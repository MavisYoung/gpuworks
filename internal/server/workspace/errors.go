package workspace

import (
	"errors"
	"fmt"

	"gpuworks.ai/gpuworks/internal/server/api/dto"
	"gpuworks.ai/gpuworks/internal/server/messages"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// NoCardsError refuses a start whose cards are taken, with what the caller
// can do instead.
type NoCardsError struct {
	*messages.ProductError
	Options []dto.WorkspaceStartOption
}

func (e *NoCardsError) Unwrap() error { return e.ProductError }

func notFound(kind string) error {
	return messages.WrapProductError(messages.ErrorWorkspaceNotFound, "no such "+kind, map[string]any{"kind": kind}, wsrow.ErrNotFound)
}

func stateConflict(ws wsrow.Workspace) error {
	return messages.WrapProductError(messages.ErrorWorkspaceState, "the container is "+ws.State+", which does not allow this",
		map[string]any{"state": ws.State}, wsrow.ErrState)
}

// refusal turns what the store answered about ws into the caller's error;
// anything else passes through as the server's own failure.
func refusal(ws wsrow.Workspace, err error) error {
	var quota *wsrow.QuotaError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &quota):
		return messages.WrapProductError(messages.ErrorWorkspaceQuota,
			fmt.Sprintf("the quota of %s is %d; %d in use, %d more asked for", quota.Kind, quota.Limit, quota.Used, quota.Want),
			map[string]any{"kind": quota.Kind, "used": quota.Used, "want": quota.Want, "limit": quota.Limit}, err)
	case errors.Is(err, wsrow.ErrNotFound):
		return notFound("workspace")
	case errors.Is(err, wsrow.ErrVolumeMissing):
		return notFound("volume")
	case errors.Is(err, wsrow.ErrNameTaken):
		return messages.WrapProductError(messages.ErrorWorkspaceNameTaken, "you already have one named "+ws.Name, map[string]any{"name": ws.Name}, err)
	case errors.Is(err, wsrow.ErrVolumeInUse):
		return messages.WrapProductError(messages.ErrorWorkspaceVolumeInUse, "another container uses the data volume", nil, err)
	case errors.Is(err, wsrow.ErrQueueFull):
		return messages.WrapProductError(messages.ErrorWorkspaceQueueFull, "too many starts wait for GPUs already", nil, err)
	case errors.Is(err, wsrow.ErrState):
		return stateConflict(ws)
	}
	return err
}

// volumeRefusal is refusal for a request about volume v itself.
func volumeRefusal(v wsrow.Volume, err error) error {
	switch {
	case errors.Is(err, wsrow.ErrNotFound):
		return notFound("volume")
	case errors.Is(err, wsrow.ErrState):
		return messages.WrapProductError(messages.ErrorWorkspaceState, "the data volume is "+string(v.State)+", which does not allow this",
			map[string]any{"state": string(v.State)}, err)
	}
	return refusal(wsrow.Workspace{Name: v.Name}, err)
}
