package store

import (
	"errors"
	"testing"
	"time"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/computecontainer/ccrow"
)

// Memory is not oversold: a claim adds up what the node's other compute
// containers were given, those without cards included.
func TestAClaimKeepsToTheNodesMemory(t *testing.T) {
	f := newWSFixture(t, 2)
	sized := func(count int, memory int64) ccrow.Claim {
		claim := f.claim(count, f.nodes[0])
		claim.Want.Size.MemoryBytes = memory
		claim.Candidates[0].MemoryBytes, claim.Candidates[0].NodeMemoryBytes = memory, 100
		return claim
	}
	first := f.create(t, f.alice, "first", sized(0, 60))
	if first.Want.Size.MemoryBytes != 60 {
		t.Fatalf("the size asked for is not kept: %+v", first.Want)
	}
	try := func(count int, memory int64) error {
		_, err := f.tenant(DefaultTenantID).CreateComputeContainer(ccrow.ComputeContainer{UserID: f.bob, Name: "second", Image: "x"}, nil, sized(count, memory))
		return err
	}
	var busy *ccrow.BusyError
	for _, count := range []int{0, 1} {
		if err := try(count, 41); !errors.As(err, &busy) || !busy.Memory {
			t.Fatalf("%d cards: %v, want a refusal for memory", count, err)
		}
	}
	if err := try(1, 40); err != nil {
		t.Fatalf("what is left was refused: %v", err)
	}
	// One that waits for memory gets it once the first has stopped.
	until := time.Now().Add(time.Hour)
	waits := sized(0, 50)
	waits.Wait = &until
	third := f.create(t, f.bob, "third", waits)
	pass := map[string]ccrow.Claim{third.ID: sized(0, 50)}
	if got, err := f.s.ClaimableComputeContainersAcrossTenants(pass); err != nil || got[third.ID] {
		t.Fatalf("claimable without memory: %v %v", got, err)
	}
	if _, err := f.tenant(DefaultTenantID).StopComputeContainer(first.ID, "", ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.s.ClaimableComputeContainersAcrossTenants(pass); got[third.ID] {
		t.Fatal("a container still stopping has its memory")
	}
	if err := f.s.ApplyComputeContainerReportAcrossTenants(reportOf(first, proto.ComputeContainerStopped)); err != nil {
		t.Fatal(err)
	}
	if got, err := f.s.ClaimableComputeContainersAcrossTenants(pass); err != nil || !got[third.ID] {
		t.Fatalf("not claimable after the stop: %v %v", got, err)
	}
	if _, err := f.tenant(DefaultTenantID).ClaimWaitingComputeContainer(third.ID, pass[third.ID]); err != nil {
		t.Fatal(err)
	}
}
