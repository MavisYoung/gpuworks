package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"gpuworks.ai/gpuworks/internal/server/api/dto"
	"gpuworks.ai/gpuworks/internal/server/workspace"
)

// What compute containers use besides themselves: data volumes, SSH keys,
// shared directories, quotas and the site's policy.

func (a *apiHandlers) listWorkspaceVolumes(w http.ResponseWriter, r *http.Request) {
	list, err := a.d.Workspaces.Volumes(a.workspaceCaller(r), r.URL.Query().Get("mine") == "true")
	if err != nil {
		writeWorkspaceError(w, r, err)
		return
	}
	shown, err := a.d.Workspaces.ShowVolumes(list...)
	if err != nil {
		writeWorkspaceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string][]dto.WorkspaceVolume{"items": shown})
}

// changedVolume answers a changed volume, or why it was not changed.
func (a *apiHandlers) changedVolume(w http.ResponseWriter, r *http.Request, status int, v workspace.VolumeRow, err error) {
	if err != nil {
		writeWorkspaceError(w, r, err)
		return
	}
	shown, err := a.d.Workspaces.ShowVolumes(v)
	if err != nil {
		writeWorkspaceError(w, r, err)
		return
	}
	writeJSON(w, status, shown[0])
}

func (a *apiHandlers) createWorkspaceVolume(w http.ResponseWriter, r *http.Request) {
	var req dto.WorkspaceVolumeRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	v, err := a.d.Workspaces.CreateVolume(a.workspaceCaller(r), req)
	a.changedVolume(w, r, http.StatusCreated, v, err)
}

func (a *apiHandlers) resizeWorkspaceVolume(w http.ResponseWriter, r *http.Request) {
	var req dto.WorkspaceVolumeResizeRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	v, err := a.d.Workspaces.ResizeVolume(a.workspaceCaller(r), chi.URLParam(r, "id"), req.LimitBytes)
	a.changedVolume(w, r, http.StatusOK, v, err)
}

// deleteWorkspaceVolume answers 202: a node moves the files to the trash, or
// with permanent=true erases them.
func (a *apiHandlers) deleteWorkspaceVolume(w http.ResponseWriter, r *http.Request) {
	v, err := a.d.Workspaces.DeleteVolume(a.workspaceCaller(r), chi.URLParam(r, "id"), r.URL.Query().Get("permanent") == "true")
	a.changedVolume(w, r, http.StatusAccepted, v, err)
}

// restoreWorkspaceVolume answers 202: a node moves the files back first.
func (a *apiHandlers) restoreWorkspaceVolume(w http.ResponseWriter, r *http.Request) {
	var req dto.WorkspaceVolumeRestoreRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	v, err := a.d.Workspaces.RestoreVolume(a.workspaceCaller(r), chi.URLParam(r, "id"), req.Name)
	a.changedVolume(w, r, http.StatusAccepted, v, err)
}

func (a *apiHandlers) listSSHKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := a.d.Workspaces.Keys(a.workspaceCaller(r))
	if err != nil {
		writeWorkspaceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string][]dto.SSHKey{"items": keys})
}

func (a *apiHandlers) addSSHKey(w http.ResponseWriter, r *http.Request) {
	var req dto.SSHKeyRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	key, err := a.d.Workspaces.AddKey(a.workspaceCaller(r), req)
	if err != nil {
		writeWorkspaceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, key)
}

func (a *apiHandlers) removeSSHKey(w http.ResponseWriter, r *http.Request) {
	id := parseUint(chi.URLParam(r, "id"))
	if err := a.d.Workspaces.RemoveKey(a.workspaceCaller(r), id); err != nil {
		writeWorkspaceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *apiHandlers) workspacePolicy(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, a.d.Workspaces.Policy())
}

// setWorkspacePolicy replaces the policy. The body is laid over the present
// one, so a client that predates a field leaves it as it is.
func (a *apiHandlers) setWorkspacePolicy(w http.ResponseWriter, r *http.Request) {
	p := a.d.Workspaces.Policy()
	if !decodeJSONBody(w, r, &p) {
		return
	}
	if err := a.d.Workspaces.SetPolicy(a.workspaceCaller(r), p); err != nil {
		writeWorkspaceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a.d.Workspaces.Policy())
}

func (a *apiHandlers) listWorkspaceSharedDirs(w http.ResponseWriter, r *http.Request) {
	dirs, err := a.d.Workspaces.SharedDirs()
	if err != nil {
		writeWorkspaceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string][]dto.WorkspaceSharedDir{"items": dirs})
}

func (a *apiHandlers) createWorkspaceSharedDir(w http.ResponseWriter, r *http.Request) {
	a.saveWorkspaceSharedDir(w, r, 0, http.StatusCreated)
}

func (a *apiHandlers) updateWorkspaceSharedDir(w http.ResponseWriter, r *http.Request) {
	id := parseUint(chi.URLParam(r, "id"))
	a.saveWorkspaceSharedDir(w, r, id, http.StatusOK)
}

func (a *apiHandlers) saveWorkspaceSharedDir(w http.ResponseWriter, r *http.Request, id uint, status int) {
	var req dto.WorkspaceSharedDirRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	dir, err := a.d.Workspaces.SaveSharedDir(a.workspaceCaller(r), id, req)
	if err != nil {
		writeWorkspaceError(w, r, err)
		return
	}
	writeJSON(w, status, dir)
}

func (a *apiHandlers) deleteWorkspaceSharedDir(w http.ResponseWriter, r *http.Request) {
	id := parseUint(chi.URLParam(r, "id"))
	if err := a.d.Workspaces.DeleteSharedDir(a.workspaceCaller(r), id); err != nil {
		writeWorkspaceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// userWorkspaceQuota serves GET /api/v1/users/{id}/workspace-quota.
func (a *apiHandlers) userWorkspaceQuota(w http.ResponseWriter, r *http.Request) {
	a.answerWorkspaceQuota(w, r, func(_ workspace.Caller, tenant, user uint) (dto.WorkspaceQuota, error) {
		return a.d.Workspaces.Quota(tenant, user)
	})
}

// setUserWorkspaceQuota gives an account its own quota.
func (a *apiHandlers) setUserWorkspaceQuota(w http.ResponseWriter, r *http.Request) {
	var req dto.WorkspaceQuotaRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	a.answerWorkspaceQuota(w, r, func(c workspace.Caller, tenant, user uint) (dto.WorkspaceQuota, error) {
		return a.d.Workspaces.SetQuota(c, tenant, user, &req)
	})
}

// resetUserWorkspaceQuota gives an account the site's quota again.
func (a *apiHandlers) resetUserWorkspaceQuota(w http.ResponseWriter, r *http.Request) {
	a.answerWorkspaceQuota(w, r, func(c workspace.Caller, tenant, user uint) (dto.WorkspaceQuota, error) {
		return a.d.Workspaces.SetQuota(c, tenant, user, nil)
	})
}

// answerWorkspaceQuota runs act for the account the path names, one of the
// caller's tenant, and answers its quota.
func (a *apiHandlers) answerWorkspaceQuota(w http.ResponseWriter, r *http.Request, act func(c workspace.Caller, tenant, user uint) (dto.WorkspaceQuota, error)) {
	user, err := a.inTenant(r).UserByID(parseUint(chi.URLParam(r, "id")))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	quota, err := act(a.workspaceCaller(r), uint(user.TenantID), user.ID)
	if err != nil {
		writeWorkspaceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, quota)
}
