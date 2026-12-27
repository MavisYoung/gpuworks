package store

import (
	"maps"
	"slices"

	"gorm.io/gorm"

	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// A pass over the queue asks about every waiting workspace at once, on a full
// site mostly to hear that nothing changed. Answering reads the cards and the
// queue once and plans every claim as the claim itself would.

// moves reports whether claiming for the waiting row would change something:
// it finds its cards, or the node it keeps cards on has to change.
func (p claimPlan) moves(row *Workspace) bool {
	if p.on != nil {
		return true
	}
	if keepsWaitNode(p.candidates, row) {
		return false
	}
	return len(p.candidates) > 0 || row.WaitNodeID != 0
}

// ClaimableWorkspacesAcrossTenants are those of the waiting workspaces claims
// is keyed by whose ClaimWaitingWorkspace would do something now: take cards,
// move what it keeps, or refuse its owner. It only spares the others a claim:
// the claim decides.
func (s *Store) ClaimableWorkspacesAcrossTenants(claims map[string]wsrow.Claim) (map[string]bool, error) {
	out := map[string]bool{}
	if len(claims) == 0 {
		return out, nil
	}
	facts, rows, err := s.readPass(claims)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		row := &rows[i]
		claim := claims[row.ID]
		if s.TenantRefusal(row.TenantID) != nil {
			out[row.ID] = row.WaitNodeID != 0
			continue
		}
		p, err := planClaim(facts, row, claim, true)
		switch {
		case refusedForOwner(err):
			out[row.ID] = row.WaitNodeID != 0
		case err != nil:
			out[row.ID] = true // the claim says what is wrong
		default:
			out[row.ID] = p.moves(row)
		}
	}
	maps.DeleteFunc(out, func(_ string, claimable bool) bool { return !claimable })
	return out, nil
}

// passFacts are the claimFacts of every waiting workspace of a pass, read at
// once.
type passFacts struct {
	queue   waitingQueue
	owner   map[string]uint // workspace to account, of the waiting's owners
	held    map[uint]int    // cards held by account
	heldBy  map[string]int  // cards held by workspace
	volumes map[string]WorkspaceVolume
	local   map[uint]bool // storage is local to a node
	bounds  map[string][]WorkspaceBoundCard
	free    map[uint][]freeCard
}

// readPass reads the facts of the claims' workspaces and their rows, those
// that still wait.
func (s *Store) readPass(claims map[string]wsrow.Claim) (*passFacts, []Workspace, error) {
	db := s.reader()
	f := &passFacts{owner: map[string]uint{}, held: map[uint]int{}, heldBy: map[string]int{},
		volumes: map[string]WorkspaceVolume{}, local: map[uint]bool{}, bounds: map[string][]WorkspaceBoundCard{}, free: map[uint][]freeCard{}}
	var err error
	if f.queue, err = readQueue(db); err != nil {
		return nil, nil, err
	}
	var rows []Workspace
	if err := inChunks(slices.Sorted(maps.Keys(claims)), func(chunk []string) error {
		var found []Workspace
		err := acrossTenants(db).db.Where("id IN ?", chunk).Where(whereWaiting).Find(&found).Error
		rows = append(rows, found...)
		return err
	}); err != nil {
		return nil, nil, err
	}
	for _, read := range []func(*gorm.DB, []Workspace) error{f.readHeld, f.readVolumes, f.readBounds} {
		if err := read(db, rows); err != nil {
			return nil, nil, err
		}
	}
	return f, rows, f.readCards(db, claims)
}

