package store

import (
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// WorkspacePolicy returns the site's compute container policy; a missing or
// refused value is the default, which opens no node.
func (s *Store) WorkspacePolicy() wsrow.Policy {
	if raw := s.GetSetting(SettingWorkspaces); raw != "" {
		policy, _ := wsrow.DecodePolicy(raw)
		return policy
	}
	return wsrow.DefaultPolicy()
}
