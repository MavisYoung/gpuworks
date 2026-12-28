package store

import (
	"context"
	"sync"
	"testing"
	"time"

	"gpuworks.ai/gpuworks/internal/server/bus"
	"gpuworks.ai/gpuworks/internal/testenv/memdb"
)

func TestInMemoryTestPoolResetsDatabaseAndStoreState(t *testing.T) {
	pool := NewInMemoryTestPool(OpenOptions{Audit: true})
	t.Cleanup(func() { _ = pool.Close() })

	// First acquire: dirty tables, seeded rows, triggers, PRAGMA, and Go caches.
	st1, err := pool.Acquire(bus.New())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st1.RegisterNode("pool-node-1", HashToken("tok-1"), "host-1"); err != nil {
		t.Fatal(err)
	}
	if err := st1.SetSetting(SettingKey("tests.pool"), `"dirty"`); err != nil {
		t.Fatal(err)
	}
	if err := st1.DB().Exec(`CREATE TRIGGER fail_events AFTER INSERT ON audit_events BEGIN SELECT RAISE(ABORT, 'injected'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if err := st1.DB().Exec(`PRAGMA foreign_keys=ON`).Error; err != nil {
		t.Fatal(err)
	}
	// Mutate a trigger-guarded seeded table to prove trigger drop/recreate works.
	if err := st1.DB().Exec(`UPDATE maintenance_phase SET phase = 'freezing', revision = revision + 1`).Error; err != nil {
		t.Fatal(err)
	}
	if err := st1.Close(); err != nil {
		t.Fatal(err)
	}
	// Double Close must be safe.
	if err := st1.Close(); err != nil {
		t.Fatal(err)
	}

	// Second acquire reuses and resets the database; compare against a brand-new OpenWith.
	beforeFresh := time.Now().UTC()
	fresh, err := OpenWith(memdb.DSN(t, "fresh_ref"), bus.New(), OpenOptions{Audit: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fresh.Close() })
	afterFresh := time.Now().UTC()

	beforePool := time.Now().UTC()
	st2, err := pool.Acquire(bus.New())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st2.Close() })
	afterPool := time.Now().UTC()

	// Both databases must match schema, triggers, sequences, and every row.
	if err := compareEmptyStoreWithRealMigration(fresh.db, beforeFresh, afterFresh, st2.db, beforePool, afterPool); err != nil {
		t.Fatalf("reset pooled store diverged from fresh OpenWith: %v", err)
	}
	// Compare the reverse direction too so extra rows or triggers in st2 fail.
	if err := compareEmptyStoreWithRealMigration(st2.db, beforePool, afterPool, fresh.db, beforeFresh, afterFresh); err != nil {
		t.Fatalf("reset pooled store has extra objects/rows vs fresh OpenWith: %v", err)
	}

	// PRAGMA foreign_keys must be back to OFF (OpenWith default).
	var fk int
	if err := st2.DB().Raw(`PRAGMA foreign_keys`).Scan(&fk).Error; err != nil {
		t.Fatal(err)
	}
	if fk != 0 {
		t.Fatalf("PRAGMA foreign_keys = %d after reset, want 0", fk)
	}

	// Inserting an audit event must succeed (fail_events trigger was dropped).
	if _, _, _, err := st2.EnsureAdmin(SystemAudit(AuditSourceSeed, "tests.pool"), "admin", "gpuworks-test-password-2026"); err != nil {
		t.Fatalf("EnsureAdmin on reset store failed (trigger leaked?): %v", err)
	}
	// Template maintenance_phase trigger must still be enforced.
	if err := st2.DB().Exec(`DELETE FROM maintenance_phase`).Error; err == nil {
		t.Fatal("DELETE FROM maintenance_phase succeeded; template trigger missing after reset")
	}
}

func TestInMemoryTestPoolDiscardsSchemaMutatedDB(t *testing.T) {
	pool := NewInMemoryTestPool(OpenOptions{Audit: true})
	t.Cleanup(func() { _ = pool.Close() })

	st1, err := pool.Acquire(bus.New())
	if err != nil {
		t.Fatal(err)
	}
	if err := st1.DB().Exec(`CREATE TABLE tmp_schema_mutation (id INTEGER PRIMARY KEY)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := st1.Close(); err != nil {
		t.Fatal(err)
	}

	st2, err := pool.Acquire(bus.New())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st2.Close() })

	var n int64
	if err := st2.DB().Raw(`SELECT count(*) FROM sqlite_master WHERE name = 'tmp_schema_mutation'`).Scan(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("mutated schema table leaked into next acquired store")
	}
}

func TestInMemoryTestPoolConcurrentAcquireAndClose(t *testing.T) {
	pool := NewInMemoryTestPool(OpenOptions{Audit: true})
	t.Cleanup(func() { _ = pool.Close() })

	var wg sync.WaitGroup
	for g := range 4 {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := range 5 {
				st, err := pool.Acquire(bus.New())
				if err != nil {
					t.Errorf("worker %d iter %d acquire: %v", worker, i, err)
					return
				}
				if _, err := st.CreateTenant(context.Background(), SystemAudit(AuditSourceSeed, "tests.pool"),
					NewTenant{Slug: "t-conc", Name: "Concurrent"}, func() *TenantLimit { return nil }); err != nil {
					t.Errorf("worker %d iter %d create tenant: %v", worker, i, err)
				}
				if err := st.Close(); err != nil {
					t.Errorf("worker %d iter %d close: %v", worker, i, err)
				}
			}
		}(g)
	}
	wg.Wait()
}
