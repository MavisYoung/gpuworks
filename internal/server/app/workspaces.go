package app

import (
	"gpuworks.ai/gpuworks/internal/server/serverconfig"
	"gpuworks.ai/gpuworks/internal/server/store"
	"gpuworks.ai/gpuworks/internal/server/workspace"
)

// newWorkspaces builds the compute containers (ADR 0173).
func (a *App) newWorkspaces(st *store.Store) *workspace.Service {
	a.workspaces = workspace.New(workspace.Config{Store: st, InTenant: workspace.InTenant(st.InTenant), Nodes: a.hub, Metrics: a.obs.fan, Log: a.log,
		ServerPorts: func() []int { return serverconfig.Ports(a.cfg.bindings()) }})
	a.hub.SetWorkspaces(a.workspaces)
	return a.workspaces
}
