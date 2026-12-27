package store

// WorkspaceSharedDir is a directory of a storage offered to every workspace.
//
// Ownership: platform.
type WorkspaceSharedDir struct {
	ID        uint   `gorm:"primaryKey"`
	Name      string `gorm:"size:64;not null"`
	StorageID uint   `gorm:"not null"`
	Rel       string `gorm:"size:512;not null"`
	ReadOnly  bool   `gorm:"not null"`
}

// UserWorkspaceQuota overrides the site's workspace quota for one account; no
// row means the site default. 0 is no limit.
//
// Ownership: tenant, from User.
type UserWorkspaceQuota struct {
	UserID        uint `gorm:"primaryKey;autoIncrement:false"`
	MaxCards      int  `gorm:"not null"`
	MaxWorkspaces int  `gorm:"not null"`
}

// TableName names the table; gorm would take "quota" for its own plural.
func (UserWorkspaceQuota) TableName() string { return "user_workspace_quotas" }
