package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gpuworks.ai/gpuworks/internal/agent/engine"
	"gpuworks.ai/gpuworks/internal/agent/gpu"
	"gpuworks.ai/gpuworks/internal/proto"
)

// The two processes in the shared-card review examples have one engine
// slot between them. The larger one is charged provisionally (ADR 0068).
func sharedCardProcesses() (gpu.ComputeProcess, gpu.ComputeProcess) {
	bdf := twoOwnedCards()[0].PCIeBDF
	return gpu.ComputeProcess{PID: 7001, Name: "vllm", PCIeBDF: bdf, MemoryBytes: 2 << 30},
		gpu.ComputeProcess{PID: 4242, Name: "python3", PCIeBDF: bdf, MemoryBytes: 10 << 30}
}

func sharedCardProber(procs ...gpu.ComputeProcess) *occupiedProber {
	return &occupiedProber{FixedProber: gpu.FixedProber{VendorName: "nvidia", GPUs: twoOwnedCards()}, procs: procs}
}

func startOccupancyAgent(dir string, p *occupiedProber, partition bool) *NodeRuntime {
	n := newNodeRuntime(slog.New(slog.DiscardHandler), nil, filepath.Join(dir, "models"), "none", p, nil)
	n.cards.heldCards = func() engine.HeldCards {
		if !partition {
			return engine.HeldCards{}
		}
		held := ourFirstCard()
		held.Partitions = held.Idents
		return held
	}
	return n
}

func checkCharge(t *testing.T, n *NodeRuntime, want ...proto.CardProcess) {
	t.Helper()
	if got := readCards(n)[0].ForeignProcesses; !slices.Equal(got, want) {
		t.Fatalf("outside charge = %+v, want %+v", got, want)
	}
}

func TestPartialListDoesNotReserveAGuessedWorkerTwice(t *testing.T) {
	worker, job := sharedCardProcesses()
	for _, tc := range []struct {
		name string
		rows []gpu.ComputeProcess
	}{
		{"both", []gpu.ComputeProcess{worker, job}},
		{"worker alone", []gpu.ComputeProcess{worker}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &occupiedProber{FixedProber: gpu.FixedProber{VendorName: "nvidia", GPUs: twoOwnedCards()}, procs: []gpu.ComputeProcess{worker, job}}
			n := startOccupancyAgent(t.TempDir(), p, true)
			charge := proto.CardProcess{PID: job.PID, Name: job.Name, MemoryBytes: job.MemoryBytes}
			checkCharge(t, n, charge)
			p.partial, p.procs = true, tc.rows
			checkCharge(t, n, charge)
			p.partial, p.procs = false, []gpu.ComputeProcess{worker}
			for range occupancyReleaseRounds - 1 {
				checkCharge(t, n, charge)
			}
			checkCharge(t, n)
		})
	}
}

func TestPartialGuessCanBeRevisedAfterRestart(t *testing.T) {
	worker, job := sharedCardProcesses()
	worker.MemoryBytes, job.MemoryBytes = job.MemoryBytes, worker.MemoryBytes
	for _, tc := range []struct {
		name    string
		restart bool
	}{{"same agent", false}, {"restarted", true}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			p := &occupiedProber{FixedProber: gpu.FixedProber{VendorName: "nvidia", GPUs: twoOwnedCards()}, partial: true, procs: []gpu.ComputeProcess{worker, job}}
			n := startOccupancyAgent(dir, p, true)
			charge := proto.CardProcess{PID: worker.PID, Name: worker.Name, MemoryBytes: worker.MemoryBytes}
			checkCharge(t, n, charge)
			data, err := os.ReadFile(filepath.Join(dir, cardOccupancyFile))
			if err != nil {
				t.Fatal(err)
			}
			var saved map[string][]proto.CardProcess
			if err := json.Unmarshal(data, &saved); err != nil {
				t.Fatal(err)
			}
			anonymous := charge
			anonymous.PID = 0
			if got := saved[ourFirstCard().Idents[0]]; !slices.Equal(got, []proto.CardProcess{anonymous}) {
				t.Fatalf("persisted guess = %+v, want anonymous charge", got)
			}
			if tc.restart {
				n = startOccupancyAgent(dir, p, true)
				charge = anonymous
			}
			p.partial, p.procs = false, []gpu.ComputeProcess{worker}
			for range occupancyReleaseRounds - 1 {
				checkCharge(t, n, charge)
			}
			checkCharge(t, n)
		})
	}
}

