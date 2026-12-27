package workspace

import (
	"slices"
	"testing"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/sshkeys"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

func TestAdministratorsMayDoWhateverTheOwnerMay(t *testing.T) {
	ws := wsrow.Workspace{TenantID: 1, UserID: 10, Created: true, Desired: proto.WorkspaceDesiredRunning}
	owner := Caller{TenantID: 1, UserID: 10}
	for _, state := range []string{proto.WorkspaceRunning, proto.WorkspaceStopped, proto.WorkspaceFailed, proto.WorkspaceWaiting} {
		ws.State = state
		want := Actions(owner, ws)
		for name, c := range map[string]Caller{
			"tenant admin": {TenantID: 1, UserID: 11, TenantAdmin: true},
			"site admin":   {TenantID: 2, UserID: 12, PlatformAdmin: true},
		} {
			if got := Actions(c, ws); !slices.Equal(got, want) || len(got) == 0 {
				t.Errorf("%s, %s: %v, the owner %v", state, name, got, want)
			}
		}
		for name, c := range map[string]Caller{
			"a colleague":            {TenantID: 1, UserID: 13},
			"another tenant's admin": {TenantID: 2, UserID: 14, TenantAdmin: true},
			"the same ID, elsewhere": {TenantID: 2, UserID: 10},
		} {
			if got := Actions(c, ws); got != nil || c.Reaches(ws) {
				t.Errorf("%s, %s: %v", state, name, got)
			}
		}
	}
}

func TestActionsFollowTheState(t *testing.T) {
	c := Caller{TenantID: 1, UserID: 10}
	base := wsrow.Workspace{TenantID: 1, UserID: 10, Created: true}
	for _, tc := range []struct {
		name    string
		change  func(*wsrow.Workspace)
		has, no []Action
	}{
		{"running", func(w *wsrow.Workspace) { w.State = proto.WorkspaceRunning }, []Action{ActionStop, ActionConnect, ActionRestart, ActionSave}, []Action{ActionStart, ActionKeep}},
		{"stopped", func(w *wsrow.Workspace) { w.State = proto.WorkspaceStopped }, []Action{ActionStart, ActionSave, ActionDelete}, []Action{ActionStop, ActionConnect}},
		{"waiting", func(w *wsrow.Workspace) { w.State = proto.WorkspaceWaiting }, []Action{ActionStop}, []Action{ActionStart, ActionConnect}},
		{"saving", func(w *wsrow.Workspace) {
			w.State, w.Snapshot.State = proto.WorkspaceRunning, proto.WorkspaceSnapshotRunning
		}, []Action{ActionStop, ActionConnect}, []Action{ActionSave, ActionRestart}},
		{"lost", func(w *wsrow.Workspace) {
			w.State, w.Code = proto.WorkspaceFailed, proto.ErrorWorkspaceContainerLost
		}, []Action{ActionDelete}, []Action{ActionStart, ActionSave, ActionLogs}},
		{"deleting", func(w *wsrow.Workspace) { w.Desired = proto.WorkspaceDesiredDeleted }, nil, []Action{ActionDelete, ActionStart}},
	} {
		ws := base
		tc.change(&ws)
		got := Actions(c, ws)
		for _, a := range tc.has {
			if !slices.Contains(got, a) {
				t.Errorf("%s: no %s in %v", tc.name, a, got)
			}
		}
		for _, a := range tc.no {
			if slices.Contains(got, a) {
				t.Errorf("%s: %s offered", tc.name, a)
			}
		}
	}
}

func TestEveryKeyIsWrittenOnce(t *testing.T) {
	a, b := sshkeys.Key{PublicKey: "a"}, sshkeys.Key{PublicKey: "b"}
	if got := lines([]sshkeys.Key{a}, []sshkeys.Key{b, a}, nil); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("%v", got)
	}
}
