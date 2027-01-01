package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizeRouterBaseURL(t *testing.T) {
	u, err := normalizeRouterBaseURL("http://127.0.0.1:8080", false)
	if err != nil || u != "http://127.0.0.1:8080/v1" {
		t.Fatalf("unexpected loopback url: %q %v", u, err)
	}
	if _, err := normalizeRouterBaseURL("http://example.com:8080", false); err == nil {
		t.Fatal("expected remote HTTP to be rejected without allowHTTP")
	}
	u, err = normalizeRouterBaseURL("https://router.example.com/v1/", false)
	if err != nil || u != "https://router.example.com/v1" {
		t.Fatalf("unexpected https url: %q %v", u, err)
	}
}

func TestChooseCodexModelAndArgs(t *testing.T) {
	slugs := []string{"auto", "auto:coding", "llama-3.3-70b"}
	m, err := chooseCodexModel(slugs, "")
	if err != nil || m != "auto" {
		t.Fatalf("expected auto, got %q %v", m, err)
	}
	if _, err := chooseCodexModel(slugs, "missing"); err == nil {
		t.Fatal("expected error for missing model")
	}
	args := codexCLIArgs("http://127.0.0.1:8080/v1", `C:\tmp\models.json`, "auto:coding", []string{"--full-auto"})
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, `model="auto:coding"`) || !strings.Contains(joined, `model_provider="olr"`) || !strings.Contains(joined, `--full-auto`) {
		t.Fatalf("unexpected args: %v", args)
	}
}

func TestSetupCodexFilesInDir(t *testing.T) {
	dir := t.TempDir()
	cfgPath, catPath, err := setupCodexFilesInDir(dir, "http://127.0.0.1:8080/v1", "auto", []byte(`{"models":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(catPath); err != nil {
		t.Fatalf("catalog not written: %v", err)
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, `model = "auto"`) || !strings.Contains(text, `[model_providers.olr]`) || !strings.Contains(text, filepath.ToSlash(catPath)) {
		t.Fatalf("unexpected config.toml:\n%s", text)
	}
	// Re-running should replace the managed block cleanly without duplicating it.
	if _, _, err := setupCodexFilesInDir(dir, "http://127.0.0.1:8080/v1", "auto:coding", []byte(`{"models":[]}`)); err != nil {
		t.Fatal(err)
	}
	raw2, _ := os.ReadFile(cfgPath)
	if strings.Count(string(raw2), olrBlockStart) != 1 || !strings.Contains(string(raw2), `model = "auto:coding"`) {
		t.Fatalf("managed block duplicated or not updated:\n%s", string(raw2))
	}
}
