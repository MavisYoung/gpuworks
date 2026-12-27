package api

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/store"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

const testPublicKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl laptop"

func init() {
	auditCases["POST /api/v1/workspaces"] = []auditCase{{
		request: func(t *testing.T, rig *tokenRig) (string, string, auditCaseObject) {
			openWorkspaceNode(t, rig.st)
			return "/api/v1/workspaces", `{"name":"train","image":"ubuntu:24.04","env":{"A":"` + auditSentinel + `"},"web_password":"` + auditSentinel + `","gpu":{"count":0}}`,
				auditCaseObject{kind: "workspace", name: "train"}
		},
		objectID: answeredID,
	}}
	for route, c := range map[string]struct{ state, suffix, body string }{
		"DELETE /api/v1/workspaces/{id}":                 {proto.WorkspaceRunning, "", ""},
		"POST /api/v1/workspaces/{id}/start":             {proto.WorkspaceStopped, "/start", `{}`},
		"POST /api/v1/workspaces/{id}/stop":              {proto.WorkspaceRunning, "/stop", ""},
		"POST /api/v1/workspaces/{id}/restart":           {proto.WorkspaceRunning, "/restart", ""},
		"POST /api/v1/workspaces/{id}/images":            {proto.WorkspaceRunning, "/images", `{"name":"saved"}`},
		"POST /api/v1/workspaces/{id}/keep":              {proto.WorkspaceRunning, "/keep", `{"hours":12}`},
		"POST /api/v1/workspaces/{id}/ports":             {proto.WorkspaceRunning, "/ports", `{"port":7860}`},
		"PATCH /api/v1/workspaces/{id}/ports/{port}":     {proto.WorkspaceRunning, "/ports/8888", `{"visibility":"public"}`},
		"DELETE /api/v1/workspaces/{id}/ports/{port}":    {proto.WorkspaceRunning, "/ports/8888", ""},
		"POST /api/v1/workspaces/{id}/ports/{port}/open": {proto.WorkspaceRunning, "/ports/8888/open", ""},
		"GET /api/v1/workspaces/{id}/terminal":           {proto.WorkspaceRunning, "/terminal", ""},
	} {
		// The caller is the site's administrator: the second case changes
		// another tenant's container, and the event is that tenant's.
		for _, second := range []bool{false, true} {
			auditCases[route] = append(auditCases[route], auditCase{
				storage: map[bool]string{false: "default tenant", true: "second tenant"}[second],
				send:    map[bool]func(*testing.T, auditCaseRun) (*httptest.ResponseRecorder, string){true: sendTerminalWebSocket}[c.suffix == "/terminal"],
				request: func(t *testing.T, rig *tokenRig) (string, string, auditCaseObject) {
					workspaceDoors(rig)
					tenant, owner := auditTenantActor(t, rig, second)
					ws := seedWorkspace(t, rig.st, tenant, owner, openWorkspaceNode(t, rig.st), "train")
					reportWorkspace(t, rig.st, ws, proto.WorkspaceRunning)
					if c.suffix == "/keep" { // offered to an idle container
						since := time.Now().UTC().Add(-time.Hour)
						if err := rig.st.SetWorkspacesIdleAcrossTenants(map[string]*time.Time{ws.ID: &since}); err != nil {
							t.Fatal(err)
						}
					}
					if c.state == proto.WorkspaceStopped {
						stopped, err := rig.st.InTenant(tenant).StopWorkspace(ws.ID, "", "")
						if err != nil {
							t.Fatal(err)
						}
						reportWorkspace(t, rig.st, stopped, proto.WorkspaceStopped)
					}
					return "/api/v1/workspaces/" + ws.ID + c.suffix, c.body, auditCaseObject{kind: "workspace", id: ws.ID, name: "train", tenant: tenant}
				},
			})
		}
	}

	volume := func(t *testing.T, rig *tokenRig) (string, auditCaseObject) {
		v, err := rig.st.AuditedWorkspaces(fixtureAudit()).InTenant(store.DefaultTenantID).CreateWorkspaceVolume(wsrow.Volume{UserID: 1, Name: "data", StorageID: workspaceStorage(t, rig.st)})
		if err != nil {
			t.Fatal(err)
		}
		return "/api/v1/workspace-volumes/" + v.ID, auditCaseObject{kind: "workspace_volume", id: v.ID, name: "data"}
	}
	auditCases["POST /api/v1/workspace-volumes"] = []auditCase{{
		request: func(t *testing.T, rig *tokenRig) (string, string, auditCaseObject) {
			return "/api/v1/workspace-volumes", fmt.Sprintf(`{"name":"data","storage_id":%d}`, workspaceStorage(t, rig.st)), auditCaseObject{kind: "workspace_volume", name: "data"}
		},
		objectID: answeredID,
	}}
	auditCases["PATCH /api/v1/workspace-volumes/{id}"] = []auditCase{{request: func(t *testing.T, rig *tokenRig) (string, string, auditCaseObject) {
		path, obj := volume(t, rig)
		return path, `{"limit_bytes":1073741824}`, obj
	}}}
	auditCases["DELETE /api/v1/workspace-volumes/{id}"] = []auditCase{{request: func(t *testing.T, rig *tokenRig) (string, string, auditCaseObject) {
		path, obj := volume(t, rig)
		return path, "", obj
	}}}

	auditCases["POST /api/v1/workspace-volumes/{id}/restore"] = []auditCase{{request: func(t *testing.T, rig *tokenRig) (string, string, auditCaseObject) {
		path, obj := volume(t, rig)
		err := rig.st.AuditedWorkspaces(fixtureAudit()).InTenant(store.DefaultTenantID).TrashWorkspaceVolume(obj.id, time.Now().Add(time.Hour))
		return path + "/restore", prepared(t, `{}`, err), obj
	}}}

	auditCases["PUT /api/v1/workspace-policy"] = []auditCase{{request: func(*testing.T, *tokenRig) (string, string, auditCaseObject) {
		return "/api/v1/workspace-policy", `{"open":"all"}`, auditCaseObject{kind: "setting", id: string(store.SettingWorkspaces), name: string(store.SettingWorkspaces)}
	}}}
	dirBody := func(t *testing.T, rig *tokenRig) string {
		return fmt.Sprintf(`{"name":"datasets","storage_id":%d,"path":"datasets","read_only":true}`, workspaceStorage(t, rig.st))
	}
	auditCases["POST /api/v1/workspace-shared-dirs"] = []auditCase{{
		request: func(t *testing.T, rig *tokenRig) (string, string, auditCaseObject) {
			return "/api/v1/workspace-shared-dirs", dirBody(t, rig), auditCaseObject{kind: "workspace_shared_dir", name: "datasets"}
		},
		objectID: answeredID,
	}}
	dir := func(t *testing.T, rig *tokenRig) (string, auditCaseObject) {
		d, err := rig.st.AuditedWorkspaces(fixtureAudit()).SaveWorkspaceSharedDir(wsrow.SharedDir{Name: "datasets", StorageID: workspaceStorage(t, rig.st), Rel: "datasets"})
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("/api/v1/workspace-shared-dirs/%d", d.ID), auditCaseObject{kind: "workspace_shared_dir", id: fmt.Sprint(d.ID), name: "datasets"}
	}
	auditCases["PUT /api/v1/workspace-shared-dirs/{id}"] = []auditCase{{request: func(t *testing.T, rig *tokenRig) (string, string, auditCaseObject) {
		path, obj := dir(t, rig)
		return path, dirBody(t, rig), obj
	}}}
	auditCases["DELETE /api/v1/workspace-shared-dirs/{id}"] = []auditCase{{request: func(t *testing.T, rig *tokenRig) (string, string, auditCaseObject) {
		path, obj := dir(t, rig)
		return path, "", obj
	}}}

	for route, body := range map[string]string{
		"PUT /api/v1/users/{id}/workspace-quota":    `{"max_gpus":8,"max_workspaces":10}`,
		"DELETE /api/v1/users/{id}/workspace-quota": "",
	} {
		auditCases[route] = []auditCase{{request: func(t *testing.T, rig *tokenRig) (string, string, auditCaseObject) {
			own := &wsrow.Quota{MaxCards: 1, MaxWorkspaces: 1}
			if err := rig.st.AuditedWorkspaces(fixtureAudit()).InTenant(store.DefaultTenantID).SetWorkspaceQuota(1, own); err != nil {
				t.Fatal(err)
			}
			return "/api/v1/users/1/workspace-quota", body, adminObject
		}}}
	}
	auditCases["POST /api/v1/ssh-keys"] = []auditCase{{
		request: func(*testing.T, *tokenRig) (string, string, auditCaseObject) {
			return "/api/v1/ssh-keys", `{"public_key":"` + testPublicKey + `"}`, auditCaseObject{kind: "ssh_key", name: "laptop"}
		},
		objectID: answeredID,
	}}
	auditCases["DELETE /api/v1/ssh-keys/{id}"] = []auditCase{{request: func(t *testing.T, rig *tokenRig) (string, string, auditCaseObject) {
		rec := rig.do(rig.session, "POST", "/api/v1/ssh-keys", `{"public_key":"`+testPublicKey+`"}`)
		id := answeredID(t, rec)
		return "/api/v1/ssh-keys/" + id, "", auditCaseObject{kind: "ssh_key", id: id, name: "laptop"}
	}}}
}

// answeredID is the id of what a request created.
func answeredID(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var out struct {
		ID any `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.ID == nil {
		t.Fatalf("no id in %s: %v", rec.Body, err)
	}
	return fmt.Sprint(out.ID)
}

// openWorkspaceNode adds a node with a card and opens the site's nodes to
// compute containers.
func openWorkspaceNode(t *testing.T, st *store.Store) uint {
	t.Helper()
	p := wsrow.DefaultPolicy()
	p.Open = wsrow.OpenAll
	if err := st.AuditedWorkspaces(fixtureAudit()).SetWorkspacePolicy(p); err != nil {
		t.Fatal(err)
	}
	return seedAuditNode(t, st, "ws-node").ID
}

// workspaceStorage is a shared storage, made once.
func workspaceStorage(t *testing.T, st *store.Store) uint {
	t.Helper()
	list, err := st.ListStorages()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range list {
		if s.Name == "ws-nas" {
			return s.ID
		}
	}
	s := &store.Storage{Name: "ws-nas", Type: proto.StorageNFS, Path: "/mnt/ws-nas"}
	if err := st.DB().Create(s).Error; err != nil {
		t.Fatal(err)
	}
	return s.ID
}
