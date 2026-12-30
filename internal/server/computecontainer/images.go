package computecontainer

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/api/dto"
	"gpuworks.ai/gpuworks/internal/server/computecontainer/ccrow"
)

// Images saved from compute containers. They are rows of the platform's image
// catalog, which their owners do not manage; here an owner has their own.

// imageRemoveTimeout bounds the removal of a saved image's files by a node.
const imageRemoveTimeout = time.Minute

// Images are the saved images c may see; mine narrows an administrator's
// answer to the caller's own.
func (s *Service) Images(c Caller, mine bool) ([]dto.ComputeContainerSavedImage, error) {
	list, err := s.imagesOf(c, mine)
	if err != nil {
		return nil, err
	}
	var n names
	var users, nodes []uint
	var refs []string
	for _, i := range list {
		users, nodes, refs = append(users, i.UserID), append(nodes, i.NodeID), append(refs, i.Ref)
	}
	if err := s.readNames(&n, users, nodes, nil); err != nil {
		return nil, fmt.Errorf("name what the saved images refer to: %w", err)
	}
	used, err := s.Store.ImageReferenceCounts(refs)
	if err != nil {
		return nil, err
	}
	out := make([]dto.ComputeContainerSavedImage, 0, len(list))
	for _, i := range list {
		inUse, actions := used[i.Ref] > 0, []string{}
		if !inUse && !i.Deleting {
			actions = append(actions, "delete")
		}
		out = append(out, dto.ComputeContainerSavedImage{
			ID: i.ID, Name: i.Name, Image: i.Ref, OwnerID: i.UserID, Owner: n.users[i.UserID],
			ComputeContainerID: i.ComputeContainerID, NodeUUID: n.nodes[i.NodeID].UUID, Node: n.nodes[i.NodeID].Name,
			SizeBytes: i.SizeBytes, InUse: inUse, Deleting: i.Deleting, Actions: actions, CreatedAt: i.CreatedAt,
		})
	}
	return out, nil
}

func (s *Service) imagesOf(c Caller, mine bool) ([]ccrow.SavedImage, error) {
	switch {
	case c.PlatformAdmin && !mine:
		return s.Store.SavedImagesAcrossTenants()
	case c.administers(c.TenantID) && !mine:
		return s.InTenant(c.TenantID).SavedImages(0)
	}
	return s.InTenant(c.TenantID).SavedImages(c.UserID)
}

// DeleteImage deletes a saved image nothing uses. Its files go as soon as the
// node that holds it is there to remove them.
func (s *Service) DeleteImage(c Caller, id uint) error {
	list, err := s.imagesOf(c, false)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(list, func(i ccrow.SavedImage) bool { return i.ID == id })
	if at < 0 {
		return notFound("image")
	}
	return refusal(ccrow.ComputeContainer{}, c.Writes(list[at].TenantID).DeleteSavedImage(id))
}

// removeImages has the nodes remove the files of the images being deleted.
func (s *Service) removeImages(ctx context.Context) error {
	images, err := s.Store.DeletingSavedImagesAcrossTenants()
	if err != nil || len(images) == 0 {
		return err
	}
	var ids []uint
	for _, i := range images {
		ids = append(ids, i.NodeID)
	}
	nodes, err := s.Store.ComputeContainerNodeNames(ids)
	if err != nil {
		return err
	}
	byNode := map[string][]ccrow.SavedImage{}
	for _, i := range images {
		// Under "" those no node holds, or whose node was deleted.
		if uuid := nodes[i.NodeID].UUID; uuid == "" || s.Nodes.HasCap(uuid, proto.CapComputeContainers) {
			byNode[uuid] = append(byNode[uuid], i)
		}
	}
	eachNode(ctx, byNode, func(node string, i ccrow.SavedImage) {
		s.warn(ctx, "remove a deleted saved image", s.removeImage(ctx, node, i), "image", i.Ref)
	})
	return nil
}

// removeImage has node remove the files of image, then forgets it.
func (s *Service) removeImage(ctx context.Context, node string, image ccrow.SavedImage) error {
	if node != "" {
		if err := s.removeImageFiles(ctx, node, image.Ref); err != nil {
			return err
		}
	}
	return s.InTenant(image.TenantID).RemoveSavedImage(image.ID)
}

// removeImageFiles removes image ref from node. A runtime refuses to remove
// what it does not have, so it is asked first.
func (s *Service) removeImageFiles(ctx context.Context, node, ref string) error {
	ctx, cancel := context.WithTimeout(ctx, imageRemoveTimeout)
	defer cancel()
	raw, err := s.Nodes.CallNode(ctx, node, proto.RPCImageExists, proto.ImageExistsParams{ImageRef: ref})
	if err != nil {
		return err
	}
	var there struct {
		Exists bool `json:"exists"`
	}
	if err := json.Unmarshal(raw, &there); err != nil {
		return fmt.Errorf("read the node's answer: %w", err)
	}
	if !there.Exists {
		return nil
	}
	_, err = s.Nodes.CallNode(ctx, node, proto.RPCImageRemove, proto.ImageRemoveParams{ImageRef: ref})
	return err
}
