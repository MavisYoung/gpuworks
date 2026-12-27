package store

import (
	"fmt"
	"testing"

	"gorm.io/gorm"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/sshkeys"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// seedWorkspaceRow inserts a stopped workspace of the default tenant's account
// 1 under id, as change leaves it.
func seedWorkspaceRow(t *testing.T, s *Store, id string, change func(*Workspace)) {
	t.Helper()
	row := Workspace{ID: id, TenantID: DefaultTenantID, UserID: 1, Name: id, Desired: proto.WorkspaceDesiredStopped,
		State: proto.WorkspaceStopped, Generation: 1, Binding: 1, StartSeq: 1, Image: "example.com/base:1"}
	if change != nil {
		change(&row)
	}
	seedRows(t, s, &row)
}

func seedRows(t *testing.T, s *Store, rows ...any) {
	t.Helper()
	for _, row := range rows {
		if err := s.DB().Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
}

// deleteSet runs set on the items in one transaction and announces on topic
// those it did not refuse.
func deleteSet[K comparable](s *Store, keys []string, ids []K, topic string, set func(tx *gorm.DB, ids []K) (map[K]error, error)) ([]error, error) {
	var refused map[K]error
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var err error
		refused, err = set(tx, ids)
		return err
	})
	if err != nil {
		return nil, err
	}
	out := make([]error, len(keys))
	for i, id := range ids {
		if out[i] = refused[id]; out[i] == nil {
			s.Bus.PublishChange(topic, keys[i], wsrow.ChangeDeleted)
		}
	}
	return out, nil
}

// refusingNone adapts a set function that refuses nothing.
func refusingNone[K comparable](set func(*gorm.DB, []K) error) func(*gorm.DB, []K) (map[K]error, error) {
	return func(tx *gorm.DB, ids []K) (map[K]error, error) { return nil, set(tx, ids) }
}

func init() {
	deleteCases["workspace"] = deleteCase{
		named: true,
		seed: func(t *testing.T, s *Store, n int) ([]string, []string) {
			var ids []string
			for i := range n {
				id := fmt.Sprintf("ws-%012d", i)
				seedWorkspaceRow(t, s, id, nil)
				seedRows(t, s, &WorkspaceArg{WorkspaceID: id, List: workspaceCommand, Value: "sleep"},
					&WorkspaceEnv{WorkspaceID: id, Name: "A"}, &WorkspaceMount{WorkspaceID: id, Kind: wsrow.MountModel, RefID: 1, Target: "/m"},
					&WorkspacePort{WorkspaceID: id, Port: 80, Name: "web"}, &WorkspaceBoundCard{WorkspaceID: id, Ident: "GPU-0"},
					&CardClaim{WorkspaceID: id, GPUIndex: i, Held: true, NodeID: 1, Ident: "GPU-0"})
				ids = append(ids, id)
			}
			return ids, nil
		},
		del: func(s *Store, keys []string) ([]error, error) {
			return deleteSet(s, keys, keys, wsrow.Topic, refusingNone(deleteWorkspacesTx))
		},
		topics: []string{wsrow.Topic},
	}
	deleteCases["workspace_volume"] = deleteCase{
		named: true,
		seed: func(t *testing.T, s *Store, n int) ([]string, []string) {
			var ids []string
			for i := range n + 1 {
				id := fmt.Sprintf("vol-%012d", i)
				seedRows(t, s, &WorkspaceVolume{ID: id, TenantID: DefaultTenantID, UserID: 1, Name: id, StorageID: 1, State: wsrow.VolumeActive})
				ids = append(ids, id)
			}
			seedWorkspaceRow(t, s, "ws-000000000000", func(w *Workspace) { w.VolumeID = ids[n] })
			return ids[:n], ids[n:]
		},
		del: func(s *Store, keys []string) ([]error, error) {
			return deleteSet(s, keys, keys, WorkspaceVolumeTopic, deleteWorkspaceVolumesTx)
		},
		topics: []string{WorkspaceVolumeTopic},
	}
	deleteCases["saved_image"] = deleteCase{
		seed: func(t *testing.T, s *Store, n int) ([]string, []string) {
			var ids []string
			for i := range n {
				seedRows(t, s, &WorkspaceImage{ImageID: uint(i + 1), TenantID: DefaultTenantID, UserID: 1, WorkspaceID: "ws-000000000000"})
				ids = append(ids, fmt.Sprint(i+1))
			}
			return ids, nil
		},
		del: func(s *Store, keys []string) ([]error, error) {
			return deleteSet(s, keys, idsOfKeys(keys), "image", refusingNone(deleteSavedImagesTx))
		},
		topics: []string{"image"},
	}
	deleteCases["ssh_key"] = deleteCase{
		seed: func(t *testing.T, s *Store, n int) ([]string, []string) {
			var ids []string
			for i := range n {
				row := UserSSHKey{TenantID: DefaultTenantID, UserID: 1, Name: "k", PublicKey: "ssh-ed25519 A", Fingerprint: fmt.Sprint(i)}
				seedRows(t, s, &row)
				ids = append(ids, fmt.Sprint(row.ID))
			}
			return ids, nil
		},
		del: func(s *Store, keys []string) ([]error, error) {
			return deleteSet(s, keys, idsOfKeys(keys), sshkeys.Topic, refusingNone(deleteSSHKeysTx))
		},
		topics: []string{sshkeys.Topic},
	}
	deleteCases["workspace_shared_dir"] = deleteCase{
		seed: func(t *testing.T, s *Store, n int) ([]string, []string) {
			var ids []string
			for i := range n + 1 {
				row := WorkspaceSharedDir{Name: fmt.Sprintf("dir-%d", i), StorageID: 1}
				seedRows(t, s, &row)
				ids = append(ids, fmt.Sprint(row.ID))
			}
			seedWorkspaceRow(t, s, "ws-000000000000", nil)
			seedRows(t, s, &WorkspaceMount{WorkspaceID: "ws-000000000000", Kind: wsrow.MountShared, RefID: idsOfKeys(ids)[n], Target: "/shared/d"})
			return ids[:n], ids[n:]
		},
		del: func(s *Store, keys []string) ([]error, error) {
			return deleteSet(s, keys, idsOfKeys(keys), WorkspaceSharedDirTopic, deleteWorkspaceSharedDirsTx)
		},
		topics: []string{WorkspaceSharedDirTopic},
	}
	deleteCases["workspace_quota"] = deleteCase{
		seed: func(t *testing.T, s *Store, n int) ([]string, []string) {
			var ids []string
			for i := range n {
				seedRows(t, s, &UserWorkspaceQuota{UserID: uint(i + 1), MaxCards: 1})
				ids = append(ids, fmt.Sprint(i+1))
			}
			return ids, nil
		},
		del: func(s *Store, keys []string) ([]error, error) {
			return deleteSet(s, keys, idsOfKeys(keys), WorkspaceQuotaTopic, refusingNone(deleteWorkspaceQuotasTx))
		},
		topics: []string{WorkspaceQuotaTopic},
	}
}
