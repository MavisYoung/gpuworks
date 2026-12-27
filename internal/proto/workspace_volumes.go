package proto

import (
	"path"
	"regexp"
)

// A data volume is one directory of a storage, named by the volume's ID, in
// one of two places below StorageMetaDir: where containers mount it, or the
// trash of deleted volumes. Only these two functions say where.
const (
	workspaceVolumesDir     = "volumes"
	workspaceVolumeTrashDir = "volumes-trash"
)

// WorkspaceVolumeRel is where containers mount volume id from, relative to
// the storage root.
func WorkspaceVolumeRel(id string) string { return path.Join(StorageMetaDir, workspaceVolumesDir, id) }

// WorkspaceVolumeTrashRel is where volume id lies while it is in the trash.
// It is not StorageTrashDir, which the agents empty by age: when a volume is
// erased is the server's decision alone.
func WorkspaceVolumeTrashRel(id string) string {
	return path.Join(StorageMetaDir, workspaceVolumeTrashDir, id)
}

// workspaceVolumeIDPattern is a data volume's ID: "vol-" + 12 lowercase hex.
var workspaceVolumeIDPattern = regexp.MustCompile(`^vol-[0-9a-f]{12}$`)

// ValidWorkspaceVolumeID reports whether id is a well-formed volume ID. An
// agent touches no directory for anything else.
func ValidWorkspaceVolumeID(id string) bool { return workspaceVolumeIDPattern.MatchString(id) }

// RPCWorkspaceVolumeFiles brings the files of a data volume to where the
// server wants them. It names the volume and never a path, and asking again
// is harmless.
const RPCWorkspaceVolumeFiles = "workspace.volume.files"

// Where the server wants a volume's files.
const (
	WorkspaceVolumeInPlace = "in_place" // back from the trash
	WorkspaceVolumeInTrash = "in_trash"
	WorkspaceVolumeErased  = "erased" // from either place, for good
)

// WorkspaceVolumeFilesParams names the volume and the place.
type WorkspaceVolumeFilesParams struct {
	StorageID uint   `json:"storage_id"`
	VolumeID  string `json:"volume_id"`
	Want      string `json:"want"`
}

// WorkspaceVolumeFilesResult says whether the files are there now; a volume
// of many files is erased in the background, and the server asks again.
type WorkspaceVolumeFilesResult struct {
	Done bool `json:"done"`
}
