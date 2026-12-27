package store

import (
	"fmt"
	"testing"
	"time"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/sshkeys"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// Every write of a request records one event naming its object, in the
// object's tenant and in its own transaction: when the append fails nothing is
// written and nothing announced. The platform's own writes record nothing.
func TestAuditedWorkspaceWrites(t *testing.T) {
	f := newWSFixtureWith(t, OpenOptions{Audit: true}, 2)
	node := f.nodes[0]
	ten, other := f.tenant(DefaultTenantID), f.tenant(2)
	events := f.s.Bus.Subscribe(256, wsrow.Topic, wsrow.TopicDesired, sshkeys.Topic, WorkspaceVolumeTopic,
		WorkspaceQuotaTopic, WorkspaceSharedDirTopic, "setting")
	defer events.Close()
	rename := func(from, to string) {
		t.Helper()
		if err := f.s.DB().Exec("ALTER TABLE " + from + " RENAME TO " + to).Error; err != nil {
			t.Fatal(err)
		}
	}
	audited := func(name string, run func() error, object func() AuditObject) {
		t.Helper()
		before := len(storedAudit(t, f.s))
		for len(events.C()) > 0 {
			<-events.C()
		}
		rename("audit_events", "audit_away")
		err := run()
		rename("audit_away", "audit_events")
		if err == nil || len(events.C()) != 0 {
			t.Fatalf("%s with a failing append = %v, %d announced", name, err, len(events.C()))
		}
		// The same write now succeeds, so the failed one left nothing behind.
		if err := run(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		rows := storedAudit(t, f.s)
		if len(rows) != before+1 {
			t.Fatalf("%s: %d events, want 1", name, len(rows)-before)
		}
		row, want := rows[len(rows)-1], object()
		tenant := want.tenant
		if tenant == 0 {
			tenant = DefaultTenantID
		}
		if row.ObjectKind == nil || *row.ObjectKind != fmt.Sprint(want.kind) || *row.ObjectID != want.id ||
			row.ObjectName == nil || *row.ObjectName != want.name || row.TenantID != tenant {
			t.Fatalf("%s: event %+v, want %+v", name, row, want)
		}
	}
	silent := func(name string, run func() error) {
		t.Helper()
		before := len(storedAudit(t, f.s))
		if err := run(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if n := len(storedAudit(t, f.s)) - before; n != 0 {
			t.Fatalf("%s appended %d events", name, n)
		}
	}
	errOf := func(_ wsrow.Workspace, err error) error { return err }

	audited("policy", func() error { return f.site().SetWorkspacePolicy(wsrow.DefaultPolicy()) },
		func() AuditObject { return SettingAuditObject(SettingWorkspaces) })
	var dir wsrow.SharedDir
	dirObject := func() AuditObject { return WorkspaceSharedDirAuditObject(dir.ID, "sets") }
	audited("save directory", func() error {
		saved, err := f.site().SaveWorkspaceSharedDir(wsrow.SharedDir{Name: "sets", StorageID: f.storage, Rel: "sets"})
		if err == nil {
			dir = saved
		}
		return err
	}, dirObject)
	var volume wsrow.Volume
	volumeObject := func() AuditObject { return WorkspaceVolumeAuditObject(volume) }
	audited("create volume", func() error {
		v, err := ten.CreateWorkspaceVolume(wsrow.Volume{UserID: f.alice, Name: "data", StorageID: f.storage})
		if err == nil {
			volume = v
		}
		return err
	}, volumeObject)
	w := wsrow.Workspace{ID: "ws-aaaaaaaaaaaa", TenantID: uint(DefaultTenantID), Name: "dev"}
	wsObject := func() AuditObject { return WorkspaceAuditObject(w) }
	audited("create", func() error {
		return errOf(ten.CreateWorkspace(wsrow.Workspace{ID: w.ID, UserID: f.alice, Name: w.Name, Image: "x", VolumeID: volume.ID},
			nil, f.claim(1, node)))
	}, wsObject)
	audited("add port", func() error { return errOf(ten.AddWorkspacePort(w.ID, wsrow.Port{Port: 80, Name: "web"})) }, wsObject)
	audited("port visibility", func() error {
		return errOf(ten.SetWorkspacePortVisibility(w.ID, 80, wsrow.VisibilityPublic))
	}, wsObject)
	audited("remove port", func() error { return errOf(ten.RemoveWorkspacePort(w.ID, 80)) }, wsObject)
	until := time.Now().Add(time.Hour)
	audited("keep", func() error { return errOf(ten.KeepWorkspaceUntil(w.ID, &until)) }, wsObject)
	audited("resize volume", func() error { return ten.ResizeWorkspaceVolume(volume.ID, 1<<30) }, volumeObject)
	audited("restart", func() error { return errOf(ten.RestartWorkspace(w.ID)) }, wsObject)
	silent("a report", func() error {
		return f.s.ApplyWorkspaceReportAcrossTenants(reportOf(f.get(t, w.ID), proto.WorkspaceRunning))
	})
	silent("idle", func() error { return f.s.SetWorkspacesIdleAcrossTenants(map[string]*time.Time{w.ID: &until}) })
	silent("volume usage", func() error { return ten.RecordWorkspaceVolumeUsage(volume.ID, 1, true, time.Now()) })
	audited("snapshot", func() error { return errOf(ten.RequestWorkspaceSnapshot(w.ID, "mine")) }, wsObject)
	silent("snapshot outcome", func() error {
		r := reportOf(f.get(t, w.ID), proto.WorkspaceRunning)
		r.Snapshot = &wsrow.SnapshotReport{Seq: 1, State: proto.WorkspaceSnapshotFailed}
		return f.s.ApplyWorkspaceReportAcrossTenants(r)
	})
	audited("stop", func() error { return errOf(ten.writes().StopWorkspace(w.ID, "", "")) }, wsObject)
	silent("stopping what is stopping", func() error { return errOf(ten.writes().StopWorkspace(w.ID, "", "")) })
	silent("a stopped report", func() error {
		return f.s.ApplyWorkspaceReportAcrossTenants(reportOf(f.get(t, w.ID), proto.WorkspaceStopped))
	})
	audited("start", func() error { return errOf(ten.StartWorkspace(w.ID, f.claim(1, node))) }, wsObject)
	silent("the platform's stop", func() error { return errOf(ten.StopWorkspace(w.ID, proto.ErrorWorkspaceIdle, "idle")) })
	waiting := f.create(t, f.alice, "later", f.waiting(f.claim(2, node)))
	silent("the report of that stop", func() error {
		return f.s.ApplyWorkspaceReportAcrossTenants(reportOf(f.get(t, w.ID), proto.WorkspaceStopped))
	})
	silent("the queue's claim", func() error { return errOf(ten.ClaimWaitingWorkspace(waiting.ID, f.claim(2, node))) })

	carol := func() AuditObject { return UserAuditObject(&User{ID: f.carol, Username: "carol", TenantID: 2}) }
	audited("quota", func() error { return other.SetWorkspaceQuota(f.carol, &wsrow.Quota{MaxCards: 1}) }, carol)
	var key sshkeys.Key
	keyObject := func() AuditObject { return SSHKeyAuditObject(2, key.ID, "laptop") }
	audited("add key", func() error {
		added, err := other.AddSSHKey(sshkeys.Key{UserID: f.carol, Name: "laptop", PublicKey: "ssh-ed25519 A", Fingerprint: "f"})
		if err == nil {
			key = added
		}
		return err
	}, keyObject)
	audited("remove key", func() error { return other.RemoveSSHKey(f.carol, key.ID) }, keyObject)

	audited("delete", func() error {
		_, err := ten.DeleteWorkspace(w.ID)
		return err
	}, wsObject)
	silent("a removed report", func() error {
		r := reportOf(f.get(t, w.ID), proto.WorkspaceStopped)
		r.Removed = true
		return f.s.ApplyWorkspaceReportAcrossTenants(r)
	})
	audited("trash volume", func() error { return ten.TrashWorkspaceVolume(volume.ID, time.Now().Add(time.Hour)) }, volumeObject)
	silent("settle volume", func() error { return ten.SettleWorkspaceVolume(volume.ID, wsrow.VolumeTrashing) })
	audited("restore volume", func() error { return ten.RestoreWorkspaceVolume(volume.ID, "") }, volumeObject)
	audited("purge volume", func() error { return ten.PurgeWorkspaceVolume(volume.ID) }, volumeObject)
	silent("remove volume", func() error { return ten.RemoveWorkspaceVolume(volume.ID) })
	audited("delete directory", func() error { return f.site().DeleteWorkspaceSharedDir(dir.ID) }, dirObject)
}
