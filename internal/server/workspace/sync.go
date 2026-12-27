package workspace

import (
	"context"
	"errors"
	"slices"
	"time"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/sshkeys"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// Keeping nodes and rows in step: what a node is told, and what it answers.

// NodeState is the workspace part of a node's full desired state.
func (s *Service) NodeState(nodeID uint) ([]proto.Workspace, *proto.WorkspaceNetwork, error) {
	set, err := s.Store.NodeWorkspacesAcrossTenants(nodeID)
	if err != nil {
		return nil, nil, err
	}
	policy := s.Store.WorkspacePolicy()
	bodies, err := s.bodies(set, policy)
	return bodies, network(policy, s.ServerPorts()), err
}

// bodies renders the workspaces of set, all on one node or each on its own.
func (s *Service) bodies(set wsrow.NodeSet, policy wsrow.Policy) ([]proto.Workspace, error) {
	if len(set.Workspaces) == 0 {
		return nil, nil // most nodes, when a fleet reconnects at once
	}
	shared, err := s.sharedDirs()
	if err != nil {
		return nil, err
	}
	administrators, err := s.Store.AdministratorSSHKeysAcrossTenants()
	if err != nil {
		return nil, err
	}
	models := map[uint]map[uint]string{} // by model, by node
	out := make([]proto.Workspace, 0, len(set.Workspaces))
	for _, ws := range set.Workspaces {
		if !placed(ws) {
			continue
		}
		in := surroundings{Shared: shared, ModelPaths: map[uint]string{}, AuthorizedKeys: lines(set.Keys[ws.UserID], administrators[siteWide], administrators[ws.TenantID]), Policy: policy}
		if v, ok := set.Volumes[ws.VolumeID]; ok {
			in.Volume = &v
		}
		for _, m := range ws.Mounts {
			if m.Kind != wsrow.MountModel {
				continue
			}
			if models[m.RefID] == nil {
				if models[m.RefID], err = s.Store.ModelPathsByNode(m.RefID); err != nil {
					return nil, err
				}
			}
			in.ModelPaths[m.RefID] = models[m.RefID][ws.NodeID]
		}
		if !ws.Created && ws.Desired == proto.WorkspaceDesiredRunning {
			// Only a first start pulls. A node with no way to pull says so
			// itself, as a failure of the container.
			if in.Pull, err = s.Nodes.ImagePullPlan(ws.NodeID, ws.Image); err != nil {
				s.Log.Warn("plan the pull of a compute container's image", "workspace", ws.ID, "err", err)
			}
		}
		out = append(out, nodeBody(ws, in))
	}
	return out, nil
}

// siteWide is where the keys of the site's administrators are listed.
const siteWide = 0

// lines are the authorized_keys lines of every key once. A container's sshd
// takes the keys of all who may log in; the gateway, the only way there,
// decides at each login whether they still may.
func lines(lists ...[]sshkeys.Key) []string {
	out := []string{}
	for _, keys := range lists {
		for _, k := range keys {
			if !slices.Contains(out, k.PublicKey) {
				out = append(out, k.PublicKey)
			}
		}
	}
	return out
}

// push sends workspace id to its node. A node that is away gets it with its
// next full state.
func (s *Service) push(id string) error {
	ws, err := s.Store.GetWorkspaceAcrossTenants(id)
	if errors.Is(err, wsrow.ErrNotFound) {
		s.live.Forget(id)
		return nil
	}
	if err != nil {
		return err
	}
	s.live.renewed(id)
	if !placed(ws) {
		return nil
	}
	nodes, err := s.Store.WorkspaceNodeNames([]uint{ws.NodeID})
	if err != nil {
		return err
	}
	uuid := nodes[ws.NodeID].UUID
	if uuid == "" || !s.Nodes.HasCap(uuid, proto.CapWorkspaces) {
		return nil
	}
	set, err := s.setOf(ws)
	if err != nil {
		return err
	}
	bodies, err := s.bodies(set, s.Store.WorkspacePolicy())
	if err != nil {
		return err
	}
	return s.Nodes.PushToNode(uuid, proto.StateUpdate{Workspaces: bodies})
}

// setOf is a NodeSet of one workspace.
func (s *Service) setOf(ws wsrow.Workspace) (wsrow.NodeSet, error) {
	set := wsrow.NodeSet{Workspaces: []wsrow.Workspace{ws}, Volumes: map[string]wsrow.Volume{}, Keys: map[uint][]sshkeys.Key{}}
	volume, err := s.volumeOf(ws)
	if err != nil {
		return set, err
	}
	if volume != nil {
		set.Volumes[volume.ID] = *volume
	}
	set.Keys[ws.UserID], err = s.InTenant(ws.TenantID).SSHKeys(ws.UserID)
	return set, err
}

// networksChanged tells the connected nodes that run workspaces about their
// network once the site's prefixes differ from told, those of the last look; nil
// is the first look, which sends nothing, as in keySync. A node that cannot be
// told now reads them with its next full state.
func (s *Service) networksChanged(ctx context.Context, told *[]string) {
	p := s.Store.WorkspacePolicy()
	now := append([]string{p.ContainerNetwork}, p.DenyNetworks...)
	if *told == nil || slices.Equal(*told, now) {
		*told = now
		return
	}
	nodes, err := s.fleet.read(ctx)
	if err != nil {
		s.warn(ctx, "read the nodes to tell what compute containers may reach", err)
		return // looked at again with the next pass
	}
	update := proto.StateUpdate{WorkspaceNetwork: network(p, s.ServerPorts())}
	for _, n := range nodes {
		if n.Capable {
			s.warn(ctx, "tell a node what compute containers may reach", s.Nodes.PushToNode(n.UUID, update), "node", n.Name)
		}
	}
	*told = now
}

// HandleStatus takes a node's report of a workspace.
func (s *Service) HandleStatus(nodeID uint, st proto.WorkspaceStatus) error {
	if !proto.ValidWorkspaceID(st.ID) {
		return nil
	}
	report := reportOf(nodeID, st)
	store, volume := s.live.see(st, report)
	if store {
		if err := s.Store.ApplyWorkspaceReportAcrossTenants(report); err != nil {
			return err
		}
		if st.Removed {
			s.live.Forget(st.ID)
			return nil
		}
		s.live.applied(st.ID, report)
	}
	if volume {
		return s.recordVolume(nodeID, st)
	}
	return nil
}

func (s *Service) recordVolume(nodeID uint, st proto.WorkspaceStatus) error {
	ws, err := s.Store.GetWorkspaceAcrossTenants(st.ID)
	if errors.Is(err, wsrow.ErrNotFound) || (err == nil && (ws.VolumeID == "" || ws.NodeID != nodeID)) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := s.InTenant(ws.TenantID).RecordWorkspaceVolumeUsage(ws.VolumeID, *st.VolumeBytes, st.VolumeQuota, s.Now().UTC().Truncate(time.Second)); err != nil {
		return err
	}
	s.live.measured(st.ID, *st.VolumeBytes, st.VolumeQuota)
	return nil
}

func reportOf(nodeID uint, st proto.WorkspaceStatus) wsrow.Report {
	out := wsrow.Report{
		NodeID: nodeID, ID: st.ID, State: st.State, Generation: st.Generation, Binding: st.Binding, Start: st.Start,
		Container: st.Container, Code: st.Code, Message: st.Message, Removed: st.Removed,
	}
	if sn := st.Snapshot; sn != nil {
		out.Snapshot = &wsrow.SnapshotReport{Seq: sn.Seq, State: sn.State, Ref: sn.Ref, ImageID: sn.ImageID, SizeBytes: sn.SizeBytes, Code: sn.Code, Message: sn.Message}
	}
	return out
}
