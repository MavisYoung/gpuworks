package store

import (
	"errors"
	"slices"
	"time"

	"gorm.io/gorm"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// reported is what a node's report makes of a workspace's row, worked out
// without writing, so that a report saying nothing new costs no transaction.
type reported struct {
	row Workspace
	// gone: the node removed a workspace that was being deleted.
	gone bool
	// release: the node no longer needs what the workspace holds.
	release bool
	// saved is the successful snapshot to register, nil for none.
	saved *wsrow.SnapshotReport
}

func applyReport(row Workspace, r wsrow.Report, now time.Time) reported {
	out := reported{row: row}
	if row.NodeID != r.NodeID {
		return out
	}
	if row.Desired == proto.WorkspaceDesiredDeleted {
		out.gone = r.Removed
		return out
	}
	out.saved = applySnapshotOutcome(&out.row, r.Snapshot)
	out.release = applyReportedState(&out.row, r, now)
	return out
}

func (o reported) changes(row Workspace) bool { return o.gone || o.row != row }

// bodyChanged says whether what the node is told of row changed with o.
func (o reported) bodyChanged(row Workspace) bool {
	return o.row.Desired != row.Desired || o.row.Created != row.Created || o.row.SnapshotState != row.SnapshotState
}

// applyWorkspaceReport writes what report r makes of a workspace of the tenant,
// read again in the writing transaction.
func (t *TenantStore) applyWorkspaceReport(r wsrow.Report) error {
	var out reported
	var before Workspace
	var savedImage string
	err := t.db().Transaction(func(tx *gorm.DB) error {
		row, err := t.workspaceRow(t.mark(tx), r.ID)
		if errors.Is(err, wsrow.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		before, out = row, applyReport(row, r, time.Now().UTC())
		switch {
		case !out.changes(row):
			return nil
		case out.gone:
			return deleteWorkspacesTx(tx, []string{row.ID})
		}
		if out.saved != nil {
			if savedImage, err = t.registerSavedImage(tx, &out.row, out.saved); err != nil {
				return err
			}
		}
		if out.release {
			if err := t.releaseWorkspace(tx, row.ID); err != nil {
				return err
			}
		}
		out.row.UpdatedAt = time.Now().UTC()
		return t.saveWorkspace(tx, &out.row)
	})
	if err != nil || !out.changes(before) {
		return err
	}
	if out.gone {
		t.s.workspaceDeleted(t.id, r.ID)
		return nil
	}
	t.s.workspaceChanged(t.id, r.ID, out.bodyChanged(before))
	if savedImage != "" {
		t.s.Bus.PublishChange("image", savedImage, "created")
	}
	return nil
}

// observedStates are what a node may say of a container that is to run.
var observedStates = []string{proto.WorkspacePending, proto.WorkspacePulling, proto.WorkspaceStarting,
	proto.WorkspaceRunning, proto.WorkspaceStopping, proto.WorkspaceSnapshotting}

// applyReportedState moves row by the report and says whether the node no
// longer needs what the workspace holds.
func applyReportedState(row *Workspace, r wsrow.Report, now time.Time) (release bool) {
	stale := r.Start < row.StartSeq ||
		(r.Generation != 0 && r.Generation < row.Generation) || (r.Binding != 0 && r.Binding < row.Binding)
	if stale {
		return false
	}
	if r.Container && r.Generation == row.Generation {
		row.Created = true
	}
	switch {
	case row.State == proto.WorkspaceWaiting:
		return false
	case r.State == proto.WorkspaceFailed:
		if row.State != r.State {
			row.StoppedAt = &now
		}
		row.State, row.Code, row.Message = r.State, r.Code, r.Message
		row.Desired = proto.WorkspaceDesiredStopped
		row.IdleSince, row.KeepUntil = nil, nil
		return true
	case row.Desired == proto.WorkspaceDesiredStopped:
		return applyWhileStopping(row, r, now)
	case slices.Contains(observedStates, r.State):
		if r.State == proto.WorkspaceRunning && row.State != r.State {
			row.StartedAt, row.StoppedAt = &now, nil
		}
		row.State, row.Code, row.Message = r.State, r.Code, r.Message
	}
	return false
}

// applyWhileStopping is applyReportedState of a workspace that is to be
// stopped: only its being stopped, or the snapshot of a stopped one, counts.
func applyWhileStopping(row *Workspace, r wsrow.Report, now time.Time) bool {
	switch r.State {
	case proto.WorkspaceStopped:
		if row.State != proto.WorkspaceStopped && row.State != proto.WorkspaceFailed {
			row.State, row.StoppedAt = r.State, &now
		}
		// An empty code keeps why it was asked to stop.
		if r.Code != "" && row.State != proto.WorkspaceFailed {
			row.Code, row.Message = r.Code, r.Message
		}
		return true
	case proto.WorkspaceSnapshotting:
		if row.State == proto.WorkspaceStopped {
			row.State = r.State
		}
	}
	return false
}
