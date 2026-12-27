package workspace

import (
	"time"

	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// A card below idleGPUPercent and a container below idleCPUPercent (of one
// core) are not in use. An open connection does not count as use: an editor
// left open overnight would hold its cards.
const (
	idleGPUPercent = 5.0
	idleCPUPercent = 100.0
)

// Usage is what was measured of a running workspace over the last pass.
type Usage struct {
	// GPUPercent holds one value per card it holds, missing ones left out.
	GPUPercent []float64
	Cards      int
	CPUPercent *float64
}

// inUse reports whether u shows use; known is false when a measurement is
// missing, which never counts as idle.
func (u Usage) inUse() (used, known bool) {
	for _, v := range u.GPUPercent {
		if v >= idleGPUPercent {
			return true, true
		}
	}
	if u.CPUPercent != nil && *u.CPUPercent >= idleCPUPercent {
		return true, true
	}
	return false, u.CPUPercent != nil && len(u.GPUPercent) >= u.Cards
}

// IdleStep is what a pass does about one running workspace.
type IdleStep struct {
	// Set, Since: store Since (nil: in use) as its IdleSince.
	Set   bool
	Since *time.Time
	Stop  bool // now
}

// StopAt is when an idle workspace is stopped, false when it is not idle or
// the policy never stops one.
func StopAt(p wsrow.Policy, ws wsrow.Workspace) (time.Time, bool) {
	if p.Idle() == 0 || ws.IdleSince == nil {
		return time.Time{}, false
	}
	at := ws.IdleSince.Add(p.Idle())
	if ws.KeepUntil != nil && ws.KeepUntil.After(at) {
		at = *ws.KeepUntil
	}
	return at, true
}

// stopsSoon reports whether a stop at at is so near that the owner is told.
func stopsSoon(p wsrow.Policy, at, now time.Time) bool { return !now.Before(at.Add(-p.Notice())) }

// Idle decides one pass over a running workspace. Without a full measurement
// it changes nothing and stops nothing: a broken collector must not take
// anybody's container.
func Idle(p wsrow.Policy, ws wsrow.Workspace, u Usage, now time.Time) IdleStep {
	used, known := u.inUse()
	switch {
	case used && ws.IdleSince != nil:
		return IdleStep{Set: true}
	case used, !known:
		return IdleStep{}
	case ws.IdleSince == nil:
		return IdleStep{Set: true, Since: &now}
	}
	at, stops := StopAt(p, ws)
	return IdleStep{Stop: stops && !now.Before(at)}
}
