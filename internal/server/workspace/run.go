package workspace

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"sync"
	"time"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/bus"
	"gpuworks.ai/gpuworks/internal/server/sshkeys"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

const (
	eventBuffer = 256
	passEvery   = 15 * time.Second // the queue, pushes that failed, volumes' files
	// claimEvery bounds how often changes make the queue be gone through: a
	// fleet's reports come by the hundred.
	claimEvery = time.Second
	// requeueEvery is how often every waiting workspace is claimed for, also
	// without free cards in sight: the store then moves one whose node went
	// away to another.
	requeueEvery = time.Minute
	idleEvery    = time.Minute
	// usageWindow is how old a card's sample may be: agents that report late
	// are not taken for missing ones.
	usageWindow = 2 * time.Minute
)

// topics are what Run hears of.
var topics = []string{wsrow.Topic, wsrow.TopicDesired, sshkeys.Topic}

// Run moves workspaces on by themselves until ctx ends: it sends changes to
// nodes, gives cards that came free to whoever waits, and stops the idle. On
// a cluster it runs on the leader. An event of b that is lost is made up for by the
// passes and the nodes' next full state.
func (s *Service) Run(ctx context.Context, b *bus.Bus) {
	sub := b.Subscribe(eventBuffer, topics...)
	defer sub.Close()
	var volumes sync.WaitGroup
	defer volumes.Wait()
	volumes.Go(func() { s.keepVolumeFiles(ctx, b) })
	pass, idle := time.NewTicker(passEvery), time.NewTicker(idleEvery)
	defer pass.Stop()
	defer idle.Stop()
	unsent := map[string]bool{}
	send := func(id string) {
		delete(unsent, id)
		if err := s.push(id); err != nil {
			unsent[id] = true
			s.warn(ctx, "send a compute container to its node", err, "workspace", id)
		}
	}
	claim := time.NewTicker(claimEvery)
	defer claim.Stop()
	var keys keySync
	s.administratorsChanged(ctx, &keys)
	var denied []string
	s.networksChanged(ctx, &denied)
	freed := true // cards or entry ports may have come free since the last pass
	var requeued time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-sub.C():
			switch {
			case !ok:
				return
			case ev.Topic == wsrow.TopicDesired:
				send(ev.Key)
			case ev.Topic == sshkeys.Topic:
				if user, err := strconv.ParseUint(ev.Key, 10, 64); err == nil {
					s.userChanged(ctx, ev.Tenant, uint(user))
				}
			case ev.Reason == wsrow.ChangeDeleted:
				delete(unsent, ev.Key)
				s.live.Forget(ev.Key)
				freed = true
			default:
				freed = true
			}
		case <-claim.C:
			if freed {
				freed = false
				all := s.Now().Sub(requeued) >= requeueEvery
				if all {
					requeued = s.Now()
				}
				s.claimWaiting(ctx, all)
				s.assignEntryPorts(ctx)
			}
		case <-pass.C:
			for id := range unsent {
				send(id)
			}
			freed = true // inference may have given cards back
			s.administratorsChanged(ctx, &keys)
			s.networksChanged(ctx, &denied)
		case <-idle.C:
			s.sweepIdle(ctx)
		}
	}
}

// claimWaiting goes through the queue once, first come first. The store keeps
// the order: a later request gets a card only if no earlier one needs it. It
// is asked about the whole queue at once, so that a pass over a full site
// costs one look at its cards, and only the workspaces a claim would do
// something for are claimed for. Without all, those are the ones some node
// seems to have the cards for.
func (s *Service) claimWaiting(ctx context.Context, all bool) {
	waiting, err := s.Store.WaitingWorkspacesAcrossTenants()
	if err != nil {
		s.warn(ctx, "read the compute containers that wait for GPUs", err)
		return
	}
	if len(waiting) == 0 {
		return
	}
	policy := s.Store.WorkspacePolicy()
	pass := s.WithStore(&passStore{Store: s.Store}, s.InTenant)
	claims := map[string]wsrow.Claim{}
	var asked []wsrow.Workspace
	for _, ws := range waiting {
		if ctx.Err() != nil {
			return
		}
		if ws.WaitDeadline != nil && !s.Now().Before(*ws.WaitDeadline) {
			_, err := s.InTenant(ws.TenantID).StopWorkspace(ws.ID, proto.ErrorWorkspaceWaitTimeout, "the GPUs asked for did not come free in time")
			s.warn(ctx, "end a compute container's wait", err, "workspace", ws.ID)
			continue
		}
		claim, ok, err := pass.waitingClaim(ctx, policy, ws, all)
		s.warn(ctx, "plan the claim of a waiting compute container", err, "workspace", ws.ID)
		if ok {
			claims[ws.ID] = claim
			asked = append(asked, ws)
		}
	}
	claimable, err := s.Store.ClaimableWorkspacesAcrossTenants(claims)
	s.warn(ctx, "find which waiting compute containers can have GPUs", err)
	for _, ws := range asked {
		if ctx.Err() != nil {
			return
		}
		if claimable[ws.ID] {
			s.warn(ctx, "claim GPUs for a waiting compute container", s.claimFor(ws, claims[ws.ID]), "workspace", ws.ID)
		}
	}
}

