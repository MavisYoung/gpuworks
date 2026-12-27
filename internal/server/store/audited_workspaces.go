package store

import (
	"context"
	"encoding/json"
	"time"

	"gpuworks.ai/gpuworks/internal/server/sshkeys"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// AuditedWorkspaces are the compute container writes of one request, each
// recording its audit event in its own transaction (ADR 0104 decision 2).
type AuditedWorkspaces struct {
	s  *Store
	by Audit
}

// AuditedWorkspaces are the writes of the request a.
func (s *Store) AuditedWorkspaces(a Audit) *AuditedWorkspaces {
	return &AuditedWorkspaces{s: s, by: a}
}

// InTenant are the request's writes of the rows of tenant id.
func (a *AuditedWorkspaces) InTenant(id TenantID) *AuditedTenantWorkspaces {
	return &AuditedTenantWorkspaces{t: a.s.InTenant(id), by: a.by}
}

// SetWorkspacePolicy replaces the site's policy.
func (a *AuditedWorkspaces) SetWorkspacePolicy(policy wsrow.Policy) error {
	if err := policy.Check(); err != nil {
		return InvalidSettingError(SettingWorkspaces, err)
	}
	b, err := json.Marshal(policy)
	if err != nil {
		return err
	}
	return a.s.SetBusinessSetting(context.Background(), a.by, SettingWorkspaces, string(b))
}

// SaveWorkspaceSharedDir creates dir (ID 0) or replaces it. Errors:
// wsrow.ErrNotFound (no such directory or storage), ErrNameTaken.
func (a *AuditedWorkspaces) SaveWorkspaceSharedDir(dir wsrow.SharedDir) (wsrow.SharedDir, error) {
	return a.s.saveWorkspaceSharedDir(&a.by, dir)
}

// DeleteWorkspaceSharedDir removes a shared directory no workspace mounts
// (wsrow.ErrState). Its files stay.
func (a *AuditedWorkspaces) DeleteWorkspaceSharedDir(id uint) error {
	return a.s.deleteWorkspaceSharedDir(&a.by, id)
}

// AuditedTenantWorkspaces are one request's writes of one tenant's compute
// container rows. The errors are those of the writes they record.
type AuditedTenantWorkspaces struct {
	t  *TenantStore
	by Audit
}

// CreateWorkspace stores a workspace of account w.UserID with its rows and,
// when newVolume is given, its data volume (else it mounts w.VolumeID), and
// claims its cards, or queues it, in one transaction. It reads what the
// request says from w: name, template, image, entrypoint, command, env,
// mounts, ports, SSH user, web password hash, and the ID when the caller
// chose one.
//
// Errors: wsrow.ErrNotFound (no such account), ErrNameTaken, ErrVolumeMissing,
// ErrVolumeInUse, ErrQueueFull, *wsrow.QuotaError, *wsrow.BusyError, and
// ErrTenantDisabled.
func (a *AuditedTenantWorkspaces) CreateWorkspace(w wsrow.Workspace, newVolume *wsrow.Volume, claim wsrow.Claim) (wsrow.Workspace, error) {
	return a.t.createWorkspace(&a.by, w, newVolume, claim)
}

// StartWorkspace claims cards for a stopped or failed workspace and sets it to
// run, or queues it when claim.Wait is set. Errors: wsrow.ErrState,
// ErrQueueFull, *QuotaError, *BusyError, and ErrTenantDisabled.
func (a *AuditedTenantWorkspaces) StartWorkspace(id string, claim wsrow.Claim) (wsrow.Workspace, error) {
	return a.t.startWorkspace(&a.by, id, claim)
}

// RestartWorkspace starts the container of a workspace that is to run again,
// with the cards it holds.
func (a *AuditedTenantWorkspaces) RestartWorkspace(id string) (wsrow.Workspace, error) {
	return a.t.restartWorkspace(&a.by, id)
}

// StopWorkspace is TenantStore.StopWorkspace, asked by the request.
func (a *AuditedTenantWorkspaces) StopWorkspace(id, code, message string) (wsrow.Workspace, error) {
	return a.t.stopWorkspace(&a.by, id, code, message)
}

// DeleteWorkspace marks a workspace to be removed by its node, which reports
// when the container is gone; one on no node, or on a node that is gone, is
// removed at once. Its volume and saved images stay. It reports whether the
// rows are gone.
func (a *AuditedTenantWorkspaces) DeleteWorkspace(id string) (bool, error) {
	return a.t.deleteWorkspace(&a.by, id)
}

// RequestWorkspaceSnapshot asks for the container of a running or stopped
// workspace to be saved as the image name. wsrow.ErrState when it has none or
// one is being saved.
func (a *AuditedTenantWorkspaces) RequestWorkspaceSnapshot(id, name string) (wsrow.Workspace, error) {
	return a.t.requestWorkspaceSnapshot(&a.by, id, name)
}

// KeepWorkspaceUntil puts the idle stop of a workspace off until then, nil to
// stop putting it off.
func (a *AuditedTenantWorkspaces) KeepWorkspaceUntil(id string, until *time.Time) (wsrow.Workspace, error) {
	return a.t.keepWorkspaceUntil(&a.by, id, until)
}

// AddWorkspacePort declares a port; wsrow.ErrNameTaken when the workspace has
// that number or name.
func (a *AuditedTenantWorkspaces) AddWorkspacePort(id string, p wsrow.Port) (wsrow.Workspace, error) {
	return a.t.addWorkspacePort(&a.by, id, p)
}

// RemoveWorkspacePort forgets a declared port.
func (a *AuditedTenantWorkspaces) RemoveWorkspacePort(id string, port int) (wsrow.Workspace, error) {
	return a.t.removeWorkspacePort(&a.by, id, port)
}

// SetWorkspacePortVisibility makes a declared port public or private.
func (a *AuditedTenantWorkspaces) SetWorkspacePortVisibility(id string, port int, visibility string) (wsrow.Workspace, error) {
	return a.t.setWorkspacePortVisibility(&a.by, id, port, visibility)
}

// SetWorkspaceQuota overrides the quota of account userID; nil goes back to
// the site's default.
func (a *AuditedTenantWorkspaces) SetWorkspaceQuota(userID uint, quota *wsrow.Quota) error {
	return a.t.setWorkspaceQuota(&a.by, userID, quota)
}

// CreateWorkspaceVolume stores a volume of account v.UserID. Errors:
// wsrow.ErrNotFound (no such account or storage), ErrNameTaken.
func (a *AuditedTenantWorkspaces) CreateWorkspaceVolume(v wsrow.Volume) (wsrow.Volume, error) {
	return a.t.createWorkspaceVolume(&a.by, v)
}

// ResizeWorkspaceVolume sets a volume's size limit (0: none). The workspace
// that mounts it gets a new body.
func (a *AuditedTenantWorkspaces) ResizeWorkspaceVolume(id string, limitBytes int64) error {
	return a.t.resizeWorkspaceVolume(&a.by, id, limitBytes)
}

// TrashWorkspaceVolume puts a volume no workspace mounts into the trash, where
// it can be restored until purgeAt. Errors: wsrow.ErrVolumeMissing,
// ErrVolumeInUse, ErrState.
func (a *AuditedTenantWorkspaces) TrashWorkspaceVolume(id string, purgeAt time.Time) error {
	return a.t.trashWorkspaceVolume(&a.by, id, purgeAt)
}

// PurgeWorkspaceVolume deletes a volume no workspace mounts for good, in the
// trash or not; RemoveWorkspaceVolume drops the row once its files are gone.
func (a *AuditedTenantWorkspaces) PurgeWorkspaceVolume(id string) error {
	return a.t.purgeWorkspaceVolume(&a.by, id)
}

// RestoreWorkspaceVolume takes a volume out of the trash, under name when it is
// not "". Errors as above, and ErrNameTaken.
func (a *AuditedTenantWorkspaces) RestoreWorkspaceVolume(id, name string) error {
	return a.t.restoreWorkspaceVolume(&a.by, id, name)
}

// AddSSHKey registers k, parsed, for account k.UserID. Errors: ErrNotFound (no
// such account), sshkeys.ErrTaken.
func (a *AuditedTenantWorkspaces) AddSSHKey(k sshkeys.Key) (sshkeys.Key, error) {
	return a.t.addSSHKey(&a.by, k)
}

// RemoveSSHKey removes key id of account userID (sshkeys.ErrMissing).
func (a *AuditedTenantWorkspaces) RemoveSSHKey(userID, id uint) error {
	return a.t.removeSSHKey(&a.by, userID, id)
}
