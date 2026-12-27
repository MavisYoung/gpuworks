package workspace

import (
	"context"
	"net"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// Dial connects to a TCP port inside workspace id. Whoever asks has checked
// that it may (Allow): the terminal, the SSH gateway and the ports all come in
// here.
func (s *Service) Dial(ctx context.Context, id string, port int) (net.Conn, error) {
	ws, err := s.Store.GetWorkspaceAcrossTenants(id)
	if err != nil {
		return nil, refusal(ws, err)
	}
	if ws.State != proto.WorkspaceRunning {
		return nil, stateConflict(ws)
	}
	node, err := s.nodeName(ws)
	if err != nil {
		return nil, err
	}
	return s.Nodes.OpenWorkspaceTunnel(ctx, node.UUID, ws.ID, port)
}

func (s *Service) nodeName(ws wsrow.Workspace) (wsrow.NodeName, error) {
	names, err := s.Store.WorkspaceNodeNames([]uint{ws.NodeID})
	if err != nil {
		return wsrow.NodeName{}, err
	}
	node, ok := names[ws.NodeID]
	if !ok {
		return node, notFound("workspace")
	}
	return node, nil
}
