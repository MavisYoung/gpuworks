package conn

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"testing"

	"github.com/libp2p/go-yamux/v5"

	"gpuworks.ai/gpuworks/internal/proto"
)

type fakeWorkspaces struct {
	Workspaces
	dial  func(id string, port int) (net.Conn, proto.WorkspaceTunnelReply)
	calls []string
}

func (f *fakeWorkspaces) DialTunnel(_ context.Context, id string, port int) (net.Conn, proto.WorkspaceTunnelReply) {
	return f.dial(id, port)
}

func (f *fakeWorkspaces) ApplySync(context.Context, []proto.Workspace, *proto.WorkspaceNetwork) {
	f.calls = append(f.calls, "sync")
}

func (f *fakeWorkspaces) ApplyUpdate(context.Context, []proto.Workspace, *proto.WorkspaceNetwork) {
	f.calls = append(f.calls, "update")
}

func (f *fakeWorkspaces) TerminalSession(_ context.Context, ref string) ([]string, func(context.Context) error, error) {
	return []string{"workspace-shell", ref}, nil, nil
}

// tunnel runs handleWorkspaceTunnel over a yamux pair and returns the
// server's end and the reply line.
func tunnel(t *testing.T, c *Conn) (*yamux.Stream, *bufio.Reader, proto.WorkspaceTunnelReply) {
	t.Helper()
	left, right := net.Pipe()
	client, err := yamux.Client(left, yamux.DefaultConfig(), nil)
	if err != nil {
		t.Fatal(err)
	}
	server, err := yamux.Server(right, yamux.DefaultConfig(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close(); _ = server.Close() })
	peer, err := server.OpenStream(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		accepted, err := client.AcceptStream()
		if err == nil {
			c.handleWorkspaceTunnel(context.Background(), proto.StreamHeader{Ref: "ws-0123456789ab", Port: 22}, accepted)
		}
	}()
	// A yamux stream is announced by its first frame.
	if _, err := peer.Write(nil); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(peer)
	line, err := reader.ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	var reply proto.WorkspaceTunnelReply
	if err := json.Unmarshal(line, &reply); err != nil {
		t.Fatal(err)
	}
	return peer, reader, reply
}

func TestAWorkspaceTunnelCopiesBothWaysAndHalfCloses(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		server, err := listener.Accept()
		if err != nil {
			return
		}
		defer server.Close()
		// Answers only once the client has finished sending.
		request, _ := io.ReadAll(server)
		_, _ = server.Write(append([]byte("got "), request...))
	}()
	f := &fakeWorkspaces{dial: func(id string, port int) (net.Conn, proto.WorkspaceTunnelReply) {
		if id != "ws-0123456789ab" || port != 22 {
			t.Errorf("dialled %s:%d", id, port)
		}
		inner, err := net.Dial("tcp", listener.Addr().String())
		if err != nil {
			t.Error(err)
		}
		return inner, proto.WorkspaceTunnelReply{}
	}}
	peer, reader, reply := tunnel(t, (&Conn{log: slog.New(slog.DiscardHandler)}).WithWorkspaces(f))
	if reply.Code != "" {
		t.Fatalf("reply = %+v", reply)
	}
	if _, err := peer.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if err := peer.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(reader)
	if err != nil || string(got) != "got hello" {
		t.Fatalf("read %q, %v", got, err)
	}
}

func TestARefusedWorkspaceTunnelSaysWhyAndCloses(t *testing.T) {
	refused := &fakeWorkspaces{dial: func(string, int) (net.Conn, proto.WorkspaceTunnelReply) {
		return nil, proto.WorkspaceTunnelReply{Code: proto.ErrorWorkspacePortRefused}
	}}
	for code, c := range map[string]*Conn{
		proto.ErrorWorkspacePortRefused: (&Conn{}).WithWorkspaces(refused),
		proto.ErrorWorkspaceNotRunning:  {},
	} {
		_, reader, reply := tunnel(t, c)
		if reply.Code != code {
			t.Fatalf("reply = %+v, want %s", reply, code)
		}
		if _, err := reader.ReadByte(); err != io.EOF {
			t.Fatalf("after a refusal: %v", err)
		}
	}
}

// A workspace's ref never reaches the handlers, which would open any
// container by that name.
func TestAWorkspaceRefIsServedByTheWorkspacesOnly(t *testing.T) {
	handlers := &ownedTerminalHandlers{}
	c := &Conn{handlers: handlers}
	for _, ref := range []string{"ws-0123456789ab", "gwws-ws-0123456789ab", "gwws-anything"} {
		if _, _, err := c.containerTerminal(t.Context(), ref); err == nil || handlers.fallback {
			t.Fatalf("%s without workspaces: %v", ref, err)
		}
	}
	c.WithWorkspaces(&fakeWorkspaces{})
	argv, _, err := c.containerTerminal(t.Context(), "ws-0123456789ab")
	if err != nil || argv[0] != "workspace-shell" || handlers.fallback {
		t.Fatalf("argv = %v, %v", argv, err)
	}
}

func TestStateReachesTheWorkspaces(t *testing.T) {
	f := &fakeWorkspaces{}
	c := (&Conn{}).WithWorkspaces(f)
	c.syncWorkspaces(t.Context(), proto.DesiredState{})
	c.updateWorkspaces(t.Context(), proto.StateUpdate{})
	c.updateWorkspaces(t.Context(), proto.StateUpdate{Workspaces: []proto.Workspace{{ID: "ws-0123456789ab"}}})
	c.updateWorkspaces(t.Context(), proto.StateUpdate{WorkspaceNetwork: &proto.WorkspaceNetwork{}})
	if len(f.calls) != 3 || f.calls[0] != "sync" || f.calls[1] != "update" {
		t.Fatalf("calls = %v", f.calls)
	}
}

func (f *fakeWorkspaces) VolumeFiles(p proto.WorkspaceVolumeFilesParams) (proto.WorkspaceVolumeFilesResult, error) {
	f.calls = append(f.calls, p.VolumeID+" "+p.Want)
	return proto.WorkspaceVolumeFilesResult{Done: true}, nil
}

func TestVolumeFilesAreAskedOfTheWorkspaces(t *testing.T) {
	const params = `{"storage_id":2,"volume_id":"vol-0123456789ab","want":"in_trash"}`
	if _, err := (&Conn{}).rpc(t.Context(), proto.RPCWorkspaceVolumeFiles, []byte(params)); err == nil {
		t.Fatal("answered without workspaces")
	}
	f := &fakeWorkspaces{}
	c := (&Conn{}).WithWorkspaces(f)
	got, err := c.rpc(t.Context(), proto.RPCWorkspaceVolumeFiles, []byte(params))
	if err != nil || got != (proto.WorkspaceVolumeFilesResult{Done: true}) || len(f.calls) != 1 || f.calls[0] != "vol-0123456789ab in_trash" {
		t.Fatalf("answered %v, %v after %v", got, err, f.calls)
	}
	if _, err := c.rpc(t.Context(), proto.RPCWorkspaceVolumeFiles, []byte(`[]`)); err == nil {
		t.Fatal("a malformed request was answered")
	}
}
