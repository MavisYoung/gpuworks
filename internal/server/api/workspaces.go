package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/api/dto"
	"gpuworks.ai/gpuworks/internal/server/messages"
	"gpuworks.ai/gpuworks/internal/server/workspace"
)

// Compute containers (ADR 0173; docs/explanation/compute-containers.md). The
// handlers decode, call the service and answer; every rule, including who may
// do what, is the service's.

// Workspaces is the compute container service (workspace.Service) as the
// handlers use it.
type Workspaces interface {
	List(c workspace.Caller, q workspace.ListQuery) ([]dto.Workspace, int64, error)
	Offers(ctx context.Context) ([]dto.WorkspaceOffer, error)
	Find(c workspace.Caller, id string) (workspace.Row, error)
	Allow(c workspace.Caller, id string, a workspace.Action) (workspace.Row, error)
	Show(c workspace.Caller, list ...workspace.Row) ([]dto.Workspace, error)
	Create(ctx context.Context, c workspace.Caller, req dto.WorkspaceCreateRequest) (workspace.Row, error)
	Start(ctx context.Context, c workspace.Caller, id string, req dto.WorkspaceStartRequest) (workspace.Row, error)
	Stop(c workspace.Caller, id string) (workspace.Row, error)
	Restart(c workspace.Caller, id string) (workspace.Row, error)
	Delete(c workspace.Caller, id string) (gone bool, err error)
	Save(c workspace.Caller, id, name string) (workspace.Row, error)
	Keep(c workspace.Caller, id string, hours int) (workspace.Row, error)
	AddPort(c workspace.Caller, id string, req dto.WorkspacePortRequest) (workspace.Row, error)
	SetPortVisibility(c workspace.Caller, id string, port int, visibility string) (workspace.Row, error)
	RemovePort(c workspace.Caller, id string, port int) (workspace.Row, error)
	OpenPort(c workspace.Caller, login, id string, port int) (workspace.Row, dto.WorkspacePortOpen, error)
	Volumes(c workspace.Caller, mine bool) ([]workspace.VolumeRow, error)
	ShowVolumes(list ...workspace.VolumeRow) ([]dto.WorkspaceVolume, error)
	CreateVolume(c workspace.Caller, req dto.WorkspaceVolumeRequest) (workspace.VolumeRow, error)
	ResizeVolume(c workspace.Caller, id string, limitBytes int64) (workspace.VolumeRow, error)
	DeleteVolume(c workspace.Caller, id string, permanent bool) (workspace.VolumeRow, error)
	RestoreVolume(c workspace.Caller, id, name string) (workspace.VolumeRow, error)
	Keys(c workspace.Caller) ([]dto.SSHKey, error)
	AddKey(c workspace.Caller, req dto.SSHKeyRequest) (dto.SSHKey, error)
	RemoveKey(c workspace.Caller, id uint) error
	Policy() workspace.Policy
	SetPolicy(c workspace.Caller, p workspace.Policy) error
	SharedDirs() ([]dto.WorkspaceSharedDir, error)
	SaveSharedDir(c workspace.Caller, id uint, req dto.WorkspaceSharedDirRequest) (dto.WorkspaceSharedDir, error)
	DeleteSharedDir(c workspace.Caller, id uint) error
	Quota(tenantID, userID uint) (dto.WorkspaceQuota, error)
	SetQuota(c workspace.Caller, tenantID, userID uint, req *dto.WorkspaceQuotaRequest) (dto.WorkspaceQuota, error)
}

func (a *apiHandlers) workspaceRoutes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(a.managementAuth, tokensWithinScope, compressJSON)
		a.containerRoutes(r)
	})
	// A terminal and an opened port are for whoever sits at the browser, an SSH key logs in as its
	// account and a quota is part of managing one, so like the rest of accounts
	// they take a login session, no token.
	r.Group(func(r chi.Router) {
		r.Use(a.managementAuth, sessionOnly)
		r.Get("/workspaces/{id}/terminal", a.workspaceTerminal)
		r.Post("/workspaces/{id}/ports/{port}/open", a.openWorkspacePort)
		r.Get("/ssh-keys", a.listSSHKeys)
		r.Post("/ssh-keys", a.addSSHKey)
		r.Delete("/ssh-keys/{id}", a.removeSSHKey)
		r.Get("/users/{id}/workspace-quota", a.userWorkspaceQuota)
		r.Put("/users/{id}/workspace-quota", a.setUserWorkspaceQuota)
		r.Delete("/users/{id}/workspace-quota", a.resetUserWorkspaceQuota)
	})
}

