package store

import (
	"crypto/rand"
	"encoding/hex"
	"slices"
	"time"

	"gorm.io/gorm"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// newRandomID is prefix followed by 12 random hex digits.
func newRandomID(prefix string) (string, error) {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(b[:]), nil
}

// createWorkspace is the write of AuditedTenantWorkspaces.CreateWorkspace.
func (t *TenantStore) createWorkspace(by *Audit, w wsrow.Workspace, newVolume *wsrow.Volume, claim wsrow.Claim) (wsrow.Workspace, error) {
	if w.ID == "" {
		id, err := newRandomID("ws-")
		if err != nil {
			return wsrow.Workspace{}, err
		}
		w.ID = id
	}
	if !proto.ValidWorkspaceID(w.ID) {
		return wsrow.Workspace{}, wsrow.ErrState
	}
	if claim.Wait == nil {
		if err := t.refusedBeforeCreate(w, newVolume, claim); err != nil {
			return wsrow.Workspace{}, err
		}
	}
	err := t.s.workspaceWrite(by, t.db(), func(tx *gorm.DB, done *written) error {
		if err := t.admitWorkspace(tx, w, claim.Quota); err != nil {
			return err
		}
		volumeID, err := t.attachVolume(tx, w, newVolume)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		row := Workspace{
			ID: w.ID, TenantID: t.id, UserID: w.UserID, Name: w.Name, Template: w.Template,
			Desired: proto.WorkspaceDesiredRunning, State: proto.WorkspacePending,
			Generation: 1, Binding: 1, StartSeq: 1,
			Image: w.Image, VolumeID: volumeID, SSHUser: w.SSHUser, WebPasswordHash: w.WebPasswordHash,
			CreatedAt: now, UpdatedAt: now,
		}
		if err := t.mark(tx).Create(&row).Error; err != nil {
			return err
		}
		if err := t.createWorkspaceRows(tx, w); err != nil {
			return err
		}
		done.changed(t.workspaceObject(&row))
		done.then(func() { t.s.workspaceChanged(t.id, row.ID, true) })
		return t.claimCards(tx, &row, claim, false)
	})
	if err != nil {
		return wsrow.Workspace{}, err
	}
	return t.Workspace(w.ID)
}

// refusedBeforeCreate turns down, by reads alone, a new workspace that finds
// no cards and would not queue. Whatever else would refuse it is left to the
// transaction, which checks everything again.
func (t *TenantStore) refusedBeforeCreate(w wsrow.Workspace, newVolume *wsrow.Volume, claim wsrow.Claim) error {
	db := t.reader()
	if t.admitWorkspace(db, w, claim.Quota) != nil {
		return nil //nolint:nilerr // The transaction refuses it, with the reason.
	}
	row := Workspace{ID: w.ID, TenantID: t.id, UserID: w.UserID}
	if newVolume == nil {
		var err error
		if row.VolumeID, err = t.attachVolume(db, w, nil); err != nil {
			return nil //nolint:nilerr // The transaction refuses it, with the reason.
		}
	}
	return t.noCards(db, &row, claim)
}

// admitWorkspace refuses a new workspace the tenant, the account, its names or
// its quota do not allow.
func (t *TenantStore) admitWorkspace(tx *gorm.DB, w wsrow.Workspace, quota wsrow.Quota) error {
	if err := tenantRefusalTx(tx, t.id); err != nil {
		return err
	}
	if err := t.requireAccount(tx, w.UserID); err != nil {
		return err
	}
	var names []string
	if err := t.workspaces(t.mark(tx)).Where("user_id = ?", w.UserID).Pluck("name", &names).Error; err != nil {
		return err
	}
	if slices.Contains(names, w.Name) {
		return wsrow.ErrNameTaken
	}
	if quota.MaxWorkspaces <= 0 {
		return nil
	}
	var kept int64
	if err := t.workspaces(t.mark(tx)).Where("user_id = ? AND desired <> ?", w.UserID, proto.WorkspaceDesiredDeleted).Count(&kept).Error; err != nil {
		return err
	}
	if int(kept) >= quota.MaxWorkspaces {
		return &wsrow.QuotaError{Kind: wsrow.QuotaWorkspaces, Used: int(kept), Want: 1, Limit: quota.MaxWorkspaces}
	}
	return nil
}

// requireAccount is wsrow.ErrNotFound unless userID is an account of the
// tenant.
func (t *TenantStore) requireAccount(tx *gorm.DB, userID uint) error {
	_, err := t.account(tx, userID)
	return err
}

// account is the account userID of the tenant (wsrow.ErrNotFound).
func (t *TenantStore) account(tx *gorm.DB, userID uint) (User, error) {
	var rows []User
	if err := t.users(t.mark(tx)).Select("ID", "TenantID", "Username").Where("id = ?", userID).Find(&rows).Error; err != nil {
		return User{}, err
	}
	if len(rows) == 0 {
		return User{}, wsrow.ErrNotFound
	}
	return rows[0], nil
}

func (t *TenantStore) createWorkspaceRows(tx *gorm.DB, w wsrow.Workspace) error {
	var rows []any
	for list, values := range map[string][]string{workspaceEntrypoint: w.Entrypoint, workspaceCommand: w.Command} {
		for pos, v := range values {
			rows = append(rows, &WorkspaceArg{WorkspaceID: w.ID, List: list, Pos: pos, Value: v})
		}
	}
	for pos, e := range w.Env {
		rows = append(rows, &WorkspaceEnv{WorkspaceID: w.ID, Pos: pos, Name: e.Name, Value: e.Value})
	}
	for pos, m := range w.Mounts {
		if m.Kind == wsrow.MountShared {
			if err := requireSharedDir(tx, m.RefID); err != nil {
				return err
			}
		}
		rows = append(rows, &WorkspaceMount{WorkspaceID: w.ID, Pos: pos, Kind: m.Kind, RefID: m.RefID, Target: m.Target})
	}
	for pos, p := range w.Ports {
		rows = append(rows, portRow(w.ID, pos, p))
	}
	for _, row := range rows {
		if err := t.mark(tx).Create(row).Error; err != nil {
			return err
		}
	}
	return nil
}
