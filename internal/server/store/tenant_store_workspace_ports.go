package store

import (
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

// keepWorkspaceUntil is the write of AuditedTenantWorkspaces.KeepWorkspaceUntil.
func (t *TenantStore) keepWorkspaceUntil(by *Audit, id string, until *time.Time) (wsrow.Workspace, error) {
	return t.changeWorkspace(by, id, func(tx *gorm.DB, row *Workspace) (workspaceChange, error) {
		row.KeepUntil = utcTime(until)
		row.UpdatedAt = time.Now().UTC()
		return rowChanged, t.saveWorkspace(tx, row)
	})
}
