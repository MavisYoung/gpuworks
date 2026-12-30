package planning

import (
	"errors"

	"gpuworks.ai/gpuworks/internal/server/deploy"
	"gpuworks.ai/gpuworks/internal/server/messages"
	"gpuworks.ai/gpuworks/internal/server/netplan"
	"gpuworks.ai/gpuworks/internal/server/store"
)

// SharedNetwork picks the network the nodes of a group share, the first being
// rank 0, and checks that it can carry the group (CheckGroupNetwork). Its
// refusals are product errors.
func SharedNetwork(networks GroupNetworks, nodes []store.Node) (netplan.Group, error) {
	group, err := networks.ComputeGroup(nodes)
	var ge *netplan.GroupError
	if errors.As(err, &ge) {
		switch ge.Reason {
		case netplan.ComputeMixed:
			return group, messages.NewProductError(messages.ErrorComputeNetworkMixed, ge.Error(),
				map[string]any{"node": ge.Node.Name, "other": ge.Other.Name})
		case netplan.ComputeMismatch:
			return group, messages.NewProductError(messages.ErrorComputeNetworkMismatch, ge.Error(),
				map[string]any{"node": ge.Node.Name, "network": ge.Network, "other": ge.Other.Name, "expected": ge.Expected})
		default:
			return group, messages.NewProductError(messages.ErrorComputeNetworkNone, ge.Error(), map[string]any{"node": ge.Node.Name})
		}
	}
	if err != nil {
		return group, err
	}
	return group, CheckGroupNetwork(nodes, group)
}

// GroupNode is one node of a group whose programs talk to each other.
type GroupNode struct {
	NodeID uint
	// Address is the node's on the network the group shares.
	Address string
	// Shared is that network on this node, and Networks are all it has, by role.
	Shared   netplan.Resolved
	Networks []netplan.Resolved
	// RDMA: the shared network needs the node's RDMA devices.
	RDMA bool
	// Env names the network to the collective libraries, as a rank of a
	// multi-node deployment has it.
	Env map[string]string
}

// NodeGroup is what the nodes ids, in that order, use to talk to each other. A
// node that does not exist is store.ErrNotFound.
func NodeGroup(rows interface {
	NodesForGroup(ids []uint) ([]store.Node, error)
}, networks interface {
	GroupNetworks
	Resolve(nodes []store.Node) (netplan.Resolution, error)
}, ids []uint) ([]GroupNode, error) {
	nodes, err := rows.NodesForGroup(ids)
	if err != nil {
		return nil, err
	}
	group, err := SharedNetwork(networks, nodes)
	if err != nil {
		return nil, err
	}
	resolved, err := networks.Resolve(nodes)
	if err != nil {
		return nil, err
	}
	out := make([]GroupNode, len(nodes))
	for i := range nodes {
		n := &nodes[i]
		shared := group.Ranks[n.ID]
		topology, err := RankTopology(n, &shared, GroupRank{Ranks: len(nodes), Rank: i})
		if err != nil {
			return nil, err
		}
		out[i] = GroupNode{NodeID: n.ID, Address: topology.NodeAddress, Shared: shared, Networks: resolved.Of(n.ID), RDMA: topology.Network.HostRDMA(),
			Env: deploy.ComputeNetworkEnv(deploy.Params{Vendor: n.GPUVendor, NNodes: len(nodes), NodeAddress: topology.NodeAddress, ComputeNetwork: topology.Network})}
	}
	return out, nil
}
