package dto

import "time"

// WorkspaceGPURequest asks for cards: count of a model, wherever they are
// free; node_uuid narrows it to a node and gpu_indexes to cards of that node.
type WorkspaceGPURequest struct {
	Vendor     string `json:"vendor,omitempty"`
	Model      string `json:"model,omitempty"`
	Count      int    `json:"count"`
	NodeUUID   string `json:"node_uuid,omitempty"`
	GPUIndexes []int  `json:"gpu_indexes,omitempty"`
}

// WorkspaceVolumeRequest names an existing data volume (id) or a new one.
type WorkspaceVolumeRequest struct {
	ID         string `json:"id,omitempty"`
	Name       string `json:"name,omitempty"`
	StorageID  uint   `json:"storage_id,omitempty"`
	LimitBytes *int64 `json:"limit_bytes,omitempty"`
}

// WorkspaceMountRequest mounts a platform model or a shared directory
// read-only at its usual place, /models/<name> or /shared/<name>.
type WorkspaceMountRequest struct {
	Kind string `json:"kind"` // model | shared
	ID   uint   `json:"id"`
}

// WorkspaceMount is a mounted model or shared directory and its place.
type WorkspaceMount struct {
	Kind   string `json:"kind"`
	ID     uint   `json:"id"`
	Target string `json:"target"`
}

// WorkspacePortRequest declares a port the container listens on.
type WorkspacePortRequest struct {
	Port       int    `json:"port"`
	Name       string `json:"name,omitempty"`
	Protocol   string `json:"protocol,omitempty"`   // http (default) | tcp
	Visibility string `json:"visibility,omitempty"` // public (default) | private
}

// WorkspaceCreateRequest creates a workspace and starts it. Wait queues it
// when no node has the cards now.
type WorkspaceCreateRequest struct {
	Name       string                  `json:"name"`
	Image      string                  `json:"image"`
	Template   string                  `json:"template,omitempty"`
	Entrypoint []string                `json:"entrypoint,omitempty"`
	Command    []string                `json:"command,omitempty"`
	Env        map[string]string       `json:"env,omitempty"`
	GPU        WorkspaceGPURequest     `json:"gpu"`
	Volume     *WorkspaceVolumeRequest `json:"volume,omitempty"`
	Mounts     []WorkspaceMountRequest `json:"mounts,omitempty"`
	Ports      []WorkspacePortRequest  `json:"ports,omitempty"`
	SSHUser    string                  `json:"ssh_user,omitempty"`
	// WebPassword is the login of the template's web interface, 8 to 128
	// bytes; it is stored hashed and never answered.
	WebPassword string `json:"web_password,omitempty"`
	Wait        bool   `json:"wait,omitempty"`
}

// WorkspaceStartRequest starts a stopped workspace, with the cards it had
// asked for unless gpu says otherwise.
type WorkspaceStartRequest struct {
	GPU  *WorkspaceGPURequest `json:"gpu,omitempty"`
	Wait bool                 `json:"wait,omitempty"`
}

// WorkspaceGPU is what a workspace asked for and the cards it holds.
type WorkspaceGPU struct {
	Vendor  string `json:"vendor"`
	Model   string `json:"model"`
	Count   int    `json:"count"`
	Indexes []int  `json:"indexes"` // held now; empty when it is stopped
}

// WorkspacePort is a declared port and how to reach it.
type WorkspacePort struct {
	Port       int    `json:"port"`
	Name       string `json:"name"`
	Protocol   string `json:"protocol"`
	Visibility string `json:"visibility"`
	// URL (http) or Address (tcp) is empty while the site has no entry for
	// it; Unavailable then says why, as a code.
	URL         string `json:"url"`
	Address     string `json:"address"`
	Unavailable string `json:"unavailable,omitempty"`
}

// WorkspacePortOpen is how a browser opens an HTTP port. With a Ticket it posts
// that, once and within a minute, as the form field "ticket" to URL; without
// one it goes to URL.
type WorkspacePortOpen struct {
	URL    string `json:"url"`
	Ticket string `json:"ticket,omitempty"`
}

