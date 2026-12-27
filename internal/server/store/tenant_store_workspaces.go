package store

import (
	"errors"

	"gorm.io/gorm"

	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// The tenant handle on compute containers (ADR 0173): every statement on the
// tenant's workspaces, volumes, saved images and SSH keys carries the tenant,
// and the workspaces' child tables are read by workspace ids this handle (or a
// listed cross-tenant site) read. What a method does not find, another
// tenant's row included, is wsrow.ErrNotFound.

func tenantWorkspaces(db *gorm.DB, tenant TenantID) *gorm.DB {
	return db.Model(&Workspace{}).Where("tenant_id = ?", tenant)
}

func (t *TenantStore) workspaces(db *gorm.DB) *gorm.DB { return tenantWorkspaces(db, t.id) }

func (t *TenantStore) workspaceVolumes(db *gorm.DB) *gorm.DB {
	return db.Model(&WorkspaceVolume{}).Where("tenant_id = ?", t.id)
}

func (t *TenantStore) sshKeys(db *gorm.DB) *gorm.DB {
	return db.Model(&UserSSHKey{}).Where("tenant_id = ?", t.id)
}

// workspaceChildren is db on the rows of one child table of the workspaces
// ids, which the caller read.
func workspaceChildren(db *gorm.DB, ids []string) *gorm.DB {
	return db.Where("workspace_id IN ?", ids)
}

// quotaOf is db on the quota override of account userID, an account the
// caller read.
func quotaOf(db *gorm.DB, userID uint) *gorm.DB {
	return db.Model(&UserWorkspaceQuota{}).Where("user_id = ?", userID)
}

// row reads workspace id in the tenant.
func (t *TenantStore) workspaceRow(db *gorm.DB, id string) (Workspace, error) {
	var row Workspace
	err := t.workspaces(db).Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, wsrow.ErrNotFound
	}
	return row, err
}

// Workspace is workspace id with its rows.
func (t *TenantStore) Workspace(id string) (wsrow.Workspace, error) {
	db := t.reader()
	row, err := t.workspaceRow(db, id)
	if err != nil {
		return wsrow.Workspace{}, err
	}
	return oneWorkspace(db, row)
}

func filterWorkspaces(q *gorm.DB, f wsrow.Filter) *gorm.DB {
	if f.UserID != 0 {
		q = q.Where("user_id = ?", f.UserID)
	}
	if f.State != "" {
		q = q.Where("state = ?", f.State)
	}
	if f.NodeID != 0 {
		q = q.Where("node_id = ?", f.NodeID)
	}
	return q
}

func pageWorkspaces(q *gorm.DB, f wsrow.Filter) *gorm.DB {
	q = q.Order("created_at DESC, id DESC")
	if f.Limit > 0 {
		q = q.Limit(f.Limit).Offset(f.Offset)
	}
	return q
}

// Workspaces lists the tenant's workspaces, newest first, and how many match f.
func (t *TenantStore) Workspaces(f wsrow.Filter) ([]wsrow.Workspace, int64, error) {
	db := t.reader()
	var total int64
	if err := filterWorkspaces(t.workspaces(db), f).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []Workspace
	if err := pageWorkspaces(filterWorkspaces(t.workspaces(db), f), f).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out, err := loadWorkspaces(db, rows)
	return out, total, err
}
