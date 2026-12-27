package app

import (
	"errors"
	"testing"

	"gpuworks.ai/gpuworks/internal/accelerator"
	"gpuworks.ai/gpuworks/internal/agent/engine"
	"gpuworks.ai/gpuworks/internal/agent/gpu"
	"gpuworks.ai/gpuworks/internal/proto"
)

func partialOccupancyPIDs(card proto.GPUInfo) []int {
	pids := make([]int, len(card.ForeignProcesses))
	for i, proc := range card.ForeignProcesses {
		pids[i] = proc.PID
	}
	return pids
}

func TestPartialProcessListMergesAndLaterErrorRestates(t *testing.T) {
	n := occupancyNode(t, twoOwnedCards(), []gpu.ComputeProcess{
		{PID: 4242, Name: "trainer", PCIeBDF: "0000:3f:00.0", MemoryBytes: 8 << 30},
		{PID: 4243, Name: "worker", PCIeBDF: "0000:3f:00.0", MemoryBytes: 4 << 30},
	}, nil)
	prober := n.prober.(*occupiedProber)
	if got := partialOccupancyPIDs(readCards(n)[0]); len(got) != 2 || got[0] != 4242 || got[1] != 4243 {
		t.Fatalf("complete list pids = %v, want [4242 4243]", got)
	}

	prober.partial = true
	prober.procs = []gpu.ComputeProcess{
		{PID: 4242, Name: "trainer", PCIeBDF: "0000:3f:00.0", MemoryBytes: 8 << 30},
	}
	if got := partialOccupancyPIDs(readCards(n)[0]); len(got) != 2 || got[0] != 4242 || got[1] != 4243 {
		t.Fatalf("partial list pids = %v, want the unlisted process retained", got)
	}

	prober.procs = append(prober.procs, gpu.ComputeProcess{
		PID: 4244, Name: "eval", PCIeBDF: "0000:3f:00.0", MemoryBytes: 2 << 30,
	})
	if got := partialOccupancyPIDs(readCards(n)[0]); len(got) != 3 || got[2] != 4244 {
		t.Fatalf("partial addition pids = %v, want the new process added", got)
	}

	prober.err = errors.New("driver unavailable")
	if got := partialOccupancyPIDs(readCards(n)[0]); len(got) != 3 {
		t.Fatalf("after an error pids = %v, want the partial answer restated", got)
	}

	prober.err, prober.partial = nil, false
	prober.procs = prober.procs[:1]
	if got := partialOccupancyPIDs(readCards(n)[0]); len(got) != 1 || got[0] != 4242 {
		t.Fatalf("after a complete observation pids = %v, want [4242]", got)
	}
}

func TestPartialProcessListCannotReduceMemory(t *testing.T) {
	n := occupancyNode(t, twoOwnedCards(), []gpu.ComputeProcess{
		{PID: 4242, Name: "trainer", PCIeBDF: "0000:3f:00.0", MemoryBytes: 8 << 30},
	}, nil)
	prober := n.prober.(*occupiedProber)

	for i, step := range []struct {
		partial        bool
		reported, want int64
	}{
		{false, 8, 8},
		{true, 4, 8},
		{true, 10, 10},
		// Zero means unknown. Only a complete reading can make the amount known again.
		{true, 0, 0},
		{true, 4, 0},
		{false, 4, 4},
	} {
		prober.partial = step.partial
		prober.procs[0].MemoryBytes = step.reported << 30
		got := readCards(n)[0].ForeignProcesses
		if len(got) != 1 {
			t.Fatalf("step %d: foreign processes = %d, want 1", i, len(got))
		}
		if gotMemory := got[0].MemoryBytes; gotMemory != step.want<<30 {
			t.Fatalf("step %d: memory = %d, want %d", i, gotMemory, step.want<<30)
		}
	}
}

