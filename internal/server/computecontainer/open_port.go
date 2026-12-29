package computecontainer

import (
	"context"
	"slices"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/api/dto"
	"gpuworks.ai/gpuworks/internal/server/computecontainer/ccrow"
	"gpuworks.ai/gpuworks/internal/server/messages"
)

// OpenPort is how the browser of login, a console session of c, gets to an HTTP
// port of compute container id: its address, and for one that is not public the
// ticket that lets it in.
func (s *Service) OpenPort(c Caller, login, id string, port int) (ccrow.ComputeContainer, dto.ComputeContainerPortOpen, error) {
	var out dto.ComputeContainerPortOpen
	cc, err := s.Allow(c, id, ActionOpenPort)
	if err != nil {
		return cc, out, err
	}
	p, ok := httpPort(cc, port)
	if !ok {
		return cc, out, notFound("port")
	}
	address, unavailable := s.Entry.Port(cc, p)
	if unavailable != "" {
		return cc, out, messages.NewProductError(unavailable, "the port has no address outside the container", nil)
	}
	if s.Store.ComputeContainerPolicy().Visibility(p) == ccrow.VisibilityPublic {
		return cc, dto.ComputeContainerPortOpen{URL: address}, nil
	}
	out.URL, out.Ticket = s.Entry.Ticket(cc, p, login)
	return cc, out, nil
}

func httpPort(cc ccrow.ComputeContainer, port int) (ccrow.Port, bool) {
	i := slices.IndexFunc(cc.Ports, func(p ccrow.Port) bool { return p.Port == port && p.Protocol == ccrow.PortHTTP })
	if i < 0 {
		return ccrow.Port{}, false
	}
	return cc.Ports[i], true
}

// PortGuard is what an HTTP port of compute container id asks of those who are
// not signed in to the console: nothing when it is public, the password of
// passwordHash when there is one, else they stay out. ccrow.ErrNotFound unless
// the compute container runs and declares the port.
func (s *Service) PortGuard(id string, port int) (public bool, passwordHash string, err error) {
	cc, err := s.Store.GetComputeContainerAcrossTenants(id)
	if err != nil {
		return false, "", err
	}
	p, ok := httpPort(cc, port)
	if !ok || cc.State != proto.ComputeContainerRunning {
		return false, "", ccrow.ErrNotFound
	}
	visibility := s.Store.ComputeContainerPolicy().Visibility(p)
	if visibility == ccrow.VisibilityPassword {
		passwordHash = p.PasswordHash
	}
	return visibility == ccrow.VisibilityPublic, passwordHash, nil
}

// assignEntryPorts gives the ports of running compute containers their ports of the
// site's pool.
func (s *Service) assignEntryPorts(ctx context.Context) {
	pool, unserved := s.Entry.Pool()
	if pool == (ccrow.PortRange{}) {
		return
	}
	s.warn(ctx, "give the ports of compute containers their addresses", s.Store.AssignComputeContainerEntryPortsAcrossTenants(pool, unserved))
}
