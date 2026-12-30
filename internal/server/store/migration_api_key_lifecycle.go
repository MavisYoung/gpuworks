package store

import "gorm.io/gorm"

// A retired prefix must never select another key, even after a rotation.
// No key, owner or tenant mapping is kept here.
//
// Ownership: platform.
type retiredAPIKeyPrefix struct {
	Digest []byte `gorm:"primaryKey;not null"`
}

func addAPIKeyLifecycle(db *gorm.DB) error {
	m := db.Migrator()
	if m.HasTable(&APIKey{}) && !m.HasColumn(&APIKey{}, "RevokedByOwner") {
		if err := m.AddColumn(&APIKey{}, "RevokedByOwner"); err != nil {
			return err
		}
	}
	if m.HasTable(&retiredAPIKeyPrefix{}) {
		return nil
	}
	return m.CreateTable(&retiredAPIKeyPrefix{})
}
