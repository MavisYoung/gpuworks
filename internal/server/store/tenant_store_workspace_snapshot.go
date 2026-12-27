package store

import (
	"errors"
	"slices"
	"time"

	"gorm.io/gorm"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// "Save as image" (ADR 0173): the workspace carries the last request, and a
// successful one becomes a catalog row the owner saved, present on the node
// that committed it.

const (
	// ImagePurposeWorkspace marks the catalog series of saved images, which
	// no inference or evaluation picks from.
	ImagePurposeWorkspace = "workspace"
	workspaceImageSeries  = "workspace-snapshots"
)

// requestWorkspaceSnapshot is the write of the method of that name.
func (t *TenantStore) requestWorkspaceSnapshot(by *Audit, id, name string) (wsrow.Workspace, error) {
	return t.changeWorkspace(by, id, func(tx *gorm.DB, row *Workspace) (workspaceChange, error) {
		savable := []string{proto.WorkspaceRunning, proto.WorkspaceStopped}
		if !row.Created || row.Desired == proto.WorkspaceDesiredDeleted || !slices.Contains(savable, row.State) ||
			row.SnapshotState == proto.WorkspaceSnapshotRunning {
			return unchanged, wsrow.ErrState
		}
		row.SnapshotSeq++
		row.SnapshotName, row.SnapshotState = name, proto.WorkspaceSnapshotRunning
		row.SnapshotCode, row.SnapshotMessage, row.SnapshotSizeBytes = "", "", 0
		row.UpdatedAt = time.Now().UTC()
		return bodyChanged, t.saveWorkspace(tx, row)
	})
}

// applySnapshotOutcome records on row the outcome of the snapshot it asked
// for, and answers a successful one, whose image is to be registered.
func applySnapshotOutcome(row *Workspace, r *wsrow.SnapshotReport) *wsrow.SnapshotReport {
	if r == nil || r.Seq != row.SnapshotSeq || row.SnapshotState != proto.WorkspaceSnapshotRunning ||
		(r.State != proto.WorkspaceSnapshotSucceeded && r.State != proto.WorkspaceSnapshotFailed) {
		return nil
	}
	row.SnapshotState, row.SnapshotCode, row.SnapshotMessage = r.State, r.Code, r.Message
	row.SnapshotSizeBytes = r.SizeBytes
	if r.State != proto.WorkspaceSnapshotSucceeded {
		return nil
	}
	return r
}

// registerSavedImage adds the image of row's snapshot to the catalog, on the
// node that holds it, as the owner's. The reference is the one the server
// asked for, not the node's word.
func (t *TenantStore) registerSavedImage(tx *gorm.DB, row *Workspace, r *wsrow.SnapshotReport) (string, error) {
	var series ImageSeries
	err := tx.Where("name = ?", workspaceImageSeries).First(&series).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		series = ImageSeries{Name: workspaceImageSeries, Purpose: ImagePurposeWorkspace, Source: "custom", Enabled: true}
		err = tx.Create(&series).Error
	}
	if err != nil {
		return "", err
	}
	ref := proto.WorkspaceSnapshotRef(row.ID, row.SnapshotSeq)
	image := Image{SeriesID: series.ID, Name: row.SnapshotName, ImageRef: ref, Source: "custom",
		AutoSelect: "manual", RegistrySources: "[]", VerificationState: "unknown", Enabled: true, SizeBytes: r.SizeBytes}
	if err := tx.Create(&image).Error; err != nil {
		return "", err
	}
	if err := tx.Create(&ImageNode{ImageVersionID: image.ID, NodeID: row.NodeID, State: ImageStatePresent,
		SizeBytes: r.SizeBytes, ImageDigestID: r.ImageID, Source: "local"}).Error; err != nil {
		return "", err
	}
	return ref, t.mark(tx).Create(&WorkspaceImage{ImageID: image.ID, TenantID: t.id, UserID: row.UserID,
		WorkspaceID: row.ID, CreatedAt: time.Now().UTC()}).Error
}

// SavedImages are the images saved from the tenant's workspaces.
func (t *TenantStore) SavedImages() ([]wsrow.SavedImage, error) {
	var out []wsrow.SavedImage
	err := t.mark(t.reader()).Model(&WorkspaceImage{}).
		Select("workspace_images.image_id", "workspace_images.user_id", "image_versions.image_ref AS ref").
		Joins("JOIN image_versions ON image_versions.id = workspace_images.image_id").
		Where("workspace_images.tenant_id = ?", t.id).Order("workspace_images.image_id").Scan(&out).Error
	return out, err
}
