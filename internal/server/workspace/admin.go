package workspace

import (
	"errors"
	"path"
	"strings"

	"gpuworks.ai/gpuworks/internal/server/api/dto"
	"gpuworks.ai/gpuworks/internal/server/messages"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// What administrators decide: the site's policy, the shared directories and
// one person's quota. The routes admit administrators only.

// Policy is what administrators decide about workspaces.
type Policy = wsrow.Policy

// Policy is the site's policy.
func (s *Service) Policy() Policy { return s.Store.WorkspacePolicy() }

// SetPolicy replaces it. Run tells the nodes what containers may reach now
// (networksChanged).
func (s *Service) SetPolicy(c Caller, p Policy) error {
	if err := p.Check(); err != nil {
		return messages.WrapProductError(messages.ErrorWorkspacePolicyInvalid, err.Error(), map[string]any{"detail": err.Error()}, err)
	}
	return c.Site.SetWorkspacePolicy(p)
}

// SharedDirs are the directories users can mount at /shared.
func (s *Service) SharedDirs() ([]dto.WorkspaceSharedDir, error) {
	list, err := s.Store.WorkspaceSharedDirs()
	if err != nil {
		return nil, err
	}
	ids := make([]uint, 0, len(list))
	for _, d := range list {
		ids = append(ids, d.StorageID)
	}
	storages, err := s.Store.StorageNames(ids)
	if err != nil {
		return nil, err
	}
	out := make([]dto.WorkspaceSharedDir, 0, len(list))
	for _, d := range list {
		out = append(out, showSharedDir(d, storages[d.StorageID].Name))
	}
	return out, nil
}

func showSharedDir(d wsrow.SharedDir, storage string) dto.WorkspaceSharedDir {
	return dto.WorkspaceSharedDir{ID: d.ID, Name: d.Name, StorageID: d.StorageID, Storage: storage, Path: d.Rel, ReadOnly: d.ReadOnly}
}

// SaveSharedDir adds a shared directory, or changes the one with id.
func (s *Service) SaveSharedDir(c Caller, id uint, req dto.WorkspaceSharedDirRequest) (dto.WorkspaceSharedDir, error) {
	var none dto.WorkspaceSharedDir
	if err := checkName("name", req.Name); err != nil {
		return none, err
	}
	rel := path.Clean("/" + req.Path)[1:]
	if rel == "" || strings.Contains(req.Path, "..") || strings.ContainsAny(req.Path, "\\\x00") || rel == ".gpuworks" || strings.HasPrefix(rel, ".gpuworks/") {
		return none, invalid("path", ReasonFormat) // the platform's own files are never shared
	}
	storages, err := s.Store.StorageNames([]uint{req.StorageID})
	if err != nil {
		return none, err
	}
	storage, ok := storages[req.StorageID]
	if !ok {
		return none, notFound("storage")
	}
	saved, err := c.Site.SaveWorkspaceSharedDir(wsrow.SharedDir{ID: id, Name: req.Name, StorageID: req.StorageID, Rel: rel, ReadOnly: req.ReadOnly})
	if err != nil {
		return none, sharedDirRefusal(req.Name, err)
	}
	return showSharedDir(saved, storage.Name), nil
}

// DeleteSharedDir takes a shared directory back; its files stay. One a
// container mounts is refused.
func (s *Service) DeleteSharedDir(c Caller, id uint) error {
	return sharedDirRefusal("", c.Site.DeleteWorkspaceSharedDir(id))
}

// sharedDirRefusal leaves the refusal of one in use as the store words it.
func sharedDirRefusal(name string, err error) error {
	switch {
	case errors.Is(err, wsrow.ErrNotFound):
		return notFound("shared_dir")
	case errors.Is(err, wsrow.ErrNameTaken):
		return refusal(wsrow.Workspace{Name: name}, err)
	}
	return err
}

// Quota is an account's quota and what it uses. tenantID is the account's.
func (s *Service) Quota(tenantID, userID uint) (dto.WorkspaceQuota, error) {
	q, own, err := s.InTenant(tenantID).WorkspaceQuota(userID)
	if err != nil {
		return dto.WorkspaceQuota{}, refusal(wsrow.Workspace{}, err)
	}
	if !own {
		q = s.Store.WorkspacePolicy().Quota()
	}
	cards, workspaces, err := s.InTenant(tenantID).WorkspaceUsage(userID)
	return dto.WorkspaceQuota{MaxGPUs: q.MaxCards, MaxWorkspaces: q.MaxWorkspaces, Own: own, GPUs: cards, Workspaces: workspaces}, err
}

// maxQuota bounds an account's own quota.
const maxQuota = 10000

// SetQuota gives an account its own quota, or with nil the site's again.
func (s *Service) SetQuota(c Caller, tenantID, userID uint, req *dto.WorkspaceQuotaRequest) (dto.WorkspaceQuota, error) {
	var own *wsrow.Quota
	if req != nil {
		if req.MaxGPUs < 0 || req.MaxGPUs > maxQuota || req.MaxWorkspaces < 0 || req.MaxWorkspaces > maxQuota {
			return dto.WorkspaceQuota{}, invalid("quota", ReasonRange)
		}
		own = &wsrow.Quota{MaxCards: req.MaxGPUs, MaxWorkspaces: req.MaxWorkspaces}
	}
	if err := c.Writes(tenantID).SetWorkspaceQuota(userID, own); err != nil {
		return dto.WorkspaceQuota{}, refusal(wsrow.Workspace{}, err)
	}
	return s.Quota(tenantID, userID)
}
