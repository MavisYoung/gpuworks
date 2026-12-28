package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"gpuworks.ai/gpuworks/internal/server/store"
)

const snapshotSQLiteCommand = "snapshot-sqlite"

// runSnapshotSQLite takes a consistent live snapshot of a SQLite data
// directory without stopping the running server.
func runSnapshotSQLite(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("gpuworks "+snapshotSQLiteCommand, flag.ContinueOnError)
	fs.SetOutput(stderr)
	dataDir := fs.String("data", "", "source SQLite server data directory containing gpuworks.db and master.key")
	outDir := fs.String("out", "", "absent destination directory to write the consistent snapshot into")
	asJSON := fs.Bool("json", false, "print the snapshot summary as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*dataDir) == "" || strings.TrimSpace(*outDir) == "" {
		return errors.New("usage: gpuworks snapshot-sqlite --data <data-dir> --out <dest-dir> [--json]")
	}
	snap, err := store.SnapshotSQLiteDataDir(ctx, strings.TrimSpace(*dataDir), strings.TrimSpace(*outDir))
	if err != nil {
		return err
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		return enc.Encode(snap)
	}
	fmt.Fprintf(stdout, "snapshot written to %s (source server was not stopped, %dms)\n", snap.OutDir, snap.ElapsedMs)
	fmt.Fprintf(stdout, "  gpuworks.db  %d bytes (sha256 %s)\n", snap.DatabaseBytes, snap.DatabaseSHA256)
	fmt.Fprintf(stdout, "  master.key   sha256 %s\n", snap.MasterKeySHA256)
	if len(snap.Auxiliary) > 0 {
		fmt.Fprintf(stdout, "  auxiliary    %s\n", strings.Join(snap.Auxiliary, ", "))
	}
	return nil
}

func snapshotSQLiteCLI(ctx context.Context, args []string) error {
	return runSnapshotSQLite(ctx, args, os.Stdout, os.Stderr)
}
