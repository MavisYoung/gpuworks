package workspace

import (
	"path"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// What a container finds inside: the data volume, the models and the shared
// directories, each at one fixed place whatever the image.
const (
	VolumeTarget = "/workspace"
	modelsTarget = "/models"
	sharedTarget = "/shared"
)

// pidsLimit is plenty for data loaders and compilers and stops a fork bomb.
const pidsLimit = 32768

// surroundings is what a workspace's row does not hold but its node must be
// told, read when the body is made, so that a changed key or pull rule
// reaches the node with the next body.
type surroundings struct {
	Volume *wsrow.Volume
	Shared map[uint]wsrow.SharedDir // by ID
	// ModelPaths is where the node has the models, by ID.
	ModelPaths     map[uint]string
	AuthorizedKeys []string
	Pull           []proto.ImagePullCandidate
	Policy         wsrow.Policy
}

// placed reports whether a node holds ws, or is to create it.
func placed(ws wsrow.Workspace) bool {
	return ws.NodeID != 0 && (ws.Created || ws.State != proto.WorkspaceWaiting)
}

// nodeBody is ws as its node is told to run it; ws must be placed.
func nodeBody(ws wsrow.Workspace, in surroundings) proto.Workspace {
	out := proto.Workspace{
		ID: ws.ID, Name: ws.Name, Desired: ws.Desired,
		Generation: ws.Generation, Binding: ws.Binding, Created: ws.Created, Start: ws.Start,
		Image: ws.Image, ImagePullCandidates: in.Pull,
		Entrypoint: ws.Entrypoint, Command: ws.Command, Env: containerEnv(ws),
		CPUMillis: ws.CPUMillis, MemoryBytes: ws.MemoryBytes, ShmBytes: ws.ShmBytes, PidsLimit: pidsLimit,
		Access: proto.WorkspaceAccess{AuthorizedKeys: in.AuthorizedKeys, WebPasswordHash: ws.WebPasswordHash},
	}
	if ws.State == proto.WorkspaceWaiting {
		// A created container waits stopped: it has no cards until the claim.
		out.Desired = proto.WorkspaceDesiredStopped
	}
	out.GPUIndexes, out.GPUIdents = cards(ws.Held)
	out.Mounts, out.Models = mounted(ws, in)
	if ws.Snapshot.State == proto.WorkspaceSnapshotRunning {
		out.Snapshot = &proto.WorkspaceSnapshot{
			Seq: ws.Snapshot.Seq, Ref: proto.WorkspaceSnapshotRef(ws.ID, ws.Snapshot.Seq), MaxBytes: in.Policy.ImageLimitBytes,
		}
	}
	return out
}

// mounted are the directories and models of ws as its node binds them. One
// that is gone from the site is left out: the container still starts.
func mounted(ws wsrow.Workspace, in surroundings) (dirs []proto.WorkspaceMount, models []proto.WorkspaceModelMount) {
	if v := in.Volume; v != nil {
		dirs = append(dirs, proto.WorkspaceMount{
			StorageID: v.StorageID, Rel: proto.WorkspaceVolumeRel(v.ID), Target: VolumeTarget, Volume: true, LimitBytes: v.LimitBytes,
		})
	}
	for _, m := range ws.Mounts {
		if m.Kind == wsrow.MountModel {
			if host := in.ModelPaths[m.RefID]; host != "" {
				models = append(models, proto.WorkspaceModelMount{Name: path.Base(m.Target), HostPath: host, Target: m.Target})
			}
		} else if d, ok := in.Shared[m.RefID]; ok {
			dirs = append(dirs, proto.WorkspaceMount{StorageID: d.StorageID, Rel: d.Rel, Target: m.Target, ReadOnly: d.ReadOnly})
		}
	}
	return dirs, models
}

// containerEnv is the user's environment; the agent adds the platform's own
// variables. Nothing secret belongs here: a saved image contains it.
func containerEnv(ws wsrow.Workspace) map[string]string {
	env := make(map[string]string, len(ws.Env))
	for _, e := range ws.Env {
		env[e.Name] = e.Value
	}
	return env
}

// cards are the held cards' numbers and, when every one is known, their
// hardware identities: a partial list would shift against the numbers.
func cards(held []wsrow.Card) (indexes []int, idents []string) {
	known := true
	for _, c := range held {
		indexes = append(indexes, c.Index)
		idents = append(idents, c.Ident)
		known = known && c.Ident != ""
	}
	if !known {
		idents = nil
	}
	return indexes, idents
}

// network is the network of a node's workspaces; serverPorts are the
// server's own TCP ports when it runs on that node.
func network(p wsrow.Policy, serverPorts []int) *proto.WorkspaceNetwork {
	return &proto.WorkspaceNetwork{Pool: p.ContainerNetwork, Deny: p.DenyNetworks, NodePorts: serverPorts}
}