func (f *passFacts) readHeld(db *gorm.DB, rows []Workspace) error {
	users, tenants := map[uint]bool{}, map[TenantID]bool{}
	for _, r := range rows {
		users[r.UserID], tenants[r.TenantID] = true, true
	}
	var ids []string
	if err := inChunks(slices.Sorted(maps.Keys(users)), func(chunk []uint) error {
		var owned []Workspace
		// The tenants are named for the index over (tenant, owner).
		err := acrossTenants(db).db.Select("id", "user_id").
			Where("tenant_id IN ? AND user_id IN ?", slices.Sorted(maps.Keys(tenants)), chunk).Find(&owned).Error
		for _, w := range owned {
			f.owner[w.ID] = w.UserID
			ids = append(ids, w.ID)
		}
		return err
	}); err != nil {
		return err
	}
	return inChunks(ids, func(chunk []string) error {
		var held []CardClaim
		if err := workspaceChildren(acrossTenants(db).db, chunk).Where("held").Find(&held).Error; err != nil {
			return err
		}
		for _, c := range held {
			f.heldBy[c.WorkspaceID]++
			f.held[f.owner[c.WorkspaceID]]++
		}
		return nil
	})
}

func (f *passFacts) readVolumes(db *gorm.DB, rows []Workspace) error {
	var ids []string
	for _, r := range rows {
		if r.VolumeID != "" {
			ids = append(ids, r.VolumeID)
		}
	}
	var storages []uint
	if err := inChunks(ids, func(chunk []string) error {
		var volumes []WorkspaceVolume
		err := acrossTenants(db).db.Where("id IN ?", chunk).Find(&volumes).Error
		for _, v := range volumes {
			f.volumes[v.ID] = v
			storages = append(storages, v.StorageID)
		}
		return err
	}); err != nil {
		return err
	}
	return inChunks(storages, func(chunk []uint) error {
		var found []Storage
		err := db.Select("id", "type").Where("id IN ?", chunk).Find(&found).Error
		for _, st := range found {
			f.local[st.ID] = localStorage(st)
		}
		return err
	})
}

func (f *passFacts) readBounds(db *gorm.DB, rows []Workspace) error {
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	return inChunks(ids, func(chunk []string) error {
		var bound []WorkspaceBoundCard
		err := workspaceChildren(acrossTenants(db).db, chunk).Order("gpu_index").Find(&bound).Error
		for _, c := range bound {
			f.bounds[c.WorkspaceID] = append(f.bounds[c.WorkspaceID], c)
		}
		return err
	})
}

// readCards reads the free cards of every candidate of the pass.
func (f *passFacts) readCards(db *gorm.DB, claims map[string]wsrow.Claim) error {
	nodes := map[uint]bool{}
	least := 0
	for _, claim := range claims {
		count := max(claim.Want.Count, len(claim.Want.Indexes))
		if least == 0 || count < least {
			least = count
		}
		for _, c := range claim.Candidates {
			nodes[c.NodeID] = true
		}
	}
	return inChunks(slices.Sorted(maps.Keys(nodes)), func(chunk []uint) error {
		found, err := freeCards(db, chunk, "", least) // a waiting workspace holds none
		maps.Copy(f.free, found)
		return err
	})
}

func (f *passFacts) used(row *Workspace) (int, error) {
	return f.held[row.UserID] - f.heldBy[row.ID], nil
}

func (f *passFacts) volume(id string) (WorkspaceVolume, bool, error) {
	if id == "" {
		return WorkspaceVolume{}, false, nil
	}
	v, ok := f.volumes[id]
	local, known := f.local[v.StorageID]
	if !ok || !known {
		return v, false, wsrow.ErrVolumeMissing
	}
	return v, local, nil
}

func (f *passFacts) bound(row *Workspace) ([]WorkspaceBoundCard, error) { return f.bounds[row.ID], nil }

func (f *passFacts) waiting() (waitingQueue, error) { return f.queue, nil }

func (f *passFacts) cards(_ *Workspace, want wsrow.Want, _ []wsrow.Candidate) cardSource {
	return passCards{f, want}
}

type passCards struct {
	f    *passFacts
	want wsrow.Want
}

func (c passCards) on(node uint) ([]wsrow.Card, bool, error) {
	cards, ok := c.f.free[node]
	if len(cards) < c.want.Count {
		return nil, ok, nil
	}
	return cardsOfKind(cards, c.want), ok, nil
}

func (c passCards) exists(node uint) (bool, error) {
	_, ok := c.f.free[node]
	return ok, nil
}
