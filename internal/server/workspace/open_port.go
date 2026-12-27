package workspace

import (
	"context"
	"slices"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/api/dto"
	"gpuworks.ai/gpuworks/internal/server/messages"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// OpenPort is how the browser of login, a console session of c, gets to an
// HTTP port of workspace id: its address, and for a private one the ticket that
// lets it in.
func (s *Service) OpenPort(c Caller, login, id string, port int) (wsrow.Workspace, dto.WorkspacePortOpen, error) {
	var out dto.WorkspacePortOpen
	ws, err := s.Allow(c, id, ActionOpenPort)
	if err != nil {
		return ws, out, err
	}
	p, ok := httpPort(ws, port)
	if !ok {
		return ws, out, notFound("port")
	}
	address, unavailable := s.Entry.Port(ws, p)
	if unavailable != "" {
		return ws, out, messages.NewProductError(unavailable, "the port has no address outside the container", nil)
	}
	if s.Store.WorkspacePolicy().Public(p) {
		return ws, dto.WorkspacePortOpen{URL: address}, nil
	}
	out.URL, out.Ticket = s.Entry.Ticket(ws, p, login)
	return ws, out, nil
}

func httpPort(ws wsrow.Workspace, port int) (wsrow.Port, bool) {
	i := slices.IndexFunc(ws.Ports, func(p wsrow.Port) bool { return p.Port == port && p.Protocol == wsrow.PortHTTP })
	if i < 0 {
		return wsrow.Port{}, false
	}
	return ws.Ports[i], true
}

// PublicPort reports whether an HTTP port of workspace id is open to everybody;
// wsrow.ErrNotFound unless the workspace runs and declares it.
func (s *Service) PublicPort(id string, port int) (bool, error) {
	ws, err := s.Store.GetWorkspaceAcrossTenants(id)
	if err != nil {
		return false, err
	}
	p, ok := httpPort(ws, port)
	if !ok || ws.State != proto.WorkspaceRunning {
		return false, wsrow.ErrNotFound
	}
	return s.Store.WorkspacePolicy().Public(p), nil
}

// assignEntryPorts gives the ports of running workspaces their ports of the
// site's pool.
func (s *Service) assignEntryPorts(ctx context.Context) {
	if s.EntryPool != (wsrow.PortRange{}) {
		s.warn(ctx, "give the ports of compute containers their addresses", s.Store.AssignWorkspaceEntryPortsAcrossTenants(s.EntryPool))
	}
}
