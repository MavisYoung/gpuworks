package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/auth"
	"gpuworks.ai/gpuworks/internal/server/messages"
	"gpuworks.ai/gpuworks/internal/server/store"
	"gpuworks.ai/gpuworks/internal/server/webterm"
	"gpuworks.ai/gpuworks/internal/server/workspace"
)

// workspaceTerminalCheck is how often an open terminal's caller is checked
// again. There may be one per container, so it is not as often as a node's.
const workspaceTerminalCheck = 5 * time.Second

// workspaceTerminal serves GET /api/v1/workspaces/{id}/terminal, a WebSocket
// like a node's terminal: a shell in the container for everyone who may
// connect to it.
func (a *apiHandlers) workspaceTerminal(w http.ResponseWriter, r *http.Request) {
	id, ok := a.requestIdentity(w, r)
	if !ok || !a.terminalsOn(w) {
		return
	}
	ws, err := a.d.Workspaces.Allow(a.workspaceCaller(r), chi.URLParam(r, "id"), workspace.ActionConnect)
	if err != nil {
		writeWorkspaceError(w, r, err)
		return
	}
	node, err := a.d.Store.NodeByID(ws.NodeID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if !a.terminalNodeOnline(w, node.UUID) {
		return
	}
	object := store.WorkspaceAuditObject(ws)
	a.serveTerminal(w, r, webterm.Request{
		UserID: id.claims.UserID, Username: id.claims.Username,
		NodeUUID: node.UUID, Target: proto.TermTargetContainer, Ref: ws.ID, Workspace: true,
		BindSessions: store.BindWebTermAudit(r.Context(), a.audit(r), &object),
	}, terminalAccess{every: workspaceTerminalCheck, check: func(ctx context.Context) streamAccess {
		return a.streamAccessOf(r.WithContext(ctx), func(claims auth.Claims) streamAccess {
			return a.mayConnect(claims, ws.ID)
		})
	}})
}

// mayConnect reports whether claims may still connect to workspace id.
func (a *apiHandlers) mayConnect(claims auth.Claims, id string) streamAccess {
	if !claims.May(auth.ActionWorkspacesOperate) {
		return streamRefused
	}
	_, err := a.d.Workspaces.Allow(workspace.CallerOf(claims), id, workspace.ActionConnect)
	var refused *messages.ProductError
	switch {
	case err == nil:
		return streamAllowed
	case errors.As(err, &refused):
		return streamRefused
	}
	return streamUnchecked
}

// openWorkspacePort serves POST /api/v1/workspaces/{id}/ports/{port}/open.
func (a *apiHandlers) openWorkspacePort(w http.ResponseWriter, r *http.Request) {
	id, ok := a.requestIdentity(w, r)
	if !ok {
		return
	}
	ws, open, err := a.d.Workspaces.OpenPort(a.workspaceCaller(r), id.claims.SessionID, chi.URLParam(r, "id"), pathPort(r))
	if err != nil {
		writeWorkspaceError(w, r, err)
		return
	}
	// The way in is handed out only once that is recorded.
	if err := a.d.Store.AppendAudit(r.Context(), a.audit(r), store.WorkspaceAuditObject(ws), store.AuditResultOK, ""); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, open)
}
