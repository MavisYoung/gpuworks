package store

import (
	"time"

	"gorm.io/gorm"

	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// The trash of data volumes: which state a volume is in, and what the platform
// does to those that wait for their files to be moved (wsrow.VolumeState has
// the rules).

// UnsettledWorkspaceVolumesAcrossTenants are the volumes whose files a node is
// still to move or erase.
func (s *Store) UnsettledWorkspaceVolumesAcrossTenants() ([]wsrow.Volume, error) {
	db := s.reader()
	var rows []WorkspaceVolume
	// The first condition is what the partial index holds.
	if err := acrossTenants(db).db.Where("state <> 'active' AND state IN ?",
		[]wsrow.VolumeState{wsrow.VolumeTrashing, wsrow.VolumeRestoring, wsrow.VolumeDeleting}).
		Order("id").Find(&rows).Error; err != nil {
		return nil, err
	}
	return loadVolumes(db, rows)
}

// PurgeDueWorkspaceVolumesAcrossTenants marks the volumes whose time in the
// trash is over as deleting: from then on none can be restored. It takes the
// writer only when there is one.
func (s *Store) PurgeDueWorkspaceVolumesAcrossTenants(now time.Time) error {
	const due = "state <> 'active' AND state IN ? AND purge_at <= ?"
	inTrash := []wsrow.VolumeState{wsrow.VolumeTrashing, wsrow.VolumeTrashed}
	var rows []WorkspaceVolume
	if err := acrossTenants(s.reader()).db.Select("id", "tenant_id").Where(due, inTrash, now.UTC()).
		Find(&rows).Error; err != nil || len(rows) == 0 {
		return err
	}
	if err := acrossTenants(s.db).db.Model(&WorkspaceVolume{}).Where(due, inTrash, now.UTC()).
		Updates(map[string]any{"state": wsrow.VolumeDeleting, "purge_at": nil}).Error; err != nil {
		return err
	}
	for _, r := range rows {
		s.publishOwned(r.TenantID, WorkspaceVolumeTopic, r.ID, wsrow.ChangeUpdated)
	}
	return nil
}

// SettleWorkspaceVolume notes that the files of a volume are where state wants
// them. One in another state by now (deleted again, restored) is left alone:
// its files are to be moved once more.
func (t *TenantStore) SettleWorkspaceVolume(id string, state wsrow.VolumeState) error {
	res := t.workspaceVolumes(t.db()).Where("id = ? AND state = ?", id, state).Update("state", state.Settled())
	if res.Error == nil && res.RowsAffected > 0 {
		t.s.publishOwned(t.id, WorkspaceVolumeTopic, id, wsrow.ChangeUpdated)
	}
	return res.Error
}

// trashWorkspaceVolume is the write of the method of that name.
func (t *TenantStore) trashWorkspaceVolume(by *Audit, id string, purgeAt time.Time) error {
	at := purgeAt.UTC()
	return t.moveVolume(by, id, wsrow.VolumeState.CanTrash, func(*gorm.DB, *WorkspaceVolume) (map[string]any, error) {
		return map[string]any{"state": wsrow.VolumeTrashing, "purge_at": &at}, nil
	})
}

// purgeWorkspaceVolume is the write of the method of that name.
func (t *TenantStore) purgeWorkspaceVolume(by *Audit, id string) error {
	return t.moveVolume(by, id, wsrow.VolumeState.CanPurge, func(*gorm.DB, *WorkspaceVolume) (map[string]any, error) {
		return map[string]any{"state": wsrow.VolumeDeleting, "purge_at": nil}, nil
	})
}

// restoreWorkspaceVolume is the write of the method of that name.
func (t *TenantStore) restoreWorkspaceVolume(by *Audit, id, name string) error {
	return t.moveVolume(by, id, wsrow.VolumeState.CanRestore, func(tx *gorm.DB, row *WorkspaceVolume) (map[string]any, error) {
		if name != "" {
			row.Name = name
		}
		if err := t.volumeNameFree(tx, row.UserID, row.Name); err != nil {
			return nil, err
		}
		return map[string]any{"state": wsrow.VolumeRestoring, "purge_at": nil, "name": row.Name}, nil
	})
}

// moveVolume changes volume id, which no workspace mounts, to what change
// says, when its state allows it (wsrow.ErrState), and has its files moved.
func (t *TenantStore) moveVolume(by *Audit, id string, allowed func(wsrow.VolumeState) bool,
	change func(tx *gorm.DB, row *WorkspaceVolume) (map[string]any, error)) error {
	return t.s.workspaceWrite(by, t.db(), func(tx *gorm.DB, w *written) error {
		row, err := t.volumeRow(t.mark(tx), id)
		if err != nil {
			return err
		}
		mounts, err := volumeMounts(tx, []string{id})
		if err != nil {
			return err
		}
		if mounts[id] != "" {
			return wsrow.ErrVolumeInUse
		}
		if !allowed(row.State) {
			return wsrow.ErrState
		}
		values, err := change(tx, &row)
		if err != nil {
			return err
		}
		if err := t.workspaceVolumes(t.mark(tx)).Where("id = ?", id).Updates(values).Error; err != nil {
			return err
		}
		t.volumeChanged(w, id, row.Name, wsrow.ChangeUpdated)
		w.then(func() { t.s.publishOwned(t.id, wsrow.TopicVolumeFiles, id, wsrow.ChangeUpdated) })
		return nil
	})
}
