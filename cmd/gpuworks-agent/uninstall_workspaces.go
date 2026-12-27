package main

import (
	"path/filepath"

	"gpuworks.ai/gpuworks/internal/agent/runtime/nerdctl"
	"gpuworks.ai/gpuworks/internal/proto"
)

// Uninstalling keeps compute containers: their writable layers are users'
// files. The agent's records of them say whether to mention it.

// keptWorkspaces is what to say about compute containers of the installation
// at state, "" when it has none.
func keptWorkspaces(state string) string {
	records, err := filepath.Glob(filepath.Join(state, "workspaces", "ws-*.json"))
	if err != nil || len(records) == 0 {
		return ""
	}
	filter := " ps -a --filter name=" + proto.WorkspaceContainerPrefix
	return "Compute containers and their files are kept. List them with: docker" + filter +
		" (containerd: nerdctl -n " + nerdctl.Namespace + filter + ")"
}
