package store

import "gpuworks.ai/gpuworks/internal/server/workspace"

var (
	_ workspace.TenantStore  = (*TenantStore)(nil)
	_ workspace.TenantWrites = (*AuditedTenantWorkspaces)(nil)
	_ workspace.SiteWrites   = (*AuditedWorkspaces)(nil)
)

// platformStore is *Store as the composition root hands it to the service:
// only InTenant is narrowed.
type platformStore struct{ *Store }

func (s platformStore) InTenant(id uint) workspace.TenantStore { return s.Store.InTenant(TenantID(id)) }

var _ workspace.Store = platformStore{}