// WorkspaceVolume is a data volume.
type WorkspaceVolume struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	OwnerID     uint       `json:"owner_id"`
	Owner       string     `json:"owner"`
	StorageID   uint       `json:"storage_id"`
	Storage     string     `json:"storage"`
	Shared      bool       `json:"shared"` // usable from every node of the storage
	NodeUUID    string     `json:"node_uuid"`
	Node        string     `json:"node"`
	LimitBytes  int64      `json:"limit_bytes"`
	UsedBytes   *int64     `json:"used_bytes"`
	MeasuredAt  *time.Time `json:"measured_at"`
	Enforced    bool       `json:"enforced"`
	WorkspaceID string     `json:"workspace_id"`
	// State is active, trashing or trashed (in the trash until PurgeAt),
	// restoring or deleting; Actions is what the caller can do with it now:
	// resize, delete, restore, purge (delete for good).
	State     string     `json:"state"`
	PurgeAt   *time.Time `json:"purge_at"`
	Actions   []string   `json:"actions"`
	CreatedAt time.Time  `json:"created_at"`
}

// WorkspaceSnapshot is the last save as image.
type WorkspaceSnapshot struct {
	Name      string `json:"name"`
	State     string `json:"state"`
	Code      string `json:"code,omitempty"`
	Message   string `json:"message,omitempty"`
	SizeBytes int64  `json:"size_bytes"`
}

// Workspace is a compute container. Actions are what the caller may do now.
type Workspace struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	OwnerID  uint   `json:"owner_id"`
	Owner    string `json:"owner"`
	State    string `json:"state"`
	Code     string `json:"code,omitempty"`
	Message  string `json:"message,omitempty"`
	NodeUUID string `json:"node_uuid"`
	Node     string `json:"node"`
	Image    string `json:"image"`
	Template string `json:"template"`

	GPU         WorkspaceGPU `json:"gpu"`
	CPUMillis   int64        `json:"cpu_millis"`
	MemoryBytes int64        `json:"memory_bytes"`

	Volume   *WorkspaceVolume   `json:"volume"`
	Mounts   []WorkspaceMount   `json:"mounts"`
	Ports    []WorkspacePort    `json:"ports"`
	Snapshot *WorkspaceSnapshot `json:"snapshot"`

	// SSHCommand and SSHConfig are empty while the site has no SSH gateway.
	SSHCommand string `json:"ssh_command"`
	SSHConfig  string `json:"ssh_config"`

	SystemDiskBytes *int64 `json:"system_disk_bytes"`
	Unisolated      bool   `json:"unisolated"`

	QueueAhead   *int       `json:"queue_ahead"` // while it waits for cards
	WaitDeadline *time.Time `json:"wait_deadline"`
	IdleSince    *time.Time `json:"idle_since"`
	IdleStopAt   *time.Time `json:"idle_stop_at"`
	// IdleStopSoon: the idle stop is near enough that its owner is warned.
	IdleStopSoon bool `json:"idle_stop_soon"`

	Actions   []string   `json:"actions"`
	CreatedAt time.Time  `json:"created_at"`
	StartedAt *time.Time `json:"started_at"`
	StoppedAt *time.Time `json:"stopped_at"`
}

// WorkspacePage is a page of workspaces.
type WorkspacePage struct {
	Items    []Workspace `json:"items"`
	Page     int         `json:"page"`
	PageSize int         `json:"page_size"`
	Total    int64       `json:"total"`
}

// WorkspaceImageRequest saves a workspace as an image.
type WorkspaceImageRequest struct {
	Name string `json:"name"`
}

// WorkspaceKeepRequest puts the idle stop off.
type WorkspaceKeepRequest struct {
	Hours int `json:"hours"`
}

// WorkspacePortVisibilityRequest opens a port to everyone or its owner only.
type WorkspacePortVisibilityRequest struct {
	Visibility string `json:"visibility"` // public | private
}

// WorkspaceVolumeRestoreRequest takes a data volume out of the trash, under
// Name when it is given.
type WorkspaceVolumeRestoreRequest struct {
	Name string `json:"name,omitempty"`
}

