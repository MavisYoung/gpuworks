package app

import (
	"slices"

	"gpuworks.ai/gpuworks/internal/proto"
)

// mergePartialProcesses keeps prior and newly observed facts together: a
// process omitted from a partial list may still be there, and unknown memory
// must not become shareable.
func mergePartialProcesses(previous, current []proto.CardProcess) []proto.CardProcess {
	merged := slices.Clone(previous)
	for _, proc := range current {
		i := slices.IndexFunc(merged, func(p proto.CardProcess) bool {
			return proc.PID > 0 && p.PID == proc.PID && p.Name == proc.Name
		})
		if i < 0 {
			merged = append(merged, proc)
			continue
		}
		if merged[i].MemoryBytes > 0 && proc.MemoryBytes > 0 {
			merged[i].MemoryBytes = max(merged[i].MemoryBytes, proc.MemoryBytes)
		} else {
			merged[i].MemoryBytes = 0
		}
	}
	return merged
}
