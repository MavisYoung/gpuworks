package selfinstall

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInstallWithStoppedStepsAndColdBackupDoesSingleStop(t *testing.T) {
	h := newHarness(t, t.TempDir())
	h.writeExistingInstall("v1.0.0")
	h.installSelf("new binary")
	writeFile(t, filepath.Join(h.layout.DataDir, "stats.db"), "stats data", 0o600)
	writeFile(t, filepath.Join(h.layout.DataDir, "ux.db"), "ux data", 0o600)
	writeFile(t, filepath.Join(h.layout.DataDir, "images", "layer.bin"), "huge image", 0o644)
	writeFile(t, filepath.Join(h.layout.DataDir, "catalog-packages", "pkg.tar"), "huge pkg", 0o644)

	start := time.Date(2026, 12, 28, 11, 0, 0, 0, time.UTC)
	h.now = start
	step := &recordingStep{
		pending: true,
		onApply: func() { h.now = h.now.Add(8 * time.Second) },
	}
	h.installer.WithServiceStoppedSteps(step)

	coldPath := filepath.Join(t.TempDir(), "pre-switch.tgz")
	req := h.quiet()
	req.Addr, req.AddrSet = "", false
	req.ColdBackup = coldPath

	report, err := h.installer.Install(context.Background(), req)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if report.ColdBackup != coldPath {
		t.Fatalf("report.ColdBackup = %q, want %q", report.ColdBackup, coldPath)
	}
	if report.Downtime != 8*time.Second {
		t.Fatalf("report.Downtime = %v, want 8s", report.Downtime)
	}

	// Service must have been stopped exactly once.
	stops := 0
	for _, cmd := range h.run.executed() {
		if cmd == "sudo systemctl stop gpuworks" {
			stops++
		}
	}
	if stops != 1 {
		t.Fatalf("systemctl stop count = %d, want 1; commands: %v", stops, h.run.executed())
	}

	info, err := os.Stat(coldPath)
	if err != nil {
		t.Fatalf("stat cold backup: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("cold backup mode = %o, want 0600", info.Mode().Perm())
	}
	members := readArchive(t, coldPath)
	for _, want := range []string{"gpuworks", "server.yaml", "data/gpuworks.db", "data/master.key", "data/stats.db", "data/ux.db"} {
		if _, ok := members[want]; !ok {
			t.Errorf("cold backup missing %q; members = %v", want, members)
		}
	}
	for name := range members {
		if strings.HasPrefix(name, "data/images") || strings.HasPrefix(name, "data/catalog-packages") {
			t.Errorf("cold backup should exclude %q", name)
		}
	}

	entries, err := ReadHistory(h.layout.HistoryPath())
	if err != nil || len(entries) == 0 {
		t.Fatalf("ReadHistory = %+v, %v", entries, err)
	}
	last := entries[len(entries)-1]
	if last.ColdBackup != coldPath {
		t.Fatalf("history ColdBackup = %q, want %q", last.ColdBackup, coldPath)
	}
}

func TestUpgradeWithColdBackupIncludesReplicaHelperAndStats(t *testing.T) {
	h := newHarness(t, t.TempDir())
	h.writeExistingInstall("v1.0.0")
	h.offline()
	h.replicaOnly()
	writeFile(t, filepath.Join(h.layout.Dir, helperName), "old helper", 0o755)
	writeFile(t, filepath.Join(h.layout.DataDir, "stats.db"), "stats data", 0o600)
	writeFile(t, filepath.Join(h.layout.DataDir, "ux.db"), "ux data", 0o600)
	writeFile(t, filepath.Join(h.layout.DataDir, "images", "skip.bin"), "skip", 0o644)

	archive := h.writeArchive("v2.0.0", []byte("new binary"))
	coldPath := filepath.Join(t.TempDir(), "pre-upgrade.tgz")
	req := archiveReq(archive)
	req.ColdBackup = coldPath

	report, err := h.installer.Upgrade(context.Background(), req)
	if err != nil {
		t.Fatalf("Upgrade: %v", err)
	}
	if report.ColdBackup != coldPath {
		t.Fatalf("report.ColdBackup = %q, want %q", report.ColdBackup, coldPath)
	}
	members := readArchive(t, coldPath)
	for _, want := range []string{"gpuworks", "gpuworks-dqlite", "server.yaml", "data/master.key", "data/stats.db", "data/ux.db"} {
		if _, ok := members[want]; !ok {
			t.Errorf("cold backup missing %q", want)
		}
	}
	foundReplica := false
	for name := range members {
		if strings.HasPrefix(name, "data/gpuworks.db.dqlite/") {
			foundReplica = true
		}
		if strings.HasPrefix(name, "data/images") {
			t.Errorf("cold backup should exclude %q", name)
		}
	}
	if !foundReplica {
		t.Errorf("cold backup missing replicated database members: %v", members)
	}
}

func TestColdBackupPreflightRefusesBeforeStoppingService(t *testing.T) {
	t.Run("target already exists", func(t *testing.T) {
		h := newHarness(t, t.TempDir())
		h.writeExistingInstall("v1.0.0")
		h.installSelf("new binary")
		existing := filepath.Join(t.TempDir(), "exists.tgz")
		writeFile(t, existing, "keep me", 0o600)
		req := h.quiet()
		req.Addr, req.AddrSet = "", false
		req.ColdBackup = existing
		if _, err := h.installer.Install(context.Background(), req); err == nil || !strings.Contains(err.Error(), "already exists") {
			t.Fatalf("Install = %v, want already exists error", err)
		}
		if h.run.ran("sudo systemctl stop gpuworks") {
			t.Fatalf("service was stopped despite preflight refusal: %v", h.run.executed())
		}
		if got := readFile(t, existing); got != "keep me" {
			t.Fatalf("existing file overwritten: %q", got)
		}
	})

	t.Run("target inside data directory", func(t *testing.T) {
		h := newHarness(t, t.TempDir())
		h.writeExistingInstall("v1.0.0")
		h.installSelf("new binary")
		req := h.quiet()
		req.Addr, req.AddrSet = "", false
		req.ColdBackup = filepath.Join(h.layout.DataDir, "bad.tgz")
		if _, err := h.installer.Install(context.Background(), req); err == nil || !strings.Contains(err.Error(), "outside the data directory") {
			t.Fatalf("Install = %v, want outside data directory error", err)
		}
		if h.run.ran("sudo systemctl stop gpuworks") {
			t.Fatalf("service was stopped: %v", h.run.executed())
		}
	})

	t.Run("no existing installation", func(t *testing.T) {
		h := newHarness(t, t.TempDir())
		h.installSelf("new binary")
		req := h.quiet()
		req.ColdBackup = filepath.Join(t.TempDir(), "fresh.tgz")
		if _, err := h.installer.Install(context.Background(), req); err == nil || !strings.Contains(err.Error(), "requires an existing installation") {
			t.Fatalf("Install = %v, want requires existing installation error", err)
		}
	})

	t.Run("insufficient free space", func(t *testing.T) {
		h := newHarness(t, t.TempDir())
		h.writeExistingInstall("v1.0.0")
		h.offline()
		h.freeBytes = 1
		archive := h.writeArchive("v2.0.0", []byte("new binary"))
		req := archiveReq(archive)
		req.ColdBackup = filepath.Join(t.TempDir(), "small.tgz")
		if _, err := h.installer.Upgrade(context.Background(), req); err == nil || !strings.Contains(err.Error(), "bytes") {
			t.Fatalf("Upgrade = %v, want free space error", err)
		}
		if h.run.ran("sudo systemctl stop gpuworks") {
			t.Fatalf("service was stopped despite low space: %v", h.run.executed())
		}
	})
}

func TestUpgradeCheckValidatesColdBackupWithoutWriting(t *testing.T) {
	h := newHarness(t, t.TempDir())
	h.writeExistingInstall("v1.0.0")
	h.offline()
	archive := h.writeArchive("v2.0.0", []byte("new binary"))
	coldPath := filepath.Join(t.TempDir(), "check.tgz")
	req := archiveReq(archive)
	req.Check = true
	req.ColdBackup = coldPath

	report, err := h.installer.Upgrade(context.Background(), req)
	if err != nil || !report.Checked {
		t.Fatalf("Upgrade --check = %+v, %v", report, err)
	}
	if _, err := os.Stat(coldPath); !os.IsNotExist(err) {
		t.Fatalf("--check wrote cold backup: %v", err)
	}
}
