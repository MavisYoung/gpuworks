package workspace

import (
	"cmp"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/auth"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// Caller is who asks, and the writes of the request. What a request changes
// goes through them alone, so none is left out of the audit.
type Caller struct {
	TenantID uint
	UserID   uint
	// TenantAdmin administers the caller's tenant, PlatformAdmin the site.
	TenantAdmin   bool
	PlatformAdmin bool

	Writes func(tenantID uint) TenantWrites
	Site   SiteWrites
}

// CallerOf is the account claims name, with no writes: enough to see and to
// connect. Every way in asks here what a role may do.
func CallerOf(claims auth.Claims) Caller {
	return Caller{TenantID: cmp.Or(claims.TenantID, auth.DefaultTenantID), UserID: claims.UserID,
		TenantAdmin: claims.May(auth.ActionWorkspacesManageAll), PlatformAdmin: claims.May(auth.ActionWorkspacesConfigure)}
}

func (c Caller) administers(tenantID uint) bool {
	return c.PlatformAdmin || (c.TenantAdmin && c.TenantID == tenantID)
}

// Action is something a caller does to a workspace. The console shows a
// button exactly when Actions offers it.
type Action string

// The actions.
const (
	ActionStart    Action = "start"
	ActionStop     Action = "stop"
	ActionRestart  Action = "restart"
	ActionDelete   Action = "delete"
	ActionSave     Action = "save_image"
	ActionPorts    Action = "edit_ports"
	ActionKeep     Action = "keep"
	ActionConnect  Action = "connect"
	ActionLogs     Action = "logs"
	ActionOpenPort Action = "open_port"
)

// allowed are the actions ws's state allows. The store checks again in the
// transaction that changes it.
func allowed(ws wsrow.Workspace) []Action {
	if ws.Desired == proto.WorkspaceDesiredDeleted {
		return nil
	}
	saving := ws.Snapshot.State == proto.WorkspaceSnapshotRunning
	lost := ws.Code == proto.ErrorWorkspaceContainerLost || ws.Code == proto.ErrorWorkspaceNodeLost
	out := []Action{ActionDelete, ActionPorts}
	if ws.Created && !lost {
		out = append(out, ActionLogs)
	}
	switch ws.State {
	case proto.WorkspaceStopped, proto.WorkspaceFailed:
		if !lost && !saving {
			out = append(out, ActionStart)
		}
	case proto.WorkspaceWaiting, proto.WorkspacePending, proto.WorkspacePulling, proto.WorkspaceStarting, proto.WorkspaceSnapshotting:
		out = append(out, ActionStop)
	case proto.WorkspaceRunning:
		out = append(out, ActionStop, ActionConnect, ActionOpenPort)
		if !saving {
			out = append(out, ActionRestart)
		}
		if ws.IdleSince != nil {
			out = append(out, ActionKeep)
		}
	}
	if ws.Created && !lost && !saving && (ws.State == proto.WorkspaceRunning || ws.State == proto.WorkspaceStopped) {
		out = append(out, ActionSave)
	}
	return out
}

// owns reports whether ws is c's own.
func (c Caller) owns(ws wsrow.Workspace) bool {
	return c.UserID == ws.UserID && c.TenantID == ws.TenantID
}

// Reaches reports whether c may see and use a workspace: its owner, and the
// administrators of its tenant and of the site, who may do everything its
// owner may. The SSH gateway, the terminal and private ports ask the same.
func (c Caller) Reaches(ws wsrow.Workspace) bool { return c.owns(ws) || c.administers(ws.TenantID) }

// Actions are what c may do to ws now.
func Actions(c Caller, ws wsrow.Workspace) []Action {
	if !c.Reaches(ws) {
		return nil
	}
	return allowed(ws)
}
