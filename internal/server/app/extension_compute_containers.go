package app

import (
	"context"

	"gpuworks.ai/gpuworks/internal/server/auth"
	"gpuworks.ai/gpuworks/internal/server/computecontainer"
	"gpuworks.ai/gpuworks/internal/server/messages"
	"gpuworks.ai/gpuworks/internal/server/network"
	"gpuworks.ai/gpuworks/internal/server/planning"
)

// ComputeContainerSets are the sets of compute containers this module makes and
// runs, one whole node to a member (ADR 0174). From then on the server leaves
// them out of its own lists. Call it from Init.
func (h *Host) ComputeContainerSets() *computecontainer.Sets {
	h.mustBeOpen("ComputeContainerSets")
	return h.app.computeContainers.SetsOf(h.name)
}

// ComputeContainerCaller is the caller of the request ctx is serving, for
// ComputeContainerSets; what it changes is audited as action ("<module>.<verb>"),
// each compute container in the change's own transaction. Without a caller it is
// refused with HOST_READ_CALLER_REQUIRED.
func (h *Host) ComputeContainerCaller(ctx context.Context, action string) (computecontainer.Caller, error) {
	claims, ok := auth.ClaimsFrom(ctx)
	if !ok {
		return computecontainer.Caller{}, messages.NewProductError(messages.ErrorHostReadCallerRequired,
			"compute containers are bounded by the caller of the request; this context carries none", map[string]any{"read": "compute_containers"})
	}
	writes, err := h.st.ModuleComputeContainers(h.ModuleAudit(ctx, action))
	if err != nil {
		return computecontainer.Caller{}, err
	}
	caller := computecontainer.CallerOf(claims)
	caller.Writes = computecontainer.WritesIn(writes.InTenant)
	return caller, nil
}

// NodeGroup is what the named nodes use to talk to each other, in the order of
// ids: the network they share as it is loaded on each, chosen as for the ranks of
// a multi-node deployment. Its refusals are product errors.
func (h *Host) NodeGroup(ids []uint) ([]planning.GroupNode, error) {
	nodes, err := h.st.NodesForGroup(ids)
	if err != nil {
		return nil, err
	}
	return planning.NodeGroup(network.New(h.st, network.StoreCatalog{Store: h.st}), nodes)
}