func TestDuplicateProcessUsesOnePartitionSlot(t *testing.T) {
	worker, _ := sharedCardProcesses()
	for _, partial := range []bool{false, true} {
		p := &occupiedProber{FixedProber: gpu.FixedProber{VendorName: "nvidia", GPUs: twoOwnedCards()}, partial: partial, procs: []gpu.ComputeProcess{worker, worker}}
		checkCharge(t, startOccupancyAgent(t.TempDir(), p, true))
	}
}

func TestAnonymousChargesKeepTheirMultiplicity(t *testing.T) {
	a := proto.CardProcess{Name: "python", MemoryBytes: 2 << 30}
	b := proto.CardProcess{Name: "python", MemoryBytes: 4 << 30}
	rows := []proto.CardProcess{a, b}
	var merged []proto.CardProcess
	for range 100 {
		merged = mergePartialProcesses(merged, rows)
	}
	if !slices.Equal(merged, rows) {
		t.Fatalf("two repeated anonymous holders produced %d charges", len(merged))
	}
}

func TestUnknownProcessMemorySurvivesRestart(t *testing.T) {
	_, job := sharedCardProcesses()
	for _, partial := range []bool{false, true} {
		dir := t.TempDir()
		p := &occupiedProber{FixedProber: gpu.FixedProber{VendorName: "nvidia", GPUs: twoOwnedCards()}, procs: []gpu.ComputeProcess{job}}
		n := startOccupancyAgent(dir, p, false)
		charge := proto.CardProcess{PID: job.PID, Name: job.Name, MemoryBytes: job.MemoryBytes}
		checkCharge(t, n, charge)
		p.procs[0].MemoryBytes = 0
		p.partial = partial
		charge.MemoryBytes = 0
		checkCharge(t, n, charge)
		p.err = context.DeadlineExceeded
		checkCharge(t, startOccupancyAgent(dir, p, false), charge)
	}
}

// A complete reading can settle the worker's ownership before an older
// charge has finished aging out. A different job must then count even if
// a subsequent partial list omits the worker.
func TestPartialListReservesWorkerConfirmedDuringRelease(t *testing.T) {
	for _, heavierWorker := range []bool{false, true} {
		worker, job := sharedCardProcesses()
		prior := job
		if heavierWorker {
			worker.MemoryBytes, job.MemoryBytes = job.MemoryBytes, worker.MemoryBytes
			prior = worker
		}
		p := &occupiedProber{FixedProber: gpu.FixedProber{VendorName: "nvidia", GPUs: twoOwnedCards()}, procs: []gpu.ComputeProcess{worker, job}}
		n := startOccupancyAgent(t.TempDir(), p, true)
		charge := proto.CardProcess{PID: prior.PID, Name: prior.Name, MemoryBytes: prior.MemoryBytes}
		checkCharge(t, n, charge)
		p.procs = []gpu.ComputeProcess{worker}
		checkCharge(t, n, charge)
		newJob := gpu.ComputeProcess{PID: 1234, Name: "new job", PCIeBDF: worker.PCIeBDF, MemoryBytes: 5 << 30}
		p.partial, p.procs = true, []gpu.ComputeProcess{newJob}
		checkCharge(t, n, charge, proto.CardProcess{PID: newJob.PID, Name: newJob.Name, MemoryBytes: newJob.MemoryBytes})
	}
}

