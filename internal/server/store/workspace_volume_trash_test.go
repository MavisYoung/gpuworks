package store

import (
	"errors"
	"strings"
	"testing"
	"time"

	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

func (f *wsFixture) volume(t *testing.T, name string) wsrow.Volume {
	t.Helper()
	v, err := f.tenant(DefaultTenantID).CreateWorkspaceVolume(wsrow.Volume{UserID: f.alice, Name: name, StorageID: f.storage, LimitBytes: 1 << 30})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func (f *wsFixture) volumeState(t *testing.T, id string, want wsrow.VolumeState) wsrow.Volume {
	t.Helper()
	v, err := f.s.GetWorkspaceVolumeAcrossTenants(id)
	if err != nil || v.State != want {
		t.Fatalf("volume = %+v, %v; want it %s", v, err, want)
	}
	return v
}

// A volume in the trash cannot be mounted or changed, gives up its name, and
// comes back under another when its own was taken meanwhile.
func TestAVolumeGoesToTheTrashAndComesBack(t *testing.T) {
	f := newWSFixture(t, 1)
	ten := f.tenant(DefaultTenantID)
	v := f.volume(t, "data")
	purgeAt := time.Now().Add(72 * time.Hour).UTC().Truncate(time.Second)
	if err := ten.TrashWorkspaceVolume(v.ID, purgeAt); err != nil {
		t.Fatal(err)
	}
	if got := f.volumeState(t, v.ID, wsrow.VolumeTrashing); got.PurgeAt == nil || !got.PurgeAt.Equal(purgeAt) {
		t.Fatalf("purge at = %v, want %v", got.PurgeAt, purgeAt)
	}
	if err := ten.SettleWorkspaceVolume(v.ID, wsrow.VolumeTrashing); err != nil {
		t.Fatal(err)
	}
	f.volumeState(t, v.ID, wsrow.VolumeTrashed)
	if err := ten.TrashWorkspaceVolume(v.ID, purgeAt); !errors.Is(err, wsrow.ErrState) {
		t.Errorf("trashed twice = %v", err)
	}
	if err := ten.ResizeWorkspaceVolume(v.ID, 1); !errors.Is(err, wsrow.ErrState) {
		t.Errorf("resized in the trash = %v", err)
	}
	mounting := wsrow.Workspace{UserID: f.alice, Name: "dev", Image: "x", VolumeID: v.ID}
	if _, err := ten.CreateWorkspace(mounting, nil, f.claim(0, f.nodes[0])); !errors.Is(err, wsrow.ErrVolumeMissing) {
		t.Errorf("mounted from the trash = %v", err)
	}

	f.volume(t, "data")
	if err := ten.RestoreWorkspaceVolume(v.ID, ""); !errors.Is(err, wsrow.ErrNameTaken) {
		t.Fatalf("restored to a taken name = %v", err)
	}
	if err := ten.RestoreWorkspaceVolume(v.ID, "data-2"); err != nil {
		t.Fatal(err)
	}
	if got := f.volumeState(t, v.ID, wsrow.VolumeRestoring); got.PurgeAt != nil || got.Name != "data-2" {
		t.Fatalf("restoring = %+v", got)
	}
	// Its files are not back yet: an empty directory must not take their place.
	if _, err := ten.CreateWorkspace(mounting, nil, f.claim(0, f.nodes[0])); !errors.Is(err, wsrow.ErrVolumeMissing) {
		t.Errorf("mounted while its files come back = %v", err)
	}
	// A late answer about the move into the trash changes nothing.
	if err := ten.SettleWorkspaceVolume(v.ID, wsrow.VolumeTrashing); err != nil {
		t.Fatal(err)
	}
	f.volumeState(t, v.ID, wsrow.VolumeRestoring)
	if err := ten.SettleWorkspaceVolume(v.ID, wsrow.VolumeRestoring); err != nil {
		t.Fatal(err)
	}
	f.volumeState(t, v.ID, wsrow.VolumeActive)
	if _, err := ten.CreateWorkspace(mounting, nil, f.claim(0, f.nodes[0])); err != nil {
		t.Fatalf("mounting the restored volume = %v", err)
	}
	if err := ten.PurgeWorkspaceVolume(v.ID); !errors.Is(err, wsrow.ErrVolumeInUse) {
		t.Fatalf("purged while mounted = %v", err)
	}
}

func TestOnlyVolumesPastTheirTimeAreErased(t *testing.T) {
	f := newWSFixture(t, 1)
	ten := f.tenant(DefaultTenantID)
	now := time.Now().UTC()
	kept, due, dueUnmoved, active, purged := f.volume(t, "kept"), f.volume(t, "due"), f.volume(t, "unmoved"), f.volume(t, "active"), f.volume(t, "purged")
	for id, at := range map[string]time.Time{kept.ID: now.Add(time.Minute), due.ID: now.Add(-time.Second), dueUnmoved.ID: now} {
		if err := ten.TrashWorkspaceVolume(id, at); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{kept.ID, due.ID} {
		if err := ten.SettleWorkspaceVolume(id, wsrow.VolumeTrashing); err != nil {
			t.Fatal(err)
		}
	}
	if err := ten.PurgeWorkspaceVolume(purged.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.s.PurgeDueWorkspaceVolumesAcrossTenants(now); err != nil {
		t.Fatal(err)
	}
	f.volumeState(t, kept.ID, wsrow.VolumeTrashed)
	f.volumeState(t, active.ID, wsrow.VolumeActive)
	unsettled, err := f.s.UnsettledWorkspaceVolumesAcrossTenants()
	if err != nil || len(unsettled) != 3 {
		t.Fatalf("unsettled = %+v, %v", unsettled, err)
	}
	for _, v := range unsettled {
		if v.State != wsrow.VolumeDeleting {
			t.Errorf("%s is %s", v.Name, v.State)
		}
	}
	if err := ten.RestoreWorkspaceVolume(due.ID, ""); !errors.Is(err, wsrow.ErrState) {
		t.Fatalf("restored while being erased = %v", err)
	}
}

// The pass that looks for work reads the few volumes that have some, never the
// table, and the name rule is the same in Go and in the index.
func TestTheTrashIsReadByIndex(t *testing.T) {
	f := newWSFixture(t, 1)
	for _, where := range []string{"state IN ('trashing','restoring','deleting')", "state IN ('trashing','trashed') AND purge_at <= '2026-01-01'"} {
		var plan []struct{ Detail string }
		if err := f.s.db.Raw("EXPLAIN QUERY PLAN SELECT * FROM workspace_volumes WHERE state <> 'active' AND " + where).Scan(&plan).Error; err != nil {
			t.Fatal(err)
		}
		if len(plan) == 0 || !strings.Contains(plan[0].Detail, "idx_workspace_volumes_unsettled") {
			t.Errorf("%s: plan %+v", where, plan)
		}
	}
	var index string
	if err := f.s.db.Raw("SELECT sql FROM sqlite_master WHERE name = 'idx_workspace_volumes_owner_name'").Scan(&index).Error; err != nil {
		t.Fatal(err)
	}
	for _, state := range []wsrow.VolumeState{wsrow.VolumeActive, wsrow.VolumeTrashing, wsrow.VolumeTrashed, wsrow.VolumeRestoring, wsrow.VolumeDeleting} {
		if strings.Contains(index, "'"+string(state)+"'") != state.HoldsName() {
			t.Errorf("the unique index and HoldsName differ on %s: %s", state, index)
		}
	}
}