func TestPartialProcessListOccupiedReadingResetsReleaseRounds(t *testing.T) {
	n := occupancyNode(t, twoOwnedCards(), []gpu.ComputeProcess{
		{PID: 4242, Name: "trainer", PCIeBDF: "0000:3f:00.0"},
	}, nil)
	prober := n.prober.(*occupiedProber)
	_ = readCards(n)

	prober.procs = nil
	for i := 1; i < occupancyReleaseRounds; i++ {
		if got := len(readCards(n)[0].ForeignProcesses); got != 1 {
			t.Fatalf("complete free reading %d retained %d processes, want 1", i, got)
		}
	}

	prober.partial = true
	prober.procs = []gpu.ComputeProcess{
		{PID: 4242, Name: "trainer", PCIeBDF: "0000:3f:00.0"},
	}
	if got := len(readCards(n)[0].ForeignProcesses); got != 1 {
		t.Fatalf("partial occupied reading retained %d processes, want 1", got)
	}

	prober.partial = false
	prober.procs = nil
	for i := 1; i < occupancyReleaseRounds; i++ {
		if got := len(readCards(n)[0].ForeignProcesses); got != 1 {
			t.Fatalf("complete free reading %d after partial occupancy retained %d processes, want 1", i, got)
		}
	}
	if got := len(readCards(n)[0].ForeignProcesses); got != 0 {
		t.Fatalf("a complete free reading retained %d processes, want the card released", got)
	}
}

func TestPartialProcessListKeepsReleaseRounds(t *testing.T) {
	n := occupancyNode(t, twoOwnedCards(), []gpu.ComputeProcess{
		{PID: 4242, Name: "trainer", PCIeBDF: "0000:3f:00.0"},
	}, nil)
	prober := n.prober.(*occupiedProber)
	_ = readCards(n)
	prober.procs = nil
	for i := 1; i < occupancyReleaseRounds; i++ {
		if got := len(readCards(n)[0].ForeignProcesses); got != 1 {
			t.Fatalf("complete free reading %d retained %d processes, want 1", i, got)
		}
	}
	prober.partial = true
	for i := 0; i < 2; i++ {
		if got := len(readCards(n)[0].ForeignProcesses); got != 1 {
			t.Fatalf("partial free reading %d retained %d processes, want 1", i, got)
		}
	}
	prober.partial = false
	if got := len(readCards(n)[0].ForeignProcesses); got != 0 {
		t.Fatalf("a complete free reading retained %d processes, want the card released", got)
	}
}

func TestPartialProcessListProtectsSharedPartition(t *testing.T) {
	ident := accelerator.CardIdent("GPU-3f", "0000:3f:00.0")
	n := occupancyNode(t, twoOwnedCards(), []gpu.ComputeProcess{
		{PID: 7001, Name: "vllm", PCIeBDF: "0000:3f:00.0"},
	}, nil)
	n.cards.heldCards = func() engine.HeldCards {
		return engine.HeldCards{Idents: []string{ident}, Partitions: []string{ident}}
	}
	prober := n.prober.(*occupiedProber)
	if got := len(readCards(n)[0].ForeignProcesses); got != 0 {
		t.Fatalf("initial shared partition foreign processes = %d, want 0", got)
	}
	prober.procs = append(prober.procs, gpu.ComputeProcess{
		PID: 4242, Name: "python3", PCIeBDF: "0000:3f:00.0", MemoryBytes: 4 << 30,
	})
	if got := partialOccupancyPIDs(readCards(n)[0]); len(got) != 1 || got[0] != 4242 {
		t.Fatalf("complete shared partition pids = %v, want [4242]", got)
	}

	prober.partial = true
	prober.procs = []gpu.ComputeProcess{
		{PID: 5555, Name: "trainer", PCIeBDF: "0000:3f:00.0", MemoryBytes: 2 << 30},
	}
	got := readCards(n)[0].ForeignProcesses
	if len(got) != 2 || got[0].PID != 4242 || got[1].PID != 5555 {
		t.Fatalf("partial shared partition pids = %v, want [4242 5555]", partialOccupancyPIDs(proto.GPUInfo{ForeignProcesses: got}))
	}
	o := &n.cards.occupancy
	o.mu.Lock()
	defer o.mu.Unlock()
	if got := o.own[ident][7001]; got != "vllm" {
		t.Fatalf("partial shared partition own engine = %q, want vllm", got)
	}
	if !o.shared[ident] {
		t.Fatal("partial shared partition shared flag = false, want true")
	}
}

