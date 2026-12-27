package store

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func workspaceTables(t *testing.T, db *gorm.DB) []string {
	t.Helper()
	var names []string
	if err := db.Raw(`SELECT name FROM sqlite_schema WHERE type = 'table' AND (name LIKE 'workspace%' OR name IN ('card_claims', 'user_ssh_keys', 'user_workspace_quotas')) ORDER BY name`).Scan(&names).Error; err != nil {
		t.Fatal(err)
	}
	return names
}

func TestMigration341(t *testing.T) {
	db := openTestSQLiteFile(t, filepath.Join(t.TempDir(), "gpuworks.db"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	var through []migration
	var last migration
	for _, m := range migrations {
		if m.Version <= 340 {
			through = append(through, m)
		}
		if m.Version == 341 {
			last = m
		}
	}
	if err := migrateDB(db, through); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO tenants (id, slug, name, created_at) VALUES (2, 'acme', 'Acme', '2026-12-01 03:04:05')`).Error; err != nil {
		t.Fatal(err)
	}
	if got := workspaceTables(t, db); len(got) != 0 {
		t.Fatalf("tables at 340: %v", got)
	}
	marked := func() (n int64) {
		if err := db.Model(&SchemaMigration{}).Where("version = 341").Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n
	}

	failing := last
	broken := errors.New("disk full")
	failing.Apply = func(tx *gorm.DB) error {
		if err := last.Apply(tx); err != nil {
			return err
		}
		return broken
	}
	if err := migrateDB(db, append(slices.Clone(through), failing)); !errors.Is(err, broken) {
		t.Fatalf("failing migration = %v", err)
	}
	if got := workspaceTables(t, db); len(got) != 0 || marked() != 0 {
		t.Fatalf("after the failure: tables %v, %d markers", got, marked())
	}

	full := append(slices.Clone(through), last)
	for range 2 {
		if err := migrateDB(db, full); err != nil {
			t.Fatal(err)
		}
	}
	if err := last.Apply(db); err != nil {
		t.Fatalf("applying again: %v", err)
	}
	want := []string{"card_claims", "user_ssh_keys", "user_workspace_quotas", "workspace_args", "workspace_bound_cards",
		"workspace_envs", "workspace_images", "workspace_mounts", "workspace_ports", "workspace_shared_dirs", "workspace_volumes", "workspaces"}
	if got := workspaceTables(t, db); !slices.Equal(got, want) || marked() != 1 {
		t.Fatalf("tables %v, %d markers", got, marked())
	}
	var name string
	if err := db.Raw(`SELECT name FROM tenants WHERE id = 2`).Scan(&name).Error; err != nil || name != "Acme" {
		t.Fatalf("data from 340: %q, %v", name, err)
	}
	for _, model := range []any{&Workspace{}, &WorkspaceArg{}, &WorkspaceEnv{}, &WorkspaceMount{}, &WorkspacePort{}, &WorkspaceBoundCard{},
		&CardClaim{}, &WorkspaceVolume{}, &WorkspaceImage{}, &UserSSHKey{}, &WorkspaceSharedDir{}, &UserWorkspaceQuota{}} {
		stmt := &gorm.Statement{DB: db}
		if err := stmt.Parse(model); err != nil {
			t.Fatal(err)
		}
		for _, field := range stmt.Schema.DBNames {
			if !db.Migrator().HasColumn(model, field) {
				t.Errorf("%s has no column %s", stmt.Schema.Table, field)
			}
		}
	}
}
