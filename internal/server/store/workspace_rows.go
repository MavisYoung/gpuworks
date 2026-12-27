package store

import (
	"cmp"
	"slices"

	"gorm.io/gorm"

	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

func oneWorkspace(db *gorm.DB, row Workspace) (wsrow.Workspace, error) {
	out, err := loadWorkspaces(db, []Workspace{row})
	if err != nil {
		return wsrow.Workspace{}, err
	}
	return out[0], nil
}

// workspaceRows are the child rows of a set of workspaces.
type workspaceRows struct {
	args   []WorkspaceArg
	envs   []WorkspaceEnv
	mounts []WorkspaceMount
	ports  []WorkspacePort
	bound  []WorkspaceBoundCard
	claims []CardClaim
}

// loadWorkspaces joins rows, which db's handle read, with their child rows:
// one read per child table per chunk, however many workspaces.
func loadWorkspaces(db *gorm.DB, rows []Workspace) ([]wsrow.Workspace, error) {
	out := make([]wsrow.Workspace, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]string, len(rows))
	at := make(map[string]int, len(rows))
	for i, r := range rows {
		ids[i], at[r.ID] = r.ID, i
		out[i] = r.wsrow()
	}
	err := inChunks(ids, func(chunk []string) error {
		var c workspaceRows
		if err := workspaceChildren(db, chunk).Order("workspace_id, list, pos").Find(&c.args).Error; err != nil {
			return err
		}
		if err := workspaceChildren(db, chunk).Order("workspace_id, pos").Find(&c.envs).Error; err != nil {
			return err
		}
		if err := workspaceChildren(db, chunk).Order("workspace_id, pos").Find(&c.mounts).Error; err != nil {
			return err
		}
		if err := workspaceChildren(db, chunk).Order("workspace_id, pos").Find(&c.ports).Error; err != nil {
			return err
		}
		if err := workspaceChildren(db, chunk).Order("workspace_id, gpu_index").Find(&c.bound).Error; err != nil {
			return err
		}
		if err := workspaceChildren(db, chunk).Order("workspace_id, gpu_index").Find(&c.claims).Error; err != nil {
			return err
		}
		c.addTo(out, at)
		return nil
	})
	return out, err
}

func (c workspaceRows) addTo(out []wsrow.Workspace, at map[string]int) {
	for _, a := range c.args {
		w := &out[at[a.WorkspaceID]]
		if a.List == workspaceEntrypoint {
			w.Entrypoint = append(w.Entrypoint, a.Value)
		} else {
			w.Command = append(w.Command, a.Value)
		}
	}
	for _, e := range c.envs {
		w := &out[at[e.WorkspaceID]]
		w.Env = append(w.Env, wsrow.Env{Name: e.Name, Value: e.Value})
	}
	for _, m := range c.mounts {
		w := &out[at[m.WorkspaceID]]
		w.Mounts = append(w.Mounts, wsrow.Mount{Kind: m.Kind, RefID: m.RefID, Target: m.Target})
	}
	for _, p := range c.ports {
		w := &out[at[p.WorkspaceID]]
		w.Ports = append(w.Ports, wsrow.Port{Port: p.Port, Name: p.Name, Protocol: p.Protocol, Visibility: p.Visibility, EntryPort: p.EntryPort})
	}
	for _, b := range c.bound {
		w := &out[at[b.WorkspaceID]]
		w.Bound = append(w.Bound, wsrow.Card{Index: b.GPUIndex, Ident: b.Ident})
	}
	for _, claim := range c.claims {
		w := &out[at[claim.WorkspaceID]]
		if claim.Held {
			w.Held = append(w.Held, wsrow.Card{Index: claim.GPUIndex, Ident: claim.Ident})
		} else {
			w.Want.Indexes = append(w.Want.Indexes, claim.GPUIndex)
		}
	}
	for i := range out {
		slices.SortFunc(out[i].Held, func(a, b wsrow.Card) int { return cmp.Compare(a.Index, b.Index) })
	}
}

func (r Workspace) wsrow() wsrow.Workspace {
	return wsrow.Workspace{
		ID: r.ID, TenantID: uint(r.TenantID), UserID: r.UserID, Name: r.Name, NodeID: r.NodeID, Template: r.Template,
		Desired: r.Desired, State: r.State, Code: r.Code, Message: r.Message,
		Generation: r.Generation, Binding: r.Binding, Start: r.StartSeq, Created: r.Created,
		Image: r.Image, VolumeID: r.VolumeID, SSHUser: r.SSHUser, WebPasswordHash: r.WebPasswordHash,
		CPUMillis: r.CPUMillis, MemoryBytes: r.MemoryBytes, ShmBytes: r.ShmBytes,
		Want:      wsrow.Want{Vendor: r.WantVendor, Model: r.WantModel, Count: r.WantCount, NodeID: r.WantNodeID},
		WaitSince: r.WaitSince, WaitDeadline: r.WaitDeadline, IdleSince: r.IdleSince, KeepUntil: r.KeepUntil,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, StartedAt: r.StartedAt, StoppedAt: r.StoppedAt,
		Snapshot: wsrow.Snapshot{Seq: r.SnapshotSeq, Name: r.SnapshotName, State: r.SnapshotState,
			Code: r.SnapshotCode, Message: r.SnapshotMessage, SizeBytes: r.SnapshotSizeBytes},
	}
}

// workspaceChanged announces a committed change of workspace id with its
// tenant; toNode says what its node is told changed too.
func (s *Store) workspaceChanged(tenant TenantID, id string, toNode bool) {
	s.publishOwned(tenant, wsrow.Topic, id, wsrow.ChangeUpdated)
	if toNode {
		s.publishOwned(tenant, wsrow.TopicDesired, id, wsrow.ChangeUpdated)
	}
}

// workspaceDeleted announces that the rows of workspace id are gone.
func (s *Store) workspaceDeleted(tenant TenantID, id string) {
	s.publishOwned(tenant, wsrow.Topic, id, wsrow.ChangeDeleted)
}