// waitingClaim is what ws would claim now; ok is false when there is nothing
// to ask and it waits until its deadline.
func (s *Service) waitingClaim(ctx context.Context, policy wsrow.Policy, ws wsrow.Workspace, all bool) (claim wsrow.Claim, ok bool, err error) {
	volume, err := s.volumeOf(ws)
	if err != nil {
		return claim, false, err
	}
	p, err := s.plan(ctx, policy, ws, volume, ws.Want)
	if err != nil || len(p.candidates) == 0 || (!all && !p.free) {
		return claim, false, err
	}
	quota, err := s.quota(ws.TenantID, ws.UserID, policy)
	if err != nil {
		return claim, false, err
	}
	return wsrow.Claim{Want: p.want, Candidates: p.candidates, Quota: quota}, true, nil
}

func (s *Service) claimFor(ws wsrow.Workspace, claim wsrow.Claim) error {
	_, err := s.InTenant(ws.TenantID).ClaimWaitingWorkspace(ws.ID, claim)
	var busy *wsrow.BusyError
	var over *wsrow.QuotaError
	if errors.As(err, &busy) || errors.As(err, &over) || errors.Is(err, wsrow.ErrState) {
		return nil // not its turn, over its quota for now, or no longer waiting
	}
	return err
}

// sweepIdle notes which running workspaces are idle and stops the
// ones whose time is over. Their owners are told by Show.
func (s *Service) sweepIdle(ctx context.Context) {
	policy := s.Store.WorkspacePolicy()
	if policy.Idle() == 0 {
		return
	}
	running, err := s.Store.RunningWorkspacesAcrossTenants()
	if err != nil {
		s.warn(ctx, "read the running compute containers", err)
		return
	}
	usage := s.usageReader(ctx, running)
	changed := map[string]*time.Time{}
	for _, ws := range running {
		step := Idle(policy, ws, usage(ws), s.Now().UTC())
		switch {
		case step.Set:
			changed[ws.ID] = step.Since
		case step.Stop:
			_, err := s.InTenant(ws.TenantID).StopWorkspace(ws.ID, proto.ErrorWorkspaceIdle, fmt.Sprintf("it was idle for %d hours", policy.IdleHours))
			s.warn(ctx, "stop an idle compute container", err, "workspace", ws.ID)
		}
	}
	if len(changed) > 0 {
		s.warn(ctx, "note which compute containers are idle", s.Store.SetWorkspacesIdleAcrossTenants(changed), "count", len(changed))
	}
}

// usageReader measures the workspaces of running.
func (s *Service) usageReader(ctx context.Context, running []wsrow.Workspace) func(wsrow.Workspace) Usage {
	seen := map[uint]bool{}
	for _, ws := range running {
		if len(ws.Held) > 0 {
			seen[ws.NodeID] = true
		}
	}
	names, err := s.Store.WorkspaceNodeNames(slices.Collect(maps.Keys(seen)))
	s.warn(ctx, "name the nodes of running compute containers", err)
	var cards map[string]map[int]float64
	if len(names) > 0 {
		cards, err = s.Metrics.GPUPercent(ctx, s.Now().Add(-usageWindow))
		s.warn(ctx, "read the use of the GPUs", err)
	}
	return func(ws wsrow.Workspace) Usage {
		u := Usage{Cards: len(ws.Held)}
		if st, ok := s.live.get(ws.ID); ok {
			u.CPUPercent = st.CPUPercent
		}
		for _, c := range ws.Held {
			if v, ok := cards[names[ws.NodeID].UUID][c.Index]; ok {
				u.GPUPercent = append(u.GPUPercent, v)
			}
		}
		return u
	}
}
