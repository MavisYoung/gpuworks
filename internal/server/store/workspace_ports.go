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

// freeEntryPorts gives the ports of portsWithoutEntry a free port of pool each,
// for as many as there are. Nothing is written.
func freeEntryPorts(db *gorm.DB, pool wsrow.PortRange) ([]WorkspacePort, error) {
	missing, err := portsWithoutEntry(db, pool)
	if err != nil || len(missing) == 0 {
		return nil, err
	}
	var used []int
	if err := acrossTenants(db).db.Model(&WorkspacePort{}).Where("entry_port > 0").Pluck("entry_port", &used).Error; err != nil {
		return nil, err
	}
	taken := map[int]bool{}
	for _, p := range used {
		taken[p] = true
	}
	given := 0
	for entry := pool.First; entry <= pool.Last && given < len(missing); entry++ {
		if !taken[entry] {
			missing[given].EntryPort = entry
			given++
		}
	}
	return missing[:given], nil
}

// AssignWorkspaceEntryPortsAcrossTenants gives every HTTP port of a running
// workspace that has none a free port of pool, while there are any. They are
// given back when the workspace stops.
func (s *Store) AssignWorkspaceEntryPortsAcrossTenants(pool wsrow.PortRange) error {
	// Mostly nothing is missing, or the pool is used up: no transaction then.
	if given, err := freeEntryPorts(s.reader(), pool); err != nil || len(given) == 0 {
		return err
	}
	var changed []string
	err := s.db.Transaction(func(tx *gorm.DB) error {
		changed = nil
		given, err := freeEntryPorts(tx, pool)
		if err != nil {
			return err
		}
		for _, row := range given {
			err := workspaceChildren(acrossTenants(tx).db, []string{row.WorkspaceID}).Model(&WorkspacePort{}).Where("port = ?", row.Port).Update("entry_port", row.EntryPort).Error
			if err != nil {
				return err
			}
			changed = append(changed, row.WorkspaceID)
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
