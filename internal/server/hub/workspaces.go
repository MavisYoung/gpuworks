package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"time"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/planning"
)

// Workspaces is the compute container service as sessions use it. The hub
// carries its messages and knows none of its rules.
type Workspaces interface {
	// NodeState is the workspace part of a node's full desired state.
	NodeState(nodeID uint) ([]proto.Workspace, *proto.WorkspaceNetwork, error)
	// HandleStatus takes a node's report, in the order the node sent them.
	HandleStatus(nodeID uint, st proto.WorkspaceStatus) error
}

// SetWorkspaces wires the compute containers. Call it before the hub serves;
// unset, nodes are told of none and their reports are dropped.
func (h *Hub) SetWorkspaces(w Workspaces) { h.workspaces = w }

// addWorkspaces completes a full replay. A failure stops the replay: a list
// that is absent would read as "none".
func (s *Session) addWorkspaces(nodeID uint, ds *proto.DesiredState) error {
	if s.hub.workspaces == nil || !s.HasCap(proto.CapWorkspaces) {
		return nil
	}
	var err error
	if ds.Workspaces, ds.WorkspaceNetwork, err = s.hub.workspaces.NodeState(nodeID); err != nil {
		return fmt.Errorf("read the compute containers of node %s: %w", s.NodeUUID, err)
	}
	return nil
}

func (s *Session) handleWorkspaceStatus(raw json.RawMessage) {
	var st proto.WorkspaceStatus
	if err := json.Unmarshal(raw, &st); err != nil {
		s.hub.log.Warn("bad status.workspace", "node", s.NodeUUID, "err", err)
		return
	}
	if s.hub.workspaces == nil {
		return
	}
	s.submitReport(func() {
		if _, err := s.applyCurrent(func(nodeID uint) error { return s.hub.workspaces.HandleStatus(nodeID, st) }); err != nil {
			s.hub.log.Warn("apply status.workspace", "node", s.NodeUUID, "workspace", st.ID, "err", err)
		}
	})
}

// ImagePullPlan is where a node pulls image from now, in order.
func (h *Hub) ImagePullPlan(nodeID uint, image string) ([]proto.ImagePullCandidate, error) {
	node, err := h.store.NodeByID(nodeID)
	if err != nil {
		return nil, err
	}
	return planning.PullCandidatesFor(h.store, h.nodeResolver(), node, image, h.store.ImageCopies(image, nil))
}

// WorkspaceTunnelError is a node's refusal to connect into a workspace.
type WorkspaceTunnelError struct{ Reply proto.WorkspaceTunnelReply }

func (e *WorkspaceTunnelError) Error() string {
	return "connect into the compute container: " + e.Reply.Code + ": " + e.Reply.Message
}

// TunnelCode is the node's code (proto.ErrorWorkspace*), for who does not
// import the hub.
func (e *WorkspaceTunnelError) TunnelCode() string { return e.Reply.Code }

// workspaceReplyTimeout is how long the node may take to connect and answer.
// It is longer than the agent's own limit for the connection.
const workspaceReplyTimeout = 15 * time.Second

// OpenWorkspaceTunnel connects to a TCP port inside workspace id on a node.
// The node's refusal is a *WorkspaceTunnelError. It rides an agent reconnect
// like OpenTunnel.
func (h *Hub) OpenWorkspaceTunnel(ctx context.Context, nodeUUID, id string, port int) (net.Conn, error) {
	conn, err := h.openTunnel(ctx, nodeUUID, proto.StreamHeader{Kind: proto.StreamWorkspaceTunnel, Ref: id, Port: port})
	if err != nil {
		return nil, err
	}
	reply, err := readWorkspaceReply(ctx, conn)
	if err == nil && reply.Code != "" {
		err = &WorkspaceTunnelError{Reply: reply}
	}
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

// maxWorkspaceReply bounds the reply line.
const maxWorkspaceReply = 4 << 10

// readWorkspaceReply reads the reply line and not a byte more: what follows
// is the container's. ctx ends the wait.
func readWorkspaceReply(ctx context.Context, conn net.Conn) (reply proto.WorkspaceTunnelReply, err error) {
	ctx, cancel := context.WithTimeout(ctx, workspaceReplyTimeout)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { _ = conn.SetReadDeadline(time.Unix(1, 0)) })
	defer func() {
		if !stop() && err == nil {
			// The deadline is set or about to be: the connection is no good.
			err = ctx.Err()
		}
	}()
	line, one := make([]byte, 0, 128), make([]byte, 1)
	for {
		if _, err := conn.Read(one); err != nil {
			return reply, errors.Join(fmt.Errorf("read the node's answer: %w", err), ctx.Err())
		}
		if one[0] == '\n' {
			break
		}
		if line = append(line, one[0]); len(line) > maxWorkspaceReply {
			return reply, errors.New("the node's answer is too long")
		}
	}
	if err := json.Unmarshal(line, &reply); err != nil {
		return reply, fmt.Errorf("parse the node's answer: %w", err)
	}
	return reply, nil
}
