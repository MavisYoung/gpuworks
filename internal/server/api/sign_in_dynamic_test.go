package api

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"gpuworks.ai/gpuworks/internal/server/auth"
	"gpuworks.ai/gpuworks/internal/server/featuregate"
)

func TestDynamicSignInEntriesResolveViaStartPatternAndFailClosed(t *testing.T) {
	src := &switchSource{}
	src.set(map[featuregate.Key]featuregate.Availability{"sso.login": {Access: featuregate.Full}})
	gate := mustGate(t, src, featuregate.Feature{Key: "sso.login"})

	var live atomic.Pointer[[]SignInOption]
	empty := []SignInOption{}
	live.Store(&empty)

	var routeCheck func(module, pattern string) bool
	h := Router(Deps{Extensions: ExtensionDeps{
		Features: gate,
		Accounts: fakeRedeemer{},
		Extensions: []Extension{fakeExtension{name: "sso", routes: []RouteSpec{
			{Method: http.MethodGet, Pattern: "/x/sso/{source}/start", Access: AccessPublic, Feature: "sso.login", SignIn: true},
			{Method: http.MethodGet, Pattern: "/x/sso/{source}/plain", Access: AccessPublic, Feature: "sso.login"},
			{Method: http.MethodGet, Pattern: "/x/sso/{source}/admin", Access: AccessAdmin, Feature: "sso.login"},
		}}},
		SignInsFunc:  func() []SignInOption { return *live.Load() },
		SignInRoutes: func(has func(module, pattern string) bool) { routeCheck = has },
	}}, auth.SessionPolicy{LocalPassword: auth.LocalPasswordLocalAdmin})

	if routeCheck == nil {
		t.Fatal("Router did not deliver SignInRoutes checker")
	}
	if !routeCheck("sso", "/x/sso/{source}/start") {
		t.Fatal("mounted SignIn route not recognized")
	}
	for _, bad := range []struct{ mod, pat string }{
		{"sso", "/x/sso/{source}/plain"},
		{"sso", "/x/sso/{source}/admin"},
		{"sso", "/x/sso/{source}/missing"},
		{"other", "/x/sso/{source}/start"},
	} {
		if routeCheck(bad.mod, bad.pat) {
			t.Fatalf("routeCheck(%q, %q) = true, want false", bad.mod, bad.pat)
		}
	}

	// Initially empty -> no entries, notice says not configured.
	rec := serve(h, httptestRequest(http.MethodGet, "/api/v1/auth/sign-in-options", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"entries":[]`) ||
		!strings.Contains(rec.Body.String(), `"IDENTITY_SOURCES_NOT_CONFIGURED"`) {
		t.Fatalf("initial options = %d %s", rec.Code, rec.Body)
	}

	// Add a valid dynamic entry using StartPattern.
	valid := []SignInOption{{
		Source:       "dingtalk_hq",
		Label:        "DingTalk HQ",
		Start:        "/x/sso/dingtalk_hq/start",
		StartPattern: "/x/sso/{source}/start",
		Module:       "sso",
	}}
	live.Store(&valid)

	rec = serve(h, httptestRequest(http.MethodGet, "/api/v1/auth/sign-in-options", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"source":"dingtalk_hq"`) ||
		!strings.Contains(rec.Body.String(), `"password_form":"folded"`) {
		t.Fatalf("options after adding dynamic entry = %d %s", rec.Code, rec.Body)
	}

	rec = serve(h, httptestRequest(http.MethodGet, "/api/v1/auth/sign-in/start?source=dingtalk_hq", ""))
	loc := rec.Header().Get("Location")
	if rec.Code != http.StatusFound || !strings.HasPrefix(loc, "/api/v1/x/sso/dingtalk_hq/start?handle=") {
		t.Fatalf("dynamic start redirect = %d %q", rec.Code, loc)
	}

	// Feature locked -> entry disappears, notice switches to UNAVAILABLE, start refuses naming source.
	src.set(map[featuregate.Key]featuregate.Availability{"sso.login": {Access: featuregate.Locked}})
	rec = serve(h, httptestRequest(http.MethodGet, "/api/v1/auth/sign-in-options", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"entries":[]`) ||
		!strings.Contains(rec.Body.String(), `"IDENTITY_SOURCES_UNAVAILABLE"`) {
		t.Fatalf("options while locked = %d %s", rec.Code, rec.Body)
	}
	rec = serve(h, httptestRequest(http.MethodGet, "/api/v1/auth/sign-in/start?source=dingtalk_hq", ""))
	if got := optionsWith(h, refusalCookie(rec)); !strings.Contains(got, `"params":{"source":"dingtalk_hq"}`) {
		t.Fatalf("locked start refusal = %s", got)
	}

	// Restore feature and verify malformed/unmounted dynamic entries fail closed.
	src.set(map[featuregate.Key]featuregate.Availability{"sso.login": {Access: featuregate.Full}})
	badEntries := []SignInOption{
		{Source: "bad_plain", Label: "Plain", Start: "/x/sso/bad_plain/plain", StartPattern: "/x/sso/{source}/plain", Module: "sso"},
		{Source: "bad_unmounted", Label: "Missing", Start: "/x/sso/bad_unmounted/none", StartPattern: "/x/sso/{source}/none", Module: "sso"},
		{Source: "bad_mod", Label: "OtherMod", Start: "/x/sso/bad_mod/start", StartPattern: "/x/sso/{source}/start", Module: "other"},
		{Source: "bad_trav", Label: "Trav", Start: "/x/sso/../other/start", StartPattern: "/x/sso/{source}/start", Module: "sso"},
		{Source: "bad_query", Label: "Query", Start: "/x/sso/q/start?x=1", StartPattern: "/x/sso/{source}/start", Module: "sso"},
		{Source: "bad_frag", Label: "Frag", Start: "/x/sso/f/start#a", StartPattern: "/x/sso/{source}/start", Module: "sso"},
		{Source: "bad_mismatch", Label: "Mismatch", Start: "/x/sso/m/plain", StartPattern: "/x/sso/{source}/start", Module: "sso"},
	}
	live.Store(&badEntries)
	rec = serve(h, httptestRequest(http.MethodGet, "/api/v1/auth/sign-in-options", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"entries":[]`) ||
		!strings.Contains(rec.Body.String(), `"IDENTITY_SOURCES_NOT_CONFIGURED"`) {
		t.Fatalf("malformed dynamic entries leaked into options = %d %s", rec.Code, rec.Body)
	}
	for _, b := range badEntries {
		rec = serve(h, httptestRequest(http.MethodGet, "/api/v1/auth/sign-in/start?source="+b.Source, ""))
		if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/login" {
			t.Fatalf("bad entry %s redirected to %d %q", b.Source, rec.Code, rec.Header().Get("Location"))
		}
	}

	// SignInsFunc without Accounts panics at Router build time.
	got := routerPanic(Deps{Extensions: ExtensionDeps{
		Features:    gate,
		SignInsFunc: func() []SignInOption { return nil },
	}})
	if !strings.Contains(got, "without an account redeemer") {
		t.Fatalf("SignInsFunc without Accounts panic = %q", got)
	}
}
