package workspace

import (
	"fmt"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/api/dto"
	"gpuworks.ai/gpuworks/internal/server/messages"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// Entry is how the site lets users in from outside: the SSH gateway and the
// addresses of ports. Empty answers mean the site has no such entry.
type Entry interface {
	// SSH is the command and the ssh_config lines that log in to ws.
	SSH(ws wsrow.Workspace) (command, config string)
	// Port is where a declared port is reached: a URL for HTTP, host:port
	// for TCP, or a code saying why it is not reachable.
	Port(ws wsrow.Workspace, p wsrow.Port) (address, unavailable string)
	// Ticket signs login, a console session, in to a private port: where the
	// browser posts it, and the ticket.
	Ticket(ws wsrow.Workspace, p wsrow.Port, login string) (address, ticket string)
}

// noEntry is a site that offers no way in from outside.
type noEntry struct{}

func (noEntry) SSH(wsrow.Workspace) (command, config string) { return "", "" }

func (noEntry) Port(wsrow.Workspace, wsrow.Port) (address, unavailable string) {
	return "", messages.ErrorWorkspaceEntryOff
}

func (noEntry) Ticket(wsrow.Workspace, wsrow.Port, string) (address, ticket string) { return "", "" }

// names are the names the rows of one answer refer to, read in one go.
type names struct {
	users    map[uint]string
	nodes    map[uint]wsrow.NodeName
	storages map[uint]wsrow.StorageName
	volumes  map[string]wsrow.Volume
}

// Show renders workspaces for c.
func (s *Service) Show(c Caller, list ...wsrow.Workspace) ([]dto.Workspace, error) {
	n, err := s.namesOf(list)
	if err != nil {
		return nil, err
	}
	policy := s.Store.WorkspacePolicy()
	ahead, err := s.queueAhead(list)
	if err != nil {
		return nil, err
	}
	out := make([]dto.Workspace, 0, len(list))
	for _, ws := range list {
		item := s.show(c, policy, n, ws)
		if a, waits := ahead[ws.ID]; waits {
			item.QueueAhead = &a
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *Service) namesOf(list []wsrow.Workspace) (names, error) {
	n := names{volumes: map[string]wsrow.Volume{}}
	var users, nodes, storages []uint
	byTenant := map[uint][]string{}
	for _, ws := range list {
		users, nodes = append(users, ws.UserID), append(nodes, ws.NodeID)
		if ws.VolumeID != "" {
			byTenant[ws.TenantID] = append(byTenant[ws.TenantID], ws.VolumeID)
		}
	}
	for tenant, ids := range byTenant {
		volumes, err := s.InTenant(tenant).WorkspaceVolumesByID(ids)
		if err != nil {
			return n, err
		}
		for _, v := range volumes {
			n.volumes[v.ID] = v
			storages, nodes = append(storages, v.StorageID), append(nodes, v.NodeID)
		}
	}
	return n, s.readNames(&n, users, nodes, storages)
}

func (s *Service) readNames(n *names, users, nodes, storages []uint) (err error) {
	if n.users, err = s.Store.UserNamesAcrossTenants(users); err != nil {
		return err
	}
	if n.nodes, err = s.Store.WorkspaceNodeNames(nodes); err != nil {
		return err
	}
	n.storages, err = s.Store.StorageNames(storages)
	return err
}

// queueAhead is how many earlier requests for the same kind of card each
// waiting workspace of list has before it.
func (s *Service) queueAhead(list []wsrow.Workspace) (map[string]int, error) {
	out := map[string]int{}
	for _, ws := range list {
		if ws.State == proto.WorkspaceWaiting {
			out[ws.ID] = 0
		}
	}
	if len(out) == 0 {
		return out, nil
	}
	waiting, err := s.Store.WaitingWorkspacesAcrossTenants()
	if err != nil {
		return nil, err
	}
	seen := map[[2]string]int{}
	for _, w := range waiting {
		kind := [2]string{w.Want.Vendor, w.Want.Model}
		if _, asked := out[w.ID]; asked {
			out[w.ID] = seen[kind]
		}
		seen[kind]++
	}
	return out, nil
}

func (s *Service) show(c Caller, policy wsrow.Policy, n names, ws wsrow.Workspace) dto.Workspace {
	node := n.nodes[ws.NodeID]
	out := dto.Workspace{
		ID: ws.ID, Name: ws.Name, OwnerID: ws.UserID, Owner: n.users[ws.UserID],
		State: ws.State, Code: ws.Code, Message: ws.Message, NodeUUID: node.UUID, Node: node.Name,
		Image: ws.Image, Template: ws.Template,
		GPU:       dto.WorkspaceGPU{Vendor: ws.Want.Vendor, Model: ws.Want.Model, Count: ws.Want.Count, Indexes: []int{}},
		CPUMillis: ws.CPUMillis, MemoryBytes: ws.MemoryBytes,
		Mounts: []dto.WorkspaceMount{}, Ports: []dto.WorkspacePort{}, Actions: []string{},
		WaitDeadline: ws.WaitDeadline, IdleSince: ws.IdleSince,
		CreatedAt: ws.CreatedAt, StartedAt: ws.StartedAt, StoppedAt: ws.StoppedAt,
	}
	for _, held := range ws.Held {
		out.GPU.Indexes = append(out.GPU.Indexes, held.Index)
	}
	if v, ok := n.volumes[ws.VolumeID]; ok {
		shown := showVolume(n, v)
		out.Volume = &shown
	}
	for _, m := range ws.Mounts {
		out.Mounts = append(out.Mounts, dto.WorkspaceMount{Kind: m.Kind, ID: m.RefID, Target: m.Target})
	}
	if sn := ws.Snapshot; sn.Seq > 0 {
		out.Snapshot = &dto.WorkspaceSnapshot{Name: sn.Name, State: sn.State, Code: sn.Code, Message: sn.Message, SizeBytes: sn.SizeBytes}
	}
	if at, stops := StopAt(policy, ws); stops {
		out.IdleStopAt, out.IdleStopSoon = &at, stopsSoon(policy, at, s.Now())
	}
	if st, ok := s.live.get(ws.ID); ok {
		out.SystemDiskBytes, out.Unisolated = st.SystemDiskBytes, st.Unisolated != ""
	}
	for _, a := range Actions(c, ws) {
		out.Actions = append(out.Actions, string(a))
	}
	out.SSHCommand, out.SSHConfig = s.Entry.SSH(ws)
	for _, p := range ws.Ports {
		out.Ports = append(out.Ports, s.showPort(policy, ws, p))
	}
	return out
}

func (s *Service) showPort(policy wsrow.Policy, ws wsrow.Workspace, p wsrow.Port) dto.WorkspacePort {
	out := dto.WorkspacePort{Port: p.Port, Name: p.Name, Protocol: p.Protocol, Visibility: p.Visibility}
	if p.Protocol == wsrow.PortHTTP && !policy.Public(p) {
		out.Visibility = wsrow.VisibilityPrivate // also when the site turned public ports off
	}
	address, unavailable := s.Entry.Port(ws, p)
	if out.Unavailable = unavailable; p.Protocol == wsrow.PortHTTP {
		out.URL = address
	} else {
		out.Address = address
	}
	return out
}

// ShowVolumes renders data volumes.
func (s *Service) ShowVolumes(list ...wsrow.Volume) ([]dto.WorkspaceVolume, error) {
	var n names
	var users, nodes, storages []uint
	for _, v := range list {
		users, nodes, storages = append(users, v.UserID), append(nodes, v.NodeID), append(storages, v.StorageID)
	}
	if err := s.readNames(&n, users, nodes, storages); err != nil {
		return nil, fmt.Errorf("name what the data volumes refer to: %w", err)
	}
	out := make([]dto.WorkspaceVolume, 0, len(list))
	for _, v := range list {
		out = append(out, showVolume(n, v))
	}
	return out, nil
}

// volumeActions is what can be done with v now, by anyone who sees it: that is
// its owner and administrators.
func volumeActions(v wsrow.Volume) []string {
	out := []string{}
	for _, a := range []struct {
		name string
		can  bool
	}{
		{"resize", v.State.CanMount()},
		{"delete", v.State.CanTrash() && v.WorkspaceID == ""},
		{"restore", v.State.CanRestore()},
		{"purge", v.State.CanPurge() && v.WorkspaceID == ""},
	} {
		if a.can {
			out = append(out, a.name)
		}
	}
	return out
}

func showVolume(n names, v wsrow.Volume) dto.WorkspaceVolume {
	node, storage := n.nodes[v.NodeID], n.storages[v.StorageID]
	return dto.WorkspaceVolume{
		ID: v.ID, Name: v.Name, OwnerID: v.UserID, Owner: n.users[v.UserID],
		StorageID: v.StorageID, Storage: storage.Name, Shared: storage.Shared, NodeUUID: node.UUID, Node: node.Name,
		LimitBytes: v.LimitBytes, UsedBytes: v.UsedBytes, MeasuredAt: v.MeasuredAt, Enforced: v.Enforced,
		WorkspaceID: v.WorkspaceID, CreatedAt: v.CreatedAt,
		State: string(v.State), PurgeAt: v.PurgeAt, Actions: volumeActions(v),
	}
}
