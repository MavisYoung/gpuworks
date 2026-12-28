package app

import (
	"cmp"
	"maps"
	"slices"

	"gpuworks.ai/gpuworks/internal/proto"
)

// Even a confirmed engine can have a charge left over from an earlier
// guess. Its PID must not be used as evidence of foreign ownership.
func (u cardUsage) unconfirmedForeign(p proto.CardProcess) bool {
	key := processKey(p)
	return u.guessed[key] || u.own[key]
}

func (u cardUsage) pendingCharges(own processSet) processSet {
	var pending processSet
	for _, p := range u.foreign {
		key := processKey(p)
		if u.unconfirmedForeign(p) && !own[key] {
			if pending == nil {
				pending = make(processSet)
			}
			pending[key] = true
		}
	}
	return pending
}

// classifyShared returns the outside charge and the identities used to
// reach it. It never edits the previous round or the caller's observations.
func classifyShared(prev cardUsage, r cardReading, partial bool) (foreign []proto.CardProcess, own, guessed processSet) {
	known := make(map[processID]int64, len(prev.foreign))
	for _, p := range prev.foreign {
		if p.PID > 0 && !prev.unconfirmedForeign(p) {
			known[processKey(p)] = p.MemoryBytes
		}
	}
	// A complete read without fresh root evidence can claim only the
	// ordinary worker slots, even if a previous lookup proved more workers.
	previous := prev.own
	if !partial && len(previous) > r.slots {
		previous = nil
	}
	own = make(processSet)
	var fresh []proto.CardProcess
	for _, p := range r.rows {
		key := processKey(p)
		memory, wasForeign := known[key]
		switch {
		case r.verified != nil:
			// A successful root lookup supersedes both guesses and the
			// previous PID associations, even if none of these PIDs is ours.
			if r.verified[p.PID] {
				own[key] = true
				continue
			}
		case p.PID <= 0:
			// Anonymous rows cannot establish the owner of an engine slot.
		case prev.guessed[key]:
			fresh = append(fresh, p)
			continue
		case previous[key]:
			own[key] = true
			continue
		case !wasForeign:
			fresh = append(fresh, p)
			continue
		}
		if !partial && p.MemoryBytes <= 0 {
			p.MemoryBytes = memory
		}
		foreign = append(foreign, p)
	}

	// Confirmed workers can be missing from an incomplete list. Guessed
	// workers are back in fresh above and must not consume a second slot.
	used := len(own)
	if partial {
		used = 0
		for key := range previous {
			if !prev.guessed[key] {
				used++
			}
		}
	}
	free := max(0, r.slots-used)
	if len(fresh) > free {
		if free > 0 {
			// ADR 0068: overcharging can refuse a partition, undercharging
			// can run it out of memory. Reconsider both sides next time.
			guessed = make(processSet, len(fresh))
			for _, p := range fresh {
				guessed[processKey(p)] = true
			}
		}
		slices.SortStableFunc(fresh, func(a, b proto.CardProcess) int {
			return cmp.Compare(a.MemoryBytes, b.MemoryBytes)
		})
		foreign = append(foreign, fresh[free:]...)
		fresh = fresh[:free]
	}
	if partial {
		// Incomplete evidence must not turn a guess into a confirmed
		// identity, including when a charge is saved across a restart.
		if guessed == nil {
			guessed = prev.guessed
		} else {
			maps.Copy(guessed, prev.guessed)
		}
		return foreign, prev.own, guessed
	}
	for _, p := range fresh {
		own[processKey(p)] = true
	}
	return foreign, own, guessed
}
