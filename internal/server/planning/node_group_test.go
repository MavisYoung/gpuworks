package planning

import (
	"errors"
	"testing"

	"gpuworks.ai/gpuworks/internal/server/messages"
	"gpuworks.ai/gpuworks/internal/server/netplan"
	"gpuworks.ai/gpuworks/internal/server/store"
)

// groupNetworks are the networks of two nodes: a shared RDMA network and a
// storage network of the first alone.
type groupNetworks struct {
	Networks
	err error
}

var shared = netplan.Network{ID: 3, Name: "ib-a", Type: netplan.TypeHostRDMA}

func (n groupNetworks) ComputeGroup(nodes []store.Node) (netplan.Group, error) {
	group := netplan.Group{Network: shared, Ranks: map[uint]netplan.Resolved{}}
	for _, node := range nodes {
		group.Ranks[node.ID] = netplan.Resolved{NodeID: node.ID, Network: shared, Interface: "ib0", IP: map[uint]string{7: "10.20.0.7", 9: "10.20.0.9"}[node.ID], HCAs: []string{"mlx5_0:1"}}
	}
	return group, n.err
}

func (groupNetworks) Resolve([]store.Node) (netplan.Resolution, error) {
	return netplan.Resolution{}, nil
}

type groupRows map[uint]store.Node

func (r groupRows) NodesForGroup(ids []uint) (out []store.Node, err error) {
	for _, id := range ids {
		n, ok := r[id]
		if !ok {
			return nil, store.ErrNotFound
		}
		out = append(out, n)
	}
	return out, nil
}

func TestNodeGroupIsWhatEachNodeUses(t *testing.T) {
	rows := groupRows{}
	for id, name := range map[uint]string{7: "a", 9: "b"} {
		rows[id] = store.Node{ID: id, UUID: name, Name: name, GPUVendor: "nvidia"}
	}
	group, err := NodeGroup(rows, groupNetworks{}, []uint{9, 7})
	if err != nil {
		t.Fatal(err)
	}
	if len(group) != 2 || group[0].NodeID != 9 || group[0].Address != "10.20.0.9" || group[1].Address != "10.20.0.7" {
		t.Fatalf("not in the order asked for: %+v", group)
	}
	for _, n := range group {
		if !n.RDMA || n.Shared.Network.Name != "ib-a" || n.Env["NCCL_SOCKET_IFNAME"] != "ib0" || n.Env["NCCL_IB_HCA"] == "" {
			t.Errorf("%+v", n)
		}
	}
	if _, err := NodeGroup(rows, groupNetworks{}, []uint{9, 8}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("an unknown node: %v", err)
	}
	mixed := &netplan.GroupError{Reason: netplan.ComputeMixed, Node: netplan.Node{Name: "a"}, Other: netplan.Node{Name: "b"}}
	var product *messages.ProductError
	if _, err := NodeGroup(rows, groupNetworks{err: mixed}, []uint{9, 7}); !errors.As(err, &product) || product.Code() != messages.ErrorComputeNetworkMixed {
		t.Errorf("nodes with nothing in common: %v", err)
	}
}
