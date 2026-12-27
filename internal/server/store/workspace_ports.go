package store

import (
	"slices"

	"gorm.io/gorm"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/bus"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// portsWithoutEntry are the HTTP ports of running workspaces, every tenant's,
// that hold no port of pool.
func portsWithoutEntry(db *gorm.DB, pool wsrow.PortRange) ([]WorkspacePort, error) {
	var out []WorkspacePort
	running := acrossTenants(db).db.Model(&Workspace{}).Select("id").Where(whereRunning).Where("desired = ?", proto.WorkspaceDesiredRunning)
	err := acrossTenants(db).db.Where("protocol = ? AND (entry_port < ? OR entry_port > ?) AND workspace_id IN (?)", wsrow.PortHTTP, pool.First, pool.Last, running).
		Order("workspace_id, pos").Find(&out).Error
	return out, err
}

// AssignWorkspaceEntryPortsAcrossTenants gives every HTTP port of a running
// workspace that has none a free port of pool, while there are any. They are
// given back when the workspace stops.
func (s *Store) AssignWorkspaceEntryPortsAcrossTenants(pool wsrow.PortRange) error {
	// Mostly there is nothing to do, and then nothing is written.
	if missing, err := portsWithoutEntry(s.reader(), pool); err != nil || len(missing) == 0 {
		return err
	}
	var changed []string
	err := s.db.Transaction(func(tx *gorm.DB) error {
		changed = nil
		missing, err := portsWithoutEntry(tx, pool)
		if err != nil {
			return err
		}
		var used []int
		if err := acrossTenants(tx).db.Model(&WorkspacePort{}).Where("entry_port > 0").Pluck("entry_port", &used).Error; err != nil {
			return err
		}
		taken := map[int]bool{}
		for _, p := range used {
			taken[p] = true
		}
		next := pool.First
		for _, row := range missing {
			for ; next <= pool.Last && taken[next]; next++ {
			}
			if next > pool.Last {
				return nil
			}
			err := workspaceChildren(acrossTenants(tx).db, []string{row.WorkspaceID}).Model(&WorkspacePort{}).Where("port = ?", row.Port).Update("entry_port", next).Error
			if err != nil {
				return err
			}
			changed = append(changed, row.WorkspaceID)
			next++
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, id := range slices.Compact(changed) {
		s.Bus.Publish(bus.Event{Topic: wsrow.Topic, Key: id, Reason: wsrow.ChangeUpdated})
	}
	return nil
}

// WorkspaceBehindEntryPortAcrossTenants is the workspace and its port that hold
// a port of the entry pool.
func (s *Store) WorkspaceBehindEntryPortAcrossTenants(entry int) (id string, port int, err error) {
	var rows []WorkspacePort
	if entry > 0 {
		err = acrossTenants(s.reader()).db.Where("entry_port > 0 AND entry_port = ?", entry).Find(&rows).Error
	}
	if err == nil && len(rows) == 0 {
		err = wsrow.ErrNotFound
	}
	if err != nil {
		return "", 0, err
	}
	return rows[0].WorkspaceID, rows[0].Port, nil
}
