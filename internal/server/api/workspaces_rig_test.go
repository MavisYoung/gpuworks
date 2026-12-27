package api

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"testing"
	"time"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/store"
	"gpuworks.ai/gpuworks/internal/server/workspace"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// workspaceNodes are connected nodes whose agents run compute containers and
// answer nothing: pushes are dropped and calls fail as an old agent's do.
type workspaceNodes struct{}

func (workspaceNodes) HasCap(string, string) bool                 { return true }
func (workspaceNodes) PushToNode(string, proto.StateUpdate) error { return nil }
func (workspaceNodes) CallNode(context.Context, string, string, any) (json.RawMessage, error) {
	return nil, errors.New("unknown method")
}
func (workspaceNodes) OpenWorkspaceTunnel(context.Context, string, string, int) (net.Conn, error) {
	return nil, errors.New("no tunnel")
}
func (workspaceNodes) ImagePullPlan(uint, string) ([]proto.ImagePullCandidate, error) {
	return nil, nil
}

type noGPUMetrics struct{}

func (noGPUMetrics) GPUPercent(context.Context, time.Time) (map[string]map[int]float64, error) {
	return nil, nil
}

// workspacesOn is the service as the server wires it, over st.
func workspacesOn(st *store.Store) *workspace.Service {
	return workspace.New(workspace.Config{Store: st, InTenant: workspace.InTenant(st.InTenant), Nodes: workspaceNodes{},
		Metrics: noGPUMetrics{}, ServerPorts: func() []int { return nil }})
}

// seedWorkspace stores a compute container without cards, placed on node.
func seedWorkspace(t *testing.T, st *store.Store, tenant store.TenantID, user, node uint, name string) wsrow.Workspace {
	t.Helper()
	ws, err := st.AuditedWorkspaces(fixtureAudit()).InTenant(tenant).CreateWorkspace(
		wsrow.Workspace{UserID: user, Name: name, Image: "ubuntu:24.04", Ports: []wsrow.Port{{Port: 8888, Protocol: wsrow.PortHTTP, Visibility: wsrow.VisibilityPrivate}}},
		nil, wsrow.Claim{Candidates: []wsrow.Candidate{{NodeID: node, CPUMillis: 2000, MemoryBytes: 8 << 30, ShmBytes: 1 << 30}}})
	if err != nil {
		t.Fatal(err)
	}
	return ws
}

// reportWorkspace has the node report state for ws as the server last told it.
func reportWorkspace(t *testing.T, st *store.Store, ws wsrow.Workspace, state string) {
	t.Helper()
	err := st.ApplyWorkspaceReportAcrossTenants(wsrow.Report{NodeID: ws.NodeID, ID: ws.ID, State: state,
		Generation: ws.Generation, Binding: ws.Binding, Start: ws.Start, Container: true})
	if err != nil {
		t.Fatal(err)
	}
}
