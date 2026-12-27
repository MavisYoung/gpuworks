package wsentry

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/messages"
	"gpuworks.ai/gpuworks/internal/server/portgateway"
	"gpuworks.ai/gpuworks/internal/server/serverconfig"
	"gpuworks.ai/gpuworks/internal/server/workspace"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// Addresses tells users where the ways in are. The zero value is a site that
// has none.
type Addresses struct {
	// SSHHost and SSHPort are the gateway as users reach it.
	SSHHost, SSHPort string
	// HTTP is where HTTP ports are, Keys what signs browsers in to the
	// private ones.
	HTTP serverconfig.HTTPEntry
	Keys *portgateway.Keys
}

var _ workspace.Entry = Addresses{}

// gatewayUser is what the commands name for the gateway, which looks at the
// key alone; loginUser is the account inside the container.
const (
	gatewayUser = "gw"
	loginUser   = "root"
)

// SSH is the command that logs in to ws and the ssh_config lines for editors.
func (a Addresses) SSH(ws wsrow.Workspace) (command, config string) {
	if a.SSHHost == "" {
		return "", ""
	}
	host := a.SSHHost
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	jump := fmt.Sprintf("%s@%s:%s", gatewayUser, host, a.SSHPort)
	return fmt.Sprintf("ssh -J %s %s@%s", jump, loginUser, ws.ID),
		fmt.Sprintf("Host %s\n  HostName %s\n  User %s\n  ProxyJump %s\n", ws.ID, ws.ID, loginUser, jump)
}

// Port is the URL of an HTTP port of a running workspace. Other ports are not
// reachable from outside but through SSH.
func (a Addresses) Port(ws wsrow.Workspace, p wsrow.Port) (address, unavailable string) {
	host := a.HTTP.Host
	port := strconv.Itoa(p.EntryPort)
	switch {
	case a.HTTP.Scheme == "" || p.Protocol != wsrow.PortHTTP:
		return "", messages.ErrorWorkspaceEntryOff
	case ws.State != proto.WorkspaceRunning:
		return "", ""
	case a.HTTP.Domain != "":
		host, port = portgateway.Target{Container: ws.ID, Port: p.Port}.Label()+"."+a.HTTP.Domain, a.HTTP.Port
	case p.EntryPort < a.HTTP.First || p.EntryPort > a.HTTP.Last:
		return "", messages.ErrorWorkspaceEntryWaiting
	}
	if port != "" {
		host = net.JoinHostPort(host, port)
	}
	return (&url.URL{Scheme: a.HTTP.Scheme, Host: host, Path: "/"}).String(), ""
}

// Ticket is where the browser of login posts the ticket for a private port.
func (a Addresses) Ticket(ws wsrow.Workspace, p wsrow.Port, login string) (address, ticket string) {
	address, unavailable := a.Port(ws, p)
	if address == "" || unavailable != "" {
		return "", ""
	}
	return strings.TrimSuffix(address, "/") + portgateway.EnterPath, a.Keys.Ticket(portgateway.Target{Container: ws.ID, Port: p.Port}, login)
}
