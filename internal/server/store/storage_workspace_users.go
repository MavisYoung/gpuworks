package store

import "gorm.io/gorm"

// addStorageWorkspaceUsers adds what compute containers keep on a storage:
// data volumes and shared directories. Their files are on it, so it can be
// neither removed nor moved while they exist.
func addStorageWorkspaceUsers(db *gorm.DB, storageID uint, users *StorageUserIDs) error {
	if err := acrossTenants(db).db.Model(&WorkspaceVolume{}).Where("storage_id = ?", storageID).Order("id").
		Pluck("id", &users.VolumeIDs).Error; err != nil {
		return err
	}
	return db.Model(&WorkspaceSharedDir{}).Where("storage_id = ?", storageID).Order("id").
		Pluck("id", &users.SharedDirIDs).Error
}