func (a *apiHandlers) containerRoutes(r chi.Router) {
	r.Get("/workspaces", a.listWorkspaces)
	r.Post("/workspaces", a.createWorkspace)
	r.Get("/workspaces/offers", a.workspaceOffers)
	r.Get("/workspaces/{id}", a.getWorkspace)
	r.Delete("/workspaces/{id}", a.deleteWorkspace)
	r.Post("/workspaces/{id}/start", a.startWorkspace)
	r.Post("/workspaces/{id}/stop", a.stopWorkspace)
	r.Post("/workspaces/{id}/restart", a.restartWorkspace)
	r.Post("/workspaces/{id}/images", a.saveWorkspaceImage)
	r.Post("/workspaces/{id}/keep", a.keepWorkspace)
	r.Post("/workspaces/{id}/ports", a.addWorkspacePort)
	r.Patch("/workspaces/{id}/ports/{port}", a.updateWorkspacePort)
	r.Delete("/workspaces/{id}/ports/{port}", a.removeWorkspacePort)
	r.Get("/workspaces/{id}/logs", a.workspaceLogs)

	r.Get("/workspace-volumes", a.listWorkspaceVolumes)
	r.Post("/workspace-volumes", a.createWorkspaceVolume)
	r.Patch("/workspace-volumes/{id}", a.resizeWorkspaceVolume)
	r.Delete("/workspace-volumes/{id}", a.deleteWorkspaceVolume)
	r.Post("/workspace-volumes/{id}/restore", a.restoreWorkspaceVolume)

	r.Get("/workspace-policy", a.workspacePolicy)
	r.Put("/workspace-policy", a.setWorkspacePolicy)
	r.Get("/workspace-shared-dirs", a.listWorkspaceSharedDirs)
	r.Post("/workspace-shared-dirs", a.createWorkspaceSharedDir)
	r.Put("/workspace-shared-dirs/{id}", a.updateWorkspaceSharedDir)
	r.Delete("/workspace-shared-dirs/{id}", a.deleteWorkspaceSharedDir)
}

// workspaceCaller is who a request acts for.
func (a *apiHandlers) workspaceCaller(r *http.Request) workspace.Caller {
	claims, _ := a.claimsFromRequest(r)
	writes := a.d.Store.AuditedWorkspaces(a.audit(r))
	caller := workspace.CallerOf(claims)
	caller.Writes, caller.Site = workspace.WritesIn(writes.InTenant), writes
	return caller
}

// workspaceStatuses is the HTTP status of the service's refusals.
var workspaceStatuses = map[string]int{
	messages.ErrorWorkspaceRequestInvalid: http.StatusBadRequest,
	messages.ErrorWorkspacePolicyInvalid:  http.StatusBadRequest,
	messages.ErrorSSHKeyInvalid:           http.StatusBadRequest,
	messages.ErrorWorkspaceNotFound:       http.StatusNotFound,
	messages.ErrorWorkspacePublicPortsOff: http.StatusForbidden,
}

// writeWorkspaceError answers a refusal; those without a status of their own
// are conflicts with the present state.
func writeWorkspaceError(w http.ResponseWriter, r *http.Request, err error) {
	if writeInUse(w, r, err) {
		return
	}
	var refused *messages.ProductError
	if !errors.As(err, &refused) {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	status, ok := workspaceStatuses[refused.Code()]
	if !ok {
		status = http.StatusConflict
	}
	var taken *workspace.NoCardsError
	if errors.As(err, &taken) {
		writeErrWith(w, status, err, map[string]any{"start_options": taken.Options})
		return
	}
	writeErr(w, status, err)
}

// workspaceStates are the states the list filters by.
var workspaceStates = proto.WorkspaceStates()

// listWorkspaces serves GET /api/v1/workspaces?page=&page_size=&state=&mine=.
func (a *apiHandlers) listWorkspaces(w http.ResponseWriter, r *http.Request) {
	q, err := parseListQuery(r, workspaceStates)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	state := r.URL.Query().Get("state")
	if q.search != "" || len(q.states) > 1 {
		writeErr(w, http.StatusBadRequest, listFilterError("state", state))
		return
	}
	items, total, err := a.d.Workspaces.List(a.workspaceCaller(r), workspace.ListQuery{
		Mine: r.URL.Query().Get("mine") == "true", State: strings.TrimSpace(state), Offset: (q.page - 1) * q.pageSize, Limit: q.pageSize,
	})
	if err != nil {
		writeWorkspaceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, dto.WorkspacePage{Items: items, Page: q.page, PageSize: q.pageSize, Total: total})
}

func (a *apiHandlers) workspaceOffers(w http.ResponseWriter, r *http.Request) {
	offers, err := a.d.Workspaces.Offers(r.Context())
	if err != nil {
		writeWorkspaceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string][]dto.WorkspaceOffer{"items": offers})
}

func (a *apiHandlers) getWorkspace(w http.ResponseWriter, r *http.Request) {
	c := a.workspaceCaller(r)
	ws, err := a.d.Workspaces.Find(c, chi.URLParam(r, "id"))
	if err != nil {
		writeWorkspaceError(w, r, err)
		return
	}
	a.answerWorkspace(w, r, c, http.StatusOK, ws)
}

