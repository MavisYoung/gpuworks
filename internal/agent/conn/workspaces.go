package conn

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"time"

	"github.com/libp2p/go-yamux/v5"

	"gpuworks.ai/gpuworks/internal/proto"
)

// Workspaces is the node's compute containers as the connection serves them.
// It persists across reconnects, like Handlers.
type Workspaces interface {
	// Supported: the node can run workspaces (proto.CapWorkspaces).
	Supported(ctx context.Context) bool
	ApplySync(ctx context.Context, specs []proto.Workspace, network *proto.WorkspaceNetwork)
	ApplyUpdate(ctx context.Context, specs []proto.Workspace, network *proto.WorkspaceNetwork)
	// DialTunnel connects inside the container of workspace id; the reply's
	// code is empty exactly when a connection is returned.
	DialTunnel(ctx context.Context, id string, port int) (net.Conn, proto.WorkspaceTunnelReply)
	TerminalSession(ctx context.Context, ref string) ([]string, func(context.Context) error, error)
	StreamLogs(ctx context.Context, id string, follow bool, w io.Writer) error
	// VolumeFiles serves proto.RPCWorkspaceVolumeFiles.
	VolumeFiles(p proto.WorkspaceVolumeFilesParams) (proto.WorkspaceVolumeFilesResult, error)
}

// WithWorkspaces makes the connection serve w; without it the node offers no
// workspaces.
func (c *Conn) WithWorkspaces(w Workspaces) *Conn {
	c.workspaces = w
	return c
}

// syncWorkspaces runs before the instances' sync: the cards running
// workspaces hold are then this agent's own by the time the engine's are
// known, and the card occupancy never reads them as somebody else's.
func (c *Conn) syncWorkspaces(ctx context.Context, ds proto.DesiredState) {
	if c.workspaces != nil {
		c.workspaces.ApplySync(ctx, ds.Workspaces, ds.WorkspaceNetwork)
	}
}

func (c *Conn) updateWorkspaces(ctx context.Context, su proto.StateUpdate) {
	if c.workspaces != nil && (len(su.Workspaces) > 0 || su.WorkspaceNetwork != nil) {
		c.workspaces.ApplyUpdate(ctx, su.Workspaces, su.WorkspaceNetwork)
	}
}

// namesWorkspace reports whether ref is a workspace's ID or its container's
// name: such a ref is served by the workspaces and nothing else.
func namesWorkspace(ref string) bool {
	return proto.ValidWorkspaceID(ref) || strings.HasPrefix(ref, proto.WorkspaceContainerPrefix)
}

// rpc answers a short action: the workspaces' own here, anything else in the
// node's handlers.
func (c *Conn) rpc(ctx context.Context, method string, params json.RawMessage) (any, error) {
	if method != proto.RPCWorkspaceVolumeFiles {
		return c.handlers.OnRPC(ctx, method, params)
	}
	if c.workspaces == nil {
		return nil, proto.UnknownRPCMethod(method)
	}
	var p proto.WorkspaceVolumeFilesParams
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, err
	}
	return c.workspaces.VolumeFiles(p)
}

// logSource is what serves the logs of ref, nil for nothing.
func (c *Conn) logSource(ref string) func(context.Context, string, bool, io.Writer) error {
	switch {
	case proto.ValidWorkspaceID(ref):
		if c.workspaces == nil {
			return nil
		}
		return c.workspaces.StreamLogs
	case c.handlers == nil:
		return nil
	}
	return c.handlers.StreamLogs
}

// workspaceDialTimeout bounds the connection into a container.
const workspaceDialTimeout = 10 * time.Second

// handleWorkspaceTunnel connects first, answers one reply line, then copies
// both ways. Each direction's end is passed on as a half-close; a failure of
// either ends both.
func (c *Conn) handleWorkspaceTunnel(ctx context.Context, hdr proto.StreamHeader, stream *yamux.Stream) {
	defer stream.Close()
	var inner net.Conn
	reply := proto.WorkspaceTunnelReply{Code: proto.ErrorWorkspaceNotRunning, Message: "this agent runs no workspaces"}
	if c.workspaces != nil {
		dialCtx, cancel := context.WithTimeout(ctx, workspaceDialTimeout)
		inner, reply = c.workspaces.DialTunnel(dialCtx, hdr.Ref, hdr.Port)
		cancel()
	}
	if inner != nil {
		defer inner.Close()
	}
	line, err := json.Marshal(reply)
	if err != nil {
		return
	}
	if _, err := stream.Write(append(line, '\n')); err != nil || inner == nil {
		return
	}
	bridge(stream, inner)
}

// bridge copies between a and b until both directions ended.
func bridge(a, b net.Conn) {
	done := make(chan struct{})
	forward := func(dst, src net.Conn) {
		_, err := io.Copy(dst, src)
		half, ok := dst.(interface{ CloseWrite() error })
		if err == nil && ok {
			err = half.CloseWrite()
		}
		if (err != nil && !errors.Is(err, net.ErrClosed)) || !ok {
			// The other direction cannot finish on its own.
			_ = a.Close()
			_ = b.Close()
		}
	}
	go func() {
		defer close(done)
		forward(b, a)
	}()
	forward(a, b)
	<-done
}
