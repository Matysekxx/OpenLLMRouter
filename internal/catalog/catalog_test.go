package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"openllmrouter/internal/core"
)

func testProvider(id, base string) core.ProviderConfig {
	return core.ProviderConfig{ID: id, BaseURL: base, Enabled: true, AllowHTTP: true, Discovery: "generic"}
}
func rule(id, canonical string) core.ModelRule {
	return core.ModelRule{ID: id, Canonical: canonical, Tier: core.VerifiedFree, Evidence: "test fixture: official zero-price account offer", FreeUntil: time.Now().Add(24 * time.Hour).UTC()}
}
func testConfig(t *testing.T, providers ...core.ProviderConfig) core.Config {
	return core.Config{DataDir: t.TempDir(), Providers: providers, MaxCatalogAgeSeconds: 30}
}
func newManager(t *testing.T, cfg core.Config) *Manager {
	t.Helper()
	m, e := New(cfg, nil)
	if e != nil {
		t.Fatal(e)
	}
	return m
}
func mustSync(t *testing.T, m *Manager) {
	t.Helper()
	if err := m.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestPaginatedGenericWithRulesAndScopedIdentity(t *testing.T) {
	var gotAuth atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Errorf("path %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") == "Bearer fixture-token" {
			gotAuth.Store(true)
		}
		if r.URL.Query().Get("after") == "first" {
			fmt.Fprint(w, `{"data":[{"id":"second","context_length":4096},{"id":"unverified"}]}`)
			return
		}
		fmt.Fprint(w, `{"data":[{"id":"first","context_length":1234,"supported_parameters":["tools","response_format"]}],"has_more":true,"last_id":"first"}`)
	}))
	defer srv.Close()
	t.Setenv("CATALOG_TEST_KEY", "fixture-token")
	p := testProvider("p", srv.URL+"/v1")
	p.APIKeyEnv = "CATALOG_TEST_KEY"
	p.Rules = []core.ModelRule{rule("first", "checkpoint"), rule("second", "")}
	m := newManager(t, testConfig(t, p))
	mustSync(t, m)
	if !gotAuth.Load() {
		t.Fatal("missing bearer")
	}
	snap := m.Snapshot()
	if len(snap.Offerings) != 3 || snap.Providers[0].Count != 3 || snap.Providers[0].VerifiedFree != 2 {
		t.Fatalf("%+v", snap)
	}
	got := m.Available(time.Now())
	if len(got) != 2 || got[0].CanonicalID != "checkpoint" || got[1].CanonicalID != "p:second" || got[0].Capabilities.Context != 1234 || !got[0].Capabilities.Tools || !got[0].Capabilities.Structured {
		t.Fatalf("%+v", got)
	}
	snap.Offerings[0].Tier = core.Paid
	if len(m.Available(time.Now())) != 2 {
		t.Fatal("snapshot mutation escaped")
	}
	t.Setenv("CATALOG_TEST_KEY", "")
	if len(m.Available(time.Now())) != 0 {
		t.Fatal("route without API key")
	}
}

