package store

import (
	"gorm.io/gorm"

	"gpuworks.ai/gpuworks/internal/server/messages"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// WorkspaceVolumeTopic is the bus topic of data volume changes; the key is the
// volume's ID.
const WorkspaceVolumeTopic = "workspace_volume"

// volumeMounts is which workspace mounts each of the volumes ids; which one
// does is recorded on the workspace only.
func volumeMounts(db *gorm.DB, ids []string) (map[string]string, error) {
	out := make(map[string]string, len(ids))
	err := inChunks(ids, func(chunk []string) error {
		var rows []Workspace
		if err := acrossTenants(db).db.Select("id", "volume_id").Where("volume_id IN ? AND volume_id <> ''", chunk).Find(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			out[r.VolumeID] = r.ID
		}
		return nil
	})
	return out, err
}

func loadVolumes(db *gorm.DB, rows []WorkspaceVolume) ([]wsrow.Volume, error) {
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	mounts, err := volumeMounts(db, ids)
	if err != nil {
		return nil, err
	}
	out := make([]wsrow.Volume, len(rows))
	for i, r := range rows {
		out[i] = wsrow.Volume{ID: r.ID, TenantID: uint(r.TenantID), UserID: r.UserID, Name: r.Name, StorageID: r.StorageID,
			NodeID: r.NodeID, LimitBytes: r.LimitBytes, CreatedAt: r.CreatedAt, UsedBytes: r.UsedBytes, MeasuredAt: r.MeasuredAt,
			Enforced: r.Enforced, State: r.State, PurgeAt: r.PurgeAt, WorkspaceID: mounts[r.ID]}
	}
	return out, nil
}

// deleteWorkspaceVolumesTx removes the rows of the volumes ids that no
// workspace mounts and answers the refusal of each one kept.
func deleteWorkspaceVolumesTx(tx *gorm.DB, ids []string) (map[string]error, error) {
	mounts, err := volumeMounts(tx, ids)
	if err != nil {
		return nil, err
	}
	refused := map[string]error{}
	var gone []string
	for _, id := range ids {
		if mounts[id] == "" {
			gone = append(gone, id)
			continue
		}
		refused[id] = &InUseError{Code: messages.ErrorWorkspaceVolumeInUse,
			Referrers: []ReferrerGroup{{Kind: "workspace", Count: 1}},
			Fallback:  "a compute container mounts the volume", Err: wsrow.ErrVolumeInUse}
	}
	return refused, inChunks(gone, func(chunk []string) error {
		return acrossTenants(tx).db.Where("id IN ?", chunk).Delete(&WorkspaceVolume{}).Error
	})
}

// GetWorkspaceVolumeAcrossTenants is volume id whoever owns it
// (wsrow.ErrVolumeMissing).
func (s *Store) GetWorkspaceVolumeAcrossTenants(id string) (wsrow.Volume, error) {
	db := s.reader()
	var rows []WorkspaceVolume
	if err := acrossTenants(db).db.Where("id = ?", id).Find(&rows).Error; err != nil {
		return wsrow.Volume{}, err
	}
	if len(rows) == 0 {
		return wsrow.Volume{}, wsrow.ErrVolumeMissing
	}
	out, err := loadVolumes(db, rows)
	if err != nil {
		return wsrow.Volume{}, err
	}
	return out[0], nil
}

// ListWorkspaceVolumesAcrossTenants are every tenant's volumes.
func (s *Store) ListWorkspaceVolumesAcrossTenants() ([]wsrow.Volume, error) {
	db := s.reader()
	var rows []WorkspaceVolume
	if err := acrossTenants(db).db.Order("id").Find(&rows).Error; err != nil {
		return nil, err
	}
	return loadVolumes(db, rows)
}