// WorkspaceVolumeResizeRequest changes a data volume's limit; 0 is none.
type WorkspaceVolumeResizeRequest struct {
	LimitBytes int64 `json:"limit_bytes"`
}

// Kinds of WorkspaceStartOption.
const (
	WorkspaceStartWait       = "wait"
	WorkspaceStartFewer      = "fewer"
	WorkspaceStartOtherModel = "other_model"
	WorkspaceStartCPUOnly    = "cpu_only"
)

// WorkspaceStartOption is a way to start a workspace whose cards are taken.
type WorkspaceStartOption struct {
	Kind  string `json:"kind"`
	Model string `json:"model,omitempty"` // fewer, other_model
	Count int    `json:"count,omitempty"` // fewer, other_model
	Ahead int    `json:"ahead,omitempty"` // wait
}

// WorkspaceOffer is a kind of card the caller can ask for.
type WorkspaceOffer struct {
	Vendor string `json:"vendor"`
	Model  string `json:"model"`
	// MemoryBytes is one card's memory.
	MemoryBytes int64 `json:"memory_bytes"`
	Total       int   `json:"total"`
	Free        int   `json:"free"`
	// MaxOnOneNode is the most a request can count; MaxFreeOnOneNode the
	// most it can count without waiting.
	MaxOnOneNode     int                  `json:"max_on_one_node"`
	MaxFreeOnOneNode int                  `json:"max_free_on_one_node"`
	Waiting          int                  `json:"waiting"`
	Nodes            []WorkspaceOfferNode `json:"nodes"`
}

// WorkspaceOfferNode is one node of an offer, for choosing cards by hand.
type WorkspaceOfferNode struct {
	UUID        string               `json:"uuid"`
	Name        string               `json:"name"`
	CPUMillis   int64                `json:"cpu_millis_per_gpu"`
	MemoryBytes int64                `json:"memory_bytes_per_gpu"`
	GPUs        []WorkspaceOfferCard `json:"gpus"`
}

// WorkspaceOfferCard is one card of an offered node.
type WorkspaceOfferCard struct {
	Index int  `json:"index"`
	Free  bool `json:"free"`
}

// WorkspaceSharedDirRequest offers a directory of a storage to all users.
type WorkspaceSharedDirRequest struct {
	Name      string `json:"name"` // mounted at /shared/<name>
	StorageID uint   `json:"storage_id"`
	Path      string `json:"path"` // relative to the storage's root
	ReadOnly  bool   `json:"read_only"`
}

// WorkspaceSharedDir is a directory users can mount.
type WorkspaceSharedDir struct {
	ID        uint   `json:"id"`
	Name      string `json:"name"`
	StorageID uint   `json:"storage_id"`
	Storage   string `json:"storage"`
	Path      string `json:"path"`
	ReadOnly  bool   `json:"read_only"`
}

// WorkspaceQuotaRequest is an account's own quota; 0 is no limit.
type WorkspaceQuotaRequest struct {
	MaxGPUs       int `json:"max_gpus"`
	MaxWorkspaces int `json:"max_workspaces"`
}

// WorkspaceQuota is what an account may use and uses. Own: it has a quota of
// its own rather than the site's.
type WorkspaceQuota struct {
	MaxGPUs       int  `json:"max_gpus"`
	MaxWorkspaces int  `json:"max_workspaces"`
	Own           bool `json:"own"`
	GPUs          int  `json:"gpus"`
	Workspaces    int  `json:"workspaces"`
}

// SSHKeyRequest registers a public key, a line of a .pub file.
type SSHKeyRequest struct {
	Name      string `json:"name,omitempty"` // the line's comment when empty
	PublicKey string `json:"public_key"`
}

// SSHKey is a key an account registered.
type SSHKey struct {
	ID          uint      `json:"id"`
	Name        string    `json:"name"`
	PublicKey   string    `json:"public_key"`
	Fingerprint string    `json:"fingerprint"`
	CreatedAt   time.Time `json:"created_at"`
}
