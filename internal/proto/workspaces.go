package proto

import (
	"regexp"
	"strconv"
	"strings"
)

// Compute containers ("workspaces" in code, ADR 0173): long-lived containers
// a user creates, each on one node, holding whole cards while it runs. A
// workspace's container is created once and then only started and stopped:
// its writable layer is the user's files and survives a stop. The server
// hands each node every workspace placed on it, complete (Workspace).

// CapWorkspaces: the agent runs Workspace, reports WorkspaceStatus and serves
// StreamWorkspaceTunnel. Advertised only by an agent that runs as root with a
// runtime that can start a stopped container again, commit one and enforce
// CPU and memory limits. The server places workspaces only on such nodes.
const CapWorkspaces = "workspaces"

// TStatusWorkspace carries one WorkspaceStatus (agent -> server).
const TStatusWorkspace = "status.workspace"

// StreamWorkspaceTunnel (server opens, data lane): a byte stream to TCP port
// Port on the loopback inside the container of workspace Ref. The agent
// connects first and answers one line, a WorkspaceTunnelReply, before any byte.
const StreamWorkspaceTunnel = "workspace.tunnel"

// WorkspaceTunnelReply says whether the connection was made. Code is empty
// when it was, else ErrorWorkspaceNotRunning or ErrorWorkspacePortRefused.
type WorkspaceTunnelReply struct {
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

// WorkspaceContainerPrefix names every workspace container:
// WorkspaceContainerPrefix + ID. No other sweep's prefix matches it, and the
// agent never removes a workspace container no desired state names: its
// writable layer is the user's files.
const WorkspaceContainerPrefix = "gwws-"

// workspaceIDPattern is a workspace ID: "ws-" + 12 lowercase hex.
var workspaceIDPattern = regexp.MustCompile(`^ws-[0-9a-f]{12}$`)

// ValidWorkspaceID reports whether id is a well-formed workspace ID.
// Anything else is refused where an ID names a container, a file or a log
// stream; it never matches an instance UUID.
func ValidWorkspaceID(id string) bool { return workspaceIDPattern.MatchString(id) }

// Desired states of a workspace (Workspace.Desired).
const (
	WorkspaceDesiredRunning = "running"
	WorkspaceDesiredStopped = "stopped"
	// WorkspaceDesiredDeleted: remove the container (and the images the
	// agent made for its card bindings); report Removed once it is gone.
	WorkspaceDesiredDeleted = "deleted"
)

// Workspace states (WorkspaceStatus.State, and the ones the server
// sets: WorkspaceWaiting before the cards are claimed, WorkspaceDeleting
// while the node removes it).
const (
	WorkspaceWaiting      = "waiting"
	WorkspacePending      = "pending"
	WorkspacePulling      = "pulling"
	WorkspaceStarting     = "starting"
	WorkspaceRunning      = "running"
	WorkspaceStopping     = "stopping"
	WorkspaceStopped      = "stopped"
	WorkspaceFailed       = "failed"
	WorkspaceSnapshotting = "snapshotting"
	WorkspaceDeleting     = "deleting"
)

// WorkspaceStates are all of them.
func WorkspaceStates() []string {
	return []string{WorkspaceWaiting, WorkspacePending, WorkspacePulling, WorkspaceStarting, WorkspaceRunning,
		WorkspaceStopping, WorkspaceStopped, WorkspaceFailed, WorkspaceSnapshotting, WorkspaceDeleting}
}

// Workspace is one workspace a node holds, complete.
//
// Generation names the container: the agent creates the container of a
// generation once (an existing one of that generation is adopted, never
// recreated) and a body of a higher generation is a recreate: the old
// container and its writable layer go and a new one is created. Binding
// names the cards the container was
// created with: a body whose Binding differs from the container's while
// the container is stopped is a rebind: the agent commits the stopped
// container's writable layer to a node-local image
// (WorkspaceBindingImage), creates the container again from that image
// with the new cards, and removes the old one, so the files survive and
// the devices change. A container is never created for a workspace whose
// container went missing after it was created (ErrorWorkspaceContainerLost).
type Workspace struct {
	// ID is the workspace's ID (ValidWorkspaceID); it names the
	// container (WorkspaceContainerPrefix).
	ID string `json:"id"`
	// Name is the workspace's name: the container's hostname and logs only.
	Name string `json:"name"`
	// Desired is WorkspaceDesired*.
	Desired    string `json:"desired"`
	Generation int64  `json:"generation"`
	Binding    int64  `json:"binding"`
	// Created: the server has seen this generation's container exist. An
	// agent that finds no container for a created generation reports
	// ErrorWorkspaceContainerLost and never creates one.
	Created bool `json:"created,omitempty"`
	// Start counts the starts the server asked for (0: an older server). A
	// body whose Start differs from the one the agent last held is a new
	// start even when nothing else changed (a stop and a start the bus
	// merged into one body): the agent lets go of a failure it held to and,
	// when the container still runs, restarts it. The agent reports the
	// Start it acted on, so the server can tell a report of an earlier start.
	Start int64 `json:"start,omitempty"`

	Image               string               `json:"image"`
	ImagePullCandidates []ImagePullCandidate `json:"image_pull_candidates,omitempty"`
	// Entrypoint and Command override the image's; empty keeps them.
	Entrypoint []string          `json:"entrypoint,omitempty"`
	Command    []string          `json:"command,omitempty"`
	Env        map[string]string `json:"env,omitempty"`
	// Mounts are directories of storages: the data volume and shared
	// directories. Models are platform models, always read-only.
	Mounts []WorkspaceMount      `json:"mounts,omitempty"`
	Models []WorkspaceModelMount `json:"models,omitempty"`
	// GPUIndexes are the cards the workspace holds while it runs, granted
	// through the node's device injection; GPUIdents their hardware
	// identities in the same order, when known. Empty: no card.
	GPUIndexes []int    `json:"gpu_indexes,omitempty"`
	GPUIdents  []string `json:"gpu_idents,omitempty"`
	// CPUMillis, MemoryBytes and PidsLimit are the container's hard limits;
	// ShmBytes (/dev/shm) counts against MemoryBytes. A workspace always has
	// them: a body without one is refused.
	CPUMillis   int64 `json:"cpu_millis"`
	MemoryBytes int64 `json:"memory_bytes"`
	PidsLimit   int64 `json:"pids_limit"`
	ShmBytes    int64 `json:"shm_bytes"`
	// Access is what lets the user in. The agent writes it to a directory it
	// mounts read-only at WorkspaceAccessDir and rewrites it in place: a
	// change needs no restart, and a committed image does not contain it.
	Access WorkspaceAccess `json:"access"`

	// Snapshot asks for the container to be committed to an image; nil
	// for none. The agent commits once per Snapshot.Seq and reports the
	// outcome with that Seq; a body still carrying a Seq the agent already
	// reported is not committed again.
	Snapshot *WorkspaceSnapshot `json:"snapshot,omitempty"`
}

// WorkspaceMount is a directory below a storage's root, bound at Target.
type WorkspaceMount struct {
	StorageID uint   `json:"storage_id"`
	Rel       string `json:"rel"`
	Target    string `json:"target"`
	ReadOnly  bool   `json:"read_only,omitempty"`
	// Volume marks the workspace's data volume: the agent creates the
	// directory when missing, measures its size, and applies LimitBytes
	// (0: none) as a project quota where the filesystem has them.
	Volume     bool  `json:"volume,omitempty"`
	LimitBytes int64 `json:"limit_bytes,omitempty"`
}

// WorkspaceModelMount is a platform model's directory on the node.
type WorkspaceModelMount struct {
	Name     string `json:"name"`
	HostPath string `json:"host_path"`
	Target   string `json:"target"`
}

// WorkspaceAccessDir is where a container finds its WorkspaceAccess, one file
// each: authorized_keys (one key a line), web_password_hash.
const WorkspaceAccessDir = "/etc/gpuworks/access"

// WorkspaceAccess is what lets the user in.
type WorkspaceAccess struct {
	AuthorizedKeys []string `json:"authorized_keys,omitempty"`
	// WebPasswordHash is the web interface's login password as
	// "sha256:<hex salt>:<hex sha256(password+salt)>", empty for none.
	WebPasswordHash string `json:"web_password_hash,omitempty"`
}

// WorkspaceNetwork is the network of a node's workspaces
// (DesiredState.WorkspaceNetwork): what they may not reach, and the server's
// own TCP ports when it runs on this node.
type WorkspaceNetwork struct {
	// Pool is the IPv4 prefix the node takes the workspaces' own subnet from
	// when it creates their network.
	Pool      string   `json:"pool,omitempty"`
	Deny      []string `json:"deny,omitempty"`
	NodePorts []int    `json:"node_ports,omitempty"`
}

// WorkspaceSnapshot is one snapshot the server asks for.
type WorkspaceSnapshot struct {
	Seq int64 `json:"seq"`
	// Ref is the image reference to commit to (WorkspaceSnapshotRef).
	Ref string `json:"ref"`
	// MaxBytes caps the resulting image's size: the agent refuses before
	// committing when the container's writable layer plus its image
	// already exceed it, and removes the image after committing when it
	// is larger (ErrorWorkspaceSnapshotTooLarge).
	MaxBytes int64 `json:"max_bytes"`
}

// workspaceImageRegistry is the registry of the images made of workspaces. No
// such registry exists: they are never pushed or pulled.
const workspaceImageRegistry = "gpuworks.local"

// IsWorkspaceImage reports whether ref names an image made of a workspace. It
// holds what a user kept in there, so only the workspaces code runs one, after
// the server checked whose it is.
func IsWorkspaceImage(ref string) bool {
	registry, _, found := strings.Cut(strings.TrimSpace(ref), "/")
	return found && strings.EqualFold(registry, workspaceImageRegistry)
}

// WorkspaceSnapshotRepository is the local repository every snapshot image
// is committed to: WorkspaceSnapshotRepository + ":" + <workspace ID> +
// "-" + <seq>, never pushed anywhere (WorkspaceSnapshotRef).
const WorkspaceSnapshotRepository = workspaceImageRegistry + "/workspace-snapshot"

// WorkspaceBindingRepository holds the images a rebind commits a stopped
// container's writable layer to: WorkspaceBindingRepository + ":" +
// <workspace ID> + "-b" + <binding>. The agent removes the previous one
// when it rebinds again and every one of a workspace when it is deleted.
const WorkspaceBindingRepository = workspaceImageRegistry + "/workspace-binding"

// WorkspaceStatus is one workspace's observed state.
type WorkspaceStatus struct {
	ID    string `json:"id"`
	State string `json:"state"`
	// Generation and Binding are the container's (0 while none exists).
	Generation int64 `json:"generation,omitempty"`
	Binding    int64 `json:"binding,omitempty"`
	// Start is the body's Start the agent acted on (Workspace.Start).
	Start int64 `json:"start,omitempty"`
	// Container: the agent saw the container of Generation on the node
	// when it reported (the server then knows the generation was created:
	// Workspace.Created). A stopped workspace whose container was never
	// made, or was just discarded by a recreate, reports without it.
	Container bool `json:"container,omitempty"`
	// Code is a stable failure code when State is failed
	// (ErrorWorkspace*); Message the English detail, a fallback.
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
	// Pull progress while State is pulling.
	Progress   float64 `json:"progress,omitempty"`
	BytesDone  int64   `json:"bytes_done,omitempty"`
	BytesTotal int64   `json:"bytes_total,omitempty"`
	// Removed: the container is gone after Desired deleted.
	Removed bool `json:"removed,omitempty"`
	// Snapshot is the outcome of the last snapshot the agent took (or is
	// taking), nil for none.
	Snapshot *WorkspaceSnapshotStatus `json:"snapshot,omitempty"`
	// CPU and memory of the running container, when the runtime reports
	// them (nil otherwise).
	CPUPercent  *float64 `json:"cpu_percent,omitempty"`
	MemoryBytes *int64   `json:"memory_bytes,omitempty"`
	// SystemDiskBytes is the writable layer's size, VolumeBytes the data
	// volume's, measured now and then (nil otherwise); VolumeQuota says the
	// filesystem enforces the volume's limit.
	SystemDiskBytes *int64 `json:"system_disk_bytes,omitempty"`
	VolumeBytes     *int64 `json:"volume_bytes,omitempty"`
	VolumeQuota     bool   `json:"volume_quota,omitempty"`
	// Unisolated is why the container's network rules are not in force on
	// this node (ErrorWorkspaceUnisolated's English detail), "" when they are.
	Unisolated string `json:"unisolated,omitempty"`
}

// Snapshot outcomes (WorkspaceSnapshotStatus.State).
const (
	WorkspaceSnapshotRunning   = "running"
	WorkspaceSnapshotSucceeded = "succeeded"
	WorkspaceSnapshotFailed    = "failed"
)

// WorkspaceSnapshotStatus is a snapshot's outcome on the node.
type WorkspaceSnapshotStatus struct {
	Seq   int64  `json:"seq"`
	State string `json:"state"`
	Ref   string `json:"ref,omitempty"`
	// ImageID is the committed image's ID, SizeBytes its size.
	ImageID   string `json:"image_id,omitempty"`
	SizeBytes int64  `json:"size_bytes,omitempty"`
	Code      string `json:"code,omitempty"`
	Message   string `json:"message,omitempty"`
}

// Workspace failure codes (WorkspaceStatus.Code, the snapshot's Code,
// and the ones the server sets).
const (
	// ErrorWorkspaceContainerLost: the container of a workspace that was
	// created is gone; the platform never creates it again (the user's
	// files were in it). Delete the workspace, or recreate it.
	ErrorWorkspaceContainerLost = "WORKSPACE_CONTAINER_LOST"
	// ErrorWorkspaceStart: the container could not be created or started.
	ErrorWorkspaceStart = "WORKSPACE_START_FAILED"
	// ErrorWorkspaceDevices: the cards could not be granted.
	ErrorWorkspaceDevices = "WORKSPACE_DEVICES_FAILED"
	// ErrorWorkspaceExited: the container exited by itself while it was
	// to run (the message names its exit code); its files are kept, start
	// it again.
	ErrorWorkspaceExited = "WORKSPACE_EXITED"
	// ErrorWorkspaceRebind: committing the stopped container to change its
	// cards failed; the container is kept as it was.
	ErrorWorkspaceRebind = "WORKSPACE_REBIND_FAILED"
	// ErrorWorkspaceRuntimeUnsupported: the node's runtime cannot run
	// workspaces.
	ErrorWorkspaceRuntimeUnsupported = "WORKSPACE_RUNTIME_UNSUPPORTED"
	// ErrorWorkspaceImagePull: the image could not be pulled.
	ErrorWorkspaceImagePull = "WORKSPACE_IMAGE_PULL_FAILED"
	// ErrorWorkspaceMount: a directory could not be mounted.
	ErrorWorkspaceMount = "WORKSPACE_MOUNT_FAILED"
	// ErrorWorkspaceNetwork: the workspaces' network could not be made.
	ErrorWorkspaceNetwork = "WORKSPACE_NETWORK_FAILED"
	// ErrorWorkspaceOOM: the container was killed at its memory limit.
	ErrorWorkspaceOOM = "WORKSPACE_OOM_KILLED"
	// ErrorWorkspaceUnisolated: the node could not put the containers'
	// network rules in force (a warning, never a failure).
	ErrorWorkspaceUnisolated = "WORKSPACE_UNISOLATED"
	// ErrorWorkspaceNotRunning, ErrorWorkspacePortRefused: a tunnel was not
	// opened: the container does not run, or nothing listens on the port.
	ErrorWorkspaceNotRunning  = "WORKSPACE_NOT_RUNNING"
	ErrorWorkspacePortRefused = "WORKSPACE_PORT_REFUSED"
	// ErrorWorkspaceSnapshotUnsupported: the node's runtime cannot commit
	// a container to an image.
	ErrorWorkspaceSnapshotUnsupported = "WORKSPACE_SNAPSHOT_UNSUPPORTED"
	// ErrorWorkspaceSnapshotTooLarge: the snapshot would exceed (or
	// exceeded) {max_bytes}; {size_bytes} is the size found.
	ErrorWorkspaceSnapshotTooLarge = "WORKSPACE_SNAPSHOT_TOO_LARGE"
	// ErrorWorkspaceSnapshotFailed: the commit failed.
	ErrorWorkspaceSnapshotFailed = "WORKSPACE_SNAPSHOT_FAILED"
	// ErrorWorkspaceModelUnavailable: a platform model the workspace
	// mounts is not readable on its node (not there, not ready, or its
	// directory gone): the start fails instead of binding a missing path.
	ErrorWorkspaceModelUnavailable = "WORKSPACE_MODEL_UNAVAILABLE"
	// ErrorWorkspaceNodeLost: the node was deleted with the workspace on
	// it (a forced node delete).
	ErrorWorkspaceNodeLost = "WORKSPACE_NODE_LOST"
	// ErrorWorkspaceWaitTimeout: a start waited {seconds} for its cards
	// and they did not come free; the workspace is stopped again (a stop
	// reason).
	ErrorWorkspaceWaitTimeout = "WORKSPACE_WAIT_TIMEOUT"
	// ErrorWorkspaceIdle: the platform stopped it after it was idle for as
	// long as the site allows (a stop reason: the state is stopped).
	ErrorWorkspaceIdle = "WORKSPACE_IDLE_STOPPED"
)

// WorkspaceSnapshotRef is the image reference snapshot seq of workspace id
// is committed to.
func WorkspaceSnapshotRef(id string, seq int64) string {
	return WorkspaceSnapshotRepository + ":" + id + "-" + strconv.FormatInt(seq, 10)
}

// WorkspaceBindingImage is the image a rebind of workspace id to binding
// commits the stopped container to.
func WorkspaceBindingImage(id string, binding int64) string {
	return WorkspaceBindingRepository + ":" + id + "-b" + strconv.FormatInt(binding, 10)
}
