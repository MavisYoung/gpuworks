package store

import "gorm.io/gorm"

// entryPortsInUse are the ports of the entry pool workspaces hold, every
// tenant's: one read of their partial index.
func entryPortsInUse(db *gorm.DB) ([]int, error) {
	var used []int
	err := acrossTenants(db).db.Model(&WorkspacePort{}).Where("entry_port > 0").Pluck("entry_port", &used).Error
	return used, err
}
