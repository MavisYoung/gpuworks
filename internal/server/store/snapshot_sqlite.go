package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// auxiliarySQLiteNames are optional companion SQLite databases in a server
// data directory that SnapshotSQLiteDataDir snapshots alongside gpuworks.db
// when present.
var auxiliarySQLiteNames = []string{"stats.db", "ux.db", "logs.db", "metrics.db"}

// SQLiteDataSnapshot describes a consistent live snapshot taken from a running
// SQLite server data directory without stopping the server.
type SQLiteDataSnapshot struct {
	OutDir          string        `json:"out_dir"`
	DatabaseBytes   int64         `json:"database_bytes"`
	DatabaseSHA256  string        `json:"database_sha256"`
	MasterKeySHA256 string        `json:"master_key_sha256"`
	Auxiliary       []string      `json:"auxiliary,omitempty"`
	Elapsed         time.Duration `json:"-"`
	ElapsedMs       int64         `json:"elapsed_ms"`
}

// SnapshotSQLiteDataDir takes a consistent, self-contained hot snapshot of a
// SQLite data directory (gpuworks.db, master.key, and optional auxiliary
// SQLite databases) into outDir without stopping the running server.
//
// Each SQLite database is opened read-only and copied via VACUUM main INTO,
// which acquires only a shared read snapshot over committed WAL frames and
// produces a single standalone file needing no -wal or -shm sidecars. outDir
// must not already exist; any failure removes the partial outDir.
func SnapshotSQLiteDataDir(ctx context.Context, dataDir, outDir string) (SQLiteDataSnapshot, error) {
	start := time.Now().UTC()
	if dataDir == "" || outDir == "" {
		return SQLiteDataSnapshot{}, errors.New("data directory and output directory are required")
	}
	absData, err := filepath.Abs(dataDir)
	if err != nil {
		return SQLiteDataSnapshot{}, err
	}
	absOut, err := filepath.Abs(outDir)
	if err != nil {
		return SQLiteDataSnapshot{}, err
	}
	if absOut == absData {
		return SQLiteDataSnapshot{}, errors.New("output directory must differ from data directory")
	}
	if _, err := os.Lstat(filepath.Join(absData, "gpuworks.db.dqlite")); err == nil {
		return SQLiteDataSnapshot{}, errors.New("data directory holds a replicated database (gpuworks.db.dqlite), not a SQLite database")
	} else if !errors.Is(err, os.ErrNotExist) {
		return SQLiteDataSnapshot{}, err
	}
	srcDB := filepath.Join(absData, "gpuworks.db")
	if err := requireRegularSourceFile(srcDB); err != nil {
		return SQLiteDataSnapshot{}, err
	}
	srcKey := filepath.Join(absData, "master.key")
	if err := requireRegularSourceFile(srcKey); err != nil {
		return SQLiteDataSnapshot{}, err
	}

	if err := os.Mkdir(absOut, 0o700); err != nil {
		return SQLiteDataSnapshot{}, fmt.Errorf("create snapshot output directory %s: %w", absOut, err)
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(absOut)
		}
	}()

	dstDB := filepath.Join(absOut, "gpuworks.db")
	if err := snapshotOneSQLiteFile(ctx, srcDB, dstDB, true); err != nil {
		return SQLiteDataSnapshot{}, fmt.Errorf("snapshot gpuworks.db: %w", err)
	}
	dbBytes, dbSum, err := hashSnapshotFile(dstDB)
	if err != nil {
		return SQLiteDataSnapshot{}, err
	}

	dstKey := filepath.Join(absOut, "master.key")
	if err := copyPrivateSnapshotFile(srcKey, dstKey); err != nil {
		return SQLiteDataSnapshot{}, fmt.Errorf("copy master.key: %w", err)
	}
	_, keySum, err := hashSnapshotFile(dstKey)
	if err != nil {
		return SQLiteDataSnapshot{}, err
	}

	var aux []string
	for _, name := range auxiliarySQLiteNames {
		src := filepath.Join(absData, name)
		info, err := os.Lstat(src)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return SQLiteDataSnapshot{}, err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		if err := snapshotOneSQLiteFile(ctx, src, filepath.Join(absOut, name), false); err != nil {
			return SQLiteDataSnapshot{}, fmt.Errorf("snapshot %s: %w", name, err)
		}
		aux = append(aux, name)
	}

	elapsed := time.Since(start)
	keep = true
	return SQLiteDataSnapshot{
		OutDir:          absOut,
		DatabaseBytes:   dbBytes,
		DatabaseSHA256:  dbSum,
		MasterKeySHA256: keySum,
		Auxiliary:       aux,
		Elapsed:         elapsed,
		ElapsedMs:       elapsed.Milliseconds(),
	}, nil
}

func requireRegularSourceFile(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("inspect %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s must be a regular file", path)
	}
	return nil
}

func snapshotOneSQLiteFile(ctx context.Context, src, dst string, checkIntegrity bool) error {
	db, err := openSQLiteImportReader(ctx, src, false)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := createSQLiteImportBackup(ctx, db, dst); err != nil {
		return err
	}
	if !checkIntegrity {
		return nil
	}
	checkDB, err := openSQLiteImportReader(ctx, dst, true)
	if err != nil {
		return fmt.Errorf("reopen snapshot for integrity check: %w", err)
	}
	defer checkDB.Close()
	var result string
	if err := checkDB.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&result); err != nil {
		return fmt.Errorf("integrity check snapshot: %w", err)
	}
	if result != "ok" {
		return fmt.Errorf("snapshot failed integrity check: %s", result)
	}
	return nil
}

func copyPrivateSnapshotFile(src, dst string) (retErr error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() { retErr = errors.Join(retErr, out.Close()) }()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}

func hashSnapshotFile(path string) (int64, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return 0, "", err
	}
	return n, hex.EncodeToString(h.Sum(nil)), nil
}
