package messages

// Codes of compute container (workspace) and SSH key requests. What a node
// reports of a container has its codes in proto (ErrorWorkspace*).
const (
	// ErrorWorkspaceRequestInvalid: params field and reason (a
	// workspace.Reason* word).
	ErrorWorkspaceRequestInvalid = "WORKSPACE_REQUEST_INVALID"
	// ErrorWorkspaceNotFound: no such workspace, volume, key or shared
	// directory for the caller (params kind).
	ErrorWorkspaceNotFound = "WORKSPACE_NOT_FOUND"
	// ErrorWorkspaceNameTaken: the owner has one of that name (params name).
	ErrorWorkspaceNameTaken = "WORKSPACE_NAME_TAKEN"
	// ErrorWorkspaceState: its state does not allow the action (params state).
	ErrorWorkspaceState = "WORKSPACE_STATE_CONFLICT"
	// ErrorWorkspaceQuota: params kind (gpus, workspaces), used, want, limit.
	ErrorWorkspaceQuota = "WORKSPACE_QUOTA_EXCEEDED"
	// ErrorWorkspaceNoCards: no node has the cards now (params count, model,
	// ahead). The answer carries start_options.
	ErrorWorkspaceNoCards = "WORKSPACE_NO_FREE_CARDS"
	// ErrorWorkspaceNoNode: no node can ever take it as asked (params
	// reason: a workspace.Node* word, the commonest one).
	ErrorWorkspaceNoNode = "WORKSPACE_NO_NODE"
	// ErrorWorkspaceQueueFull: too many starts wait for cards already.
	ErrorWorkspaceQueueFull = "WORKSPACE_QUEUE_FULL"
	// ErrorWorkspaceVolumeInUse: another workspace mounts it (params name).
	ErrorWorkspaceVolumeInUse = "WORKSPACE_VOLUME_IN_USE"
	// ErrorWorkspacePublicPortsOff: the site allows no public ports.
	ErrorWorkspacePublicPortsOff = "WORKSPACE_PUBLIC_PORTS_OFF"
	// ErrorWorkspaceEntryOff: the site offers no way to reach a container's
	// ports from outside.
	ErrorWorkspaceEntryOff = "WORKSPACE_ENTRY_OFF"
	// ErrorWorkspaceEntryWaiting: the port waits for a free one of the
	// site's entry pool.
	ErrorWorkspaceEntryWaiting = "WORKSPACE_ENTRY_WAITING"
	// ErrorWorkspaceSharedDirInUse: compute containers mount the shared
	// directory.
	ErrorWorkspaceSharedDirInUse = "WORKSPACE_SHARED_DIR_IN_USE"
	// ErrorNodeDeleteHasWorkspaces: the node has compute containers or local
	// data volumes.
	ErrorNodeDeleteHasWorkspaces = "NODE_DELETE_HAS_WORKSPACES"
	// ErrorWorkspacePolicyInvalid: the site's policy holds a value out of its
	// bounds (params detail).
	ErrorWorkspacePolicyInvalid = "WORKSPACE_POLICY_INVALID"
	// ErrorSSHKeyInvalid: params reason (format, options, weak, type).
	ErrorSSHKeyInvalid = "SSH_KEY_INVALID"
	// ErrorSSHKeyTaken: the account has this key already.
	ErrorSSHKeyTaken = "SSH_KEY_TAKEN"
)
