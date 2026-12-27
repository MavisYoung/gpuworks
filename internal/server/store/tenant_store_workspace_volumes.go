package store

import (
	"errors"
	"slices"
	"time"

	"gorm.io/gorm"

	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// Data volumes of the tenant (ADR 0173): they outlive the workspaces that
// mount them.

func (t *TenantStore) volumeRow(db *gorm.DB, id string) (WorkspaceVolume, error) {
	var row WorkspaceVolume
	err := t.workspaceVolumes(db).Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, wsrow.ErrVolumeMissing
	}
	return row, err
}

// createWorkspaceVolume is the write of the method of that name.
func (t *TenantStore) createWorkspaceVolume(by *Audit, v wsrow.Volume) (wsrow.Volume, error) {
	var id string
	err := t.s.workspaceWrite(by, t.db(), func(tx *gorm.DB, w *written) error {
		var err error
		if id, err = t.createVolume(tx, v); err != nil {
			return err
		}
		t.volumeChanged(w, id, v.Name, wsrow.ChangeUpdated)
		return nil
	})
	if err != nil {
		return wsrow.Volume{}, err
	}
	return t.WorkspaceVolume(id)
}

// volumeChanged records on w a change of volume id and announces it.
func (t *TenantStore) volumeChanged(w *written, id, name, reason string) {
	w.changed(WorkspaceVolumeAuditObject(wsrow.Volume{ID: id, Name: name, TenantID: uint(t.id)}))
	w.then(func() { t.s.publishOwned(t.id, WorkspaceVolumeTopic, id, reason) })
}

func (t *TenantStore) createVolume(tx *gorm.DB, v wsrow.Volume) (string, error) {
	if err := t.requireAccount(tx, v.UserID); err != nil {
		return "", err
	}
	var storages int64
	if err := tx.Model(&Storage{}).Where("id = ?", v.StorageID).Count(&storages).Error; err != nil {
		return "", err
	}
	if storages == 0 {
		return "", wsrow.ErrNotFound
	}
	if err := t.volumeNameFree(tx, v.UserID, v.Name); err != nil {
		return "", err
	}
	id, err := newRandomID("vol-")
	if err != nil {
		return "", err
	}
	return id, t.mark(tx).Create(&WorkspaceVolume{ID: id, TenantID: t.id, UserID: v.UserID, Name: v.Name,
		StorageID: v.StorageID, LimitBytes: v.LimitBytes, State: wsrow.VolumeActive, CreatedAt: time.Now().UTC()}).Error
}

// volumeNameFree refuses a name another volume of userID holds
// (wsrow.ErrNameTaken).
func (t *TenantStore) volumeNameFree(tx *gorm.DB, userID uint, name string) error {
	var states []wsrow.VolumeState
	if err := t.workspaceVolumes(t.mark(tx)).Where("user_id = ? AND name = ?", userID, name).Pluck("state", &states).Error; err != nil {
		return err
	}
	if slices.ContainsFunc(states, wsrow.VolumeState.HoldsName) {
		return wsrow.ErrNameTaken
	}
	return nil
}

// attachVolume is the volume a new workspace w mounts: a new one, or the
// owner's w.VolumeID that no workspace mounts, or none.
func (t *TenantStore) attachVolume(tx *gorm.DB, w wsrow.Workspace, newVolume *wsrow.Volume) (string, error) {
	if newVolume != nil {
		v := *newVolume
		v.UserID = w.UserID
		return t.createVolume(tx, v)
	}
	if w.VolumeID == "" {
		return "", nil
	}
	row, err := t.volumeRow(t.mark(tx), w.VolumeID)
	if err != nil {
		return "", err
	}
	if row.UserID != w.UserID || !row.State.CanMount() {
		return "", wsrow.ErrVolumeMissing
	}
	mounts, err := volumeMounts(tx, []string{row.ID})
	if err != nil {
		return "", err
	}
	if mounts[row.ID] != "" {
		return "", wsrow.ErrVolumeInUse
	}
	return row.ID, nil
}

// WorkspaceVolume is volume id of the tenant.
func (t *TenantStore) WorkspaceVolume(id string) (wsrow.Volume, error) {
	db := t.reader()
	row, err := t.volumeRow(db, id)
	if err != nil {
		return wsrow.Volume{}, err
	}
	out, err := loadVolumes(db, []WorkspaceVolume{row})
	if err != nil {
		return wsrow.Volume{}, err
	}
	return out[0], nil
}

// WorkspaceVolumesByID are the tenant's volumes among ids.
func (t *TenantStore) WorkspaceVolumesByID(ids []string) ([]wsrow.Volume, error) {
	db := t.reader()
	var rows []WorkspaceVolume
	err := inChunks(ids, func(chunk []string) error {
		var found []WorkspaceVolume
		err := t.workspaceVolumes(db).Where("id IN ?", chunk).Order("id").Find(&found).Error
		rows = append(rows, found...)
		return err
	})
	if err != nil {
		return nil, err
	}
	return loadVolumes(db, rows)
}

// WorkspaceVolumes lists the tenant's volumes, userID's only when not 0.
func (t *TenantStore) WorkspaceVolumes(userID uint) ([]wsrow.Volume, error) {
	db := t.reader()
	q := t.workspaceVolumes(db)
	if userID != 0 {
		q = q.Where("user_id = ?", userID)
	}
	var rows []WorkspaceVolume
	if err := q.Order("user_id, name").Find(&rows).Error; err != nil {
		return nil, err
	}
	return loadVolumes(db, rows)
}

// resizeWorkspaceVolume is the write of the method of that name.
func (t *TenantStore) resizeWorkspaceVolume(by *Audit, id string, limitBytes int64) error {
	return t.s.workspaceWrite(by, t.db(), func(tx *gorm.DB, w *written) error {
		row, err := t.volumeRow(t.mark(tx), id)
		if err != nil {
			return err
		}
		if !row.State.CanMount() {
			return wsrow.ErrState
		}
		if err := t.workspaceVolumes(t.mark(tx)).Where("id = ?", id).Update("limit_bytes", limitBytes).Error; err != nil {
			return err
		}
		mounts, err := volumeMounts(tx, []string{id})
		if err != nil {
			return err
		}
		t.volumeChanged(w, id, row.Name, wsrow.ChangeUpdated)
		if ws := mounts[id]; ws != "" {
			w.then(func() { t.s.workspaceChanged(t.id, ws, true) })
		}
		return nil
	})
}

// RecordWorkspaceVolumeUsage records what a node measured of a volume.
func (t *TenantStore) RecordWorkspaceVolumeUsage(id string, usedBytes int64, enforced bool, at time.Time) error {
	result := t.workspaceVolumes(t.db()).Where("id = ?", id).
		Updates(map[string]any{"used_bytes": usedBytes, "enforced": enforced, "measured_at": at.UTC()})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return wsrow.ErrVolumeMissing
	}
	t.s.publishOwned(t.id, WorkspaceVolumeTopic, id, wsrow.ChangeUpdated)
	return nil
}

// RemoveWorkspaceVolume removes the row of a volume no workspace mounts.
func (t *TenantStore) RemoveWorkspaceVolume(id string) error {
	err := t.db().Transaction(func(tx *gorm.DB) error {
		if _, err := t.volumeRow(t.mark(tx), id); err != nil {
			return err
		}
		refused, err := deleteWorkspaceVolumesTx(tx, []string{id})
		if err != nil {
			return err
		}
		return refused[id]
	})
	if err != nil {
		return err
	}
	t.s.publishOwned(t.id, WorkspaceVolumeTopic, id, wsrow.ChangeDeleted)
	return nil
}
