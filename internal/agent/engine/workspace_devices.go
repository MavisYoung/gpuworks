package engine

import (
	"gpuworks.ai/gpuworks/internal/accelerator"
	agentruntime "gpuworks.ai/gpuworks/internal/agent/runtime"
)

// GrantDevices gives a compute container its cards through the device
// injection an instance's container goes through, on the given indexes. With
// no indexes the workload is granted no card: where a node's default runtime
// would add cards on its own, the grant switches them off. A refusal leaves
// ws as it was.
func (e *Engine) GrantDevices(ws *agentruntime.WorkloadSpec, indexes []int) error {
	if len(indexes) == 0 && e.prober != nil && accelerator.RequiresDeviceSelection(e.prober.Vendor()) {
		return nil // nothing is handed to the container, so it sees no card
	}
	granted := *ws
	granted.GPUIndexes = append([]int(nil), indexes...)
	if err := e.applyDeviceInjection(&granted, granted.GPUIndexes); err != nil {
		return err
	}
	*ws = granted
	return nil
}
