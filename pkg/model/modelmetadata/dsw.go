package modelmetadata

import (
	"context"
	"encoding/binary"
	"fmt"
	"path"
	"strconv"
	"strings"
)

// DSW v1 and v2 share a 4096-byte header. Only read through the model
// and source fields. See engine/weights/dsw.h at MiaAI-Lab/DeepSeek-V4.1-Flash-1214-4x-DGX-Sparks@2f87081.
const (
	dswHeaderSize = 4096
	dswPrefixSize = 392
)

type dswShard struct {
	name, model, source string
	rank, world         uint32
	valid               bool
}

func dswShards(ctx context.Context, files FileView, dir string, entries []FileInfo) ([]dswShard, error) {
	var shards []dswShard
	for _, f := range entries {
		if f.IsDir || !strings.EqualFold(path.Ext(f.Name), ".dsw") {
			continue
		}
		name := path.Join(dir, f.Name)
		info, err := files.Stat(ctx, name)
		if err != nil {
			return nil, metadataError(name, err)
		}
		if info.Size < dswPrefixSize {
			continue
		}
		h, err := files.ReadRange(ctx, name, 0, dswPrefixSize)
		if err != nil {
			return nil, metadataError(name, err)
		}
		if len(h) != dswPrefixSize || string(h[:8]) != "DSGB10W1" {
			continue
		}
		le := binary.LittleEndian
		version := le.Uint32(h[8:])
		rank, world := le.Uint32(h[16:]), le.Uint32(h[20:])
		// The producer's source path is only a grouping key. Never open it.
		model, _, _ := strings.Cut(string(h[72:136]), "\x00")
		source, _, _ := strings.Cut(string(h[136:]), "\x00")
		shards = append(shards, dswShard{
			name: name, model: model, source: source, rank: rank, world: world,
			valid: (version == 1 || version == 2) && le.Uint32(h[12:]) == dswHeaderSize &&
				info.Size >= dswHeaderSize && rank < world && le.Uint64(h[56:]) == uint64(info.Size),
		})
	}
	return shards, nil
}

func discoverDSW(ctx context.Context, dir string, files FileView) ([]dswShard, error) {
	items, err := files.ReadDir(ctx, dir)
	if err != nil {
		return nil, err
	}
	shards, err := dswShards(ctx, files, dir, items)
	if err != nil || len(shards) > 0 {
		return shards, err
	}
	// A complete child is a separate model. Only assemble split files from
	// peers one level down, with one shard per directory.
	for _, item := range items {
		if !item.IsDir {
			continue
		}
		child := path.Join(dir, item.Name)
		sub, err := files.ReadDir(ctx, child)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue
		}
		group, err := dswShards(ctx, files, child, sub)
		if err != nil {
			return nil, err
		}
		if len(group) == 1 && group[0].world > 1 {
			shards = append(shards, group[0])
		}
	}
	return shards, nil
}

func parseDSW(ctx context.Context, in Input, files FileView) (RuleResult, error) {
	shards, err := discoverDSW(ctx, in.Path, files)
	if err != nil || len(shards) == 0 {
		return RuleResult{}, err
	}
	first := shards[0]
	r := RuleResult{Repository: true}
	e := Entry{Path: in.Path, Format: "dsw", Incomplete: true}
	found := make(map[uint32]bool, len(shards))
	var configs []string
	for _, s := range shards {
		if s.model != first.model || s.source != first.source {
			return unrecognized(in.Path, "DSW files name different models or sources"), nil
		}
		dir := path.Dir(s.name)
		if dir != in.Path {
			r.Components = append(r.Components, Reference{Path: dir, Role: "component", Source: s.name})
			rel := strings.TrimPrefix(dir, in.Path+"/")
			if exists(ctx, files, path.Join(dir, "config.json")) {
				configs = append(configs, path.Join(rel, "config.json"))
			}
		}
		if !s.valid || s.world != first.world || found[s.rank] {
			r.Issues = append(r.Issues, Issue{Path: s.name, Code: "invalid_metadata", Detail: "invalid or conflicting DSW headers"})
			continue
		}
		found[s.rank] = true
		e.Files = append(e.Files, s.name)
	}
	if len(configs) == 1 {
		e.FallbackConfig = configs[0]
	}
	if uint32(len(found)) < first.world {
		// Report the first absent rank without allocating or iterating to an untrusted count.
		var missing uint32
		for found[missing] {
			missing++
		}
		if hint := dswNameHint(in.Path, shards, missing); hint != "" {
			e.Missing = []string{hint}
			dir := path.Dir(hint)
			if dir != in.Path && dswHasCompanion(ctx, files, dir, missing, shards) {
				r.Components = append(r.Components, Reference{Path: dir, Role: "component", Source: first.name})
			}
		} else {
			r.Issues = append(r.Issues, Issue{Path: in.Path, Code: CheckDeclaredFileMissing, Detail: fmt.Sprintf("missing DSW rank %d of %d", missing, first.world)})
		}
	}
	// The header can establish the DSW group, but cannot authorize removal
	// of unrelated files in the tree.
	e.DeclaredFilesPresent = uint32(len(found)) == first.world && len(r.Issues) == 0
	r.Entries = []Entry{e}
	return r, nil
}

// Only suggest a missing name if the observed paths agree on a convention.
// The rank count and membership come from the headers, never this hint.
func dswNameHint(base string, shards []dswShard, rank uint32) string {
	if len(shards) < 2 {
		return ""
	}
	var hint string
	for _, p := range shards {
		rel := strings.TrimPrefix(p.name, base+"/")
		next := strings.ReplaceAll(rel, strconv.FormatUint(uint64(p.rank), 10), strconv.FormatUint(uint64(rank), 10))
		if rel == next || hint != "" && hint != next {
			return ""
		}
		hint = next
	}
	return path.Join(base, hint)
}

// A predicted name cannot establish ownership. For an absent shard require a
// separate rank-specific companion layout shared with every observed peer.
// Never hide an independent checkpoint based on directory resemblance.
func dswHasCompanion(ctx context.Context, files FileView, dir string, rank uint32, peers []dswShard) bool {
	items, err := files.ReadDir(ctx, dir)
	if err != nil || len(checkpointWeights(dir, items)) != 0 || len(checkpointIndexes(dir, items)) != 0 {
		return false
	}
	id := strconv.FormatUint(uint64(rank), 10)
	for _, item := range items {
		if !item.IsDir {
			continue
		}
		parts, err := files.ReadDir(ctx, path.Join(dir, item.Name))
		if err != nil {
			continue
		}
		for _, part := range parts {
			k := strings.LastIndex(part.Name, id)
			if part.IsDir || k < 0 || part.Size <= 0 {
				continue
			}
			matched := true
			for _, peer := range peers {
				sibling := part.Name[:k] + strconv.FormatUint(uint64(peer.rank), 10) + part.Name[k+len(id):]
				if !exists(ctx, files, path.Join(path.Dir(peer.name), item.Name, sibling)) {
					matched = false
					break
				}
			}
			if matched {
				return true
			}
		}
	}
	return false
}
