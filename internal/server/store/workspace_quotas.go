package store

import "gorm.io/gorm"

// deleteWorkspaceQuotasTx removes the overrides of the accounts userIDs,
// which the caller read.
func deleteWorkspaceQuotasTx(tx *gorm.DB, userIDs []uint) error {
	return inChunks(userIDs, func(chunk []uint) error {
		return acrossTenants(tx).db.Where("user_id IN ?", chunk).Delete(&UserWorkspaceQuota{}).Error
	})
}
