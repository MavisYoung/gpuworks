package api

import (
	"fmt"
	"testing"

	"gpuworks.ai/gpuworks/internal/server/auth"
	"gpuworks.ai/gpuworks/internal/server/store"
)

// The cases of auditCases for what administrators do to the accounts of a
// tenant, and what they and the tests of refusals prepare.

// fixtureAudit is who prepares a test.
func fixtureAudit() store.Audit { return store.SystemAudit(store.AuditSourceSeed, fixtureAction) }

// prepared is body once err, of what the case needs, is nil.
func prepared(t *testing.T, body string, err error) string {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// tenantAdministrator adds the administrator boss to u's tenant and signs the
// rig in as boss.
func tenantAdministrator(t *testing.T, rig *tokenRig, u *store.User) *store.User {
	t.Helper()
	hash, err := auth.HashPassword(testPassword)
	if err != nil {
		t.Fatal(err)
	}
	boss := &store.User{TenantID: u.TenantID, Username: "boss", Role: auth.RoleAdmin, PasswordHash: hash}
	if err := rig.st.DB().Create(boss).Error; err != nil {
		t.Fatal(err)
	}
	rig.session, err = managementSessionTestToken(t, rig.st, rig.signer,
		auth.Claims{UserID: boss.ID, Username: boss.Username, Role: boss.Role, TenantID: uint(boss.TenantID)})
	if err != nil {
		t.Fatal(err)
	}
	return boss
}

// newAccount is the object of a case that creates the account bob, the next
// one after those there are.
func newAccount(t *testing.T, rig *tokenRig, u *store.User) auditCaseObject {
	t.Helper()
	var last uint
	if err := rig.st.DB().Table("users").Select("max(id)").Scan(&last).Error; err != nil {
		t.Fatal(err)
	}
	return auditCaseObject{kind: "user", id: fmt.Sprint(last + 1), name: "bob", tenant: u.TenantID}
}

// accountCases are the write to /api/v1/users of the account ann of another
// tenant, or below it for a path, by that tenant's administrator and by a
// platform administrator who names the tenant. body prepares the write and
// returns its body; the object is ann unless object says otherwise.
func accountCases(path string, body func(*testing.T, *tokenRig, *store.User) string, object ...func(*testing.T, *tokenRig, *store.User) auditCaseObject) []auditCase {
	by := func(name, query string, signIn bool) auditCase {
		return auditCase{storage: name, deps: withAccountServices, request: func(t *testing.T, rig *tokenRig) (string, string, auditCaseObject) {
			u := signInAccount(t, rig.st, "second", "ann")
			if signIn {
				tenantAdministrator(t, rig, u)
			}
			text := ""
			if body != nil {
				text = body(t, rig, u)
			}
			if len(object) > 0 {
				return "/api/v1/users" + path + query, text, object[0](t, rig, u)
			}
			return fmt.Sprintf("/api/v1/users/%d%s%s", u.ID, path, query), text, userObject(u)
		}}
	}
	return []auditCase{by("by the tenant's administrator", "", true), by("by a platform administrator", "?tenant_id=2", false)}
}
