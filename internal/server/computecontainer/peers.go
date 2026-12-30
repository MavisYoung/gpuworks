package computecontainer

import (
	"maps"
	"slices"
	"strings"

	"golang.org/x/crypto/ssh"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/computecontainer/ccrow"
)

// What the members of a set (ADR 0174) are told of each other.

// peers is what the bodies of a set's members have in common.
type peers struct {
	list []proto.ComputeContainerPeer
	// key logs the members in to each other: the private one, and the line of
	// its public half.
	key, public string
	// volume is the first member's, which the others mount too, nil when it has
	// none or each has its own.
	volume *ccrow.Volume
	// ready: every member may start.
	ready bool
}

// peersOf are the sets of the compute containers of list, by ID.
func (s *Service) peersOf(list []ccrow.ComputeContainer) (map[string]*peers, error) {
	ids := map[string]bool{}
	for _, cc := range list {
		if cc.Set != nil {
			ids[cc.Set.ID] = true
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	sets, err := s.Store.SetMembersAcrossTenants(slices.Sorted(maps.Keys(ids)))
	if err != nil {
		return nil, err
	}
	var nodes []uint
	for _, members := range sets {
		for _, m := range members {
			nodes = append(nodes, m.NodeID)
		}
	}
	addresses, err := s.NodeAddresses(nodes)
	if err != nil {
		return nil, err
	}
	out := make(map[string]*peers, len(sets))
	for id, members := range sets {
		if out[id], err = s.peersIn(id, members, addresses); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Service) peersIn(id string, members []ccrow.ComputeContainer, addresses map[uint][]string) (*peers, error) {
	out := &peers{ready: true}
	var err error
	if out.key, out.public, err = s.keyPair("set " + id); err != nil {
		return nil, err
	}
	for _, m := range members {
		if m.Desired == proto.ComputeContainerDesiredDeleted {
			continue
		}
		out.ready = out.ready && ccrow.Ready(m.Created, m.State)
		if m.Set.Address == "" {
			continue
		}
		_, public, err := s.keyPair(m.ID)
		if err != nil {
			return nil, err
		}
		out.list = append(out.list, proto.ComputeContainerPeer{Name: PeerName(m.Set.Pos), Address: m.Set.Address, HostKey: public, NodeAddresses: addresses[m.NodeID]})
	}
	if first := members[0]; first.VolumeID != "" {
		v, err := s.volumeOf(first)
		if err != nil {
			return nil, err
		}
		if v.NodeID == 0 { // one of a node's own storage is that member's alone
			out.volume = v
		}
	}
	return out, nil
}

// keyPair is the private key derived for name and the line of its public half.
func (s *Service) keyPair(name string) (private, public string, err error) {
	if private, err = s.HostKey(name); err != nil {
		return "", "", err
	}
	signer, err := ssh.ParsePrivateKey([]byte(private))
	if err != nil {
		return "", "", err
	}
	return private, strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))), nil
}

// addTo completes body, that of the member cc.
func (p *peers) addTo(body *proto.ComputeContainer, cc ccrow.ComputeContainer) {
	body.HostNetwork = &proto.ComputeContainerHostNetwork{Address: cc.Set.Address, RDMA: cc.Set.RDMA, Peers: p.list, PeerKey: p.key}
	body.Prepare = !cc.Created && !p.ready
}

// setMachines are the addresses of the nodes with a container on their own
// network, which no compute container but its peers may reach.
func (s *Service) setMachines() ([]string, error) {
	nodes, err := s.Store.SetNodesAcrossTenants()
	if err != nil || len(nodes) == 0 {
		return nil, err
	}
	addresses, err := s.NodeAddresses(nodes)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, list := range addresses {
		out = append(out, list...)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}
