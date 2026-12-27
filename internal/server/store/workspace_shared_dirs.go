package store

import (
	"errors"

	"gorm.io/gorm"

	"gpuworks.ai/gpuworks/internal/server/messages"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// WorkspaceSharedDirTopic is the bus topic of shared directory changes; the
// key is the directory's ID.
const WorkspaceSharedDirTopic = "workspace_shared_dir"

func (r WorkspaceSharedDir) wsrow() wsrow.SharedDir {
	return wsrow.SharedDir{ID: r.ID, Name: r.Name, StorageID: r.StorageID, Rel: r.Rel, ReadOnly: r.ReadOnly}
}

// WorkspaceSharedDirs lists the shared directories by name.
func (s *Store) WorkspaceSharedDirs() ([]wsrow.SharedDir, error) {
	var rows []WorkspaceSharedDir
	if err := s.reader().Order("name").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]wsrow.SharedDir, len(rows))
	for i, r := range rows {
		out[i] = r.wsrow()
	}
	return out, nil
}

// saveWorkspaceSharedDir is the write of the method of that name.
func (s *Store) saveWorkspaceSharedDir(by *Audit, dir wsrow.SharedDir) (wsrow.SharedDir, error) {
	row := WorkspaceSharedDir{ID: dir.ID, Name: dir.Name, StorageID: dir.StorageID, Rel: dir.Rel, ReadOnly: dir.ReadOnly}
	err := s.workspaceWrite(by, s.db, func(tx *gorm.DB, w *written) error {
		var storages, taken int64
		if err := tx.Model(&Storage{}).Where("id = ?", row.StorageID).Count(&storages).Error; err != nil {
			return err
		}
		if storages == 0 {
			return wsrow.ErrNotFound
		}
		if err := tx.Model(&WorkspaceSharedDir{}).Where("name = ? AND id <> ?", row.Name, row.ID).Count(&taken).Error; err != nil {
			return err
		}
		if taken > 0 {
			return wsrow.ErrNameTaken
		}
		var err error
		if row.ID == 0 {
			err = tx.Create(&row).Error
		} else if err = requireSharedDir(tx, row.ID); err == nil {
			err = tx.Model(&WorkspaceSharedDir{}).Where("id = ?", row.ID).Select("*").Omit("id").Updates(&row).Error
		}
		w.changed(WorkspaceSharedDirAuditObject(row.ID, row.Name))
		w.then(func() { s.Bus.PublishChange(WorkspaceSharedDirTopic, uintKey(row.ID), wsrow.ChangeUpdated) })
		return err
	})
	if err != nil {
		return wsrow.SharedDir{}, err
	}
	return row.wsrow(), nil
}

func requireSharedDir(tx *gorm.DB, id uint) error {
	_, err := sharedDir(tx, id)
	return err
}

func sharedDir(tx *gorm.DB, id uint) (WorkspaceSharedDir, error) {
	var row WorkspaceSharedDir
	err := tx.Select("id", "name").Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, wsrow.ErrNotFound
	}
	return row, err
}

// deleteWorkspaceSharedDir is the write of the method of that name.
func (s *Store) deleteWorkspaceSharedDir(by *Audit, id uint) error {
	return s.workspaceWrite(by, s.db, func(tx *gorm.DB, w *written) error {
		row, err := sharedDir(tx, id)
		if err != nil {
			return err
		}
		refused, err := deleteWorkspaceSharedDirsTx(tx, []uint{id})
		if err != nil {
			return err
		}
		w.changed(WorkspaceSharedDirAuditObject(id, row.Name))
		w.then(func() { s.Bus.PublishChange(WorkspaceSharedDirTopic, uintKey(id), wsrow.ChangeDeleted) })
		return refused[id]
	})
}

// deleteWorkspaceSharedDirsTx removes the directories ids that no workspace
// mounts and answers the refusal of each one kept.
func deleteWorkspaceSharedDirsTx(tx *gorm.DB, ids []uint) (map[uint]error, error) {
	var mounted []uint
	if err := acrossTenants(tx).db.Model(&WorkspaceMount{}).Where("kind = ? AND ref_id IN ?", wsrow.MountShared, ids).
		Distinct().Pluck("ref_id", &mounted).Error; err != nil {
		return nil, err
	}
	refused := map[uint]error{}
	for _, id := range mounted {
		refused[id] = &InUseError{Code: messages.ErrorWorkspaceSharedDirInUse,
			Fallback: "compute containers mount the shared directory", Err: wsrow.ErrState}
	}
	var gone []uint
	for _, id := range ids {
		if refused[id] == nil {
			gone = append(gone, id)
		}
	}
	return refused, inChunks(gone, func(chunk []uint) error {
		return tx.Where("id IN ?", chunk).Delete(&WorkspaceSharedDir{}).Error
	})
}
