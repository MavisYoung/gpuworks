package workspace

import (
	"time"

	"gpuworks.ai/gpuworks/internal/server/api/dto"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// FindVolume is data volume id when c may see it: like Find, another's reads
// as missing.
func (s *Service) FindVolume(c Caller, id string) (wsrow.Volume, error) {
	var v wsrow.Volume
	var err error
	if c.PlatformAdmin {
		v, err = s.Store.GetWorkspaceVolumeAcrossTenants(id)
	} else {
		v, err = s.InTenant(c.TenantID).WorkspaceVolume(id)
	}
	if err != nil {
		return wsrow.Volume{}, volumeRefusal(v, err)
	}
	if v.UserID != c.UserID && !c.administers(v.TenantID) {
		return wsrow.Volume{}, notFound("volume")
	}
	return v, nil
}

// Volumes are the data volumes c may see; mine narrows an administrator's
// answer to the caller's own.
func (s *Service) Volumes(c Caller, mine bool) ([]wsrow.Volume, error) {
	switch {
	case c.PlatformAdmin && !mine:
		return s.Store.ListWorkspaceVolumesAcrossTenants()
	case c.administers(c.TenantID) && !mine:
		return s.InTenant(c.TenantID).WorkspaceVolumes(0)
	}
	return s.InTenant(c.TenantID).WorkspaceVolumes(c.UserID)
}

// CreateVolume makes a data volume no workspace mounts yet.
func (s *Service) CreateVolume(c Caller, req dto.WorkspaceVolumeRequest) (wsrow.Volume, error) {
	v, err := s.newVolume(c, req, "", s.Store.WorkspacePolicy())
	if err != nil {
		return v, err
	}
	out, err := c.Writes(c.TenantID).CreateWorkspaceVolume(v)
	return out, volumeRefusal(v, err)
}

// ResizeVolume sets a volume's size limit. An administrator is not bound by
// the limit that bounds what a user may ask for.
func (s *Service) ResizeVolume(c Caller, id string, limitBytes int64) (wsrow.Volume, error) {
	v, err := s.FindVolume(c, id)
	if err != nil {
		return v, err
	}
	if limitBytes < 0 || (!c.administers(v.TenantID) && beyond(limitBytes, s.Store.WorkspacePolicy().VolumeLimitBytes)) {
		return v, invalid("limit_bytes", ReasonRange)
	}
	return s.changeVolume(c, id, func(t TenantWrites) error { return t.ResizeWorkspaceVolume(id, limitBytes) })
}

// DeleteVolume puts a volume into the trash for as long as the site's policy
// says. With permanent, or where the policy keeps nothing, it is deleted for
// good, also out of the trash.
func (s *Service) DeleteVolume(c Caller, id string, permanent bool) (wsrow.Volume, error) {
	return s.changeVolume(c, id, func(t TenantWrites) error {
		if hours := s.Store.WorkspacePolicy().VolumeTrashHours; hours > 0 && !permanent {
			return t.TrashWorkspaceVolume(id, s.Now().UTC().Add(time.Duration(hours)*time.Hour).Truncate(time.Second))
		}
		return t.PurgeWorkspaceVolume(id)
	})
}

// RestoreVolume takes a volume out of the trash, under a new name when one is
// given: its own may be taken by now.
func (s *Service) RestoreVolume(c Caller, id, name string) (wsrow.Volume, error) {
	if name != "" {
		if err := checkName("name", name); err != nil {
			return wsrow.Volume{}, err
		}
	}
	return s.changeVolume(c, id, func(t TenantWrites) error { return t.RestoreWorkspaceVolume(id, name) })
}

// changeVolume runs write on a volume c may see and answers it as it is then.
func (s *Service) changeVolume(c Caller, id string, write func(TenantWrites) error) (wsrow.Volume, error) {
	v, err := s.FindVolume(c, id)
	if err != nil {
		return v, err
	}
	if err := write(c.Writes(v.TenantID)); err != nil {
		return v, volumeRefusal(v, err)
	}
	return s.FindVolume(c, id)
}

// newVolume is the volume a request asks to make, named after the workspace
// unless it has a name of its own.
func (s *Service) newVolume(c Caller, req dto.WorkspaceVolumeRequest, name string, p wsrow.Policy) (wsrow.Volume, error) {
	out := wsrow.Volume{TenantID: c.TenantID, UserID: c.UserID, Name: name, StorageID: req.StorageID, LimitBytes: p.VolumeLimitBytes}
	if req.Name != "" {
		out.Name = req.Name
	}
	if err := checkName("volume.name", out.Name); err != nil {
		return out, err
	}
	if req.LimitBytes != nil {
		out.LimitBytes = *req.LimitBytes
	}
	// The site's limit bounds what a user can ask for; 0 asks for none.
	if out.LimitBytes < 0 || beyond(out.LimitBytes, p.VolumeLimitBytes) {
		return out, invalid("volume.limit_bytes", ReasonRange)
	}
	storages, err := s.Store.StorageNames([]uint{req.StorageID})
	if err != nil {
		return out, err
	}
	if _, ok := storages[req.StorageID]; !ok {
		return out, notFound("storage")
	}
	return out, nil
}

// beyond reports a size limit above most, where 0 is no limit.
func beyond(limit, most int64) bool { return most > 0 && (limit == 0 || limit > most) }

// volumeOf is the volume ws mounts, nil for none.
func (s *Service) volumeOf(ws wsrow.Workspace) (*wsrow.Volume, error) {
	if ws.VolumeID == "" {
		return nil, nil
	}
	v, err := s.InTenant(ws.TenantID).WorkspaceVolume(ws.VolumeID)
	if err != nil {
		return nil, refusal(ws, err)
	}
	return &v, nil
}
