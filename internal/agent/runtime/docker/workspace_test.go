package docker

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestWorkspaceCommands(t *testing.T) {
	log := filepath.Join(t.TempDir(), "args")
	installFakeDocker(t, "echo \"$*\" >> '"+log+"'\ncase \"$*\" in "+
		"*'{{.State.Running}}|{{.State.Pid}}'*) echo 'true|4321';; "+
		"'container inspect --format {{.Image}}'*) echo sha256:abc;; "+
		"*'{{len .RootFS.Layers}}'*) echo 101;; "+
		"stats*) echo '3.00%|1MiB / 2MiB';; esac")
	d, ctx := New(), context.Background()
	if err := d.StartContainer(ctx, "gwws-a"); err != nil {
		t.Fatal(err)
	}
	if err := d.Commit(ctx, "gwws-a", "img:1", false); err != nil {
		t.Fatal(err)
	}
	if pid, err := d.InitPID(ctx, "gwws-a"); err != nil || pid != 4321 {
		t.Fatalf("pid = %d, %v", pid, err)
	}
	if n, err := d.ContainerImageLayers(ctx, "gwws-a"); err != nil || n != 101 {
		t.Fatalf("layers = %d, %v", n, err)
	}
	if cpu, mem, err := d.ContainerStats(ctx, "gwws-a"); err != nil || cpu != 3 || mem != 1<<20 {
		t.Fatalf("stats = %v %v %v", cpu, mem, err)
	}
	if got := d.NetworkCommand(); !slices.Equal(got, []string{"docker"}) {
		t.Fatalf("network command = %v", got)
	}
	args, _ := os.ReadFile(log)
	for _, want := range []string{"start gwws-a", "commit --pause=false gwws-a img:1"} {
		if !strings.Contains(string(args), want) {
			t.Errorf("argv lacks %q:\n%s", want, args)
		}
	}
}

func TestWorkspaceCommandFailures(t *testing.T) {
	installFakeDocker(t, "case \"$*\" in *'{{.State.Running}}'*) echo 'false|0';; *) echo 'Error: No such container' >&2; exit 1;; esac")
	d, ctx := New(), context.Background()
	if err := d.StartContainer(ctx, "gwws-a"); err == nil || !strings.Contains(err.Error(), "No such container") {
		t.Fatalf("start = %v", err)
	}
	if err := d.Commit(ctx, "gwws-a", "img:1", true); err == nil {
		t.Fatal("commit of a missing container succeeded")
	}
	if _, err := d.InitPID(ctx, "gwws-a"); err == nil {
		t.Fatal("a stopped container has a pid")
	}
	if _, err := d.ContainerImageLayers(ctx, "gwws-a"); err == nil {
		t.Fatal("layers of a missing container")
	}
}
