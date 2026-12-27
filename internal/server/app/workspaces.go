package app

import (
	"context"

	"gpuworks.ai/gpuworks/internal/server/serverconfig"
	"gpuworks.ai/gpuworks/internal/server/store"
	"gpuworks.ai/gpuworks/internal/server/workspace"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsentry"
)

// workspaces are the compute containers and the way into them.
type workspaces struct {
	*workspace.Service
	serveSSH func(ctx context.Context)
}

// newWorkspaces builds the compute containers and their SSH gateway (ADR 0173).
func (a *App) newWorkspaces(st *store.Store, master string) *workspace.Service {
	var entry wsentry.Addresses
	entry.SSHHost, entry.SSHPort = a.cfg.Workspaces.SSHEndpoint(a.settings.host)
	service := workspace.New(workspace.Config{Store: st, InTenant: workspace.InTenant(st.InTenant), Nodes: a.hub, Metrics: a.obs.fan, Entry: entry, Log: a.log,
		ServerPorts: func() []int { return serverconfig.Ports(a.cfg.bindings()) }})
	a.hub.SetWorkspaces(service)
	a.workspaces = workspaces{Service: service, serveSSH: func(ctx context.Context) {
		wsentry.ServeSSH(ctx, a.cfg.Workspaces.SSHListen, master, wsentry.SSHAccess{Containers: service, Accounts: st}, a.log)
	}}
	return service
}
