package store

import (
	"errors"
	"testing"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// A pass asks about the whole queue at once, and answers as the claims would:
// a claim it leaves out changes nothing.
func TestClaimableAnswersAsTheClaimsWould(t *testing.T) {
	f := newWSFixture(t, 2, 2)
	ten := f.tenant(DefaultTenantID)
	one, two := f.nodes[0], f.nodes[1]
	first := f.create(t, f.alice, "first", f.claim(2, one))
	second := f.create(t, f.alice, "second", f.claim(1, two))
	both := f.claim(2, one, two)
	big := f.create(t, f.bob, "big", f.waiting(both))
	over := f.claim(1, one, two)
	over.Quota.MaxCards = 1
	late := f.create(t, f.bob, "late", f.waiting(both))
	claims := map[string]wsrow.Claim{big.ID: both, late.ID: both}

	check := func(when string, want ...string) {
		t.Helper()
		got, err := f.s.ClaimableWorkspacesAcrossTenants(claims)
		if err != nil || len(got) != len(want) {
			t.Fatalf("%s: claimable = %v, %v, want %v", when, got, err, want)
		}
		for _, id := range want {
			if !got[id] {
				t.Fatalf("%s: claimable = %v, want %v", when, got, want)
			}
		}
	}
	check("a full site")
	for id, claim := range claims {
		var busy *wsrow.BusyError
		if _, err := ten.ClaimWaitingWorkspace(id, claim); !errors.As(err, &busy) {
			t.Fatalf("a claim left out = %v", err)
		}
	}
	release := func(w wsrow.Workspace) {
		t.Helper()
		if _, err := ten.StopWorkspace(w.ID, "", ""); err != nil {
			t.Fatal(err)
		}
		f.apply(t, reportOf(f.get(t, w.ID), proto.WorkspaceStopped))
	}
	// The first in line gets the two cards; the one behind it may not take
	// them.
	release(first)
	check("two cards free", big.ID)
	// Over its quota, a waiter that keeps a node is claimed for, to give it up.
	over.Want.Count = 2
	claims[big.ID] = wsrow.Claim{Want: over.Want, Candidates: over.Candidates, Quota: wsrow.Quota{MaxCards: 1}}
	check("over quota", big.ID)
	var quota *wsrow.QuotaError
	if _, err := ten.ClaimWaitingWorkspace(big.ID, claims[big.ID]); !errors.As(err, &quota) {
		t.Fatalf("claim over quota = %v", err)
	}
	// Its wait node gone from the candidates, a waiter moves.
	claims = map[string]wsrow.Claim{big.ID: f.claim(2, two)}
	check("moved", big.ID)
	release(second)
	claims = map[string]wsrow.Claim{late.ID: both, "ws-000000000000": both}
	check("an unknown id and a free node", late.ID)
}
