package store

import (
	"errors"
	"time"

	"gorm.io/gorm"

	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// The platform's views of compute containers: administrators' lists and the
// service's queue, idle sweep, node reports and node bodies, which span
// tenants. What the platform then does to one goes through its tenant's handle
// (InTenant(w.TenantID)).

// ListWorkspacesAcrossTenants is TenantStore.Workspaces over every tenant.
func (s *Store) ListWorkspacesAcrossTenants(f wsrow.Filter) ([]wsrow.Workspace, int64, error) {
	db := s.reader()
	all := func() *gorm.DB { return filterWorkspaces(acrossTenants(db).db.Model(&Workspace{}), f) }
	var total int64
	if err := all().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []Workspace
	if err := pageWorkspaces(all(), f).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out, err := loadWorkspaces(acrossTenants(db).db, rows)
	return out, total, err
}

// GetWorkspaceAcrossTenants is workspace id whichever tenant owns it.
func (s *Store) GetWorkspaceAcrossTenants(id string) (wsrow.Workspace, error) {
	db := s.reader()
	var row Workspace
	err := acrossTenants(db).db.Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return wsrow.Workspace{}, wsrow.ErrNotFound
	}
	if err != nil {
		return wsrow.Workspace{}, err
	}
	return oneWorkspace(acrossTenants(db).db, row)
}

// WaitingWorkspacesAcrossTenants are the workspaces that wait for cards, first
// come first.
func (s *Store) WaitingWorkspacesAcrossTenants() ([]wsrow.Workspace, error) {
	return s.indexedWorkspaces(whereWaiting, "wait_since, id")
}

// RunningWorkspacesAcrossTenants are the running ones, for the idle sweep.
func (s *Store) RunningWorkspacesAcrossTenants() ([]wsrow.Workspace, error) {
	return s.indexedWorkspaces(whereRunning, "idle_since, id")
}

func (s *Store) indexedWorkspaces(where, order string) ([]wsrow.Workspace, error) {
	db := s.reader()
	var rows []Workspace
	if err := acrossTenants(db).db.Where(where).Order(order).Find(&rows).Error; err != nil {
		return nil, err
	}
	return loadWorkspaces(acrossTenants(db).db, rows)
}

// ApplyWorkspaceReportAcrossTenants applies a node's report of a workspace.
// One of a workspace that is gone, or is not on that node, changes nothing.
func (s *Store) ApplyWorkspaceReportAcrossTenants(r wsrow.Report) error {
	var rows []Workspace
	if err := acrossTenants(s.reader()).db.Where("id = ?", r.ID).Find(&rows).Error; err != nil || len(rows) == 0 {
		return err
	}
	if !applyReport(rows[0], r, time.Now().UTC()).changes(rows[0]) {
		return nil
	}
	return s.InTenant(rows[0].TenantID).applyWorkspaceReport(r)
}

// NodeWorkspacesAcrossTenants are the workspaces on node nodeID, deleting ones
// included, with their volumes and their owners' keys. One that waits for cards
// is there too: the node is to keep its container stopped.
func (s *Store) NodeWorkspacesAcrossTenants(nodeID uint) (wsrow.NodeSet, error) {
	db := s.reader()
	set := wsrow.NodeSet{Volumes: map[string]wsrow.Volume{}}
	var rows []Workspace
	if err := acrossTenants(db).db.Where("node_id = ?", nodeID).Order("id").Find(&rows).Error; err != nil {
		return set, err
	}
	var err error
	if set.Workspaces, err = loadWorkspaces(acrossTenants(db).db, rows); err != nil {
		return set, err
	}
	var volumeIDs []string
	owners := make([]uint, 0, len(rows))
	for _, r := range rows {
		owners = append(owners, r.UserID)
		if r.VolumeID != "" {
			volumeIDs = append(volumeIDs, r.VolumeID)
		}
	}
	if set.Keys, err = s.SSHKeysOfAccountsAcrossTenants(owners); err != nil {
		return set, err
	}
	err = inChunks(volumeIDs, func(chunk []string) error {
		var volumes []WorkspaceVolume
		if err := acrossTenants(db).db.Where("id IN ?", chunk).Find(&volumes).Error; err != nil {
			return err
		}
		loaded, err := loadVolumes(db, volumes)
		for _, v := range loaded {
			set.Volumes[v.ID] = v
		}
		return err
	})
	return set, err
}
