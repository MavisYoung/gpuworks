package wsentry

import (
	"fmt"
	"strings"

	"gpuworks.ai/gpuworks/internal/server/messages"
	"gpuworks.ai/gpuworks/internal/server/workspace"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// Addresses tells users where the ways in are. The zero value is a site that
// has none.
type Addresses struct {
	// SSHHost and SSHPort are the gateway as users reach it.
	SSHHost, SSHPort string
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

// Port says that ports are not reachable from outside.
func (Addresses) Port(wsrow.Workspace, wsrow.Port) (address, unavailable string) {
	return "", messages.ErrorWorkspaceEntryOff
}
