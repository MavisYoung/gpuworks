package store

import "gorm.io/gorm"

// deleteWorkspacesTx removes the workspaces ids and their rows, leaf to root,
// with one statement per table per chunk. Their volumes and saved images stay.
// It is every tenant's: a node's deletion takes workspaces of many.
func deleteWorkspacesTx(tx *gorm.DB, ids []string) error {
	return inChunks(ids, func(chunk []string) error {
		for _, model := range []any{&WorkspaceArg{}, &WorkspaceEnv{}, &WorkspaceMount{}, &WorkspacePort{}, &WorkspaceBoundCard{}, &CardClaim{}} {
			if err := workspaceChildren(acrossTenants(tx).db, chunk).Delete(model).Error; err != nil {
				return err
			}
		}
		return acrossTenants(tx).db.Where("id IN ?", chunk).Delete(&Workspace{}).Error
	})
}
