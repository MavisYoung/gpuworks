package store

import (
	"errors"
	"testing"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

func TestEntryPortsAreHeldWhileAWorkspaceRuns(t *testing.T) {
	f := newWSFixture(t, 0)
	pool := wsrow.PortRange{First: 20000, Last: 20001}
	report := func(id, state string) {
		t.Helper()
		w := f.get(t, id)
		f.apply(t, wsrow.Report{NodeID: w.NodeID, ID: id, State: state, Generation: w.Generation, Binding: w.Binding, Start: w.Start, Container: true})
	}
	assign := func(pool wsrow.PortRange) {
		t.Helper()
		if err := f.s.AssignWorkspaceEntryPortsAcrossTenants(pool); err != nil {
			t.Fatal(err)
		}
	}
	make := func(name string) wsrow.Workspace {
		t.Helper()
		w := f.create(t, f.alice, name, f.claim(0, f.nodes[0]))
		for _, p := range []wsrow.Port{{Port: 80, Name: "web", Protocol: wsrow.PortHTTP}, {Port: 5432, Name: "db", Protocol: wsrow.PortTCP}} {
			if _, err := f.tenant(DefaultTenantID).AddWorkspacePort(w.ID, p); err != nil {
				t.Fatal(err)
			}
		}
		return w
	}
	entry := func(w wsrow.Workspace) int {
		t.Helper()
		got, err := f.s.GetWorkspaceAcrossTenants(w.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range got.Ports {
			if p.Port == 5432 && p.EntryPort != 0 {
				t.Fatalf("a TCP port holds %d", p.EntryPort)
			}
			if p.Port == 80 {
				return p.EntryPort
			}
		}
		return 0
	}
	a, b, c := make("a"), make("b"), make("c")
	if assign(pool); entry(a)+entry(b)+entry(c) != 0 {
		t.Fatal("ports given to workspaces that do not run")
	}
	for _, w := range []wsrow.Workspace{a, b, c} {
		report(w.ID, proto.WorkspaceRunning)
	}
	assign(pool)
	var without wsrow.Workspace
	held := map[int]string{}
	for _, w := range []wsrow.Workspace{a, b, c} {
		if e := entry(w); e == 0 {
			without = w
		} else {
			held[e] = w.ID
		}
	}
	if len(held) != 2 || held[20000] == "" || held[20001] == "" || without.ID == "" {
		t.Fatalf("held = %v", held)
	}
	// With the pool used up, asking again plans nothing, so nothing is written.
	if given, err := freeEntryPorts(f.s.reader(), pool); err != nil || len(given) != 0 {
		t.Fatalf("a full pool still gives %v %v", given, err)
	}
	if id, port, err := f.s.WorkspaceBehindEntryPortAcrossTenants(20001); err != nil || id != held[20001] || port != 80 {
		t.Fatalf("behind 20001: %s %d %v", id, port, err)
	}
	for _, e := range []int{0, 20002} {
		if _, _, err := f.s.WorkspaceBehindEntryPortAcrossTenants(e); !errors.Is(err, wsrow.ErrNotFound) {
			t.Fatalf("behind %d: %v", e, err)
		}
	}
	// One that stops makes room for the one that waits.
	if _, err := f.tenant(DefaultTenantID).StopWorkspace(held[20000], "", ""); err != nil {
		t.Fatal(err)
	}
	report(held[20000], proto.WorkspaceStopped)
	if assign(pool); entry(without) != 20000 {
		t.Fatalf("the one that waited has %d", entry(without))
	}
	// Another pool moves everyone.
	if assign(wsrow.PortRange{First: 30000, Last: 30009}); entry(without) < 30000 {
		t.Fatalf("still at %d", entry(without))
	}
}
