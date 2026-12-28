package accounts

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"gpuworks.ai/gpuworks/internal/server/messages"
)

func TestDynamicSourcesClaimReleaseSetAndConflict(t *testing.T) {
	r := NewRegistry(nil, "", nil)
	if r.SignInEnabled() || r.DynamicSignInEnabled() || r.Declared() {
		t.Fatal("fresh registry reports sign-in enabled")
	}
	r.EnableDynamicSignIn()
	if !r.SignInEnabled() || !r.DynamicSignInEnabled() || r.Declared() {
		t.Fatal("EnableDynamicSignIn did not enable sign-in without static sources")
	}

	if err := r.Declare("static_mod", "corp"); err != nil {
		t.Fatal(err)
	}
	if err := r.Offer("static_mod", Entry{Source: "corp", Label: "Corp", Start: "/x/static_mod/start"}); err != nil {
		t.Fatal(err)
	}

	if err := r.ClaimSource("sso", "dingtalk_hq"); err != nil {
		t.Fatal(err)
	}
	if !r.Owns("sso", "dingtalk_hq") {
		t.Fatal("sso does not own claimed source")
	}
	if err := r.ClaimSource("sso", "corp"); code(err) != messages.ErrorIdentitySourceConflict {
		t.Fatalf("claiming another module's source = %v, want IDENTITY_SOURCE_CONFLICT", err)
	}
	if err := r.ClaimSource("sso", "Bad-Source"); err == nil {
		t.Fatal("invalid source grammar accepted")
	}

	// Releasing another module's source is a no-op.
	r.ReleaseSource("sso", "corp")
	if !r.Owns("static_mod", "corp") {
		t.Fatal("sso released static_mod's source")
	}

	if err := r.Offer("sso", Entry{
		Source:       "dingtalk_hq",
		Label:        "DingTalk HQ",
		Start:        "/x/sso/dingtalk_hq/start",
		StartPattern: "/x/sso/{source}/start",
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.SetSignInTenants("sso", "dingtalk_hq", "branch"); err != nil {
		t.Fatal(err)
	}
	r.ReleaseSource("sso", "dingtalk_hq")
	if r.Owns("sso", "dingtalk_hq") {
		t.Fatal("released source still owned")
	}
	if len(r.Entries()) != 1 || r.Entries()[0].Source != "corp" {
		t.Fatalf("entries after release = %+v, want only static_mod's corp", r.Entries())
	}
	// Page narrowing was cleared on release, so a re-claim starts unrestricted.
	if err := r.ClaimSource("sso", "dingtalk_hq"); err != nil {
		t.Fatal(err)
	}
	if !r.OnPage("dingtalk_hq", "default") {
		t.Fatal("stale page narrowing survived release")
	}

	// SetSources replaces only owner's sources and rejects conflict atomically.
	if err := r.SetSources("sso", []string{"feishu_a", "corp"}); code(err) != messages.ErrorIdentitySourceConflict {
		t.Fatalf("SetSources conflict = %v", err)
	}
	if !r.Owns("sso", "dingtalk_hq") || r.Owns("sso", "feishu_a") {
		t.Fatal("failed SetSources mutated ownership")
	}
	if err := r.SetSources("sso", []string{"feishu_a", "wecom_b"}); err != nil {
		t.Fatal(err)
	}
	if r.Owns("sso", "dingtalk_hq") || !r.Owns("sso", "feishu_a") || !r.Owns("sso", "wecom_b") || !r.Owns("static_mod", "corp") {
		t.Fatal("SetSources did not cleanly replace only sso's sources")
	}
}

func TestDynamicEntriesAndSyncSourcesValidationAndAtomicity(t *testing.T) {
	r := NewRegistry(&fakeStore{}, "", nil)
	if err := r.Declare("static_mod", "corp"); err != nil {
		t.Fatal(err)
	}
	if err := r.Offer("static_mod", Entry{Source: "corp", Label: "Corp", Start: "/x/static_mod/start"}); err != nil {
		t.Fatal(err)
	}
	if err := r.SetSignInTenants("static_mod", "corp", "default"); err != nil {
		t.Fatal(err)
	}
	r.SetRouteChecker(func(module, pattern string) bool {
		return module == "sso" && pattern == "/x/sso/{source}/start"
	})

	badEntries := []struct {
		name  string
		entry Entry
	}{
		{"dot-segment in Start", Entry{Source: "dingtalk", Label: "DT", Start: "/x/sso/../other/start", StartPattern: "/x/sso/{source}/start"}},
		{"query in Start", Entry{Source: "dingtalk", Label: "DT", Start: "/x/sso/dingtalk/start?x=1", StartPattern: "/x/sso/{source}/start"}},
		{"fragment in Start", Entry{Source: "dingtalk", Label: "DT", Start: "/x/sso/dingtalk/start#top", StartPattern: "/x/sso/{source}/start"}},
		{"control char in Start", Entry{Source: "dingtalk", Label: "DT", Start: "/x/sso/dingtalk\n/start", StartPattern: "/x/sso/{source}/start"}},
		{"Start outside namespace", Entry{Source: "dingtalk", Label: "DT", Start: "/x/other/dingtalk/start", StartPattern: "/x/sso/{source}/start"}},
		{"Start does not match pattern", Entry{Source: "dingtalk", Label: "DT", Start: "/x/sso/dingtalk/other", StartPattern: "/x/sso/{source}/start"}},
		{"unexpanded placeholder in Start", Entry{Source: "dingtalk", Label: "DT", Start: "/x/sso/{source}/start", StartPattern: "/x/sso/{source}/start"}},
		{"unmounted StartPattern", Entry{Source: "dingtalk", Label: "DT", Start: "/x/sso/dingtalk/bad", StartPattern: "/x/sso/{source}/bad"}},
		{"empty label", Entry{Source: "dingtalk", Label: "   ", Start: "/x/sso/dingtalk/start", StartPattern: "/x/sso/{source}/start"}},
		{"too long label", Entry{Source: "dingtalk", Label: strings.Repeat("a", 65), Start: "/x/sso/dingtalk/start", StartPattern: "/x/sso/{source}/start"}},
	}
	for _, tc := range badEntries {
		if err := r.SyncSources("sso", []string{"dingtalk"}, []Entry{tc.entry}, nil); err == nil {
			t.Fatalf("%s: SyncSources succeeded, want error", tc.name)
		}
		if r.Owns("sso", "dingtalk") {
			t.Fatalf("%s: failed SyncSources leaked source ownership", tc.name)
		}
	}

	// Valid SyncSources atomically sets sources, entries, and tenant pages.
	validEntry := Entry{
		Source:       "dingtalk_hq",
		Label:        "DingTalk HQ",
		Start:        "/x/sso/dingtalk_hq/start",
		StartPattern: "/x/sso/{source}/start",
	}
	if err := r.SyncSources("sso", []string{"dingtalk_hq"}, []Entry{validEntry}, map[string][]string{"dingtalk_hq": {"branch"}}); err != nil {
		t.Fatal(err)
	}
	if !r.Owns("sso", "dingtalk_hq") || !r.OnPage("dingtalk_hq", "branch") || r.OnPage("dingtalk_hq", "default") {
		t.Fatal("SyncSources did not apply ownership and tenant pages")
	}
	if !r.Owns("static_mod", "corp") || !r.OnPage("corp", "default") || r.OnPage("corp", "branch") {
		t.Fatal("SyncSources touched another module's state")
	}

	// Refusal reads live label from snapshot.
	cause := errors.New("idp error")
	out, owned := r.Refusal("sso", "dingtalk_hq", cause)
	if !owned || out.Params()["label"] != "DingTalk HQ" {
		t.Fatalf("Refusal = %+v %v, want label DingTalk HQ", out, owned)
	}

	// Updating label via SetEntries immediately updates Entries() and Refusal().
	validEntry.Label = "DingTalk Renamed"
	if err := r.SetEntries("sso", []Entry{validEntry}); err != nil {
		t.Fatal(err)
	}
	out, owned = r.Refusal("sso", "dingtalk_hq", cause)
	if !owned || out.Params()["label"] != "DingTalk Renamed" {
		t.Fatalf("Refusal after label update = %+v %v", out, owned)
	}

	// Attempting to narrow a source owned by another module fails atomically.
	if err := r.SyncSources("sso", []string{"dingtalk_hq"}, []Entry{validEntry}, map[string][]string{"corp": {"branch"}}); code(err) != messages.ErrorIdentitySourceConflict {
		t.Fatalf("narrowing another module's source = %v", err)
	}
	if !r.OnPage("corp", "default") || r.OnPage("corp", "branch") {
		t.Fatal("failed SyncSources mutated another module's pages")
	}

	// Duplicate entries in one SyncSources call are refused.
	if err := r.SyncSources("sso", []string{"dingtalk_hq"}, []Entry{validEntry, validEntry}, nil); err == nil {
		t.Fatal("duplicate entries accepted")
	}

	// Clearing sso's sources removes only sso's entries and pages.
	if err := r.SyncSources("sso", nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	if r.Owns("sso", "dingtalk_hq") || len(r.Entries()) != 1 || r.Entries()[0].Source != "corp" {
		t.Fatalf("after clearing sso: owns=%v entries=%+v", r.Owns("sso", "dingtalk_hq"), r.Entries())
	}
}

func TestRegistryConcurrentDynamicReadsAndWrites(t *testing.T) {
	r := NewRegistry(nil, "", nil)
	if err := r.Declare("static_mod", "corp"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if j%2 == 0 {
					_ = r.SyncSources("sso", []string{"dyn_a"}, []Entry{{
						Source:       "dyn_a",
						Label:        "Dyn A",
						Start:        "/x/sso/dyn_a/start",
						StartPattern: "/x/sso/{source}/start",
					}}, map[string][]string{"dyn_a": {"branch"}})
				} else {
					_ = r.SyncSources("sso", nil, nil, nil)
				}
			}
		}(i)
	}
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				_ = r.Entries()
				_ = r.Owns("sso", "dyn_a")
				_ = r.Owns("static_mod", "corp")
				_ = r.OnPage("dyn_a", "branch")
				_ = r.Declared()
				_, _ = r.Refusal("sso", "dyn_a", nil)
			}
		}()
	}
	wg.Wait()
}
