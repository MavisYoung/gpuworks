package workspace

import (
	"reflect"
	"testing"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

func TestNodeBody(t *testing.T) {
	ws := wsrow.Workspace{
		ID: "ws-3f2a9c0d1e4b", Name: "train", NodeID: 7, Desired: proto.WorkspaceDesiredRunning, State: proto.WorkspacePending,
		Generation: 1, Binding: 2, Start: 3, Image: "a/b:1", Env: []wsrow.Env{{Name: "A", Value: "1"}}, VolumeID: "vol-1",
		Mounts: []wsrow.Mount{{Kind: "model", RefID: 1, Target: "/models/qwen"}, {Kind: "shared", RefID: 2, Target: "/shared/data"},
			{Kind: "model", RefID: 9, Target: "/models/gone"}, {Kind: "shared", RefID: 9, Target: "/shared/gone"}},
		WebPasswordHash: "sha256:x:y", CPUMillis: 1000, MemoryBytes: 2048, ShmBytes: 1024,
		Held:     []wsrow.Card{{Index: 3, Ident: "GPU-3"}, {Index: 5, Ident: "GPU-5"}},
		Snapshot: wsrow.Snapshot{Seq: 4, State: proto.WorkspaceSnapshotRunning},
	}
	in := surroundings{
		Volume:     &wsrow.Volume{ID: "vol-1", StorageID: 9, LimitBytes: 100},
		Shared:     map[uint]wsrow.SharedDir{2: {Name: "data", StorageID: 8, Rel: "sets/x", ReadOnly: true}},
		ModelPaths: map[uint]string{1: "/data/qwen"}, AuthorizedKeys: []string{"ssh-ed25519 AAAA"},
		Policy: wsrow.Policy{ImageLimitBytes: 50},
	}
	got := nodeBody(ws, in)
	want := proto.Workspace{
		ID: ws.ID, Name: "train", Desired: "running", Generation: 1, Binding: 2, Start: 3, Image: "a/b:1",
		Env: map[string]string{"A": "1"},
		Mounts: []proto.WorkspaceMount{
			{StorageID: 9, Rel: ".gpuworks/volumes/vol-1", Target: "/workspace", Volume: true, LimitBytes: 100},
			{StorageID: 8, Rel: "sets/x", Target: "/shared/data", ReadOnly: true},
		},
		Models:     []proto.WorkspaceModelMount{{Name: "qwen", HostPath: "/data/qwen", Target: "/models/qwen"}},
		GPUIndexes: []int{3, 5}, GPUIdents: []string{"GPU-3", "GPU-5"},
		CPUMillis: 1000, MemoryBytes: 2048, ShmBytes: 1024, PidsLimit: pidsLimit,
		Access:   proto.WorkspaceAccess{AuthorizedKeys: []string{"ssh-ed25519 AAAA"}, WebPasswordHash: "sha256:x:y"},
		Snapshot: &proto.WorkspaceSnapshot{Seq: 4, Ref: proto.WorkspaceSnapshotRef(ws.ID, 4), MaxBytes: 50},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
	ws.Held[1].Ident = ""
	if got := nodeBody(ws, in); got.GPUIdents != nil || len(got.GPUIndexes) != 2 {
		t.Errorf("a partly known identity list: %v %v", got.GPUIndexes, got.GPUIdents)
	}
}

func TestAWaitingWorkspaceDoesNotRun(t *testing.T) {
	ws := wsrow.Workspace{NodeID: 7, State: proto.WorkspaceWaiting, Desired: proto.WorkspaceDesiredRunning}
	if placed(ws) {
		t.Error("a node is told of a workspace that never had cards")
	}
	ws.Created = true
	if !placed(ws) || nodeBody(ws, surroundings{}).Desired != proto.WorkspaceDesiredStopped {
		t.Error("a created workspace that waits must stay stopped")
	}
}