// answerWorkspace answers one workspace as c sees it.
func (a *apiHandlers) answerWorkspace(w http.ResponseWriter, r *http.Request, c workspace.Caller, status int, ws workspace.Row) {
	shown, err := a.d.Workspaces.Show(c, ws)
	if err != nil {
		writeWorkspaceError(w, r, err)
		return
	}
	writeJSON(w, status, shown[0])
}

// changeWorkspace runs a change of the workspace the path names and
// answers what the workspace is now.
func (a *apiHandlers) changeWorkspace(w http.ResponseWriter, r *http.Request, change func(c workspace.Caller, id string) (workspace.Row, error)) {
	c := a.workspaceCaller(r)
	ws, err := change(c, chi.URLParam(r, "id"))
	if err != nil {
		writeWorkspaceError(w, r, err)
		return
	}
	a.answerWorkspace(w, r, c, http.StatusOK, ws)
}

func (a *apiHandlers) createWorkspace(w http.ResponseWriter, r *http.Request) {
	var req dto.WorkspaceCreateRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	c := a.workspaceCaller(r)
	ws, err := a.d.Workspaces.Create(r.Context(), c, req)
	if err != nil {
		writeWorkspaceError(w, r, err)
		return
	}
	a.answerWorkspace(w, r, c, http.StatusCreated, ws)
}

func (a *apiHandlers) startWorkspace(w http.ResponseWriter, r *http.Request) {
	var req dto.WorkspaceStartRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	a.changeWorkspace(w, r, func(c workspace.Caller, id string) (workspace.Row, error) {
		return a.d.Workspaces.Start(r.Context(), c, id, req)
	})
}

func (a *apiHandlers) stopWorkspace(w http.ResponseWriter, r *http.Request) {
	a.changeWorkspace(w, r, a.d.Workspaces.Stop)
}

func (a *apiHandlers) restartWorkspace(w http.ResponseWriter, r *http.Request) {
	a.changeWorkspace(w, r, a.d.Workspaces.Restart)
}

func (a *apiHandlers) saveWorkspaceImage(w http.ResponseWriter, r *http.Request) {
	var req dto.WorkspaceImageRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	a.changeWorkspace(w, r, func(c workspace.Caller, id string) (workspace.Row, error) {
		return a.d.Workspaces.Save(c, id, req.Name)
	})
}

func (a *apiHandlers) keepWorkspace(w http.ResponseWriter, r *http.Request) {
	var req dto.WorkspaceKeepRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	a.changeWorkspace(w, r, func(c workspace.Caller, id string) (workspace.Row, error) {
		return a.d.Workspaces.Keep(c, id, req.Hours)
	})
}

func (a *apiHandlers) addWorkspacePort(w http.ResponseWriter, r *http.Request) {
	var req dto.WorkspacePortRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	a.changeWorkspace(w, r, func(c workspace.Caller, id string) (workspace.Row, error) {
		return a.d.Workspaces.AddPort(c, id, req)
	})
}

func (a *apiHandlers) updateWorkspacePort(w http.ResponseWriter, r *http.Request) {
	var req dto.WorkspacePortVisibilityRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	a.changeWorkspace(w, r, func(c workspace.Caller, id string) (workspace.Row, error) {
		return a.d.Workspaces.SetPortVisibility(c, id, pathPort(r), req.Visibility)
	})
}

func (a *apiHandlers) removeWorkspacePort(w http.ResponseWriter, r *http.Request) {
	a.changeWorkspace(w, r, func(c workspace.Caller, id string) (workspace.Row, error) {
		return a.d.Workspaces.RemovePort(c, id, pathPort(r))
	})
}

// pathPort is the port the path names, 0 for no number: no workspace declares
// port 0, so the service answers that it does not exist.
func pathPort(r *http.Request) int {
	port, _ := strconv.Atoi(chi.URLParam(r, "port"))
	return port
}

// deleteWorkspace answers 204 when the workspace is gone already, else 202:
// its node removes the container first.
func (a *apiHandlers) deleteWorkspace(w http.ResponseWriter, r *http.Request) {
	gone, err := a.d.Workspaces.Delete(a.workspaceCaller(r), chi.URLParam(r, "id"))
	if err != nil {
		writeWorkspaceError(w, r, err)
		return
	}
	if gone {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (a *apiHandlers) workspaceLogs(w http.ResponseWriter, r *http.Request) {
	ws, err := a.d.Workspaces.Allow(a.workspaceCaller(r), chi.URLParam(r, "id"), workspace.ActionLogs)
	if err != nil {
		writeWorkspaceError(w, r, err)
		return
	}
	a.streamContainerLogs(w, r, ws.NodeID, ws.ID)
}
