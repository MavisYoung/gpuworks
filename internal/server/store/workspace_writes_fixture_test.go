package store

import (
	"time"

	"gpuworks.ai/gpuworks/internal/server/sshkeys"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// testTenant is a tenant's rows with a request's writes beside the reads and
// the platform's own writes, as the service holds them.
type testTenant struct{ *TenantStore }

func (f wsFixture) tenant(id TenantID) testTenant { return testTenant{f.s.InTenant(id)} }

func (f wsFixture) site() *AuditedWorkspaces {
	return f.s.AuditedWorkspaces(SystemAudit(AuditSourceSeed, "workspace.test"))
}

func (t testTenant) writes() *AuditedTenantWorkspaces {
	return t.s.AuditedWorkspaces(SystemAudit(AuditSourceSeed, "workspace.test")).InTenant(t.id)
}

func (t testTenant) CreateWorkspace(w wsrow.Workspace, newVolume *wsrow.Volume, claim wsrow.Claim) (wsrow.Workspace, error) {
	return t.writes().CreateWorkspace(w, newVolume, claim)
}

func (t testTenant) StartWorkspace(id string, claim wsrow.Claim) (wsrow.Workspace, error) {
	return t.writes().StartWorkspace(id, claim)
}

func (t testTenant) RestartWorkspace(id string) (wsrow.Workspace, error) {
	return t.writes().RestartWorkspace(id)
}

func (t testTenant) DeleteWorkspace(id string) (bool, error) {
	return t.writes().DeleteWorkspace(id)
}

func (t testTenant) RequestWorkspaceSnapshot(id, name string) (wsrow.Workspace, error) {
	return t.writes().RequestWorkspaceSnapshot(id, name)
}

func (t testTenant) KeepWorkspaceUntil(id string, until *time.Time) (wsrow.Workspace, error) {
	return t.writes().KeepWorkspaceUntil(id, until)
}

func (t testTenant) AddWorkspacePort(id string, p wsrow.Port) (wsrow.Workspace, error) {
	return t.writes().AddWorkspacePort(id, p)
}

func (t testTenant) RemoveWorkspacePort(id string, port int) (wsrow.Workspace, error) {
	return t.writes().RemoveWorkspacePort(id, port)
}

func (t testTenant) SetWorkspacePortVisibility(id string, port int, visibility string) (wsrow.Workspace, error) {
	return t.writes().SetWorkspacePortVisibility(id, port, visibility)
}

func (t testTenant) SetWorkspaceQuota(userID uint, quota *wsrow.Quota) error {
	return t.writes().SetWorkspaceQuota(userID, quota)
}

func (t testTenant) CreateWorkspaceVolume(v wsrow.Volume) (wsrow.Volume, error) {
	return t.writes().CreateWorkspaceVolume(v)
}

func (t testTenant) ResizeWorkspaceVolume(id string, limitBytes int64) error {
	return t.writes().ResizeWorkspaceVolume(id, limitBytes)
}

func (t testTenant) TrashWorkspaceVolume(id string, purgeAt time.Time) error {
	return t.writes().TrashWorkspaceVolume(id, purgeAt)
}

func (t testTenant) PurgeWorkspaceVolume(id string) error {
	return t.writes().PurgeWorkspaceVolume(id)
}

func (t testTenant) RestoreWorkspaceVolume(id, name string) error {
	return t.writes().RestoreWorkspaceVolume(id, name)
}

func (t testTenant) AddSSHKey(k sshkeys.Key) (sshkeys.Key, error) {
	return t.writes().AddSSHKey(k)
}

func (t testTenant) RemoveSSHKey(userID, id uint) error {
	return t.writes().RemoveSSHKey(userID, id)
}
