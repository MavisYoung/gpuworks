package store

import (
	"slices"
	"time"

	"gorm.io/gorm"

	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// Declared ports and the idle bookkeeping of a workspace. Neither is part of
// its node's body.

func portRow(id string, pos int, p wsrow.Port) *WorkspacePort {
	return &WorkspacePort{WorkspaceID: id, Port: p.Port, Pos: pos, Name: p.Name, Protocol: p.Protocol,
		Visibility: p.Visibility, EntryPort: p.EntryPort}
}

func (t *TenantStore) portsOf(tx *gorm.DB, id string) *gorm.DB {
	return workspaceChildren(t.mark(tx), []string{id}).Model(&WorkspacePort{})
}

// addWorkspacePort is the write of AuditedTenantWorkspaces.AddWorkspacePort.
func (t *TenantStore) addWorkspacePort(by *Audit, id string, p wsrow.Port) (wsrow.Workspace, error) {
	return t.changeWorkspace(by, id, func(tx *gorm.DB, _ *Workspace) (workspaceChange, error) {
		var ports []WorkspacePort
		if err := t.portsOf(tx, id).Find(&ports).Error; err != nil {
			return unchanged, err
		}
		pos := 0
		for _, q := range ports {
			if q.Port == p.Port || q.Name == p.Name {
				return unchanged, wsrow.ErrNameTaken
			}
			pos = max(pos, q.Pos+1)
		}
		p.EntryPort = 0
		return rowChanged, t.mark(tx).Create(portRow(id, pos, p)).Error
	})
}

// onePort changes the declared port port of workspace id with change, which
// answers how many rows it wrote; none is wsrow.ErrNotFound.
func (t *TenantStore) onePort(by *Audit, id string, port int, change func(q *gorm.DB) *gorm.DB) (wsrow.Workspace, error) {
	return t.changeWorkspace(by, id, func(tx *gorm.DB, _ *Workspace) (workspaceChange, error) {
		result := change(t.portsOf(tx, id).Where("port = ?", port))
		if result.Error == nil && result.RowsAffected == 0 {
			return unchanged, wsrow.ErrNotFound
		}
		return rowChanged, result.Error
	})
}

// removeWorkspacePort is the write of AuditedTenantWorkspaces.RemoveWorkspacePort.
func (t *TenantStore) removeWorkspacePort(by *Audit, id string, port int) (wsrow.Workspace, error) {
	return t.onePort(by, id, port, func(q *gorm.DB) *gorm.DB { return q.Delete(&WorkspacePort{}) })
}

// setWorkspacePortVisibility is the write of AuditedTenantWorkspaces.SetWorkspacePortVisibility.
func (t *TenantStore) setWorkspacePortVisibility(by *Audit, id string, port int, visibility string) (wsrow.Workspace, error) {
	return t.onePort(by, id, port, func(q *gorm.DB) *gorm.DB { return q.Update("visibility", visibility) })
}

// AssignWorkspaceEntryPort gives a declared port the first port of pool no
// workspace's port holds, unless it holds one of pool already, and answers it;
// 0 when every one is taken. It is released when the workspace stops.
func (t *TenantStore) AssignWorkspaceEntryPort(id string, port int, pool []int) (int, error) {
	assigned := 0
	_, err := t.changeWorkspace(nil, id, func(tx *gorm.DB, _ *Workspace) (workspaceChange, error) {
		var row WorkspacePort
		if err := t.portsOf(tx, id).Where("port = ?", port).Limit(1).Find(&row).Error; err != nil {
			return unchanged, err
		}
		if row.Port == 0 {
			return unchanged, wsrow.ErrNotFound
		}
		if slices.Contains(pool, row.EntryPort) {
			assigned = row.EntryPort
			return unchanged, nil
		}
		used, err := entryPortsInUse(tx)
		if err != nil {
			return unchanged, err
		}
		for _, p := range pool {
			if p > 0 && !slices.Contains(used, p) {
				assigned = p
				break
			}
		}
		if assigned == 0 {
			return unchanged, nil
		}
		return rowChanged, t.portsOf(tx, id).Where("port = ?", port).Update("entry_port", assigned).Error
	})
	return assigned, err
}

// keepWorkspaceUntil is the write of AuditedTenantWorkspaces.KeepWorkspaceUntil.
func (t *TenantStore) keepWorkspaceUntil(by *Audit, id string, until *time.Time) (wsrow.Workspace, error) {
	return t.changeWorkspace(by, id, func(tx *gorm.DB, row *Workspace) (workspaceChange, error) {
		row.KeepUntil = utcTime(until)
		row.UpdatedAt = time.Now().UTC()
		return rowChanged, t.saveWorkspace(tx, row)
	})
}
