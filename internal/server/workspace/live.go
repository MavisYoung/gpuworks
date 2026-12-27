package workspace

import (
	"reflect"
	"sync"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// liveReports is the nodes' last word on each workspace. Its measurements are
// shown and judged but not stored; the rest of a report goes to the store only
// when it says something new, or a fleet of containers would write a
// transaction each every minute.
type liveReports struct {
	mu   sync.Mutex
	last map[string]liveReport
}

type liveReport struct {
	status proto.WorkspaceStatus
	// stored is the report the store applied last.
	stored wsrow.Report
	// usedBytes and enforced are the volume's as recorded last.
	usedBytes *int64
	enforced  bool
}

func newLiveReports() *liveReports { return &liveReports{last: map[string]liveReport{}} }

func (l *liveReports) get(id string) (proto.WorkspaceStatus, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	r, ok := l.last[id]
	return r.status, ok
}

// see keeps st and says whether the store needs report, and the volume's row
// its size.
func (l *liveReports) see(st proto.WorkspaceStatus, report wsrow.Report) (store, volume bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	r := l.last[st.ID]
	r.status = st
	l.last[st.ID] = r
	volume = st.VolumeBytes != nil && (r.usedBytes == nil || r.enforced != st.VolumeQuota || grew(*r.usedBytes, *st.VolumeBytes))
	return !reflect.DeepEqual(r.stored, report), volume
}

// recordStep is the least change of a volume's size worth a write.
const recordStep = 64 << 20

// grew reports a change of at least recordStep and a hundredth.
func grew(from, to int64) bool {
	change := max(from-to, to-from)
	return change >= recordStep && change >= from/100
}

func (l *liveReports) applied(id string, report wsrow.Report) {
	l.change(id, func(r *liveReport) { r.stored = report })
}

func (l *liveReports) measured(id string, used int64, enforced bool) {
	l.change(id, func(r *liveReport) { r.usedBytes, r.enforced = &used, enforced })
}

func (l *liveReports) change(id string, f func(*liveReport)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	r := l.last[id]
	f(&r)
	l.last[id] = r
}

// renewed drops what was applied for id: after a change by the server the
// same report means something else and must reach the store again.
func (l *liveReports) renewed(id string) {
	l.change(id, func(r *liveReport) { r.stored = wsrow.Report{} })
}

// Forget drops a deleted workspace.
func (l *liveReports) Forget(id string) {
	l.mu.Lock()
	delete(l.last, id)
	l.mu.Unlock()
}
