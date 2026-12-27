package store

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// WorkspaceNodes is the fleet as placement of a compute container sees it: the
// nodes of FleetNodes, and two reads for the cards that are taken.
func (s *Store) WorkspaceNodes(ctx context.Context) ([]wsrow.Node, error) {
	nodes, err := s.FleetNodes()
	if err != nil {
		return nil, err
	}
	// Both tables index the node of the rows placed on one.
	placed := func(q *gorm.DB) *gorm.DB { return q.Where("node_id > 0") }
	taken, err := takenCards(s.reader().WithContext(ctx), placed, "")
	if err != nil {
		return nil, err
	}
	out := make([]wsrow.Node, len(nodes))
	for i := range nodes {
		out[i] = workspaceNode(&nodes[i], taken)
	}
	return out, nil
}

func workspaceNode(node *Node, taken map[cardAt]bool) wsrow.Node {
	// Labels that do not decode match no label, as for every other reader.
	labels, _ := NodeLabels(node.Labels)
	out := wsrow.Node{
		ID: node.ID, UUID: node.UUID, Name: node.DisplayName(), Labels: labels,
		Online: node.State == NodeStateOnline, Schedulable: node.Scheduling.TakesReplicas(),
		Batch:     node.SlurmClusterID != 0,
		CPUMillis: int64(node.CPUCores) * 1000, MemoryBytes: node.MemTotalKB * 1024,
		Cards: make([]wsrow.NodeCard, 0, len(node.GPUs)),
	}
	for _, g := range node.OwnedGPUs() {
		if g.Index < 0 {
			continue
		}
		out.Cards = append(out.Cards, wsrow.NodeCard{
			Index: g.Index, Vendor: node.VendorOf(g), Model: g.Name, MemoryBytes: g.MemoryTotal, Free: cardFree(node, g, taken),
		})
	}
	return out
}

// NodesWithImage are the nodes that hold the catalog image ref names, none for
// a reference the catalog does not know.
func (s *Store) NodesWithImage(ref string) (map[uint]bool, error) {
	image, err := s.ResolveImageRef(ref)
	if errors.Is(err, ErrNotFound) {
		return map[uint]bool{}, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []uint
	if err := s.reader().Model(&ImageNode{}).Where("image_version_id = ? AND state = ?", image.ID, ImageStatePresent).
		Pluck("node_id", &ids).Error; err != nil {
		return nil, err
	}
	return idSet(ids), nil
}

// StorageReadyNodes are the nodes where storage storageID is ready.
func (s *Store) StorageReadyNodes(storageID uint) (map[uint]bool, error) {
	ids, err := s.ReadyStorageNodes(storageID, false)
	if err != nil {
		return nil, err
	}
	return idSet(ids), nil
}

func idSet(ids []uint) map[uint]bool {
	out := make(map[uint]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out
}

// ModelPathsByNode is the path each node reads a ready copy of model modelID
// at, by the rule deployments follow (ModelSourceOn).
func (s *Store) ModelPathsByNode(modelID uint) (map[uint]string, error) {
	nodes, err := s.FleetNodes()
	if err != nil {
		return nil, err
	}
	all := make([]*Node, len(nodes))
	for i := range nodes {
		all[i] = &nodes[i]
	}
	sources, err := s.ModelSourcesFor([]uint{modelID}, all)
	if err != nil {
		return nil, err
	}
	out := map[uint]string{}
	for _, node := range all {
		if src := sources.Source(modelID, node.ID, SourceRules{}); src.Action == SourceReady {
			out[node.ID] = src.Location.HostPath
		}
	}
	return out, nil
}

// namedRows is one entry for every row among ids, read in chunks of the
// columns given; no ids read nothing.
func namedRows[R, V any](db *gorm.DB, ids []uint, columns []string, entry func(R) (uint, V)) (map[uint]V, error) {
	out := make(map[uint]V, len(ids))
	err := inChunks(ids, func(chunk []uint) error {
		var rows []R
		if err := db.Select(columns).Where("id IN ?", chunk).Find(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			id, value := entry(r)
			out[id] = value
		}
		return nil
	})
	return out, err
}

// WorkspaceNodeNames names the nodes among ids.
func (s *Store) WorkspaceNodeNames(ids []uint) (map[uint]wsrow.NodeName, error) {
	return namedRows(s.reader(), ids, []string{"id", "uuid", "name", "hostname"}, func(n Node) (uint, wsrow.NodeName) {
		return n.ID, wsrow.NodeName{UUID: n.UUID, Name: n.DisplayName()}
	})
}

// StorageNames names the storages among ids.
func (s *Store) StorageNames(ids []uint) (map[uint]wsrow.StorageName, error) {
	return namedRows(s.reader(), ids, []string{"id", "name", "type"}, func(st Storage) (uint, wsrow.StorageName) {
		return st.ID, wsrow.StorageName{Name: st.Name, Shared: proto.StorageShared(st.Type)}
	})
}

// ModelNames names the models among ids.
func (s *Store) ModelNames(ids []uint) (map[uint]string, error) {
	return namedRows(s.reader(), ids, []string{"id", "name"}, func(m Model) (uint, string) { return m.ID, m.Name })
}
