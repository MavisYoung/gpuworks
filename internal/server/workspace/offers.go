package workspace

import (
	"cmp"
	"context"
	"slices"

	"gpuworks.ai/gpuworks/internal/server/api/dto"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// Offers are the kinds of card a caller can ask for now, with the nodes that
// have them for whoever wants to pick cards by hand. Only nodes that could
// take a workspace count, by the rule a start uses.
func (s *Service) Offers(ctx context.Context) ([]dto.WorkspaceOffer, error) {
	nodes, err := s.fleet.read(ctx)
	if err != nil {
		return nil, err
	}
	waiting, err := s.Store.WaitingWorkspacesAcrossTenants()
	if err != nil {
		return nil, err
	}
	return offers(s.Store.WorkspacePolicy(), nodes, waiting), nil
}

func offers(p wsrow.Policy, nodes []Node, waiting []wsrow.Workspace) []dto.WorkspaceOffer {
	type kind struct{ vendor, model string }
	byKind := map[kind]*dto.WorkspaceOffer{}
	for _, n := range nodes {
		onNode := map[kind]*dto.WorkspaceOfferNode{}
		if refuse(p, n, wsrow.Want{}, func(uint) bool { return true }) != "" {
			continue
		}
		cpu, memory, _, ok := Size(p, n, 1)
		if !ok {
			continue
		}
		for _, c := range n.Cards {
			k := kind{c.Vendor, c.Model}
			if byKind[k] == nil {
				byKind[k] = &dto.WorkspaceOffer{Vendor: c.Vendor, Model: c.Model, MemoryBytes: c.MemoryBytes}
			}
			if onNode[k] == nil {
				onNode[k] = &dto.WorkspaceOfferNode{UUID: n.UUID, Name: n.Name, CPUMillis: cpu, MemoryBytes: memory}
			}
			onNode[k].GPUs = append(onNode[k].GPUs, dto.WorkspaceOfferCard{Index: c.Index, Free: c.Free})
		}
		for k, node := range onNode {
			free := 0
			for _, c := range node.GPUs {
				if c.Free {
					free++
				}
			}
			o := byKind[k]
			o.Total, o.Free = o.Total+len(node.GPUs), o.Free+free
			o.MaxOnOneNode, o.MaxFreeOnOneNode = max(o.MaxOnOneNode, len(node.GPUs)), max(o.MaxFreeOnOneNode, free)
			o.Nodes = append(o.Nodes, *node)
		}
	}
	out := make([]dto.WorkspaceOffer, 0, len(byKind))
	for _, o := range byKind {
		for _, w := range waiting {
			if w.Want.Count > 0 && w.Want.Matches(o.Vendor, o.Model) {
				o.Waiting++
			}
		}
		slices.SortFunc(o.Nodes, func(a, b dto.WorkspaceOfferNode) int {
			return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.UUID, b.UUID))
		})
		out = append(out, *o)
	}
	slices.SortFunc(out, func(a, b dto.WorkspaceOffer) int {
		return cmp.Or(cmp.Compare(a.Vendor, b.Vendor), cmp.Compare(a.Model, b.Model))
	})
	return out
}
