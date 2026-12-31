package catalog

import (
	"context"
	"os"
	"testing"
	"time"

	"openllmrouter/internal/core"
)

// TestPublicCatalogs is opt-in. It sends GET requests only to documented public
// model-list endpoints, no inference, no account credentials and no paid usage.
func TestPublicCatalogs(t *testing.T) {
	if os.Getenv("OLR_LIVE_CATALOG") != "1" {
		t.Skip("set OLR_LIVE_CATALOG=1 to fetch public pricing metadata")
	}
	t.Setenv("OLR_AUDIT_OPENROUTER_KEY", "")
	t.Setenv("OLR_AUDIT_ORCA_KEY", "")
	cfg := testConfig(t,
		core.ProviderConfig{ID: "openrouter", Enabled: true, BaseURL: "https://openrouter.ai/api/v1", APIKeyEnv: "OLR_AUDIT_OPENROUTER_KEY", Discovery: "openrouter"},
		core.ProviderConfig{ID: "orcarouter", Enabled: true, BaseURL: "https://api.orcarouter.ai/v1", APIKeyEnv: "OLR_AUDIT_ORCA_KEY", Discovery: "orcarouter"},
		core.ProviderConfig{ID: "kilo", Enabled: true, BaseURL: "https://ai-gateway.kilo.ai/api/v1", Discovery: "kilo"},
	)
	m := newManager(t, cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	err := m.Sync(ctx)
	for _, s := range m.Snapshot().Providers {
		t.Logf("%s: catalog rows=%d verified-free rows=%d error=%q", s.ID, s.Count, s.VerifiedFree, s.Error)
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range m.Snapshot().Providers {
		if s.Count == 0 {
			t.Errorf("%s catalog empty", s.ID)
		}
	}
	for _, o := range m.Available(time.Now()) {
		if o.ProviderID != "kilo" {
			t.Errorf("authenticated offering available without credential: %s", o.ProviderID)
		}
	}
}
