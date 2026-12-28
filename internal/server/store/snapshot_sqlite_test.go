package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"gpuworks.ai/gpuworks/internal/server/bus"
)

func TestSnapshotSQLiteDataDirLiveWhileServing(t *testing.T) {
	dataDir := t.TempDir()
	dbPath := filepath.Join(dataDir, "gpuworks.db")
	st, err := OpenWith(dbPath, bus.New(), OpenOptions{})
	if err != nil {
		t.Fatalf("open live store: %v", err)
	}
	defer st.Close()

	// Write live data while the store stays open (WAL mode active).
	if err := st.SetSetting("snapshot_canary", `"live-value"`); err != nil {
		t.Fatalf("set setting: %v", err)
	}
	keyContent := []byte("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	if err := os.WriteFile(filepath.Join(dataDir, "master.key"), keyContent, 0o600); err != nil {
		t.Fatalf("write master.key: %v", err)
	}

	outDir := filepath.Join(t.TempDir(), "hot-snap")
	snap, err := SnapshotSQLiteDataDir(context.Background(), dataDir, outDir)
	if err != nil {
		t.Fatalf("SnapshotSQLiteDataDir: %v", err)
	}
	if snap.DatabaseBytes <= 0 || len(snap.DatabaseSHA256) != 64 || len(snap.MasterKeySHA256) != 64 {
		t.Fatalf("unexpected snapshot metadata: %+v", snap)
	}

	// Open the snapshot independently while the original store is STILL open.
	snapStore, err := OpenWith(filepath.Join(outDir, "gpuworks.db"), bus.New(), OpenOptions{})
	if err != nil {
		t.Fatalf("open snapshot store: %v", err)
	}
	defer snapStore.Close()
	val := snapStore.GetSetting("snapshot_canary")
	if val != `"live-value"` {
		t.Fatalf("snapshot setting = %q, want %q", val, `"live-value"`)
	}

	// Verify master.key mode and contents.
	keyInfo, err := os.Stat(filepath.Join(outDir, "master.key"))
	if err != nil {
		t.Fatalf("stat snapshot master.key: %v", err)
	}
	if keyInfo.Mode().Perm() != 0o600 {
		t.Fatalf("snapshot master.key mode = %o, want 0600", keyInfo.Mode().Perm())
	}
	gotKey, err := os.ReadFile(filepath.Join(outDir, "master.key"))
	if err != nil || string(gotKey) != string(keyContent) {
		t.Fatalf("snapshot master.key mismatch: %q, err=%v", gotKey, err)
	}

	// Refuses overwriting an existing output directory.
	if _, err := SnapshotSQLiteDataDir(context.Background(), dataDir, outDir); err == nil {
		t.Fatal("expected error when output directory already exists")
	}
}
