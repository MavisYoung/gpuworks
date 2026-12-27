package store

import (
	"context"
	"time"

	"gorm.io/gorm"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/messages"
)

// A node's deletion and its compute containers (ADR 0173): workspaces and
// local data volumes keep a node, unless the deletion is forced, which fails
// the workspaces.

// nodeWorkspaceRefusals answers, for each of the nodes ids that has
// workspaces or local volumes, NODE_DELETE_HAS_WORKSPACES listing them, in two
// queries however many nodes there are.
func nodeWorkspaceRefusals(tx *gorm.DB, ids []uint) (map[uint]error, error) {
	type user struct {
		ID       string
		Name     string
		TenantID TenantID
		NodeID   uint
	}
	users := map[string]map[uint][]Referrer{}
	for kind, model := range map[string]any{"workspace": &Workspace{}, "volume": &WorkspaceVolume{}} {
		var rows []user
		if err := acrossTenants(tx).db.Model(model).Select("id", "name", "tenant_id", "node_id").
			Where("node_id IN ? AND node_id > 0", ids).Order("id").Scan(&rows).Error; err != nil {
			return nil, err
		}
		users[kind] = map[uint][]Referrer{}
		for _, r := range rows {
			users[kind][r.NodeID] = append(users[kind][r.NodeID], Referrer{UUID: r.ID, Name: r.Name, Tenant: r.TenantID})
		}
	}
	out := map[uint]error{}
	for _, id := range ids {
		var groups []ReferrerGroup
		for _, kind := range []string{"workspace", "volume"} {
			if items := users[kind][id]; len(items) > 0 {
				groups = append(groups, ReferrerGroup{Kind: kind, Items: items, Count: len(items), Listed: true})
			}
		}
		if len(groups) > 0 {
			out[id] = &InUseError{Code: messages.ErrorNodeDeleteHasWorkspaces, Referrers: groups,
				Fallback: "compute containers or their data volumes are on this node", Err: ErrReferenced}
		}
	}
	return out, nil
}

// NodeWorkspaceRefusal is NODE_DELETE_HAS_WORKSPACES when compute containers or
// local data volumes keep node id, for whoever asks before the deletion
// itself, whose transaction decides again.
func (s *Store) NodeWorkspaceRefusal(id uint) error {
	refusals, err := nodeWorkspaceRefusals(s.reader(), []uint{id})
	if err != nil {
		return err
	}
	return refusals[id]
}

// forsakenWorkspace is a workspace a forced node deletion took the node of.
type forsakenWorkspace struct {
	id      string
	tenant  TenantID
	deleted bool
}

// forsakeNodeWorkspaces takes the nodes ids, which are being deleted, from
// the workspaces: one already being deleted is removed, the others on them
// fail with NODE_LOST and give their cards back, and a waiting one stops
// reserving cards on them.
func forsakeNodeWorkspaces(tx *gorm.DB, ids []uint) ([]forsakenWorkspace, error) {
	if err := acrossTenants(tx).db.Model(&Workspace{}).Where("wait_node_id IN ? AND wait_node_id > 0", ids).
		Update("wait_node_id", 0).Error; err != nil {
		return nil, err
	}
	var rows []Workspace
	if err := acrossTenants(tx).db.Select("id", "tenant_id", "desired").Where("node_id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	var deleted, lost []string
	out := make([]forsakenWorkspace, len(rows))
	for i, r := range rows {
		gone := r.Desired == proto.WorkspaceDesiredDeleted
		out[i] = forsakenWorkspace{id: r.ID, tenant: r.TenantID, deleted: gone}
		if gone {
			deleted = append(deleted, r.ID)
		} else {
			lost = append(lost, r.ID)
		}
	}
	if err := deleteWorkspacesTx(tx, deleted); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	return out, inChunks(lost, func(chunk []string) error {
		if err := workspaceChildren(acrossTenants(tx).db, chunk).Delete(&CardClaim{}).Error; err != nil {
			return err
		}
		if err := workspaceChildren(acrossTenants(tx).db, chunk).Delete(&WorkspaceBoundCard{}).Error; err != nil {
			return err
		}
		if err := workspaceChildren(acrossTenants(tx).db, chunk).Model(&WorkspacePort{}).Where("entry_port > 0").
			Update("entry_port", 0).Error; err != nil {
			return err
		}
		return acrossTenants(tx).db.Model(&Workspace{}).Where("id IN ?", chunk).Updates(map[string]any{
			"desired": proto.WorkspaceDesiredStopped, "state": proto.WorkspaceFailed,
			"code": proto.ErrorWorkspaceNodeLost, "message": "", "idle_since": nil, "keep_until": nil,
			"wait_since": nil, "wait_deadline": nil, "stopped_at": now, "updated_at": now,
		}).Error
	})
}

// DeleteNodeLosingWorkspacesAudited is DeleteNodeAndDeploymentsAudited of a
// node whose compute containers and local volumes are given up: the
// workspaces on it fail with NODE_LOST.
func (s *Store) DeleteNodeLosingWorkspacesAudited(ctx context.Context, audit Audit, uuid string, withIdleDeployments bool, by Deleter) ([]DeploymentReference, error) {
	results, err := s.deleteNodesAudited(ctx, &audit, []string{uuid},
		nodeDeleteOptions{withIdleDeployments: withIdleDeployments, loseWorkspaces: true, by: by})
	if err != nil {
		return nil, err
	}
	return results[0].Deployments, results[0].Err
}