func TestOpenRouterOnlyZeroCostPinnedVariants(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[
   {"id":"good:free","pricing":{"prompt":"0","completion":"0.00","request":0,"image":"0e-9"},"architecture":{"input_modalities":["text","image"],"output_modalities":["text"]},"context_length":4000},
   {"id":"positive:free","pricing":{"prompt":0,"completion":0,"web_search":"0.0001"}},
   {"id":"missing:free","pricing":{"prompt":"0"}},
   {"id":"invalid:free","pricing":{"prompt":"0","completion":"garbage"}},
   {"id":"zero-but-no-suffix","pricing":{"prompt":0,"completion":0}},
   {"id":"openrouter/free","pricing":{"prompt":0,"completion":0}},
   {"id":"non-text:free","pricing":{"prompt":0,"completion":0},"architecture":{"output_modalities":["image"]}},
   {"id":"known-paid","pricing":{"prompt":1,"completion":1}}
  ]}`)
	}))
	defer srv.Close()
	p := testProvider("openrouter", srv.URL)
	p.Discovery = "openrouter"
	p.Rules = []core.ModelRule{rule("positive:free", "unsafe")}
	m := newManager(t, testConfig(t, p))
	mustSync(t, m)
	got := m.Available(time.Now())
	if len(got) != 1 || got[0].ModelID != "good:free" || !got[0].Capabilities.Vision {
		t.Fatalf("%+v", got)
	}
	snap := m.Snapshot()
	if len(snap.Offerings) != 8 || snap.Providers[0].VerifiedFree != 1 {
		t.Fatal(snap)
	}
	// Public metadata can be seen with no key, but invoking a keyed offering
	// requires its configured environment variable.
	p.APIKeyEnv = "ABSENT_CATALOG_TEST_KEY"
	t.Setenv(p.APIKeyEnv, "")
	m = newManager(t, testConfig(t, p))
	mustSync(t, m)
	if len(m.Snapshot().Offerings) != 8 || len(m.Available(time.Now())) != 0 {
		t.Fatal("public catalog / routing distinction lost")
	}
}

func TestSyncRemovalFailureAndPersistentFreshness(t *testing.T) {
	var state atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch state.Load() {
		case 1:
			w.WriteHeader(503)
		case 2:
			fmt.Fprint(w, `{"data":[{"id":"new"}]}`)
		case 3:
			w.WriteHeader(401)
		default:
			fmt.Fprint(w, `{"data":[{"id":"old"}]}`)
		}
	}))
	defer srv.Close()
	p := testProvider("p", srv.URL)
	p.Rules = []core.ModelRule{rule("old", ""), rule("new", "")}
	cfg := testConfig(t, p)
	m := newManager(t, cfg)
	mustSync(t, m)
	orig := m.Snapshot().Providers[0].LastSuccess
	state.Store(1)
	if err := m.Sync(context.Background()); err == nil {
		t.Fatal("expected failure")
	}
	if len(m.Available(time.Now())) != 1 || m.Available(time.Now())[0].ModelID != "old" || !orig.Equal(m.Snapshot().Providers[0].LastSuccess) {
		t.Fatal("failure lost last successful catalog")
	}
	if len(m.Available(time.Now().Add(time.Minute))) != 0 {
		t.Fatal("stale offer routed")
	}
	m = newManager(t, cfg)
	if len(m.Available(time.Now())) != 0 || len(m.Snapshot().Offerings) != 1 {
		t.Fatal("persisted cache should be visible but cannot route before startup revalidation")
	}
	state.Store(2)
	mustSync(t, m)
	if got := m.Available(time.Now()); len(got) != 1 || got[0].ModelID != "new" {
		t.Fatal(got)
	}
	state.Store(3)
	if err := m.Sync(context.Background()); err == nil {
		t.Fatal("expected auth failure")
	}
	if len(m.Available(time.Now())) != 0 || len(m.Snapshot().Offerings) != 1 {
		t.Fatal("auth failure must retain catalog but block routing")
	}
	mode, e := os.Stat(filepath.Join(cfg.DataDir, "catalog.json"))
	if e != nil || (runtime.GOOS != "windows" && mode.Mode().Perm() != 0600) {
		t.Fatalf("catalog permissions %v %v", mode, e)
	}
	// Changing provider address/rules invalidates persisted verified offers.
	p.Rules = []core.ModelRule{rule("old", "")}
	cfg.Providers = []core.ProviderConfig{p}
	m = newManager(t, cfg)
	if len(m.Snapshot().Offerings) != 0 {
		t.Fatal("old config snapshot not invalidated")
	}
}

func TestPartialRefreshKeepsGoodProvider(t *testing.T) {
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"data":[{"id":"good"}]}`) }))
	defer good.Close()
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(429) }))
	defer bad.Close()
	a, b := testProvider("a", good.URL), testProvider("b", bad.URL)
	a.Rules = []core.ModelRule{rule("good", "")}
	m := newManager(t, testConfig(t, a, b))
	if e := m.Sync(context.Background()); e == nil {
		t.Fatal("failure not reported")
	}
	if len(m.Available(time.Now())) != 1 || m.Snapshot().Providers[1].Error == "" {
		t.Fatal(m.Snapshot())
	}
}

func TestPaginationRejectsCrossOriginAndDuplicate(t *testing.T) {
	var called atomic.Bool
	external := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called.Store(true) }))
	defer external.Close()
	var duplicate atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if duplicate.Load() {
			fmt.Fprint(w, `{"data":[{"id":"first"},{"id":"first"}]}`)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "first"}}, "next": external.URL + "/steal"})
	}))
	defer srv.Close()
	p := testProvider("p", srv.URL)
	p.APIKeyEnv = "CATALOG_TEST_SECRET"
	t.Setenv(p.APIKeyEnv, "secret-value")
	p.Rules = []core.ModelRule{rule("first", "")}
	m := newManager(t, testConfig(t, p))
	if e := m.Sync(context.Background()); e == nil || !strings.Contains(e.Error(), "cross-origin") {
		t.Fatal(e)
	}
	if called.Load() || len(m.Available(time.Now())) != 0 {
		t.Fatal("cross-origin pagination or partial catalog published")
	}
	duplicate.Store(true)
	if e := m.Sync(context.Background()); e == nil || !strings.Contains(e.Error(), "duplicate") {
		t.Fatal(e)
	}
}

