package app

import (
	"log/slog"
	"path/filepath"

	"gpuworks.ai/gpuworks/internal/agent/conn"
	"gpuworks.ai/gpuworks/internal/agent/engine"
	"gpuworks.ai/gpuworks/internal/agent/imagepull"
	"gpuworks.ai/gpuworks/internal/agent/runtime"
	"gpuworks.ai/gpuworks/internal/agent/workspaces"
	"gpuworks.ai/gpuworks/internal/agent/wsnet"
	"gpuworks.ai/gpuworks/internal/proto"
)

// Compute containers: package workspaces owns their state and runs them. The
// composition root builds the Manager, holds it beside the node rather than
// in it, lends it what it needs as narrow functions, and tells the card
// occupancy which cards it holds.

// WorkspaceHost is the host as the compute containers use it: whether the agent
// is privileged on it, and what runs the commands of their network. Hermetic
// agents supply both, since theirs must not change the test machine.
type WorkspaceHost struct {
	Privileged func() bool
	Command    wsnet.Runner
}

// workspaceNode is what the node lends the workspaces.
type workspaceNode struct {
	engine    *engine.Engine
	stateDir  string
	driver    func() runtime.Driver
	puller    *imagepull.Puller
	network   func() proto.NetworkConfig
	storage   *storageRuntime
	report    func(proto.WorkspaceStatus)
	occupancy *cardOccupancy
}

// startWorkspaces builds the node's workspace manager, nil without a
// container runtime or on a simulated node (whose containers would run on the
// real host).
func (a *Agent) startWorkspaces(log *slog.Logger, node workspaceNode) *workspaces.Manager {
	if node.engine == nil || a.cfg.SimulatedHost != nil {
		return nil
	}
	stateDir := node.stateDir
	if abs, err := filepath.Abs(stateDir); err == nil {
		stateDir = abs
	}
	cfg := workspaces.Config{
		Log:            log,
		Driver:         node.driver,
		Report:         node.report,
		Network:        node.network,
		StorageRoot:    node.storage.filesRoot,
		StorageDo:      node.storage.do,
		StateDir:       stateDir,
		Labels:         map[string]string{engine.LabelStateDir: stateDir},
		GrantDevices:   node.engine.GrantDevices,
		ResourceLimits: node.engine.ResourceLimitsUnavailable,
		Privileged:     a.cfg.WorkspaceHost.Privileged,
		Command:        a.cfg.WorkspaceHost.Command,
	}
	if node.puller != nil {
		// A nil *imagepull.Puller must not become a non-nil interface.
		cfg.Puller = node.puller
	}
	m := workspaces.New(cfg)
	node.occupancy.setWorkspaceCards(m.Cards)
	node.storage.compute.set(m.BoundDirs)
	return m
}

// withWorkspaces makes c serve the node's workspaces, when it has any.
func withWorkspaces(c *conn.Conn, m *workspaces.Manager) *conn.Conn {
	if m == nil {
		return c
	}
	return c.WithWorkspaces(m)
}

// workspaceStatusReporter is the one path a workspace's status takes to the
// server: pull progress at most once a second, anything else at once.
func workspaceStatusReporter(gate *progressGate, emit func(t string, d any)) func(proto.WorkspaceStatus) {
	return func(st proto.WorkspaceStatus) {
		gate.report("workspace\x00"+st.ID, st.State+"\x00"+st.Code, st.State != proto.WorkspacePulling, func() {
			emit(proto.TStatusWorkspace, st)
		})
	}
}
