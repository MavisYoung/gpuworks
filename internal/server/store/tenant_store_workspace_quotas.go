package store

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"gpuworks.ai/gpuworks/internal/proto"

	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// WorkspaceQuotaTopic is the bus topic of quota overrides; the key is the
// account's ID.
const WorkspaceQuotaTopic = "workspace_quota"

// WorkspaceQuota is the override of account userID; ok is false when the
// account has the site's default.
func (t *TenantStore) WorkspaceQuota(userID uint) (wsrow.Quota, bool, error) {
	db := t.reader()
	if err := t.requireAccount(db, userID); err != nil {
		return wsrow.Quota{}, false, err
	}
	var rows []UserWorkspaceQuota
	if err := quotaOf(db, userID).Find(&rows).Error; err != nil || len(rows) == 0 {
		return wsrow.Quota{}, false, err
	}
	return wsrow.Quota{MaxCards: rows[0].MaxCards, MaxWorkspaces: rows[0].MaxWorkspaces}, true, nil
}

// setWorkspaceQuota is the write of the method of that name.
func (t *TenantStore) setWorkspaceQuota(by *Audit, userID uint, quota *wsrow.Quota) error {
	return t.s.workspaceWrite(by, t.db(), func(tx *gorm.DB, w *written) error {
		account, err := t.account(tx, userID)
		if err != nil {
			return err
		}
		w.changed(UserAuditObject(&account))
		w.then(func() { t.s.publishOwned(t.id, WorkspaceQuotaTopic, uintKey(userID), wsrow.ChangeUpdated) })
		if quota == nil {
			return deleteWorkspaceQuotasTx(tx, []uint{userID})
		}
		return t.mark(tx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "user_id"}}, UpdateAll: true}).
			Create(&UserWorkspaceQuota{UserID: userID, MaxCards: quota.MaxCards, MaxWorkspaces: quota.MaxWorkspaces}).Error
	})
}

// WorkspaceUsage is what account userID takes of its quota: the cards its
// workspaces hold and the workspaces it keeps.
func (t *TenantStore) WorkspaceUsage(userID uint) (cards, workspaces int, err error) {
	db := t.reader()
	var rows []Workspace
	if err := t.workspaces(db).Select("id", "desired").Where("user_id = ?", userID).Find(&rows).Error; err != nil {
		return 0, 0, err
	}
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
		if r.Desired != proto.WorkspaceDesiredDeleted {
			workspaces++
		}
	}
	var held int64
	if len(ids) > 0 {
		err = workspaceChildren(db, ids).Model(&CardClaim{}).Where("held").Count(&held).Error
	}
	return int(held), workspaces, err
}
