package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/bus"
	"gpuworks.ai/gpuworks/internal/server/sshkeys"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

type wsFixture struct {
	s       *Store
	nodes   []*Node
	alice   uint
	bob     uint
	carol   uint // of tenant 2
	storage uint
}

// newWSFixture is a file store, so that concurrent writers queue as they do in
// a server, with nodes of cards H100 cards each.
func newWSFixture(t *testing.T, cards ...int) wsFixture {
	t.Helper()
	return newWSFixtureWith(t, OpenOptions{}, cards...)
}

func newWSFixtureWith(t *testing.T, opts OpenOptions, cards ...int) wsFixture {
	t.Helper()
	s, err := OpenWith(filepath.Join(t.TempDir(), "ws.db"), bus.New(), opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	f := wsFixture{s: s}
	for n, count := range cards {
		f.nodes = append(f.nodes, f.addNode(t, n, count))
	}
	seedRows(t, s, &Tenant{ID: 2, Slug: "second", Name: "Second"})
	for _, u := range []struct {
		id     *uint
		tenant TenantID
		name   string
	}{{&f.alice, DefaultTenantID, "alice"}, {&f.bob, DefaultTenantID, "bob"}, {&f.carol, 2, "carol"}} {
		row := User{TenantID: u.tenant, Username: u.name}
		if err := s.InTenant(u.tenant).mark(s.DB()).Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		*u.id = row.ID
	}
	storage := Storage{Name: "local-disks", Type: proto.StorageLocal, Enabled: true, Path: "/data"}
	seedRows(t, s, &storage)
	f.storage = storage.ID
	return f
}

func (f wsFixture) addNode(t *testing.T, n, cards int) *Node {
	t.Helper()
	uuid := fmt.Sprintf("ws-node-%d", n)
	if _, err := f.s.RegisterNode(uuid, HashToken(uuid), uuid); err != nil {
		t.Fatal(err)
	}
	f.report(t, uuid, cards, func(i int) string { return fmt.Sprintf("GPU-%d-%d", n, i) })
	node, err := f.s.NodeWithGPUs(uuid)
	if err != nil {
		t.Fatal(err)
	}
	return node
}

func (f wsFixture) report(t *testing.T, uuid string, cards int, ident func(index int) string) {
	t.Helper()
	status := proto.NodeStatus{Sys: proto.SysInfo{Hostname: uuid, GPUVendor: "nvidia", NvidiaDriver: "550.54.15",
		RuntimeDriver: "docker", RuntimePlugin: "NVIDIA Container Toolkit 1.20.0", Runtimes: []string{"docker"}}}
	for i := range cards {
		status.GPUs = append(status.GPUs, proto.GPUInfo{Index: i, UUID: ident(i), Name: "H100", MemoryTotalBytes: 80 << 30,
			ComputeCapability: "9.0", Vendor: "nvidia", ArchID: "sm_90", Healthy: true})
	}
	if err := f.s.UpdateNodeStatus(uuid, status); err != nil {
		t.Fatal(err)
	}
}

func (f wsFixture) claim(count int, nodes ...*Node) wsrow.Claim {
	c := wsrow.Claim{Want: wsrow.Want{Vendor: "nvidia", Model: "H100", Count: count}}
	for _, n := range nodes {
		c.Candidates = append(c.Candidates, wsrow.Candidate{NodeID: n.ID, CPUMillis: 1000, MemoryBytes: 1 << 30, ShmBytes: 1 << 20})
	}
	return c
}

func (f wsFixture) waiting(c wsrow.Claim) wsrow.Claim {
	until := time.Now().Add(time.Hour)
	c.Wait = &until
	return c
}

func (f wsFixture) create(t *testing.T, user uint, name string, claim wsrow.Claim) wsrow.Workspace {
	t.Helper()
	w, err := f.tenant(DefaultTenantID).CreateWorkspace(wsrow.Workspace{UserID: user, Name: name, Image: "example.com/base:1"}, nil, claim)
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	return w
}

func (f wsFixture) get(t *testing.T, id string) wsrow.Workspace {
	t.Helper()
	w, err := f.s.GetWorkspaceAcrossTenants(id)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// reportOf is a node's current report of w in state.
func reportOf(w wsrow.Workspace, state string) wsrow.Report {
	return wsrow.Report{NodeID: w.NodeID, ID: w.ID, State: state, Generation: w.Generation, Binding: w.Binding, Start: w.Start, Container: true}
}

func (f wsFixture) apply(t *testing.T, r wsrow.Report) {
	t.Helper()
	if err := f.s.ApplyWorkspaceReportAcrossTenants(r); err != nil {
		t.Fatal(err)
	}
}

func heldIndexes(w wsrow.Workspace) []int {
	var out []int
	for _, c := range w.Held {
		out = append(out, c.Index)
	}
	return out
}

func TestWorkspaceLifecycleAndStaleReports(t *testing.T) {
	f := newWSFixture(t, 2)
	ten := f.tenant(DefaultTenantID)
	events := f.s.Bus.Subscribe(64, wsrow.TopicDesired)
	defer events.Close()
	w, err := ten.CreateWorkspace(wsrow.Workspace{UserID: f.alice, Name: "dev", Image: "example.com/base:1",
		Command: []string{"sleep", "inf"}, Ports: []wsrow.Port{{Port: 8888, Name: "lab", Protocol: wsrow.PortHTTP, Visibility: wsrow.VisibilityPrivate}}},
		&wsrow.Volume{Name: "data", StorageID: f.storage}, f.claim(1, f.nodes[0]))
	if err != nil {
		t.Fatal(err)
	}
	if ev := <-events.C(); ev.Key != w.ID || ev.Reason != wsrow.ChangeUpdated || ev.Tenant != uint(DefaultTenantID) {
		t.Fatalf("event = %+v", ev)
	}
	if w.State != proto.WorkspacePending || w.NodeID != f.nodes[0].ID || !slices.Equal(heldIndexes(w), []int{0}) || w.VolumeID == "" {
		t.Fatalf("created = %+v", w)
	}
	volume, err := ten.WorkspaceVolume(w.VolumeID)
	if err != nil || volume.NodeID != f.nodes[0].ID || volume.WorkspaceID != w.ID {
		t.Fatalf("volume = %+v, %v", volume, err)
	}

	f.apply(t, reportOf(w, proto.WorkspaceRunning))
	running := f.get(t, w.ID)
	if running.State != proto.WorkspaceRunning || !running.Created || running.StartedAt == nil {
		t.Fatalf("running = %+v", running)
	}
	restarted, err := ten.RestartWorkspace(w.ID)
	if err != nil || restarted.Start != w.Start+1 {
		t.Fatalf("restart = %+v, %v", restarted, err)
	}
	stale := reportOf(running, proto.WorkspaceFailed)
	f.apply(t, stale)
	if got := f.get(t, w.ID); got.State != proto.WorkspacePending || len(got.Held) != 1 {
		t.Fatalf("a report of an older start changed it: %+v", got)
	}
	other := reportOf(restarted, proto.WorkspaceFailed)
	other.NodeID++
	f.apply(t, other)
	if got := f.get(t, w.ID); got.State != proto.WorkspacePending {
		t.Fatalf("another node's report changed it: %+v", got)
	}

	stopping, err := ten.StopWorkspace(w.ID, proto.ErrorWorkspaceIdle, "")
	if err != nil || stopping.State != proto.WorkspaceStopping || len(stopping.Held) != 1 {
		t.Fatalf("stopping = %+v, %v; cards stay until the node confirms", stopping, err)
	}
	if _, err := ten.StartWorkspace(w.ID, f.claim(1, f.nodes[0])); !errors.Is(err, wsrow.ErrState) {
		t.Fatalf("start while stopping = %v", err)
	}
	f.apply(t, reportOf(stopping, proto.WorkspaceStopped))
	stopped := f.get(t, w.ID)
	if stopped.State != proto.WorkspaceStopped || stopped.Code != proto.ErrorWorkspaceIdle || len(stopped.Held) != 0 {
		t.Fatalf("stopped = %+v", stopped)
	}

	started, err := ten.StartWorkspace(w.ID, f.claim(1, f.nodes[0]))
	if err != nil || started.Binding != 1 {
		t.Fatalf("start on the bound card = %+v, %v", started, err)
	}
	failed := reportOf(started, proto.WorkspaceFailed)
	failed.Code = proto.ErrorWorkspaceExited
	f.apply(t, failed)
	got := f.get(t, w.ID)
	if got.State != proto.WorkspaceFailed || got.Desired != proto.WorkspaceDesiredStopped || len(got.Held) != 0 {
		t.Fatalf("failed = %+v", got)
	}

	removed, err := ten.DeleteWorkspace(w.ID)
	if err != nil || removed {
		t.Fatalf("delete = %v, %v", removed, err)
	}
	gone := reportOf(f.get(t, w.ID), proto.WorkspaceStopped)
	gone.Removed = true
	f.apply(t, gone)
	if _, err := ten.Workspace(w.ID); !errors.Is(err, wsrow.ErrNotFound) {
		t.Fatalf("after removal: %v", err)
	}
	if v, err := ten.WorkspaceVolume(volume.ID); err != nil || v.WorkspaceID != "" {
		t.Fatalf("the volume outlives it: %+v, %v", v, err)
	}
}

// race runs n of attempt at once and answers their errors.
func race(n int, attempt func(i int) error) []error {
	errs := make([]error, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = attempt(i)
		}()
	}
	close(start)
	wg.Wait()
	return errs
}

func TestWorkspaceConcurrentClaimsForTheLastCard(t *testing.T) {
	f := newWSFixture(t, 1)
	errs := race(8, func(i int) error {
		_, err := f.tenant(DefaultTenantID).CreateWorkspace(
			wsrow.Workspace{UserID: f.alice, Name: fmt.Sprint("w", i), Image: "x"}, nil, f.claim(1, f.nodes[0]))
		return err
	})
	won := 0
	for _, err := range errs {
		var busy *wsrow.BusyError
		switch {
		case err == nil:
			won++
		case !errors.As(err, &busy):
			t.Errorf("loser: %v", err)
		}
	}
	if won != 1 {
		t.Fatalf("%d claims took the one card", won)
	}
}

func TestWorkspaceQuotaHoldsUnderConcurrency(t *testing.T) {
	f := newWSFixture(t, 8)
	claim := f.claim(1, f.nodes[0])
	claim.Quota = wsrow.Quota{MaxCards: 3}
	errs := race(8, func(i int) error {
		_, err := f.tenant(DefaultTenantID).CreateWorkspace(
			wsrow.Workspace{UserID: f.alice, Name: fmt.Sprint("w", i), Image: "x"}, nil, f.waiting(claim))
		return err
	})
	won := 0
	for _, err := range errs {
		var quota *wsrow.QuotaError
		switch {
		case err == nil:
			won++
		case !errors.As(err, &quota) || quota.Kind != wsrow.QuotaCards:
			t.Errorf("refusal: %v", err)
		}
	}
	cards, _, err := f.tenant(DefaultTenantID).WorkspaceUsage(f.alice)
	if err != nil || won != 3 || cards != 3 {
		t.Fatalf("won %d, holds %d cards, %v; want 3", won, cards, err)
	}
}

func TestWorkspaceClaimAgainstInstanceCreation(t *testing.T) {
	f := newWSFixture(t, 1)
	ten := f.tenant(DefaultTenantID)
	dep := Deployment{TenantID: DefaultTenantID, OwnerAccountID: f.alice, Name: "svc", ServedName: "svc"}
	if err := ten.mark(f.s.DB()).Create(&dep).Error; err != nil {
		t.Fatal(err)
	}
	for round := range 20 {
		var w wsrow.Workspace
		var claimErr, createErr error
		race(2, func(i int) error {
			if i == 0 {
				w, claimErr = ten.CreateWorkspace(wsrow.Workspace{UserID: f.alice, Name: fmt.Sprint("w", round), Image: "x"}, nil, f.claim(1, f.nodes[0]))
				return nil
			}
			createErr = f.s.CreateInstances(context.Background(), []*Instance{{TenantID: DefaultTenantID, UUID: fmt.Sprint("i", round),
				DeploymentID: dep.ID, NodeID: f.nodes[0].ID, State: proto.InstPending, GPUIndexes: "[0]"}}, nil)
			return nil
		})
		var busy *wsrow.BusyError
		switch {
		case claimErr == nil && errors.Is(createErr, ErrCardClaimed):
			if _, err := ten.StopWorkspace(w.ID, "", ""); err != nil {
				t.Fatal(err)
			}
			f.apply(t, reportOf(w, proto.WorkspaceStopped))
		case createErr == nil && errors.As(claimErr, &busy):
			if err := f.s.DB().Where("uuid = ?", fmt.Sprint("i", round)).Delete(&Instance{}).Error; err != nil {
				t.Fatal(err)
			}
		default:
			t.Fatalf("round %d: claim %v, create %v: want exactly one to hold the card", round, claimErr, createErr)
		}
	}
}

func TestWorkspaceQueueOrder(t *testing.T) {
	f := newWSFixture(t, 2, 1)
	big, small := f.nodes[0], f.nodes[1]
	ten := f.tenant(DefaultTenantID)
	holder := f.create(t, f.alice, "holder", f.claim(1, big))
	// A waiter for two cards reserves the free card of its preferred node.
	waiter := f.create(t, f.alice, "waiter", f.waiting(f.claim(2, big)))
	if waiter.State != proto.WorkspaceWaiting || len(waiter.Held) != 0 {
		t.Fatalf("waiter = %+v", waiter)
	}
	var busy *wsrow.BusyError
	_, err := ten.CreateWorkspace(wsrow.Workspace{UserID: f.bob, Name: "late", Image: "x"}, nil, f.claim(1, big))
	if !errors.As(err, &busy) || busy.Ahead != 1 {
		t.Fatalf("a later claim on the reserved node = %v", err)
	}
	// The other node stays open.
	elsewhere := f.create(t, f.bob, "elsewhere", f.claim(1, big, small))
	if elsewhere.NodeID != small.ID {
		t.Fatalf("placed on node %d, want the one nobody waits on", elsewhere.NodeID)
	}
	second := f.create(t, f.bob, "second", f.waiting(f.claim(1, big)))
	if second.State != proto.WorkspaceWaiting {
		t.Fatalf("second = %+v", second)
	}
	queue, err := f.s.WaitingWorkspacesAcrossTenants()
	if err != nil || len(queue) != 2 || queue[0].ID != waiter.ID || queue[1].ID != second.ID {
		t.Fatalf("queue = %v, %v", queue, err)
	}
	if _, err := ten.StopWorkspace(holder.ID, "", ""); err != nil {
		t.Fatal(err)
	}
	f.apply(t, reportOf(holder, proto.WorkspaceStopped))
	if _, err := ten.ClaimWaitingWorkspace(second.ID, f.claim(1, big)); !errors.As(err, &busy) {
		t.Fatalf("the second in line took a card of the first: %v", err)
	}
	got, err := ten.ClaimWaitingWorkspace(waiter.ID, f.claim(2, big))
	if err != nil || got.State != proto.WorkspacePending || !slices.Equal(heldIndexes(got), []int{0, 1}) || got.WaitSince != nil {
		t.Fatalf("first in line = %+v, %v", got, err)
	}
}

// A waiter that names a card stands in the same line as one asking by model.
func TestWorkspaceQueueKeepsNamedCards(t *testing.T) {
	f := newWSFixture(t, 2)
	node := f.nodes[0]
	ten := f.tenant(DefaultTenantID)
	holder := f.create(t, f.alice, "holder", f.claim(1, node))
	named := f.claim(1, node)
	named.Want.NodeID, named.Want.Indexes = node.ID, []int{0}
	waiter := f.create(t, f.alice, "waiter", f.waiting(named))
	if waiter.State != proto.WorkspaceWaiting || !slices.Equal(waiter.Want.Indexes, []int{0}) {
		t.Fatalf("waiter = %+v", waiter)
	}
	if _, err := ten.StopWorkspace(holder.ID, "", ""); err != nil {
		t.Fatal(err)
	}
	f.apply(t, reportOf(holder, proto.WorkspaceStopped))
	later := f.create(t, f.bob, "later", f.claim(1, node))
	if !slices.Equal(heldIndexes(later), []int{1}) {
		t.Fatalf("a later request by model holds %v, want the card nobody named", heldIndexes(later))
	}
	var busy *wsrow.BusyError
	if _, err := ten.CreateWorkspace(wsrow.Workspace{UserID: f.bob, Name: "more", Image: "x"}, nil, f.claim(1, node)); !errors.As(err, &busy) {
		t.Fatalf("the named card was given away: %v", err)
	}
	got, err := ten.ClaimWaitingWorkspace(waiter.ID, named)
	if err != nil || !slices.Equal(heldIndexes(got), []int{0}) {
		t.Fatalf("waiter = %+v, %v", got, err)
	}
}

func TestWorkspaceTenantsAndOwnersAreApart(t *testing.T) {
	f := newWSFixture(t, 2)
	mine := f.create(t, f.alice, "dev", f.claim(1, f.nodes[0]))
	other := f.tenant(2)
	if _, err := other.Workspace(mine.ID); !errors.Is(err, wsrow.ErrNotFound) {
		t.Fatalf("read across tenants = %v", err)
	}
	if _, err := other.StopWorkspace(mine.ID, "", ""); !errors.Is(err, wsrow.ErrNotFound) {
		t.Fatalf("stop across tenants = %v", err)
	}
	if _, err := other.DeleteWorkspace(mine.ID); !errors.Is(err, wsrow.ErrNotFound) {
		t.Fatalf("delete across tenants = %v", err)
	}
	if list, total, err := other.Workspaces(wsrow.Filter{}); err != nil || total != 0 || len(list) != 0 {
		t.Fatalf("other tenant lists %d: %v", total, err)
	}
	if _, err := other.CreateWorkspace(wsrow.Workspace{UserID: f.alice, Name: "x", Image: "x"}, nil, f.claim(0, f.nodes[0])); !errors.Is(err, wsrow.ErrNotFound) {
		t.Fatalf("create for another tenant's account = %v", err)
	}
	volume, err := f.tenant(DefaultTenantID).CreateWorkspaceVolume(wsrow.Volume{UserID: f.alice, Name: "v", StorageID: f.storage})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.tenant(DefaultTenantID).CreateWorkspace(wsrow.Workspace{UserID: f.bob, Name: "x", Image: "x", VolumeID: volume.ID}, nil, f.claim(0, f.nodes[0]))
	if !errors.Is(err, wsrow.ErrVolumeMissing) {
		t.Fatalf("mounting another owner's volume = %v", err)
	}
	if list, total, err := f.s.ListWorkspacesAcrossTenants(wsrow.Filter{UserID: f.alice}); err != nil || total != 1 || len(list) != 1 {
		t.Fatalf("admin list = %d, %v", total, err)
	}
}

func TestWorkspaceCardsFollowARenumbering(t *testing.T) {
	f := newWSFixture(t, 2)
	w := f.create(t, f.alice, "dev", f.claim(2, f.nodes[0]))
	// The two cards swap indexes.
	f.report(t, f.nodes[0].UUID, 2, func(i int) string { return fmt.Sprintf("GPU-0-%d", 1-i) })
	got := f.get(t, w.ID)
	want := []wsrow.Card{{Index: 0, Ident: w.Held[1].Ident}, {Index: 1, Ident: w.Held[0].Ident}}
	if !slices.Equal(got.Held, want) {
		t.Fatalf("held = %+v, want %+v", got.Held, want)
	}
}

func TestSSHKeyAccounts(t *testing.T) {
	f := newWSFixture(t)
	key := sshkeys.Key{UserID: f.alice, Name: "laptop", PublicKey: "ssh-ed25519 AAAA", Fingerprint: "SHA256:x"}
	ten := f.tenant(DefaultTenantID)
	added, err := ten.AddSSHKey(key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ten.AddSSHKey(key); !errors.Is(err, sshkeys.ErrTaken) {
		t.Fatalf("same key twice = %v", err)
	}
	key.UserID = f.carol
	if _, err := f.tenant(2).AddSSHKey(key); err != nil {
		t.Fatalf("the same key on another account: %v", err)
	}
	found, err := f.s.SSHLoginsByFingerprintAcrossTenants("SHA256:x")
	if err != nil || len(found) != 2 {
		t.Fatalf("found = %+v, %v", found, err)
	}
	if err := f.s.DB().Model(&User{}).Where("id = ?", f.carol).Update("disabled_at", time.Now()).Error; err != nil {
		t.Fatal(err)
	}
	found, err = f.s.SSHLoginsByFingerprintAcrossTenants("SHA256:x")
	if err != nil || len(found) != 1 || found[0].UserID != f.alice {
		t.Fatalf("with carol disabled = %+v, %v", found, err)
	}
	if err := f.tenant(2).RemoveSSHKey(f.carol, added.ID); !errors.Is(err, sshkeys.ErrMissing) {
		t.Fatalf("removing another tenant's key = %v", err)
	}
	if err := ten.RemoveSSHKey(f.alice, added.ID); err != nil {
		t.Fatal(err)
	}
}

func TestSavedImageIsInTheCatalogAndInUse(t *testing.T) {
	f := newWSFixture(t, 1)
	ten := f.tenant(DefaultTenantID)
	w := f.create(t, f.alice, "dev", f.claim(1, f.nodes[0]))
	f.apply(t, reportOf(w, proto.WorkspaceRunning))
	asked, err := ten.RequestWorkspaceSnapshot(w.ID, "mine")
	if err != nil {
		t.Fatal(err)
	}
	done := reportOf(asked, proto.WorkspaceRunning)
	done.Snapshot = &wsrow.SnapshotReport{Seq: asked.Snapshot.Seq, State: proto.WorkspaceSnapshotSucceeded, Ref: "evil.example/x", ImageID: "sha256:a", SizeBytes: 5}
	f.apply(t, done)
	f.apply(t, done) // a repeat registers nothing twice
	ref := proto.WorkspaceSnapshotRef(w.ID, asked.Snapshot.Seq)
	var image Image
	if err := f.s.DB().Where("image_ref = ?", ref).First(&image).Error; err != nil {
		t.Fatal(err)
	}
	user := f.create(t, f.bob, "from-saved", wsrow.Claim{Candidates: []wsrow.Candidate{{NodeID: f.nodes[0].ID}}})
	if err := f.s.DB().Table("workspaces").Where("id = ?", user.ID).Update("image", ref).Error; err != nil {
		t.Fatal(err)
	}
	var inUse *InUseError
	if err := f.s.DeleteImage(image.ID); !errors.As(err, &inUse) || inUse.Referrers[len(inUse.Referrers)-1].Kind != "workspace" {
		t.Fatalf("delete of a used image = %v", err)
	}
	if err := f.s.DB().Table("workspaces").Where("id = ?", user.ID).Update("image", "other").Error; err != nil {
		t.Fatal(err)
	}
	if err := f.s.DeleteImage(image.ID); err != nil {
		t.Fatal(err)
	}
	var owners int64
	if err := f.s.DB().Table("workspace_images").Count(&owners).Error; err != nil || owners != 0 {
		t.Fatalf("owner rows left = %d, %v", owners, err)
	}
}

func TestNodeDeletionWithWorkspaces(t *testing.T) {
	f := newWSFixture(t, 2)
	w := f.create(t, f.alice, "dev", f.claim(1, f.nodes[0]))
	var inUse *InUseError
	if err := f.s.DeleteNode(f.nodes[0].UUID); !errors.As(err, &inUse) || inUse.Code != "NODE_DELETE_HAS_WORKSPACES" {
		t.Fatalf("delete = %v", err)
	}
	if _, err := f.s.DeleteNodeLosingWorkspacesAudited(context.Background(), SystemAudit(AuditSourceSeed, "tests.prepare"), f.nodes[0].UUID, false, PlatformProcess); err != nil {
		t.Fatal(err)
	}
	got := f.get(t, w.ID)
	if got.State != proto.WorkspaceFailed || got.Code != proto.ErrorWorkspaceNodeLost || len(got.Held) != 0 {
		t.Fatalf("after the node went = %+v", got)
	}
	if _, err := f.tenant(DefaultTenantID).StartWorkspace(w.ID, f.claim(1, f.nodes[0])); !errors.Is(err, wsrow.ErrState) {
		t.Fatalf("start of a lost one = %v", err)
	}
}

// The reads that run per claim, per placement or per sweep use an index.
func TestWorkspaceHotQueryPlans(t *testing.T) {
	f := newWSFixture(t, 1)
	f.create(t, f.alice, "dev", f.claim(1, f.nodes[0]))
	for name, run := range map[string]func() error{
		"fleet claims": func() error { _, err := f.s.CardClaimsByNode(); return err },
		"node claims":  func() error { _, err := f.s.CardClaimsForNode(f.nodes[0].ID); return err },
		"waiting":      func() error { _, err := f.s.WaitingWorkspacesAcrossTenants(); return err },
		"running":      func() error { _, err := f.s.RunningWorkspacesAcrossTenants(); return err },
		"node set":     func() error { _, err := f.s.NodeWorkspacesAcrossTenants(f.nodes[0].ID); return err },
		"owner list": func() error {
			_, _, err := f.tenant(DefaultTenantID).Workspaces(wsrow.Filter{UserID: f.alice, Limit: 20})
			return err
		},
		"tenant list": func() error {
			_, _, err := f.tenant(DefaultTenantID).Workspaces(wsrow.Filter{Limit: 20})
			return err
		},
		"claim": func() error {
			_, err := f.tenant(DefaultTenantID).CreateWorkspace(wsrow.Workspace{UserID: f.bob, Name: "w", Image: "x"}, nil, f.waiting(f.claim(1, f.nodes[0])))
			return err
		},
		"keys": func() error { _, err := f.s.SSHLoginsByFingerprintAcrossTenants("SHA256:x"); return err },
	} {
		t.Run(name, func(t *testing.T) {
			var queries []string
			trace := &queryRecorder{Interface: logger.Discard, queries: &queries}
			db, readDB := f.s.db, f.s.readDB
			f.s.db, f.s.readDB = db.Session(&gorm.Session{Logger: trace}), readDB.Session(&gorm.Session{Logger: trace})
			defer func() { f.s.db, f.s.readDB = db, readDB }()
			if err := run(); err != nil {
				t.Fatal(err)
			}
			assertNoTableScans(t, db, name, queries)
		})
	}
}

type queryRecorder struct {
	logger.Interface
	queries *[]string
}

func (r *queryRecorder) Trace(_ context.Context, _ time.Time, fc func() (string, int64), _ error) {
	query, _ := fc()
	*r.queries = append(*r.queries, query)
}
