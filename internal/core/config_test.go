package core

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestConfigurationRejectsUnsafeDiscovery(t *testing.T) {
	for _, p := range []ProviderConfig{
		{ID: "p", BaseURL: "http://public.example/v1", AllowHTTP: true, Discovery: "generic"},
		{ID: "p", BaseURL: "https://evil.example/api/v1", APIKeyEnv: "KEY", Discovery: "openrouter"},
		{ID: "p", BaseURL: "https://openrouter.ai/api/v1", Discovery: "openrouter"},
		{ID: "p", BaseURL: "https://ai-gateway.kilo.ai/api/v1", Discovery: "kilo", APIKeyEnv: "KEY"},
		{ID: "p", BaseURL: "https://api.orcarouter.ai/v1", Discovery: "orcarouter", APIKeyEnv: "KEY", ModelsPath: "other"},
		{ID: "p", BaseURL: "https://example.com/v1", Discovery: "manual", Rules: []ModelRule{{ID: "a", Tier: VerifiedFree, Evidence: "e"}}},
	} {
		c := Defaults()
		c.Providers = []ProviderConfig{p}
		if c.Validate() == nil {
			t.Fatalf("accepted unsafe config %+v", p)
		}
	}
}
func TestConfigurationValid(t *testing.T) {
	c := Defaults()
	c.Providers = []ProviderConfig{
		{ID: "o", BaseURL: "https://openrouter.ai/api/v1", Discovery: "openrouter", APIKeyEnv: "KEY"},
		{ID: "orc", BaseURL: "https://api.orcarouter.ai/v1", Discovery: "orcarouter", APIKeyEnv: "KEY2"},
		{ID: "k", BaseURL: "https://ai-gateway.kilo.ai/api/v1", Discovery: "kilo"},
		{ID: "m", BaseURL: "http://127.0.0.1:1234/v1", AllowHTTP: true, Discovery: "manual", Rules: []ModelRule{{ID: "a", Tier: VerifiedFree, Evidence: "e", FreeUntil: time.Now().Add(time.Hour)}}},
		{ID: "u", BaseURL: "https://api.unorouter.com/v1", Discovery: "free_alias", APIKeyEnv: "UNOROUTER_KEY", FreeSuffixes: []string{":free"}},
		{ID: "mis", BaseURL: "https://api.mistral.ai/v1", Discovery: "free_tier", APIKeyEnv: "MISTRAL_KEY"},
		{ID: "g", BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai", Discovery: "google", APIKeyEnv: "GOOGLE_KEY"},
		{ID: "a", Discovery: "auto", AutoEnableWithKey: true},
	}
	if e := c.Validate(); e != nil {
		t.Fatal(e)
	}
}
func TestAutoEnableWithKeyAndDefaultKey(t *testing.T) {
	const envKey = "OLR_TEST_AUTO_ENABLE_KEY"
	t.Setenv(envKey, "")
	p := ProviderConfig{ID: "mistral", BaseURL: "https://api.mistral.ai/v1", APIKeyEnv: envKey, AutoEnableWithKey: true}
	if p.EffectiveEnabled() || p.Authorized() {
		t.Fatal("expected disabled without key")
	}
	t.Setenv(envKey, "secret-value")
	if !p.EffectiveEnabled() || !p.Authorized() {
		t.Fatal("expected enabled and authorized with key")
	}
	anon := ProviderConfig{ID: "aihorde", BaseURL: "https://oai.aihorde.net/v1", DefaultAPIKey: "0000000000", Enabled: true}
	if anon.Key() != "0000000000" || !anon.Authorized() {
		t.Fatal("expected default API key fallback")
	}
}
func TestLoadRejectsUnknownAndTrailing(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	for _, s := range []string{`{"typo":1}`, `{} {}`} {
		if e := os.WriteFile(p, []byte(s), 0600); e != nil {
			t.Fatal(e)
		}
		if _, e := LoadConfig(p); e == nil {
			t.Fatal(s)
		}
	}
	if e := os.WriteFile(p, []byte(`{}`), 0600); e != nil {
		t.Fatal(e)
	}
	c, e := LoadConfig(p)
	if e != nil || c.DataDir != filepath.Join(filepath.Dir(p), "data") {
		t.Fatal(c, e)
	}
}
