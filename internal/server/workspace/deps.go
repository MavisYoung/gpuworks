package workspace

import (
	"context"
	"encoding/json"
	"net"
	"time"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/sshkeys"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// What the service needs from the rest of the server, each as narrow as its
// use. The composition root (app) provides them.

// TenantStore is one tenant's rows (*store.TenantStore), for reads and for what
// the platform does by itself: its writes append no audit event.
type TenantStore interface {
	Workspace(id string) (wsrow.Workspace, error)
	Workspaces(f wsrow.Filter) ([]wsrow.Workspace, int64, error)
	ClaimWaitingWorkspace(id string, claim wsrow.Claim) (wsrow.Workspace, error)
	StopWorkspace(id, code, message string) (wsrow.Workspace, error)

	WorkspaceQuota(userID uint) (wsrow.Quota, bool, error)
	WorkspaceUsage(userID uint) (cards, workspaces int, err error)

	WorkspaceVolume(id string) (wsrow.Volume, error)
	WorkspaceVolumes(userID uint) ([]wsrow.Volume, error)
	WorkspaceVolumesByID(ids []string) ([]wsrow.Volume, error)
	RecordWorkspaceVolumeUsage(id string, usedBytes int64, enforced bool, at time.Time) error
	// SettleWorkspaceVolume notes that the files are where state wanted them;
	// a volume that is in another state by now is left alone.
	SettleWorkspaceVolume(id string, state wsrow.VolumeState) error
	RemoveWorkspaceVolume(id string) error

	SSHKeys(userID uint) ([]sshkeys.Key, error)

	// SavedImages are the images saved from the tenant's workspaces.
	SavedImages() ([]wsrow.SavedImage, error)
}

// TenantWrites are a request's writes of one tenant's rows, each recorded in
// its own transaction as the request's audit event (ADR 0104).
type TenantWrites interface {
	CreateWorkspace(w wsrow.Workspace, newVolume *wsrow.Volume, claim wsrow.Claim) (wsrow.Workspace, error)
	StartWorkspace(id string, claim wsrow.Claim) (wsrow.Workspace, error)
	RestartWorkspace(id string) (wsrow.Workspace, error)
	StopWorkspace(id, code, message string) (wsrow.Workspace, error)
	DeleteWorkspace(id string) (gone bool, err error)
	RequestWorkspaceSnapshot(id, name string) (wsrow.Workspace, error)
	KeepWorkspaceUntil(id string, until *time.Time) (wsrow.Workspace, error)

	AddWorkspacePort(id string, p wsrow.Port) (wsrow.Workspace, error)
	RemoveWorkspacePort(id string, port int) (wsrow.Workspace, error)
	SetWorkspacePortVisibility(id string, port int, visibility string) (wsrow.Workspace, error)

	SetWorkspaceQuota(userID uint, quota *wsrow.Quota) error

	CreateWorkspaceVolume(v wsrow.Volume) (wsrow.Volume, error)
	ResizeWorkspaceVolume(id string, limitBytes int64) error
	// TrashWorkspaceVolume puts a volume into the trash until purgeAt,
	// PurgeWorkspaceVolume deletes one for good, RestoreWorkspaceVolume takes
	// one out of the trash, under name when not "".
	TrashWorkspaceVolume(id string, purgeAt time.Time) error
	PurgeWorkspaceVolume(id string) error
	RestoreWorkspaceVolume(id, name string) error

	AddSSHKey(k sshkeys.Key) (sshkeys.Key, error)
	RemoveSSHKey(userID, id uint) error
}

// SiteWrites are a request's writes of the site's own settings, recorded
// likewise.
type SiteWrites interface {
	SetWorkspacePolicy(p wsrow.Policy) error
	SaveWorkspaceSharedDir(d wsrow.SharedDir) (wsrow.SharedDir, error)
	DeleteWorkspaceSharedDir(id uint) error
}

// Store is the platform's rows and its views across tenants (*store.Store).
type Store interface {
	Fleet
	Names
	GetWorkspaceAcrossTenants(id string) (wsrow.Workspace, error)
	ListWorkspacesAcrossTenants(f wsrow.Filter) ([]wsrow.Workspace, int64, error)
	WaitingWorkspacesAcrossTenants() ([]wsrow.Workspace, error)
	// ClaimableWorkspacesAcrossTenants are those of the waiting workspaces
	// claims is keyed by whose claim would do something now.
	ClaimableWorkspacesAcrossTenants(claims map[string]wsrow.Claim) (map[string]bool, error)
	RunningWorkspacesAcrossTenants() ([]wsrow.Workspace, error)
	NodeWorkspacesAcrossTenants(nodeID uint) (wsrow.NodeSet, error)
	ApplyWorkspaceReportAcrossTenants(r wsrow.Report) error
	// AdministratorSSHKeysAcrossTenants are the keys of the enabled
	// administrators: the site's under tenant 0, a tenant's under its ID.
	AdministratorSSHKeysAcrossTenants() (map[uint][]sshkeys.Key, error)
	// SetWorkspacesIdleAcrossTenants stores since when each workspace is
	// idle (nil: in use) in one transaction.
	SetWorkspacesIdleAcrossTenants(since map[string]*time.Time) error
	// AssignWorkspaceEntryPortsAcrossTenants gives the HTTP ports of running
	// workspaces that have none one of pool.
	AssignWorkspaceEntryPortsAcrossTenants(pool wsrow.PortRange) error
	GetWorkspaceVolumeAcrossTenants(id string) (wsrow.Volume, error)
	ListWorkspaceVolumesAcrossTenants() ([]wsrow.Volume, error)
	// PurgeDueWorkspaceVolumesAcrossTenants marks what is in the trash past
	// its time as deleting.
	PurgeDueWorkspaceVolumesAcrossTenants(now time.Time) error
	// UnsettledWorkspaceVolumesAcrossTenants are the volumes whose files are
	// to be moved or erased.
	UnsettledWorkspaceVolumesAcrossTenants() ([]wsrow.Volume, error)

	WorkspacePolicy() wsrow.Policy
	WorkspaceSharedDirs() ([]wsrow.SharedDir, error)
}

// Fleet is the site's nodes and what is on them, by node ID.
type Fleet interface {
	// WorkspaceNodes reads the whole fleet. A card is free by the rule a
	// claim applies; the service keeps the answer for a moment.
	WorkspaceNodes(ctx context.Context) ([]wsrow.Node, error)
	// NodesWithImage are the nodes that hold ref already.
	NodesWithImage(ref string) (map[uint]bool, error)
	// StorageReadyNodes are the nodes where a storage is ready.
	StorageReadyNodes(storageID uint) (map[uint]bool, error)
	// ModelPathsByNode is where each node has a model ready to read.
	ModelPathsByNode(modelID uint) (map[uint]string, error)
}

// Names names what the rows refer to by ID; an unknown ID has no entry.
type Names interface {
	UserNamesAcrossTenants(ids []uint) (map[uint]string, error)
	WorkspaceNodeNames(ids []uint) (map[uint]wsrow.NodeName, error)
	StorageNames(ids []uint) (map[uint]wsrow.StorageName, error)
	ModelNames(ids []uint) (map[uint]string, error)
}

// Nodes reaches the connected agents (the hub).
type Nodes interface {
	// HasCap: the node is connected and its agent has the capability.
	HasCap(nodeUUID, capability string) bool
	PushToNode(nodeUUID string, update proto.StateUpdate) error
	CallNode(ctx context.Context, nodeUUID, method string, params any) (json.RawMessage, error)
	// OpenWorkspaceTunnel connects to a TCP port inside a container, as seen
	// from inside it.
	OpenWorkspaceTunnel(ctx context.Context, nodeUUID, id string, port int) (net.Conn, error)
	// ImagePullPlan is where a node pulls an image from, in order.
	ImagePullPlan(nodeID uint, image string) ([]proto.ImagePullCandidate, error)
}

// Metrics measures cards.
type Metrics interface {
	// GPUPercent is the newest utilization since a time of every card of the
	// fleet, by node UUID and card number; a card without a sample has no
	// entry. One question for all nodes: it may go to every member of a
	// cluster.
	GPUPercent(ctx context.Context, since time.Time) (map[string]map[int]float64, error)
}
