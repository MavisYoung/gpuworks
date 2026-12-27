package workspaces

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"gpuworks.ai/gpuworks/internal/proto"
)

// rebound is the stopped workspace asked to run on other cards.
func rebound(spec proto.Workspace, binding int64, indexes ...int) proto.Workspace {
	spec.Desired, spec.Binding = proto.WorkspaceDesiredRunning, binding
	spec.GPUIndexes, spec.GPUIdents = indexes, nil
	return spec
}

func onBinding(binding int64) func(proto.WorkspaceStatus) bool {
	return func(st proto.WorkspaceStatus) bool {
		return st.State == proto.WorkspaceRunning && st.Binding == binding
	}
}

func TestARebindCommitsAndCreatesOnTheNewCards(t *testing.T) {
	h := newHarness(t)
	spec := h.stopped(t)
	spec = rebound(spec, 2, 0)
	h.apply(spec)
	h.rec.wait(t, "rebound", onBinding(2))
	ws := h.lastRun()
	image := proto.WorkspaceBindingImage(wsID, 2)
	if ws.Image != image || !slices.Equal(ws.GPUIndexes, []int{0}) || ws.Env["NVIDIA_VISIBLE_DEVICES"] != "0" {
		t.Fatalf("workload = %+v", ws)
	}
	if h.file("/root/notes.txt") != "hello" || h.d.count("pull") != 0 {
		t.Fatalf("file %q, pulls %d", h.file("/root/notes.txt"), h.d.count("pull"))
	}
	// Again, to no card: the grant's variable is blanked and the first
	// binding image goes.
	spec.Desired = proto.WorkspaceDesiredStopped
	h.apply(spec)
	h.rec.state(t, proto.WorkspaceStopped, "")
	spec = rebound(spec, 3)
	h.apply(spec)
	h.rec.wait(t, "rebound again", onBinding(3))
	ws = h.lastRun()
	if v, set := ws.Env["NVIDIA_VISIBLE_DEVICES"]; !set || v != "" {
		t.Fatalf("stale grant env = %q %t", v, set)
	}
	if !slices.Contains(h.d.removedImg, image) || slices.Contains(h.d.removedImg, proto.WorkspaceBindingImage(wsID, 3)) {
		t.Fatalf("removed images = %v", h.d.removedImg)
	}
	if h.file("/root/notes.txt") != "hello" {
		t.Fatal("the files did not follow the second rebind")
	}
}

func TestARefusedRebindKeepsTheContainer(t *testing.T) {
	boom := errors.New("no space left on device")
	for name, tc := range map[string]struct {
		code, want string
		broken     func(*harness)
	}{
		"commit fails":      {proto.ErrorWorkspaceRebind, "no space", func(h *harness) { h.d.fail["commit"] = boom }},
		"remove fails":      {proto.ErrorWorkspaceRebind, "no space", func(h *harness) { h.d.fail["remove"] = boom }},
		"layers unknown":    {proto.ErrorWorkspaceRebind, "count", func(h *harness) { h.d.fail["layers"] = boom }},
		"too many layers":   {proto.ErrorWorkspaceRebind, "100 layers", func(h *harness) { h.d.layers = 100 }},
		"cards not granted": {proto.ErrorWorkspaceDevices, "no space", func(h *harness) { h.grantErr = boom }},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			spec := h.stopped(t)
			h.d.with(func() { h.mu.Lock(); defer h.mu.Unlock(); tc.broken(h) })
			h.apply(rebound(spec, 2, 0))
			st := h.rec.state(t, proto.WorkspaceFailed, tc.code)
			if !strings.Contains(st.Message, tc.want) {
				t.Fatalf("message = %q", st.Message)
			}
			if h.file("/root/notes.txt") != "hello" || h.runCount() != 1 {
				t.Fatal("the old container was lost")
			}
		})
	}
}

// flatDriver is a driver that can flatten.
type flatDriver struct {
	*fakeDriver
	flattened []string
}

func (d *flatDriver) Flatten(ctx context.Context, name, ref string) error {
	if err := d.Commit(ctx, name, ref, false); err != nil {
		return err
	}
	d.flattened = append(d.flattened, ref)
	return nil
}

func TestADeepImageIsFlattenedWhereTheDriverCan(t *testing.T) {
	h := newHarness(t)
	flat := &flatDriver{fakeDriver: h.d}
	spec := h.stopped(t)
	h.m.Close()
	h.cfg.Driver = driverOf(flat)
	h.d.layers = 100
	h.restart()
	h.sync(rebound(spec, 2, 0))
	h.rec.wait(t, "rebound", onBinding(2))
	if !slices.Equal(flat.flattened, []string{proto.WorkspaceBindingImage(wsID, 2)}) {
		t.Fatalf("flattened = %v", flat.flattened)
	}
}

// A rebind that removed the old container and did not create the new one must
// create from the committed image, after an agent restart too, and never from
// the original image.
func TestAHalfDoneRebindResumesFromItsImage(t *testing.T) {
	h := newHarness(t)
	spec := h.stopped(t)
	h.setFail("run", errors.New("daemon gone"))
	spec = rebound(spec, 2, 0)
	h.apply(spec)
	h.rec.state(t, proto.WorkspaceFailed, proto.ErrorWorkspaceStart)
	if h.has() {
		t.Fatal("container still there")
	}
	h.setFail("run", nil)
	h.restart()
	stopped := spec
	stopped.Desired, stopped.Created = proto.WorkspaceDesiredStopped, true
	h.sync(stopped)
	if st := h.rec.state(t, proto.WorkspaceStopped, ""); !st.Container {
		t.Fatal("the files in the binding image are not reported")
	}
	if h.runCount() != 1 {
		t.Fatal("created while it is to be stopped")
	}
	spec.Created = true
	h.apply(spec)
	h.rec.wait(t, "running", onBinding(2))
	if h.lastRun().Image != proto.WorkspaceBindingImage(wsID, 2) || h.file("/root/notes.txt") != "hello" {
		t.Fatalf("image %q, file %q", h.lastRun().Image, h.file("/root/notes.txt"))
	}
}

// An agent stopped while the commit ran redoes it from the old container.
func TestAnAgentRestartDuringACommitRedoesTheRebind(t *testing.T) {
	h := newHarness(t)
	spec := h.stopped(t)
	h.d.with(func() { h.d.block["commit"] = make(chan struct{}) })
	spec = rebound(spec, 2, 0)
	h.apply(spec)
	eventually(t, "committing", func() bool { return h.d.count("commit") == 1 })
	h.restart()
	h.d.with(func() { delete(h.d.block, "commit") })
	h.sync(spec)
	h.rec.wait(t, "running", onBinding(2))
	if h.file("/root/notes.txt") != "hello" {
		t.Fatal("files lost")
	}
}
