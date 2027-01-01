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

func TestChooseCodexModel(t *testing.T) {
	slugs := []string{"auto", "auto:coding", "llama-3.3-70b"}
	m, err := chooseCodexModel(slugs, "")
	if err != nil || m != "auto" {
		t.Fatalf("expected auto, got %q %v", m, err)
	}
	if _, err := chooseCodexModel(slugs, "missing"); err == nil {
		t.Fatal("expected error for missing model")
	}
}

func TestSetupCodexFilesInDir(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(cfgPath, []byte("[projects.'C:/work']\ntrust_level = \"trusted\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	gotCfg, catPath, err := setupCodexFilesInDir(dir, "http://127.0.0.1:8080/v1", "sk-test-token", "auto", []byte(`{"models":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(catPath); err != nil {
		t.Fatalf("catalog not written: %v", err)
	}
	raw, err := os.ReadFile(gotCfg)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{
		`model = "auto"`,
		`model_provider = "olr"`,
		`web_search = "disabled"`,
		`[model_providers.olr]`,
		`experimental_bearer_token = "sk-test-token"`,
		`requires_openai_auth = false`,
		filepath.ToSlash(catPath),
		`[projects.'C:/work']`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in config.toml:\n%s", want, text)
		}
	}
	if _, err := os.Stat(cfgPath + ".bak"); err != nil {
		t.Fatalf("expected backup config.toml.bak: %v", err)
	}
	// Re-running should replace the managed block cleanly without duplicating it.
	if _, _, err := setupCodexFilesInDir(dir, "http://127.0.0.1:8080/v1", "sk-next-token", "auto:coding", []byte(`{"models":[]}`)); err != nil {
		t.Fatal(err)
	}
	raw2, _ := os.ReadFile(gotCfg)
	text2 := string(raw2)
	if strings.Count(text2, olrBlockStart) != 1 || !strings.Contains(text2, `model = "auto:coding"`) || !strings.Contains(text2, `experimental_bearer_token = "sk-next-token"`) || !strings.Contains(text2, `[projects.'C:/work']`) {
		t.Fatalf("managed block duplicated or not updated:\n%s", text2)
	}
}

func TestReplaceEnvVar(t *testing.T) {
	env := []string{"FOO=bar", "CODEX_HOME=old", "BAZ=1"}
	got := replaceEnvVar(env, "CODEX_HOME", "new")
	count := 0
	foundNew := false
	for _, e := range got {
		if strings.HasPrefix(e, "CODEX_HOME=") {
			count++
			if e == "CODEX_HOME=new" {
				foundNew = true
			}
		}
	}
	if count != 1 || !foundNew {
		t.Fatalf("expected single replaced CODEX_HOME=new, got %v", got)
	}
	got2 := replaceEnvVar([]string{"FOO=bar"}, "OLR_TOKEN", "abc")
	if got2[len(got2)-1] != "OLR_TOKEN=abc" {
		t.Fatalf("expected appended OLR_TOKEN=abc, got %v", got2)
	}
}

func TestReadDotEnvToken(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, ".env")
	content := "# comment\nOTHER=1\nOLR_TOKEN=\"my-secret-token\"\n"
	if err := os.WriteFile(envPath, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	if got := readDotEnvToken(envPath); got != "my-secret-token" {
		t.Fatalf("expected my-secret-token, got %q", got)
	}
	content2 := "export OLR_TOKEN='single-quoted'\n"
	if err := os.WriteFile(envPath, []byte(content2), 0600); err != nil {
		t.Fatal(err)
	}
	if got := readDotEnvToken(envPath); got != "single-quoted" {
		t.Fatalf("expected single-quoted, got %q", got)
	}
	if got := readDotEnvToken(filepath.Join(dir, "missing.env")); got != "" {
		t.Fatalf("expected empty for missing file, got %q", got)
	}
}
