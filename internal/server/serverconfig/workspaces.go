package serverconfig

import (
	"fmt"
	"net"
	"strconv"
)

// Workspaces is the workspaces section: the ways into compute containers from
// outside (ADR 0173). Without it there is no SSH gateway.
type Workspaces struct {
	// SSHListen are the IP:port addresses the SSH gateway accepts on.
	SSHListen []string `yaml:"ssh_listen,omitempty"`
	// SSHAddress is the host:port users type when it is not an address of
	// SSHListen: a domain, a virtual IP or a forwarded port.
	SSHAddress string `yaml:"ssh_address,omitempty"`
}

// Validate checks the addresses, and that the gateway does not take a port the
// server listens on already.
func (w Workspaces) Validate(server Listen) error {
	taken := map[int]bool{}
	for _, port := range Ports(Bindings(server)) {
		taken[port] = true
	}
	for _, addr := range w.SSHListen {
		_, raw, err := SplitAddr(addr)
		if err != nil {
			return fmt.Errorf("workspaces.ssh_listen: %w", err)
		}
		if port, err := strconv.Atoi(raw); err != nil || taken[port] {
			return fmt.Errorf("workspaces.ssh_listen: %q: the server listens on port %s itself", addr, raw)
		}
	}
	if w.SSHAddress == "" {
		return nil
	}
	if len(w.SSHListen) == 0 {
		return fmt.Errorf("workspaces.ssh_address needs workspaces.ssh_listen")
	}
	host, raw, err := net.SplitHostPort(w.SSHAddress)
	if port, convErr := strconv.Atoi(raw); err != nil || convErr != nil || host == "" || port < 1 || port > 65535 {
		return fmt.Errorf("workspaces.ssh_address: %q is not host:port", w.SSHAddress)
	}
	return nil
}

// SSHEndpoint is the host and port users reach the gateway at: SSHAddress, or
// the first address it listens on, with the machine's own for a wildcard. ""
// means there is no gateway, or no address to name.
func (w Workspaces) SSHEndpoint(machine Host) (host, port string) {
	if len(w.SSHListen) == 0 {
		return "", ""
	}
	if w.SSHAddress != "" {
		host, port, _ = net.SplitHostPort(w.SSHAddress)
		return host, port
	}
	ip, port, err := SplitAddr(w.SSHListen[0])
	if err == nil && ip.IsUnspecified() {
		ip, err = DetectIP(machine)
	}
	if err != nil {
		return "", ""
	}
	return ip.String(), port
}