func TestManualExpiredAndUnverified(t *testing.T) {
	p := testProvider("manual", "http://127.0.0.1:1234/v1")
	p.Discovery = "manual"
	p.Rules = []core.ModelRule{rule("free", "checkpoint"), rule("expired", ""), {ID: "trial", Tier: core.Trial}}
	p.Rules[1].FreeUntil = time.Now().Add(-time.Hour)
	m := newManager(t, testConfig(t, p))
	mustSync(t, m)
	if got := m.Available(time.Now()); len(got) != 1 || got[0].ModelID != "free" {
		t.Fatal(got)
	}
	if len(m.Snapshot().Offerings) != 3 {
		t.Fatal(m.Snapshot())
	}
	p.Rules = append(p.Rules, core.ModelRule{ID: "no-proof", Tier: core.VerifiedFree})
	if _, e := New(testConfig(t, p), nil); e == nil {
		t.Fatal("accepted verified_free without evidence")
	}
}

func TestKiloAndOrcaDynamicPricingAndIdentity(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/kilo/models" {
			fmt.Fprint(w, `{"data":[
  {"id":"maker/release:free","isFree":true,"pricing":{"prompt":"0","completion":"0"},"canonical_slug":"maker/release-20261202","hugging_face_id":"Maker/Release"},
  {"id":"custom-release","isFree":true,"pricing":{"prompt":0,"completion":0}},
  {"id":"marked-paid","isFree":true,"pricing":{"prompt":0,"completion":1}},
  {"id":"not-flagged-free","pricing":{"prompt":0,"completion":0}},
  {"id":"nvidia/model:free","isFree":true,"pricing":{"prompt":0,"completion":0}},
  {"id":"~alias:free","isFree":true,"pricing":{"prompt":0,"completion":0},"alias_target":"maker/release:free"},
  {"id":"virtual/free","isFree":true,"pricing":{"prompt":0,"completion":0},"autoRouting":{"models":["maker/release:free"]}}
 ]}`)
			return
		}
		if r.URL.Path == "/orca/models" {
			fmt.Fprint(w, `{"data":[
  {"id":"maker/release-free","pricing":{"request":"0"},"endpoint_capabilities":["chat_completions"],"canonical_slug":"maker/release-20261202","hugging_face_id":"Maker/Release"},
  {"id":"glm/flash-free","pricing":{"request":"0.000"},"endpoint_capabilities":["chat_completions"]},
  {"id":"maker/paid-free","pricing":{"request":"1"},"endpoint_capabilities":["chat_completions"]},
  {"id":"maker/not-free","pricing":{"request":"0"}},
  {"id":"other-router-free","pricing":{"request":0},"endpoint_capabilities":["chat_completions"],"router":{"builtin":true}}
 ]}`)
			return
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()
	kilo := testProvider("kilo", srv.URL+"/kilo")
	kilo.Discovery = "kilo"
	orca := testProvider("orca", srv.URL+"/orca")
	orca.Discovery = "orcarouter"
	orca.APIKeyEnv = "ORCA_TEST_KEY"
	t.Setenv(orca.APIKeyEnv, "")
	orca.Rules = []core.ModelRule{rule("maker/paid-free", "unsafe")}
	m := newManager(t, testConfig(t, kilo, orca))
	mustSync(t, m)
	if len(m.Snapshot().Offerings) != 12 {
		t.Fatal(m.Snapshot())
	}
	if len(m.Available(time.Now())) != 2 {
		t.Fatal(m.Available(time.Now()))
	}
	t.Setenv(orca.APIKeyEnv, "test")
	got := m.Available(time.Now())
	if len(got) != 4 {
		t.Fatal(got)
	}
	seen := 0
	for _, o := range got {
		if o.CanonicalID == "checkpoint:maker/release-20261202#Maker/Release" {
			seen++
		}
	}
	if seen != 2 {
		t.Fatal("matching release metadata not grouped", got)
	}
	if _, e := New(testConfig(t, core.ProviderConfig{ID: "fake", BaseURL: "https://bad.example/v1", Discovery: "orcarouter", APIKeyEnv: "K"}), nil); e == nil {
		t.Fatal("accepted fake provider pricing domain")
	}
	kilo.APIKeyEnv = "BILLING_KEY"
	if _, e := New(testConfig(t, kilo), nil); e == nil {
		t.Fatal("accepted key in anonymous Kilo policy")
	}
}

func TestManualEvidenceExpiryIsMandatory(t *testing.T) {
	p := testProvider("p", "http://127.0.0.1:1234")
	p.Discovery = "manual"
	p.Rules = []core.ModelRule{{ID: "free", Tier: core.VerifiedFree, Evidence: "sample"}}
	if _, err := New(testConfig(t, p), nil); err == nil {
		t.Fatal("accepted non-expiring manual price verification")
	}
	p.Rules[0].FreeUntil = time.Now().Add(8 * 24 * time.Hour)
	if _, err := New(testConfig(t, p), nil); err == nil {
		t.Fatal("accepted overlong manual price verification")
	}
}
