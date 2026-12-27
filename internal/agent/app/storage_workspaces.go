package app

import (
	"path/filepath"
	"slices"
	"sync/atomic"
)

// The directories compute containers have bound are in use as an instance's
// mounts are: the storage owner asks for them beside the engine's, both before
// it takes a mount down (mountBusy) and before it forces a hung one off
// (storageUsers).

// workspaceDirsReader returns the host directories bound into workspaces'
// containers; running: only into those that run or are about to.
type workspaceDirsReader func(running bool) []string

// workspaceDirs is the late-bound source of those directories: the storage
// owner is built before the workspace manager.
type workspaceDirs struct {
	read atomic.Pointer[workspaceDirsReader]
}

func (w *workspaceDirs) set(read workspaceDirsReader) { w.read.Store(&read) }

// within reports whether a workspace has bound something at or below dir.
func (w *workspaceDirs) within(dir string, running bool) bool {
	if w == nil {
		return false
	}
	read := w.read.Load()
	return read != nil && slices.ContainsFunc((*read)(running), func(source string) bool {
		return pathWithin(dir, filepath.Clean(source))
	})
}
