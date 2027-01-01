package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitWorkspaceIdempotent(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	envPath := filepath.Join(dir, ".env")
	t.Setenv("OLR_TOKEN", "")

	tok1, createdCfg1, createdTok1, err := initWorkspace(cfgPath, envPath, false)
	if err != nil {
		t.Fatal(err)
	}
	if !createdCfg1 || !createdTok1 || !strings.HasPrefix(tok1, "olr_") || len(tok1) < 32 {
		t.Fatalf("unexpected first init: cfg=%v tok=%v len=%d", createdCfg1, createdTok1, len(tok1))
	}
	if _, err := os.Stat(cfgPath); err != nil {
		t.Fatalf("config.json missing: %v", err)
	}
	if got := readDotEnvTokenForKey(envPath, "OLR_TOKEN"); got != tok1 {
		t.Fatalf(".env token mismatch: %q != %q", got, tok1)
	}

	// Re-running without force preserves config and token.
	tok2, createdCfg2, createdTok2, err := initWorkspace(cfgPath, envPath, false)
	if err != nil {
		t.Fatal(err)
	}
	if createdCfg2 || createdTok2 || tok2 != tok1 {
		t.Fatalf("expected idempotent reuse, got cfg=%v tok=%v same=%v", createdCfg2, createdTok2, tok2 == tok1)
	}
}

func TestBuildOpenCodeConfig(t *testing.T) {
	raw, err := buildOpenCodeConfig("http://127.0.0.1:8080/v1", "olr_secret", "auto:coding", []string{"auto", "auto:coding", "qwen3-coder"})
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["$schema"] != "https://opencode.ai/config.json" || parsed["model"] != "olr/auto:coding" {
		t.Fatalf("unexpected top-level fields: %+v", parsed)
	}
	prov := parsed["provider"].(map[string]any)["olr"].(map[string]any)
	opts := prov["options"].(map[string]any)
	if opts["baseURL"] != "http://127.0.0.1:8080/v1" || opts["apiKey"] != "olr_secret" {
		t.Fatalf("unexpected provider options: %+v", opts)
	}
	models := prov["models"].(map[string]any)
	if len(models) != 3 || models["qwen3-coder"] == nil {
		t.Fatalf("unexpected models map: %+v", models)
	}
}

func TestAiderCLIArgs(t *testing.T) {
	args := aiderCLIArgs("http://127.0.0.1:8080/v1", "olr_tok", "auto:fast", []string{"--no-auto-commits"})
	got := strings.Join(args, " ")
	for _, want := range []string{"--openai-api-base http://127.0.0.1:8080/v1", "--openai-api-key olr_tok", "--model openai/auto:fast", "--no-auto-commits"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %v", want, args)
		}
	}
}