func TestPartialListUpdatesGuessedCharge(t *testing.T) {
	worker, job := sharedCardProcesses()
	for _, tc := range []struct {
		name         string
		memory, want int64
	}{
		{"grew", 18 << 30, 18 << 30},
		{"unknown", 0, 0},
		{"smaller", 4 << 30, 10 << 30},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := sharedCardProber(worker, job)
			n := startOccupancyAgent(t.TempDir(), p, true)
			charge := proto.CardProcess{PID: job.PID, Name: job.Name, MemoryBytes: job.MemoryBytes}
			checkCharge(t, n, charge)
			// Only the provisionally charged process is visible. The missing
			// worker is no evidence that the charge now belongs to us.
			p.partial, p.procs = true, []gpu.ComputeProcess{job}
			p.procs[0].MemoryBytes = tc.memory
			charge.MemoryBytes = tc.want
			checkCharge(t, n, charge)
			p.partial, p.procs = false, []gpu.ComputeProcess{worker, job}
			charge.MemoryBytes = job.MemoryBytes
			checkCharge(t, n, charge)
		})
	}
}

func TestSharedCardRanksUnknownMemoryAsTheGreaterRisk(t *testing.T) {
	worker, job := sharedCardProcesses()
	unknown := job
	unknown.MemoryBytes = 0
	for _, tc := range []struct {
		name    string
		first   []gpu.ComputeProcess
		partial bool
	}{
		{"complete", nil, false},
		{"partial", nil, true},
		{"partial after estimate", []gpu.ComputeProcess{worker, job}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := sharedCardProber()
			n := startOccupancyAgent(t.TempDir(), p, true)
			if tc.first != nil {
				p.procs = tc.first
				checkCharge(t, n, proto.CardProcess{PID: job.PID, Name: job.Name, MemoryBytes: job.MemoryBytes})
			}
			p.partial, p.procs = tc.partial, []gpu.ComputeProcess{unknown, worker}
			checkCharge(t, n, proto.CardProcess{PID: job.PID, Name: job.Name})
		})
	}
}

// Once the worker is known, both new rows are external. Keep the existing
// order so that a different risk ranking cannot look like a holder change.
func TestSharedCardKeepsForeignOrderWhenAllSlotsAreTaken(t *testing.T) {
	worker, job := sharedCardProcesses()
	p := sharedCardProber(worker)
	n := startOccupancyAgent(t.TempDir(), p, true)
	checkCharge(t, n)
	other := job
	other.PID++
	other.MemoryBytes = 0
	p.procs = []gpu.ComputeProcess{worker, job, other}
	checkCharge(t, n,
		proto.CardProcess{PID: other.PID, Name: other.Name},
		proto.CardProcess{PID: job.PID, Name: job.Name, MemoryBytes: job.MemoryBytes})
}

func TestPartialGuessesStayBoundedAcrossRestarts(t *testing.T) {
	worker, job := sharedCardProcesses()
	other := job
	other.PID++
	other.MemoryBytes = 6 << 30
	for _, tc := range []struct {
		name string
		jobs []gpu.ComputeProcess
	}{
		{"one job", []gpu.ComputeProcess{job}},
		{"two jobs with the same name", []gpu.ComputeProcess{other, job}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			p := sharedCardProber(worker)
			p.procs = append(p.procs, tc.jobs...)
			p.partial = true
			var live []proto.CardProcess
			for _, proc := range tc.jobs {
				live = append(live, proto.CardProcess{PID: proc.PID, Name: proc.Name, MemoryBytes: proc.MemoryBytes})
			}
			checkCharge(t, startOccupancyAgent(dir, p, true), live...)
			saved := slices.Clone(live)
			for i := range saved {
				saved[i].PID = 0
			}
			for range 3 {
				n := startOccupancyAgent(dir, p, true)
				p.err = context.DeadlineExceeded
				checkCharge(t, n, saved...)
				p.err = nil
				checkCharge(t, n, saved...)
			}
			p.partial = false
			checkCharge(t, startOccupancyAgent(dir, p, true), live...)
		})
	}
}
