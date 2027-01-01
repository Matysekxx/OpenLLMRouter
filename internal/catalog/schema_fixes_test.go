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

func syncAndIDs(t *testing.T, p core.ProviderConfig, body string) map[string]bool {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, body)
	}))
	defer srv.Close()
	p.BaseURL = srv.URL + "/v1"
	p.AllowHTTP = true
	p.Enabled = true
	cfg := core.Defaults()
	cfg.DataDir = t.TempDir()
	cfg.Providers = []core.ProviderConfig{p}
	m := newManager(t, cfg)
	if err := m.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, o := range m.Available(time.Now()) {
		ids[o.ModelID] = true
	}
	return ids
}

func TestRealWorldProviderSchemas(t *testing.T) {
	// OrcaRouter www.orcarouter.ai/api/v1 shape (no endpoint_capabilities)
	orca := syncAndIDs(t, core.ProviderConfig{ID: "orcarouter", Discovery: "orcarouter", NormalizeModels: true}, `{"data":[
		{"id":"deepseek/deepseek-v4.1-flash-1214-free","pricing":{"prompt":"0","completion":"0","request":"0.000000"},"architecture":{"output_modalities":["text"]}},
		{"id":"z-ai/glm-5.3-flash-free","pricing":{"prompt":"0","completion":"0","request":"0.000000"},"architecture":{"output_modalities":["text"]}},
		{"id":"orcarouter/free","pricing":{"prompt":"-1","completion":"-1"}},
		{"id":"google/gemini-3-pro-image-preview","pricing":{"prompt":"0","completion":"0","request":"0.240000"}}
	]}`)
	if !orca["deepseek/deepseek-v4.1-flash-1214-free"] || !orca["z-ai/glm-5.3-flash-free"] || len(orca) != 2 {
		t.Fatalf("orcarouter unexpected: %+v", orca)
	}

	// Airforce: paid_only rejected, tier=free admitted, supports_chat=false rejected
	af := syncAndIDs(t, core.ProviderConfig{ID: "airforce", Discovery: "free_alias"}, `{"data":[
		{"id":"glm-5.3-flash","tier":"paid","access_tiers":["paid_only"],"supports_chat":true,"pricepermilliontokens":4,"output_pricepermilliontokens":15},
		{"id":"llama-free-chat","tier":"free","access_tiers":["free"],"supports_chat":true,"pricepermilliontokens":0,"output_pricepermilliontokens":0},
		{"id":"free-img","tier":"free","access_tiers":["free"],"supports_chat":false,"pricepermilliontokens":0}
	]}`)
	if !af["llama-free-chat"] || len(af) != 1 {
		t.Fatalf("airforce unexpected: %+v", af)
	}

	// xKiro: access_tier=free with currency/unit admitted, access_tier=premium with :free rejected
	xk := syncAndIDs(t, core.ProviderConfig{ID: "xkiro", Discovery: "free_alias", FreeSuffixes: []string{":free"}}, `{"data":[
		{"id":"qwen/qwen3.8-max:free","access_tier":"free","modality":"chat","pricing":{"currency":"USD","unit":"per_1m_tokens","input":0,"output":0},"capabilities":{"tools":true,"vision":true}},
		{"id":"openai/gpt-6.1-terra:free","access_tier":"premium","modality":"chat","pricing":{"currency":"USD","unit":"per_1m_tokens","input":0,"output":0}},
		{"id":"openai/gpt-6.1-sol","access_tier":"paid","modality":"chat","pricing":{"currency":"USD","unit":"per_1m_tokens","input":2,"output":10}}
	]}`)
	if !xk["qwen/qwen3.8-max:free"] || len(xk) != 1 {
		t.Fatalf("xkiro unexpected: %+v", xk)
	}

	// Routeway: nested pricing objects
	rw := syncAndIDs(t, core.ProviderConfig{ID: "routeway", Discovery: "free_alias", FreeSuffixes: []string{":free"}}, `{"data":[
		{"id":"gemma-4-26b-a4b-it:free","pricing":{"input":{"unit":"1M tokens","price_per_million_t":0.0},"output":{"unit":"1M tokens","price_per_million_t":0.0}}},
		{"id":"paid-model","pricing":{"input":{"unit":"1M tokens","price_per_million_t":1.5},"output":{"unit":"1M tokens","price_per_million_t":3.0}}}
	]}`)
	if !rw["gemma-4-26b-a4b-it:free"] || len(rw) != 1 {
		t.Fatalf("routeway unexpected: %+v", rw)
	}

	// NagaAI: pricing.meters array ignored
	ng := syncAndIDs(t, core.ProviderConfig{ID: "nagaai", Discovery: "free_alias", FreeSuffixes: []string{":free"}}, `{"data":[
		{"id":"prime-intellect/intellect-4:free","pricing":{"prompt":"0","completion":"0","meters":[{"meter":"input_token","price":"0"}]}}
	]}`)
	if !ng["prime-intellect/intellect-4:free"] || len(ng) != 1 {
		t.Fatalf("nagaai unexpected: %+v", ng)
	}

	// BazaarLink: optional web_search addon ignored
	bz := syncAndIDs(t, core.ProviderConfig{ID: "bazaarlink", Discovery: "free_alias", FreeSuffixes: []string{":free", "-free"}}, `{"data":[
		{"id":"nemotron-3.5-lightning-free","pricing":{"prompt":"0","completion":"0","web_search":"0.008"}},
		{"id":"deepseek-flash-free","pricing":{"prompt":"2e-7","completion":"4e-7","web_search":"0.008"}}
	]}`)
	if !bz["nemotron-3.5-lightning-free"] || len(bz) != 1 {
		t.Fatalf("bazaarlink unexpected: %+v", bz)
	}

	// ElectronHub: per_request coefficient metadata ignored for :free
	eh := syncAndIDs(t, core.ProviderConfig{ID: "electronhub", Discovery: "free_alias", FreeSuffixes: []string{":free"}}, `{"data":[
		{"id":"gpt-oss-120b:free","pricing":{"type":"per_request","coefficient":1}},
		{"id":"paid-only","pricing":{"type":"per_request","coefficient":5}}
	]}`)
	if !eh["gpt-oss-120b:free"] || len(eh) != 1 {
		t.Fatalf("electronhub unexpected: %+v", eh)
	}

	// UnoRouter: :free[1m] suffix admitted
	ur := syncAndIDs(t, core.ProviderConfig{ID: "unorouter", Discovery: "free_alias", FreeSuffixes: []string{":free"}}, `{"data":[
		{"id":"claude-haiku-5-5:free[1m]"}
	]}`)
	if !ur["claude-haiku-5-5:free[1m]"] || len(ur) != 1 {
		t.Fatalf("unorouter :free[1m] unexpected: %+v", ur)
	}

	// OVH: IgnoreCatalogPricing admits chat models even with commercial prices, rejects TTS/embed
	ovh := syncAndIDs(t, core.ProviderConfig{ID: "ovh", Discovery: "free_tier", IgnoreCatalogPricing: true}, `{"data":[
		{"id":"Meta-Llama-3_3-70B-Instruct","pricing":{"prompt":"0.00000074","completion":"0.00000074"}},
		{"id":"nvr-tts-en-us","pricing":{"prompt":"0","completion":"0"}},
		{"id":"bge-m3","pricing":{"prompt":"0.0000001","completion":"0"}}
	]}`)
	if !ovh["Meta-Llama-3_3-70B-Instruct"] || len(ovh) != 1 {
		t.Fatalf("ovh unexpected: %+v", ovh)
	}

	// Waterfall: admits -free and waterfall/free-smart, rejects audio & paid models
	wf := syncAndIDs(t, core.ProviderConfig{ID: "waterfall", Discovery: "free_alias", FreeSuffixes: []string{"-free", ":free"}, FreeExact: []string{"waterfall/free-smart"}}, `{"data":[
		{"id":"waterfall/free-smart","owned_by":"waterfall"},
		{"id":"gemma-4-31b-free","owned_by":"waterfall"},
		{"id":"lyria-3-clip-preview-free","owned_by":"waterfall"},
		{"id":"paid/claude-sonnet","pricing":{"prompt":"0.003","completion":"0.015"}}
	]}`)
	if !wf["waterfall/free-smart"] || !wf["gemma-4-31b-free"] || len(wf) != 2 {
		t.Fatalf("waterfall unexpected: %+v", wf)
	}

	// Puter: uses puterId, context, tool_call, modalities, and array capabilities
	puterSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"models":[
			{"puterId":"alibaba:deepseek/deepseek-v4-flash-0731","id":"deepseek-v4-flash-0731","context":1000000,"tool_call":true,"modalities":{"input":["text","image"],"output":["text"]},"capabilities":["Reasoning","TG"],"features":["function-calling","structured-outputs"]}
		]}`)
	}))
	defer puterSrv.Close()
	puterCfg := core.Defaults()
	puterCfg.DataDir = t.TempDir()
	puterCfg.Providers = []core.ProviderConfig{{
		ID:                   "puter",
		BaseURL:              puterSrv.URL + "/v1",
		AllowHTTP:            true,
		Enabled:              true,
		Discovery:            "free_tier",
		IgnoreCatalogPricing: true,
	}}
	puterMgr := newManager(t, puterCfg)
	if err := puterMgr.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	puterOffers := puterMgr.Available(time.Now())
	if len(puterOffers) != 1 || puterOffers[0].ModelID != "alibaba:deepseek/deepseek-v4-flash-0731" {
		t.Fatalf("puter unexpected offers: %+v", puterOffers)
	}
	pc := puterOffers[0].Capabilities
	if pc.Context != 1000000 || !pc.Tools || !pc.Vision || !pc.Reasoning || !pc.Structured {
		t.Fatalf("puter unexpected capabilities: %+v", pc)
	}

	// Moondream: top-level input_modalities sets Vision, IgnoreCatalogPricing admits despite reference price
	mdSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[
			{"id":"moondream/moondream3-preview","context_length":32000,"input_modalities":["text","image"],"output_modalities":["text"],"pricing":{"prompt":"0.0000003","completion":"0.0000025"}}
		]}`)
	}))
	defer mdSrv.Close()
	mdCfg := core.Defaults()
	mdCfg.DataDir = t.TempDir()
	mdCfg.Providers = []core.ProviderConfig{{
		ID:                   "moondream",
		BaseURL:              mdSrv.URL + "/v1",
		AllowHTTP:            true,
		Enabled:              true,
		Discovery:            "free_tier",
		IgnoreCatalogPricing: true,
	}}
	mdMgr := newManager(t, mdCfg)
	if err := mdMgr.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	mdOffers := mdMgr.Available(time.Now())
	if len(mdOffers) != 1 || mdOffers[0].ModelID != "moondream/moondream3-preview" || !mdOffers[0].Capabilities.Vision {
		t.Fatalf("moondream unexpected offers: %+v", mdOffers)
	}
}
