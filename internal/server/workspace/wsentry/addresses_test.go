package wsentry

import (
	"testing"

	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

func TestSSHCommands(t *testing.T) {
	ws := wsrow.Workspace{ID: "ws-0123456789ab"}
	command, config := Addresses{SSHHost: "gpu.example.com", SSHPort: "2222"}.SSH(ws)
	if command != "ssh -J gw@gpu.example.com:2222 root@ws-0123456789ab" {
		t.Errorf("command = %q", command)
	}
	if want := "Host ws-0123456789ab\n  HostName ws-0123456789ab\n  User root\n  ProxyJump gw@gpu.example.com:2222\n"; config != want {
		t.Errorf("config = %q", config)
	}
	if command, _ := (Addresses{SSHHost: "fd00::5", SSHPort: "2222"}).SSH(ws); command != "ssh -J gw@[fd00::5]:2222 root@ws-0123456789ab" {
		t.Errorf("IPv6 command = %q", command)
	}
	if command, config := (Addresses{}).SSH(ws); command != "" || config != "" {
		t.Errorf("without a gateway: %q %q", command, config)
	}
}