func TestPartialProcessListAddsExternalOnIdentifiedSleepingCard(t *testing.T) {
	ident := accelerator.CardIdent("GPU-3f", "0000:3f:00.0")
	n := occupancyNode(t, twoOwnedCards(), nil, nil)
	n.cards.heldCards = func() engine.HeldCards {
		return engine.HeldCards{Idents: []string{ident}}
	}
	n.cards.sleepingCards = func() map[string]map[int]bool {
		return map[string]map[int]bool{ident: {7001: true}}
	}
	prober := n.prober.(*occupiedProber)
	prober.partial = true
	prober.procs = []gpu.ComputeProcess{
		{PID: 7001, Name: "vllm", PCIeBDF: "0000:3f:00.0"},
		{PID: 4242, Name: "python3", PCIeBDF: "0000:3f:00.0", MemoryBytes: 2 << 30},
	}
	got := readCards(n)[0].ForeignProcesses
	if len(got) != 1 || got[0].PID != 4242 {
		t.Fatalf("sleeping card partial pids = %v, want [4242]", partialOccupancyPIDs(proto.GPUInfo{ForeignProcesses: got}))
	}
	o := &n.cards.occupancy
	o.mu.Lock()
	defer o.mu.Unlock()
	if got := len(o.own[ident]); got != 0 {
		t.Fatalf("partial sleeping card own engines = %d, want 0", got)
	}
	if o.shared[ident] {
		t.Fatal("partial sleeping card shared flag = true, want false")
	}
}

func TestPartialProcessListAddsExternalOnUnheldCard(t *testing.T) {
	n := occupancyNode(t, twoOwnedCards(), nil, nil)
	prober := n.prober.(*occupiedProber)
	prober.partial = true
	prober.procs = []gpu.ComputeProcess{
		{PID: 4242, Name: "python3", PCIeBDF: "0000:3f:00.0", MemoryBytes: 2 << 30},
		{PID: 4242, Name: "python3", PCIeBDF: "0000:3f:00.0", MemoryBytes: 2 << 30},
	}
	got := readCards(n)[0].ForeignProcesses
	if len(got) != 1 || got[0].PID != 4242 || got[0].MemoryBytes != 2<<30 {
		t.Fatalf("unheld card partial processes = %+v, want one [4242] using 2 GiB", got)
	}
}

func TestPartialProcessListLeavesWholeCardOwnInstanceAlone(t *testing.T) {
	ident := accelerator.CardIdent("GPU-3f", "0000:3f:00.0")
	n := occupancyNode(t, twoOwnedCards(), nil, nil)
	n.cards.heldCards = func() engine.HeldCards {
		return engine.HeldCards{Idents: []string{ident}}
	}
	prober := n.prober.(*occupiedProber)
	prober.partial = true
	prober.procs = []gpu.ComputeProcess{
		{PID: 7001, Name: "vllm", PCIeBDF: "0000:3f:00.0"},
		{PID: 4242, Name: "python3", PCIeBDF: "0000:3f:00.0"},
	}
	if got := len(readCards(n)[0].ForeignProcesses); got != 0 {
		t.Fatalf("whole-card own instance reported %d foreign processes, want 0", got)
	}
}

func TestPartialProcessListKeepsLeavingEngines(t *testing.T) {
	ident := accelerator.CardIdent("GPU-3f", "0000:3f:00.0")
	n := occupancyNode(t, twoOwnedCards(), []gpu.ComputeProcess{
		{PID: 7001, Name: "vllm", PCIeBDF: "0000:3f:00.0"},
	}, nil)
	n.cards.heldCards = func() engine.HeldCards {
		return engine.HeldCards{Idents: []string{ident}}
	}
	_ = readCards(n)

	n.cards.heldCards = func() engine.HeldCards { return engine.HeldCards{} }
	prober := n.prober.(*occupiedProber)
	prober.partial = true
	prober.procs = []gpu.ComputeProcess{
		{PID: 4242, Name: "python3", PCIeBDF: "0000:3f:00.0"},
	}
	got := readCards(n)[0].ForeignProcesses
	if len(got) != 1 || got[0].PID != 4242 {
		t.Fatalf("partial card after our instance left pids = %v, want [4242]", partialOccupancyPIDs(proto.GPUInfo{ForeignProcesses: got}))
	}
	o := &n.cards.occupancy
	o.mu.Lock()
	defer o.mu.Unlock()
	if got := o.engines[ident][7001]; got != "vllm" {
		t.Fatalf("leaving engine = %q, want it retained by a partial result", got)
	}
}
