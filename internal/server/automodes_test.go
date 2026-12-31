package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"openllmrouter/internal/catalog"
	"openllmrouter/internal/core"
	"openllmrouter/internal/routing"
)

func TestAutoModesAndCodexCatalog(t *testing.T) {
	t.Setenv("OLR_TEST_TOK", "test-secret-token-1234567890")
	t.Setenv("OPENROUTER_API_KEY", "test-key")
	t.Setenv("GROQ_API_KEY", "test-key")
	t.Setenv("NVIDIA_API_KEY", "test-key")
	cfg := core.Defaults()
	cfg.TokenEnv = "OLR_TEST_TOK"
	cfg.DataDir = t.TempDir()
	cfg.UseBuiltinFreeProviders = true
	cfg = catalog.ExpandBuiltinProviders(cfg)

	cat, err := catalog.New(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	eng := routing.New(cfg)
	gw, err := New(cfg, cat, eng, http.DefaultClient)
	if err != nil {
		t.Fatal(err)
	}

	// Verify built-in modes include uncensored, coding, reasoning, fast, vision.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/admin/auto-modes", nil)
	req.Header.Set("Authorization", "Bearer test-secret-token-1234567890")
	gw.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("GET /admin/auto-modes status %d: %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Modes []map[string]any `json:"modes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Modes) < 7 {
		t.Fatalf("expected >= 7 built-in auto modes, got %d", len(listResp.Modes))
	}

	// Create a custom auto mode.
	body := `{"id":"my-roleplay","name":"My Roleplay","description":"Custom uncensored","strategy":"quality","include_terms":["dolphin","hermes"]}`
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/admin/auto-modes", bytes.NewBufferString(body))
	req.Header.Set("Authorization", "Bearer test-secret-token-1234567890")
	req.Header.Set("Content-Type", "application/json")
	gw.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("POST /admin/auto-modes status %d: %s", rec.Code, rec.Body.String())
	}
	if m, ok := gw.lookupAutoMode("auto:my-roleplay"); !ok || m.Name != "My Roleplay" {
		t.Fatalf("custom mode not found: %+v %v", m, ok)
	}

	// Matching test for uncensored & grouped models.
	offers := []core.Offering{
		{ProviderID: "openrouter", ModelID: "cognitivecomputations/dolphin-mistral-24b-venice-edition:free", CanonicalID: "dolphin-mistral-24b-venice-edition", Tier: core.VerifiedFree, Evidence: "test", VerifiedAt: time.Now(), Capabilities: core.Capabilities{Context: 32768}},
		{ProviderID: "groq", ModelID: "llama-3.3-70b-versatile", CanonicalID: "llama-3.3-70b", Tier: core.VerifiedFree, Evidence: "test", VerifiedAt: time.Now(), Capabilities: core.Capabilities{Context: 131072, Tools: true}},
		{ProviderID: "nvidia", ModelID: "meta/llama-3.3-70b-instruct", CanonicalID: "llama-3.3-70b", Tier: core.VerifiedFree, Evidence: "test", VerifiedAt: time.Now(), Capabilities: core.Capabilities{Context: 131072, Tools: true}},
	}
	grouped := groupedModelSummaries(offers)
	if len(grouped) != 2 {
		t.Fatalf("expected 2 grouped canonical models, got %d", len(grouped))
	}
	for _, gm := range grouped {
		if gm["canonical_id"] == "llama-3.3-70b" && gm["provider_count"].(int) != 2 {
			t.Fatalf("expected llama-3.3-70b to have 2 providers, got %v", gm)
		}
	}

	uncensoredMode, _ := gw.lookupAutoMode("auto:uncensored")
	ranked := gw.filterAndRankAutoMode(uncensoredMode, offers, core.Requirements{}, time.Now())
	if len(ranked) != 1 || ranked[0].CanonicalID != "dolphin-mistral-24b-venice-edition" {
		t.Fatalf("expected dolphin model for auto:uncensored, got %+v", ranked)
	}

	// Verify Codex catalog JSON includes auto modes + grouped models + base_instructions.
	catObj := gw.buildCodexCatalog(offers)
	catModels := catObj["models"].([]object)
	if len(catModels) < 10 {
		t.Fatalf("expected auto modes + grouped models in Codex catalog, got %d", len(catModels))
	}
	if catModels[0]["base_instructions"] == "" {
		t.Fatal("missing base_instructions in Codex catalog")
	}

	// Delete custom mode.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/admin/auto-modes/my-roleplay", nil)
	req.Header.Set("Authorization", "Bearer test-secret-token-1234567890")
	gw.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("DELETE /admin/auto-modes/my-roleplay status %d: %s", rec.Code, rec.Body.String())
	}
}
