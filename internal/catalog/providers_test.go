package catalog

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"openllmrouter/internal/core"
)

func TestBuiltinProviderRegistry(t *testing.T) {
	builtins := Builtins()
	if len(builtins) < 55 {
		t.Fatalf("expected at least 55 strictly-free built-in providers, got %d", len(builtins))
	}
	for _, paid := range []string{"openai", "deepseek", "xai", "together", "fireworks", "deepinfra", "perplexity", "scaleway", "hyperbolic", "ainative", "aion", "qianfan", "reka", "siliconflow", "opencode", "iteracompute"} {
		if _, ok := LookupBuiltin(paid); ok {
			t.Fatalf("paid/retired provider %q must not be in strictly-free registry", paid)
		}
	}
	for _, id := range []string{
		"openrouter", "kilo", "orcarouter", "unorouter", "xkiro",
		"routeway", "bazaarlink", "mistral", "groq", "cerebras",
		"nvidia", "google", "cohere", "zhipu", "huggingface",
		"ollama", "ovh", "aihorde", "llm7", "pollinations",
		"60db", "modelscopeintl", "waterfall", "puter", "moondream",
	} {
		b, ok := LookupBuiltin(id)
		if !ok {
			t.Fatalf("missing built-in provider %q", id)
		}
		if b.Discovery == "" {
			t.Fatalf("provider %q has empty discovery mode", id)
		}
	}
	// Verify ApplyBuiltinDefaults populates fields for discovery=auto.
	p := ApplyBuiltinDefaults(core.ProviderConfig{ID: "unorouter", Discovery: "auto", AutoEnableWithKey: true})
	if p.BaseURL != "https://api.unorouter.com/v1" || p.APIKeyEnv != "UNOROUTER_API_KEY" || p.Discovery != "free_alias" {
		t.Fatalf("unexpected defaults for unorouter: %+v", p)
	}
	nv := ApplyBuiltinDefaults(core.ProviderConfig{ID: "nvidia", Discovery: "auto"})
	if !nv.ForceSingleToolCall {
		t.Fatalf("expected ForceSingleToolCall on nvidia")
	}
}

func TestFreeAliasDiscoveryMode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Custom") != "yes" {
			http.Error(w, "missing custom header", 400)
			return
		}
		fmt.Fprint(w, `{"models":[
			{"id":"mistral/small:free","context_length":32768,"supported_parameters":["tools"]},
			{"id":"paid/model","pricing":{"prompt":"0.001","completion":"0.002"}},
			{"id":"zero/model","pricing":{"prompt":"0","completion":"0"}},
			{"id":"free/image-flux","context_length":4096},
			{"id":"other/paid-no-price"}
		]}`)
	}))
	defer srv.Close()

	cfg := core.Defaults()
	cfg.DataDir = t.TempDir()
	cfg.Providers = []core.ProviderConfig{{
		ID:           "unorouter-test",
		BaseURL:      srv.URL + "/v1",
		AllowHTTP:    true,
		Enabled:      true,
		Discovery:    "free_alias",
		FreeSuffixes: []string{":free"},
		ExtraHeaders: map[string]string{"X-Custom": "yes"},
	}}
	m := newManager(t, cfg)
	if err := m.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := m.Available(time.Now())
	if len(got) != 2 {
		t.Fatalf("expected 2 verified free models, got %d: %+v", len(got), got)
	}
	found := map[string]bool{}
	for _, o := range got {
		found[o.ModelID] = true
	}
	if !found["mistral/small:free"] || !found["zero/model"] {
		t.Fatalf("unexpected admitted models: %+v", got)
	}
}

func TestFreeTierAndGoogleDiscoveryModes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[
			{"id":"models/gemini-2.5-flash","context_window":1048576},
			{"id":"models/gemini-2.5-pro","context_window":1048576},
			{"id":"models/gemma-3-27b-it","context_window":131072},
			{"id":"models/text-embedding-004"}
		]}`)
	}))
	defer srv.Close()

	cfg := core.Defaults()
	cfg.DataDir = t.TempDir()
	cfg.Providers = []core.ProviderConfig{{
		ID:        "google-test",
		BaseURL:   srv.URL + "/v1beta/openai",
		AllowHTTP: true,
		Enabled:   true,
		Discovery: "google",
	}}
	m := newManager(t, cfg)
	if err := m.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := m.Available(time.Now())
	if len(got) != 2 {
		t.Fatalf("expected 2 free Google chat models (flash + gemma), got %d: %+v", len(got), got)
	}
	found := map[string]bool{}
	for _, o := range got {
		found[o.ModelID] = true
	}
	if !found["models/gemini-2.5-flash"] || !found["models/gemma-3-27b-it"] {
		t.Fatalf("unexpected Google models: %+v", got)
	}
}
