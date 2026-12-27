package store

import (
	"errors"
	"time"

	"gorm.io/gorm"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// What a user or the platform asks of a workspace (ADR 0173): each method is
// one transaction that moves the desired state and the cards together, then
// announces it.

// workspaceChange is who is to hear of what a change did.
type workspaceChange int

const (
	unchanged workspaceChange = iota
	// rowChanged: the node is told nothing new.
	rowChanged
	// bodyChanged: the node is to be told.
	bodyChanged
)

// changeWorkspace reads workspace id and runs change on it in one transaction,
// recording it for by, and announces what it did once it commits.
func (t *TenantStore) changeWorkspace(by *Audit, id string, change func(tx *gorm.DB, row *Workspace) (workspaceChange, error)) (wsrow.Workspace, error) {
	err := t.s.workspaceWrite(by, t.db(), func(tx *gorm.DB, w *written) error {
		row, err := t.workspaceRow(t.mark(tx), id)
		if err != nil {
			return err
		}
		done, err := change(tx, &row)
		if err != nil || done == unchanged {
			return err
		}
		w.changed(t.workspaceObject(&row))
		w.then(func() { t.s.workspaceChanged(t.id, id, done == bodyChanged) })
		return nil
	})
	if err != nil {
		return wsrow.Workspace{}, err
	}
	return t.Workspace(id)
}

// workspaceObject is row as the audit names it.
func (t *TenantStore) workspaceObject(row *Workspace) AuditObject {
	return WorkspaceAuditObject(wsrow.Workspace{ID: row.ID, Name: row.Name, TenantID: uint(t.id)})
}

// startable reports whether a start may claim cards for row: it is stopped or
// it failed for a reason a start can mend. One still stopping holds its cards
// until its node says it stopped.
func startable(row *Workspace) bool {
	if row.Desired == proto.WorkspaceDesiredDeleted || row.SnapshotState == proto.WorkspaceSnapshotRunning {
		return false
	}
	switch row.State {
	case proto.WorkspaceStopped:
		return true
	case proto.WorkspaceFailed:
		return row.Code != proto.ErrorWorkspaceContainerLost && row.Code != proto.ErrorWorkspaceNodeLost
	}
	return false
}

// startWorkspace is the write of AuditedTenantWorkspaces.StartWorkspace.
func (t *TenantStore) startWorkspace(by *Audit, id string, claim wsrow.Claim) (wsrow.Workspace, error) {
	if claim.Wait == nil {
		db := t.reader()
		row, err := t.workspaceRow(db, id)
		if err == nil && startable(&row) && t.s.TenantRefusal(t.id) == nil {
			if err := t.noCards(db, &row, claim); err != nil {
				return wsrow.Workspace{}, err
			}
		}
	}
	return t.changeWorkspace(by, id, func(tx *gorm.DB, row *Workspace) (workspaceChange, error) {
		if !startable(row) {
			return unchanged, wsrow.ErrState
		}
		if err := tenantRefusalTx(tx, t.id); err != nil {
			return unchanged, err
		}
		row.Desired, row.Code, row.Message = proto.WorkspaceDesiredRunning, "", ""
		row.StartSeq++
		row.IdleSince, row.KeepUntil = nil, nil
		return bodyChanged, t.claimCards(tx, row, claim, false)
	})
}

// ClaimWaitingWorkspace claims for a waiting workspace in its place in the
// queue; claim.Wait is not needed. Errors: wsrow.ErrState when it no longer
// waits, *BusyError when its turn has not come, *QuotaError and
// ErrTenantDisabled, which also stop it keeping cards from others.
func (t *TenantStore) ClaimWaitingWorkspace(id string, claim wsrow.Claim) (wsrow.Workspace, error) {
	claim.Wait = nil
	if ahead, idle, err := t.stillBusy(id, claim); err != nil {
		return wsrow.Workspace{}, err
	} else if idle {
		out, err := t.Workspace(id)
		if err != nil {
			return out, err
		}
		return out, &wsrow.BusyError{Ahead: ahead}
	}
	var busy *wsrow.BusyError
	out, err := t.changeWorkspace(nil, id, func(tx *gorm.DB, row *Workspace) (workspaceChange, error) {
		if row.State != proto.WorkspaceWaiting {
			return unchanged, wsrow.ErrState
		}
		if err := tenantRefusalTx(tx, t.id); err != nil {
			return unchanged, err
		}
		if err := t.claimCards(tx, row, claim, true); err != nil {
			return unchanged, err
		}
		if row.State == proto.WorkspaceWaiting {
			// Still waiting: the wait node may have moved, which commits.
			busy = &wsrow.BusyError{}
			return rowChanged, nil
		}
		return bodyChanged, nil
	})
	switch {
	case err == nil && busy != nil:
		return out, busy
	case refusedForOwner(err):
		if stop := t.releaseWaitNode(id); stop != nil {
			return out, stop
		}
	}
	return out, err
}

// stillBusy reports, by reads alone, that a claim for a waiting workspace
// would change nothing: no candidate has its cards and it keeps its wait node.
// A queue gone through on a full site must not hold the writer for each. A
// card freed meanwhile is found by the next pass, and a refusal for the owner
// is left to the claim itself.
func (t *TenantStore) stillBusy(id string, claim wsrow.Claim) (ahead int, busy bool, err error) {
	db := t.reader()
	row, err := t.workspaceRow(db, id)
	if err != nil || row.State != proto.WorkspaceWaiting || t.s.TenantRefusal(t.id) != nil {
		return 0, false, err
	}
	p, err := planClaim(txClaimFacts{t, db}, &row, claim, true)
	if refusedForOwner(err) {
		return 0, false, nil
	}
	return p.ahead, err == nil && !p.moves(&row), err
}

// refusedForOwner reports a refusal that waiting longer for cards cannot
// lift.
func refusedForOwner(err error) bool {
	var quota *wsrow.QuotaError
	return errors.As(err, &quota) || errors.Is(err, ErrTenantDisabled)
}

func (t *TenantStore) releaseWaitNode(id string) error {
	return t.workspaces(t.db()).Where("id = ? AND state = ?", id, proto.WorkspaceWaiting).Update("wait_node_id", 0).Error
}

// restartWorkspace is the write of AuditedTenantWorkspaces.RestartWorkspace.
func (t *TenantStore) restartWorkspace(by *Audit, id string) (wsrow.Workspace, error) {
	return t.changeWorkspace(by, id, func(tx *gorm.DB, row *Workspace) (workspaceChange, error) {
		switch {
		case row.Desired != proto.WorkspaceDesiredRunning, row.State == proto.WorkspaceWaiting,
			row.SnapshotState == proto.WorkspaceSnapshotRunning:
			return unchanged, wsrow.ErrState
		}
		row.StartSeq++
		row.State, row.Code, row.Message = proto.WorkspacePending, "", ""
		row.UpdatedAt = time.Now().UTC()
		return bodyChanged, t.saveWorkspace(tx, row)
	})
}

// StopWorkspace sets a workspace to be stopped, saying why in code and message
// (empty for a user's own stop). A workspace with a node stops there and gives
// its cards back when the node says so; a waiting one or a failed one is
// stopped at once. Stopping a stopped one changes nothing.
func (t *TenantStore) StopWorkspace(id, code, message string) (wsrow.Workspace, error) {
	return t.stopWorkspace(nil, id, code, message)
}

func (t *TenantStore) stopWorkspace(by *Audit, id, code, message string) (wsrow.Workspace, error) {
	return t.changeWorkspace(by, id, func(tx *gorm.DB, row *Workspace) (workspaceChange, error) {
		switch {
		case row.Desired == proto.WorkspaceDesiredDeleted:
			return unchanged, wsrow.ErrState
		case row.Desired == proto.WorkspaceDesiredStopped && row.State != proto.WorkspaceFailed:
			return unchanged, nil
		}
		now := time.Now().UTC()
		atOnce := row.NodeID == 0 || row.State == proto.WorkspaceWaiting || row.State == proto.WorkspaceFailed
		row.Desired, row.State, row.Code, row.Message, row.UpdatedAt = proto.WorkspaceDesiredStopped, proto.WorkspaceStopping, code, message, now
		row.IdleSince, row.KeepUntil = nil, nil
		if atOnce {
			row.State, row.StoppedAt = proto.WorkspaceStopped, &now
			row.WaitSince, row.WaitDeadline, row.WaitNodeID = nil, nil, 0
			if err := t.releaseWorkspace(tx, row.ID); err != nil {
				return unchanged, err
			}
		}
		return bodyChanged, t.saveWorkspace(tx, row)
	})
}

// releaseWorkspace gives up what a workspace holds while it runs: its cards
// and its entry ports.
func (t *TenantStore) releaseWorkspace(tx *gorm.DB, id string) error {
	if err := t.releaseCards(tx, id); err != nil {
		return err
	}
	return workspaceChildren(t.mark(tx), []string{id}).Model(&WorkspacePort{}).Where("entry_port > 0").Update("entry_port", 0).Error
}

// deleteWorkspace is the write of AuditedTenantWorkspaces.DeleteWorkspace.
func (t *TenantStore) deleteWorkspace(by *Audit, id string) (bool, error) {
	removed := false
	err := t.s.workspaceWrite(by, t.db(), func(tx *gorm.DB, w *written) error {
		row, err := t.workspaceRow(t.mark(tx), id)
		if err != nil {
			return err
		}
		w.changed(t.workspaceObject(&row))
		removed, err = t.markDeleted(tx, &row)
		w.then(func() {
			if removed {
				t.s.workspaceDeleted(t.id, id)
			} else {
				t.s.workspaceChanged(t.id, id, true)
			}
		})
		return err
	})
	if err != nil {
		return false, err
	}
	return removed, nil
}

func (t *TenantStore) markDeleted(tx *gorm.DB, row *Workspace) (bool, error) {
	var nodes int64
	if row.NodeID != 0 {
		if err := tx.Model(&Node{}).Where("id = ?", row.NodeID).Count(&nodes).Error; err != nil {
			return false, err
		}
	}
	if nodes == 0 {
		return true, deleteWorkspacesTx(tx, []string{row.ID})
	}
	row.Desired, row.State, row.Code, row.Message = proto.WorkspaceDesiredDeleted, proto.WorkspaceDeleting, "", ""
	row.WaitSince, row.WaitDeadline, row.WaitNodeID, row.UpdatedAt = nil, nil, 0, time.Now().UTC()
	return false, t.saveWorkspace(tx, row)
}
