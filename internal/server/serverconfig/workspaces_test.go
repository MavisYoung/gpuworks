package serverconfig

import (
	"net"
	"strings"
	"testing"
)

func TestWorkspacesSection(t *testing.T) {
	server := Listen{Console: []string{"10.0.0.5:8800"}}
	machine := Host{RouteIP: func() (net.IP, error) { return net.ParseIP("10.0.0.5"), nil }}
	for name, tc := range map[string]struct {
		w          Workspaces
		refused    string
		host, port string
	}{
		"absent":              {},
		"one address":         {w: Workspaces{SSHListen: []string{"10.0.0.6:2222"}}, host: "10.0.0.6", port: "2222"},
		"every address":       {w: Workspaces{SSHListen: []string{"0.0.0.0:2222"}}, host: "10.0.0.5", port: "2222"},
		"a domain":            {w: Workspaces{SSHListen: []string{"0.0.0.0:2222"}, SSHAddress: "ssh.example.com:22"}, host: "ssh.example.com", port: "22"},
		"not an IP":           {w: Workspaces{SSHListen: []string{"ssh.example.com:2222"}}, refused: "not an IP"},
		"the console's port":  {w: Workspaces{SSHListen: []string{"0.0.0.0:8800"}}, refused: "8800"},
		"address, no gateway": {w: Workspaces{SSHAddress: "ssh.example.com:22"}, refused: "ssh_listen"},
		"address, no port":    {w: Workspaces{SSHListen: []string{"0.0.0.0:2222"}, SSHAddress: "ssh.example.com"}, refused: "host:port"},
	} {
		t.Run(name, func(t *testing.T) {
			err := tc.w.Validate(server)
			if tc.refused != "" {
				if err == nil || !strings.Contains(err.Error(), tc.refused) {
					t.Fatalf("err = %v, want %q", err, tc.refused)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if host, port := tc.w.SSHEndpoint(machine); host != tc.host || port != tc.port {
				t.Fatalf("endpoint = %s %s, want %s %s", host, port, tc.host, tc.port)
			}
		})
	}
}
