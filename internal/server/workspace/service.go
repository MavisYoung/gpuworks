package workspace

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"gpuworks.ai/gpuworks/internal/server/api/dto"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// Config wires a Service; every field but Log and Now is required.
type Config struct {
	Store Store
	// InTenant is a tenant's part of Store.
	InTenant func(tenantID uint) TenantStore
	Nodes    Nodes
	Metrics  Metrics
	Entry    Entry // nil while the site has none
	// EntryPool are the server's ports the HTTP ports of workspaces are
	// reached at, none when each has a host name.
	EntryPool wsrow.PortRange
	// ServerPorts are the server's own TCP ports. Workspaces may reach them
	// on any node: the server may run on it, and elsewhere nothing answers.
	ServerPorts func() []int
	Log         *slog.Logger
	Now         func() time.Time
}

// InTenant is a store's own InTenant as Config wants it, whatever types the
// store gives a tenant's ID and part.
func InTenant[ID ~uint, T TenantStore](of func(ID) T) func(tenantID uint) TenantStore {
	return func(tenantID uint) TenantStore { return of(ID(tenantID)) }
}

// WritesIn is InTenant for Caller.Writes.
func WritesIn[ID ~uint, T TenantWrites](of func(ID) T) func(tenantID uint) TenantWrites {
	return func(tenantID uint) TenantWrites { return of(ID(tenantID)) }
}

// Service answers for compute containers. What it keeps in memory can be lost
// at any time: the last look at the fleet and the nodes' last measurements.
type Service struct {
	Config
	fleet *fleetView
	live  *liveReports
}

// New makes a Service.
func New(c Config) *Service {
	if c.Log == nil {
		c.Log = slog.Default()
	}
	if c.Entry == nil {
		c.Entry = noEntry{}
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	return &Service{Config: c, fleet: newFleetView(c.nodes, c.Now), live: newLiveReports()}
}

// WithStore is s over another handle of the same store, sharing what s keeps
// in memory: Run writes through the leader term's.
func (s *Service) WithStore(st Store, inTenant func(uint) TenantStore) *Service {
	out := *s
	out.Store, out.InTenant = st, inTenant
	return &out
}

// Find is workspace id when c may see it: its own, or one it administers.
// Another's reads as missing, so that an ID tells nothing.
func (s *Service) Find(c Caller, id string) (wsrow.Workspace, error) {
	var ws wsrow.Workspace
	var err error
	if c.PlatformAdmin {
		ws, err = s.Store.GetWorkspaceAcrossTenants(id)
	} else {
		ws, err = s.InTenant(c.TenantID).Workspace(id)
	}
	if err != nil {
		return ws, refusal(ws, err)
	}
	if !c.Reaches(ws) {
		return wsrow.Workspace{}, notFound("workspace")
	}
	return ws, nil
}

// Allow is Find for a caller about to do a to it.
func (s *Service) Allow(c Caller, id string, a Action) (wsrow.Workspace, error) {
	ws, err := s.Find(c, id)
	if err != nil {
		return ws, err
	}
	if slices.Contains(Actions(c, ws), a) {
		return ws, nil
	}
	return ws, stateConflict(ws)
}

// Row is a workspace as the service hands it on; Show renders it.
type Row = wsrow.Workspace

// VolumeRow is a data volume likewise; ShowVolumes renders it.
type VolumeRow = wsrow.Volume

// ListQuery asks for a page of workspaces.
type ListQuery struct {
	// Mine narrows an administrator's list to the caller's own.
	Mine   bool
	State  string // "" for all
	Offset int
	Limit  int
}

// List is a page of the workspaces c may see, newest first, and how many there
// are.
func (s *Service) List(c Caller, q ListQuery) ([]dto.Workspace, int64, error) {
	f := wsrow.Filter{State: q.State, Offset: q.Offset, Limit: q.Limit}
	if q.Mine || !c.administers(c.TenantID) {
		f.UserID = c.UserID
	}
	list := s.Store.ListWorkspacesAcrossTenants
	if !c.PlatformAdmin || q.Mine {
		list = s.InTenant(c.TenantID).Workspaces
	}
	rows, total, err := list(f)
	if err != nil {
		return nil, 0, err
	}
	out, err := s.Show(c, rows...)
	return out, total, err
}

// quota is an account's own quota, or the site's.
func (s *Service) quota(tenantID, userID uint, p wsrow.Policy) (wsrow.Quota, error) {
	q, own, err := s.InTenant(tenantID).WorkspaceQuota(userID)
	if err != nil || own {
		return q, err
	}
	return p.Quota(), nil
}

// warn logs a background failure; the pass that met it is repeated.
func (s *Service) warn(ctx context.Context, what string, err error, args ...any) {
	if err != nil && !errors.Is(err, context.Canceled) {
		s.Log.WarnContext(ctx, what, append(args, "err", err)...)
	}
}
