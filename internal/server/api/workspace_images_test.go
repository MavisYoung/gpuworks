package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/store"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// A saved image holds everything its user kept in the container: nobody else
// may find it in the catalog or start a container from it, by its reference,
// by the reference of what a card change leaves on the node, or by an ID.
func TestASavedImageIsItsUsersOwn(t *testing.T) {
	site := newWorkspaceSite(t)
	ann, bob := site.signIn(store.DefaultTenantID, "ann", "user"), site.signIn(store.DefaultTenantID, "bob", "user")
	ws := site.create(ann, "dev", 1, false)
	site.report(ws.ID, proto.WorkspaceRunning)
	if rec := site.do(ann, "POST", "/api/v1/workspaces/"+ws.ID+"/images", `{"name":"mine"}`); rec.Code >= 300 {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	row, err := site.st.GetWorkspaceAcrossTenants(ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := site.st.ApplyWorkspaceReportAcrossTenants(wsrow.Report{NodeID: row.NodeID, ID: row.ID, State: proto.WorkspaceRunning,
		Generation: row.Generation, Binding: row.Binding, Start: row.Start, Container: true,
		Snapshot: &wsrow.SnapshotReport{Seq: row.Snapshot.Seq, State: proto.WorkspaceSnapshotSucceeded, ImageID: "sha256:a", SizeBytes: 5}}); err != nil {
		t.Fatal(err)
	}
	ref := proto.WorkspaceSnapshotRef(ws.ID, row.Snapshot.Seq)
	image, err := site.st.ResolveImageRef(ref)
	if err != nil {
		t.Fatal(err)
	}
	series := fmt.Sprintf("/api/v1/images/%d", image.SeriesID)
	for name, tc := range map[string]struct {
		session          string
		version, catalog bool
	}{
		"the user":         {ann, true, false},
		"another user":     {bob, false, false},
		"an administrator": {site.signIn(store.DefaultTenantID, "root2", "admin"), true, true},
	} {
		if got := strings.Contains(site.do(tc.session, "GET", "/api/v1/images/versions", "").Body.String(), ref); got != tc.version {
			t.Errorf("%s: listed %v, want %v", name, got, tc.version)
		}
		if got := site.do(tc.session, "GET", series, "").Code == http.StatusOK; got != tc.catalog {
			t.Errorf("%s: series read %v, want %v", name, got, tc.catalog)
		}
		if got := strings.Contains(site.do(tc.session, "GET", "/api/v1/images", "").Body.String(), "workspace-snapshots"); got != tc.catalog {
			t.Errorf("%s: series listed %v, want %v", name, got, tc.catalog)
		}
	}
	from := func(session, name, image string) (int, string) {
		rec := site.do(session, "POST", "/api/v1/workspaces", fmt.Sprintf(`{"name":%q,"image":%q}`, name, image))
		return rec.Code, rec.Body.String()
	}
	for _, image := range []string{ref, strings.Replace(ref, "gpuworks.local", "GPUWORKS.local", 1), proto.WorkspaceBindingImage(ws.ID, 2)} {
		if code, body := from(bob, "theirs", image); code != http.StatusNotFound {
			t.Errorf("another user from %s: %d %s", image, code, body)
		}
	}
	if code, body := from(ann, "again", proto.WorkspaceBindingImage(ws.ID, 2)); code != http.StatusNotFound {
		t.Errorf("the user from a card change's image: %d %s", code, body)
	}
	if code, body := from(ann, "again", ref); code != http.StatusCreated {
		t.Errorf("the user from their own: %d %s", code, body)
	}
}
