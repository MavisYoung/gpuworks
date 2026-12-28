package recovery

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gpuworks.ai/gpuworks/internal/server/provider"
	"gpuworks.ai/gpuworks/internal/server/provision"
	"gpuworks.ai/gpuworks/internal/server/store"
)

// serverDialNode is an offline node the server dials on a provider instance,
// last reached at 203.0.113.158:10034 and logged in to at :10033.
func serverDialNode(t *testing.T, st *store.Store) *store.Node {
	t.Helper()
	node := newOfflineNode(t, st, true)
	if err := st.DB().Model(&store.Node{}).Where("uuid = ?", node.UUID).Updates(map[string]any{"connect_mode": "server_dial", "server_url": ""}).Error; err != nil {
		t.Fatal(err)
	}
	if err := st.SetNodeServerDialListen(node.UUID, "0.0.0.0:18801"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetNodeServerDialAddress(node.UUID, "203.0.113.158:10034"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetNodeSSHCredential(node.UUID, "203.0.113.158", 10033, "root", store.NodeSSHSecrets{Password: "secret"}); err != nil {
		t.Fatal(err)
	}
	if err := st.DB().Create(&store.ProviderInstance{ProviderID: 7, ExternalID: "pod-1", NodeID: node.ID}).Error; err != nil {
		t.Fatal(err)
	}
	node, err := st.NodeByUUID(node.UUID)
	if err != nil {
		t.Fatal(err)
	}
	return node
}

// A restarted pod: every port renumbered, SSH included.
func renumberedPod() provider.Instance {
	return provider.Instance{ExternalID: "pod-1", PublicIP: "203.0.113.158", SSHPort: 15755, SSHUser: "root", SSHConnections: []provider.SSHConnection{
		{ID: "direct", Type: "direct", Host: "203.0.113.158", Port: 15755, User: "root", InstallSupported: true},
	}}
}

// The provider moved the agent: the node records the new address and the
// server dials it at once, before recovery logs in to the host.
func TestRecoveryFollowsAServerDialAgentTheProviderMoved(t *testing.T) {
	r, st, hub, fake := newRecoveryHarness(t)
	providers := &fakeProviders{instances: []provider.Instance{renumberedPod()}, address: "203.0.113.158:15756"}
	r.providers = providers
	node := serverDialNode(t, st)
	outcome, err := r.recoverStoreNode(context.Background(), node, false)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Action != "redial" || fake.probes.Load() != 0 {
		t.Fatalf("outcome = %+v, probes = %d", outcome, fake.probes.Load())
	}
	updated, _ := st.NodeByUUID(node.UUID)
	if updated.ServerDialAddress != "203.0.113.158:15756" || updated.ServerDialListen != "0.0.0.0:18801" {
		t.Fatalf("node address = %s listen = %s", updated.ServerDialAddress, updated.ServerDialListen)
	}
	if len(hub.resets) != 1 || hub.resets[0] != node.UUID {
		t.Fatalf("hub resets = %v", hub.resets)
	}
	credential, _, err := st.GetNodeSSHCredential(node.UUID)
	if err != nil || credential.Port != 15755 {
		t.Fatalf("SSH endpoint = %+v, %v; want the renumbered port", credential, err)
	}
}

// Where the agent did not move (or the provider maps no ports) recovery goes
// on as before, through the SSH endpoint the provider lists now.
func TestRecoveryLogsInThroughTheRenumberedSSHEndpoint(t *testing.T) {
	for name, providers := range map[string]*fakeProviders{
		"unchanged address": {instances: []provider.Instance{renumberedPod()}, address: "203.0.113.158:10034"},
		"no port mapping":   {instances: []provider.Instance{renumberedPod()}},
	} {
		t.Run(name, func(t *testing.T) {
			r, st, hub, fake := newRecoveryHarness(t)
			r.providers = providers
			fake.probeResult = provision.ProbeResult{Reachable: true, AgentInstalled: true}
			node := serverDialNode(t, st)
			if _, err := r.recoverStoreNode(context.Background(), node, false); err != nil {
				t.Fatal(err)
			}
			if fake.probes.Load() != 1 || fake.probeReq.Port != 15755 || len(hub.resets) != 0 {
				t.Fatalf("probes = %d at port %d, resets = %v", fake.probes.Load(), fake.probeReq.Port, hub.resets)
			}
			updated, _ := st.NodeByUUID(node.UUID)
			if updated.ServerDialAddress != "203.0.113.158:10034" {
				t.Fatalf("address changed to %s", updated.ServerDialAddress)
			}
		})
	}
}

// A provider that cannot be asked leaves the node as it was; recovery still
// tries the host.
func TestRecoveryKeepsTheAddressWhenTheProviderCannotSay(t *testing.T) {
	r, st, hub, fake := newRecoveryHarness(t)
	r.providers = &fakeProviders{instances: []provider.Instance{renumberedPod()}, addressErr: errors.New("api down")}
	fake.probeResult = provision.ProbeResult{Reachable: true, AgentInstalled: true}
	node := serverDialNode(t, st)
	if _, err := r.recoverStoreNode(context.Background(), node, false); err != nil {
		t.Fatal(err)
	}
	updated, _ := st.NodeByUUID(node.UUID)
	if updated.ServerDialAddress != "203.0.113.158:10034" || len(hub.resets) != 0 || fake.probes.Load() != 1 {
		t.Fatalf("address = %s, resets = %v, probes = %d", updated.ServerDialAddress, hub.resets, fake.probes.Load())
	}
}

// Many offline nodes of one provider account list it once per round.
func TestRecoveryListsAProviderOncePerRound(t *testing.T) {
	r, _, _, _ := newRecoveryHarness(t)
	providers := &fakeProviders{instances: []provider.Instance{renumberedPod()}}
	r.providers = providers
	for i := 0; i < 3; i++ {
		if _, err := r.syncProvider(context.Background(), 7); err != nil {
			t.Fatal(err)
		}
	}
	if providers.calls != 1 {
		t.Fatalf("listed %d times", providers.calls)
	}
}

// A running RunPod pod as its list reports it (GET /v2/pods, 2026-10-26):
// no runtime and no direct SSH, only the interactive proxy, whatever the
// pod's ports are. The single-pod read carries the direct endpoint.
func listedRunpodPod() provider.Instance {
	return provider.Instance{ExternalID: "pod-1", Power: provider.PowerRunning, SSHConnections: []provider.SSHConnection{
		{ID: "proxy", Type: "proxy", Host: "ssh.runpod.io", Port: 22, User: "pod-1-64410f3e", InstallSupported: false},
	}}
}

func describedRunpodPod() provider.Instance {
	pod := renumberedPod()
	pod.SSHConnections = append(pod.SSHConnections, provider.SSHConnection{ID: "proxy", Type: "proxy", Host: "ssh.runpod.io", Port: 22, User: "pod-1-64410f3e", InstallSupported: false})
	return pod
}

// The pod list says nothing of SSH, so the renumbered endpoint comes from the
// pod's own description; without it recovery kept probing the old port, where
// the restarted pod answers nothing, and never reinstalled the agent.
func TestRecoveryReadsTheRenumberedSSHEndpointFromTheInstanceDetail(t *testing.T) {
	r, st, _, fake := newRecoveryHarness(t)
	detail := describedRunpodPod()
	providers := &fakeProviders{instances: []provider.Instance{listedRunpodPod()}, detail: &detail}
	r.providers = providers
	fake.probeResult = provision.ProbeResult{Reachable: true, AgentInstalled: false}
	node := serverDialNode(t, st)
	if _, err := r.recoverStoreNode(context.Background(), node, false); err != nil {
		t.Fatal(err)
	}
	if fake.probes.Load() != 1 || fake.probeReq.Port != 15755 || fake.probeReq.Host != "203.0.113.158" {
		t.Fatalf("probes = %d at %s:%d, want one at 203.0.113.158:15755", fake.probes.Load(), fake.probeReq.Host, fake.probeReq.Port)
	}
	credential, _, err := st.GetNodeSSHCredential(node.UUID)
	if err != nil || credential.Port != 15755 || credential.User != "root" {
		t.Fatalf("SSH credential = %+v, %v", credential, err)
	}
}

// The listing alone cannot move the credential to the proxy, and a pod that
// is restarting (no direct endpoint in its description yet) leaves it as it
// was; so does a detail endpoint that cannot be read.
func TestRecoveryKeepsTheSSHEndpointWithoutAnInstallableOneInTheDetail(t *testing.T) {
	restarting := listedRunpodPod()
	for name, providers := range map[string]*fakeProviders{
		"restarting pod": {instances: []provider.Instance{listedRunpodPod()}, detail: &restarting},
		"detail error":   {instances: []provider.Instance{listedRunpodPod()}, detailErr: errors.New("api down")},
		"no detail":      {instances: []provider.Instance{listedRunpodPod()}},
	} {
		t.Run(name, func(t *testing.T) {
			r, st, _, fake := newRecoveryHarness(t)
			r.providers = providers
			fake.probeResult = provision.ProbeResult{Reachable: false}
			node := serverDialNode(t, st)
			if _, err := r.recoverStoreNode(context.Background(), node, false); err != nil {
				t.Fatal(err)
			}
			if fake.probes.Load() != 1 || fake.probeReq.Port != 10033 {
				t.Fatalf("probes = %d at port %d, want one at the stored port 10033", fake.probes.Load(), fake.probeReq.Port)
			}
			if providers.details != 1 {
				t.Fatalf("instance detail read %d times", providers.details)
			}
		})
	}
}

type blockingProviderSyncer struct {
	syncFn func(ctx context.Context, providerID uint) ([]provider.Instance, error)
}

func (b *blockingProviderSyncer) Sync(ctx context.Context, providerID uint) ([]provider.Instance, error) {
	return b.syncFn(ctx, providerID)
}

func (b *blockingProviderSyncer) ServerDialAddress(context.Context, uint, string, string) (string, error) {
	return "", provider.ErrUnsupported
}

func (b *blockingProviderSyncer) InstanceDetail(context.Context, uint, string) (provider.Instance, error) {
	return provider.Instance{}, provider.ErrUnsupported
}

func TestSyncProviderOffLockSingleflightAndCancellation(t *testing.T) {
	r := &Recoverer{
		now: func() time.Time { return time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC) },
	}
	started2 := make(chan struct{})
	release2 := make(chan struct{})
	var closeRelease2 sync.Once
	t.Cleanup(func() { closeRelease2.Do(func() { close(release2) }) })
	started4 := make(chan struct{})
	canceled4 := make(chan struct{})
	var calls [5]atomic.Int32
	var once2, once4 sync.Once

	syncer := &blockingProviderSyncer{
		syncFn: func(ctx context.Context, providerID uint) ([]provider.Instance, error) {
			calls[providerID].Add(1)
			switch providerID {
			case 1:
				return []provider.Instance{{ExternalID: "p1"}}, nil
			case 2:
				once2.Do(func() { close(started2) })
				select {
				case <-release2:
					return []provider.Instance{{ExternalID: "p2"}}, nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			case 3:
				return []provider.Instance{{ExternalID: "p3"}}, nil
			case 4:
				once4.Do(func() { close(started4) })
				<-ctx.Done()
				close(canceled4)
				return nil, ctx.Err()
			default:
				return nil, nil
			}
		},
	}

	// Prime cache for provider 1.
	got1, err := r.syncProviderOn(t.Context(), syncer, 1, false)
	if err != nil || len(got1) != 1 || got1[0].ExternalID != "p1" {
		t.Fatalf("prime provider 1: %+v, %v", got1, err)
	}

	// Start a slow sync for provider 2.
	res2a := make(chan error, 1)
	go func() {
		got, err := r.syncProviderOn(t.Context(), syncer, 2, false)
		if err == nil && (len(got) != 1 || got[0].ExternalID != "p2") {
			err = errors.New("unexpected instances for provider 2")
		}
		res2a <- err
	}()
	select {
	case <-started2:
	case <-time.After(time.Second):
		t.Fatal("provider 2 sync did not start")
	}

	// Cached read for provider 1 must NOT block behind provider 2's in-flight Sync.
	cachedDone := make(chan error, 1)
	go func() {
		got, err := r.syncProviderOn(t.Context(), syncer, 1, false)
		if err == nil && (len(got) != 1 || got[0].ExternalID != "p1") {
			err = errors.New("unexpected cached instances")
		}
		cachedDone <- err
	}()
	select {
	case err := <-cachedDone:
		if err != nil {
			t.Fatalf("cached provider 1 failed: %v", err)
		}
	case <-time.After(200 * time.Millisecond):
		t.Fatal("cached read for provider 1 blocked behind provider 2 Sync")
	}

	// Unrelated uncached provider 3 must NOT block behind provider 2's in-flight Sync.
	otherDone := make(chan error, 1)
	go func() {
		got, err := r.syncProviderOn(t.Context(), syncer, 3, false)
		if err == nil && (len(got) != 1 || got[0].ExternalID != "p3") {
			err = errors.New("unexpected instances for provider 3")
		}
		otherDone <- err
	}()
	select {
	case err := <-otherDone:
		if err != nil {
			t.Fatalf("unrelated provider 3 failed: %v", err)
		}
	case <-time.After(200 * time.Millisecond):
		t.Fatal("unrelated provider 3 blocked behind provider 2 Sync")
	}

	// A waiter on provider 2 that cancels must abort promptly without cancelling caller 1.
	waiterCtx, cancelWaiter := context.WithCancel(t.Context())
	waiterDone := make(chan error, 1)
	go func() {
		_, err := r.syncProviderOn(waiterCtx, syncer, 2, false)
		waiterDone <- err
	}()
	time.Sleep(20 * time.Millisecond)
	cancelWaiter()
	select {
	case err := <-waiterDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled waiter err = %v, want context.Canceled", err)
		}
	case <-time.After(200 * time.Millisecond):
		t.Fatal("cancelled waiter for provider 2 did not abort promptly")
	}

	// Another waiter joins the same singleflight for provider 2.
	res2b := make(chan error, 1)
	go func() {
		got, err := r.syncProviderOn(t.Context(), syncer, 2, false)
		if err == nil && (len(got) != 1 || got[0].ExternalID != "p2") {
			err = errors.New("unexpected coalesced instances for provider 2")
		}
		res2b <- err
	}()
	time.Sleep(20 * time.Millisecond)
	closeRelease2.Do(func() { close(release2) })
	for i, ch := range []chan error{res2a, res2b} {
		select {
		case err := <-ch:
			if err != nil {
				t.Fatalf("provider 2 caller %d failed: %v", i, err)
			}
		case <-time.After(time.Second):
			t.Fatalf("provider 2 caller %d did not complete", i)
		}
	}
	if got := calls[2].Load(); got != 1 {
		t.Fatalf("provider 2 Sync calls = %d, want 1 (singleflight)", got)
	}

	// When the only waiter cancels, the underlying provider Sync context is cancelled.
	onlyCtx, cancelOnly := context.WithCancel(t.Context())
	onlyDone := make(chan error, 1)
	go func() {
		_, err := r.syncProviderOn(onlyCtx, syncer, 4, false)
		onlyDone <- err
	}()
	select {
	case <-started4:
	case <-time.After(time.Second):
		t.Fatal("provider 4 sync did not start")
	}
	cancelOnly()
	select {
	case err := <-onlyDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("only caller err = %v, want context.Canceled", err)
		}
	case <-time.After(200 * time.Millisecond):
		t.Fatal("only caller did not abort promptly")
	}
	select {
	case <-canceled4:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("underlying provider 4 Sync context was not cancelled when last waiter left")
	}
}
