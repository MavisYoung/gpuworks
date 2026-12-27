package workspace

import (
	"time"

	"gpuworks.ai/gpuworks/internal/server/api/dto"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// Stop stops a workspace; one that waits for cards leaves the queue.
func (s *Service) Stop(c Caller, id string) (wsrow.Workspace, error) {
	return s.change(c, id, ActionStop, func(t TenantWrites, _ wsrow.Workspace) (wsrow.Workspace, error) {
		return t.StopWorkspace(id, "", "")
	})
}

// Restart starts the container again with the cards it holds.
func (s *Service) Restart(c Caller, id string) (wsrow.Workspace, error) {
	return s.change(c, id, ActionRestart, func(t TenantWrites, _ wsrow.Workspace) (wsrow.Workspace, error) {
		return t.RestartWorkspace(id)
	})
}

// Delete removes the container and its files; its data volume and saved
// images stay. It reports whether it is gone already.
func (s *Service) Delete(c Caller, id string) (gone bool, err error) {
	_, err = s.change(c, id, ActionDelete, func(t TenantWrites, ws wsrow.Workspace) (wsrow.Workspace, error) {
		var err error
		gone, err = t.DeleteWorkspace(id)
		return ws, err
	})
	return gone, err
}

// Save saves the container as an image named name.
func (s *Service) Save(c Caller, id, name string) (wsrow.Workspace, error) {
	if err := checkName("name", name); err != nil {
		return wsrow.Workspace{}, err
	}
	return s.change(c, id, ActionSave, func(t TenantWrites, _ wsrow.Workspace) (wsrow.Workspace, error) {
		return t.RequestWorkspaceSnapshot(id, name)
	})
}

// Keep puts the idle stop off for hours, at most the site's limit.
func (s *Service) Keep(c Caller, id string, hours int) (wsrow.Workspace, error) {
	if hours < 1 || hours > s.Store.WorkspacePolicy().MaxKeepHours {
		return wsrow.Workspace{}, invalid("hours", ReasonRange)
	}
	until := s.Now().UTC().Add(time.Duration(hours) * time.Hour)
	return s.change(c, id, ActionKeep, func(t TenantWrites, _ wsrow.Workspace) (wsrow.Workspace, error) {
		return t.KeepWorkspaceUntil(id, &until)
	})
}

// AddPort declares a port; the container needs no restart.
func (s *Service) AddPort(c Caller, id string, req dto.WorkspacePortRequest) (wsrow.Workspace, error) {
	p, err := Port(req)
	if err != nil {
		return wsrow.Workspace{}, err
	}
	if err := publicAllowed(s.Store.WorkspacePolicy(), p); err != nil {
		return wsrow.Workspace{}, err
	}
	return s.change(c, id, ActionPorts, func(t TenantWrites, ws wsrow.Workspace) (wsrow.Workspace, error) {
		if len(ws.Ports) >= MaxPorts {
			return ws, invalid("ports", ReasonTooMany)
		}
		return t.AddWorkspacePort(id, p)
	})
}

// RemovePort takes a declared port back.
func (s *Service) RemovePort(c Caller, id string, port int) (wsrow.Workspace, error) {
	return s.change(c, id, ActionPorts, func(t TenantWrites, _ wsrow.Workspace) (wsrow.Workspace, error) {
		return t.RemoveWorkspacePort(id, port)
	})
}

// SetPortVisibility opens a port to everyone or to its owner only.
func (s *Service) SetPortVisibility(c Caller, id string, port int, visibility string) (wsrow.Workspace, error) {
	return s.change(c, id, ActionPorts, func(t TenantWrites, ws wsrow.Workspace) (wsrow.Workspace, error) {
		for _, p := range ws.Ports {
			if p.Port != port {
				continue
			}
			changed, err := Port(dto.WorkspacePortRequest{Port: p.Port, Name: p.Name, Protocol: p.Protocol, Visibility: visibility})
			if err != nil {
				return ws, err
			}
			if err := publicAllowed(s.Store.WorkspacePolicy(), changed); err != nil {
				return ws, err
			}
			return t.SetWorkspacePortVisibility(id, port, changed.Visibility)
		}
		return ws, notFound("port")
	})
}

// change checks that c may do a to workspace id and does it.
func (s *Service) change(c Caller, id string, a Action, do func(TenantWrites, wsrow.Workspace) (wsrow.Workspace, error)) (wsrow.Workspace, error) {
	ws, err := s.Allow(c, id, a)
	if err != nil {
		return ws, err
	}
	out, err := do(c.Writes(ws.TenantID), ws)
	return out, refusal(ws, err)
}
