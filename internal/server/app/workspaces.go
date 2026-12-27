package app

import (
	"context"

	"gpuworks.ai/gpuworks/internal/server/auth"
	"gpuworks.ai/gpuworks/internal/server/portgateway"
	"gpuworks.ai/gpuworks/internal/server/serverconfig"
	"gpuworks.ai/gpuworks/internal/server/sshgateway"
	"gpuworks.ai/gpuworks/internal/server/sshkeys"
	"gpuworks.ai/gpuworks/internal/server/store"
	"gpuworks.ai/gpuworks/internal/server/workspace"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsentry"
)

// workspaces are the compute containers and the ways into them.
type workspaces struct {
	*workspace.Service
	doors *wsentry.Doors
}

// newWorkspaces builds the compute containers and their doors (ADR 0173).
func (a *App) newWorkspaces(st *store.Store, master string) *workspace.Service {
	entry := wsentry.Addresses{Keys: portgateway.NewKeys(master), HTTP: a.cfg.Workspaces.HTTPEntry(a.settings.host, a.cfg.TLSCertFile != "")}
	entry.SSHHost, entry.SSHPort = a.cfg.Workspaces.SSHEndpoint(a.settings.host)
	service := workspace.New(workspace.Config{Store: st, InTenant: workspace.InTenant(st.InTenant), Nodes: a.hub, Metrics: a.obs.fan, Entry: entry, EntryPool: entry.EntryPool(), Log: a.log,
		ServerPorts: func() []int { return serverconfig.Ports(a.cfg.bindings()) }})
	a.hub.SetWorkspaces(service)
	doors := wsentry.NewDoors(wsentry.Config{Addresses: entry, SSHListen: a.cfg.Workspaces.SSHListen, Master: master, Containers: service, Accounts: st, TLS: a.cfg.listenerTLS,
		Bus: st.Bus, Topics: []string{sshkeys.Topic, store.AccountStateTopic, store.TenantStateTopic}, Log: a.log,
		Record: func(ctx context.Context, login auth.Claims, sess sshgateway.Session) (func(in, out int64), error) {
			return st.RecordSSHSession(ctx, store.SSHLogin{Account: login, Fingerprint: sess.Fingerprint, ClientAddr: sess.RemoteAddr}, sess.Container)
		}})
	a.workspaces = workspaces{Service: service, doors: doors}
	return service
}
