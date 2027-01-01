package catalog

import (
	"maps"
	"slices"

	"openllmrouter/internal/core"
)

// BuiltinProvider defines default connection and free-tier discovery metadata
// for a strictly-free / free-tier LLM/chat provider from FreeLLMAPI.
type BuiltinProvider struct {
	ID                   string            `json:"id"`
	Name                 string            `json:"name"`
	Category             string            `json:"category"` // "major", "aggregator", "keyless", "community"
	KeyURL               string            `json:"key_url,omitempty"`
	FreeNote             string            `json:"free_note,omitempty"`
	BaseURL              string            `json:"base_url"`
	APIKeyEnv            string            `json:"api_key_env,omitempty"`
	DefaultAPIKey        string            `json:"default_api_key,omitempty"`
	Discovery            string            `json:"discovery"` // openrouter, kilo, orcarouter, free_alias, free_tier, google
	ModelsPath           string            `json:"models_path,omitempty"`
	Keyless              bool              `json:"keyless,omitempty"`
	IgnoreCatalogPricing bool              `json:"ignore_catalog_pricing,omitempty"`
	ForceSingleToolCall  bool              `json:"force_single_tool_call,omitempty"`
	ExtraHeaders         map[string]string `json:"extra_headers,omitempty"`
	FreeSuffixes         []string          `json:"free_suffixes,omitempty"`
	FreePrefixes         []string          `json:"free_prefixes,omitempty"`
	FreeExact            []string          `json:"free_exact,omitempty"`
	Evidence             string            `json:"evidence"`
}

// builtinList contains strictly-free / recurring no-card free-tier / free-alias
// / keyless chat LLM providers (no paid-only, card-required, or retired APIs).
var builtinList = []BuiltinProvider{
	// ── Major Free-Tier APIs ─────────────────────────────────────────────────
	{
		ID:           "openrouter",
		Name:         "OpenRouter",
		Category:     "major",
		KeyURL:       "https://openrouter.ai/keys",
		FreeNote:     "Recurring :free models ($0, no card)",
		BaseURL:      "https://openrouter.ai/api/v1",
		APIKeyEnv:    "OPENROUTER_API_KEY",
		Discovery:    "openrouter",
		FreeSuffixes: []string{":free"},
		FreeExact:    []string{"openrouter/free"},
		ExtraHeaders: map[string]string{
			"HTTP-Referer": "http://localhost:8080",
			"X-Title":      "OpenLLMRouter",
		},
		Evidence: openRouterEvidence,
	},
	{
		ID:        "mistral",
		Name:      "Mistral AI",
		Category:  "major",
		KeyURL:    "https://console.mistral.ai/api-keys/",
		FreeNote:  "Free Experiment tier (no card)",
		BaseURL:   "https://api.mistral.ai/v1",
		APIKeyEnv: "MISTRAL_API_KEY",
		Discovery: "free_tier",
		Evidence:  "https://console.mistral.ai (La Plateforme free experiment tier)",
	},
	{
		ID:        "groq",
		Name:      "Groq",
		Category:  "major",
		KeyURL:    "https://console.groq.com/keys",
		FreeNote:  "Ultra-fast free developer tier (no card)",
		BaseURL:   "https://api.groq.com/openai/v1",
		APIKeyEnv: "GROQ_API_KEY",
		Discovery: "free_tier",
		Evidence:  "https://console.groq.com (developer free tier)",
	},
	{
		ID:        "cerebras",
		Name:      "Cerebras",
		Category:  "major",
		KeyURL:    "https://cloud.cerebras.ai",
		FreeNote:  "High-speed free tier (no card)",
		BaseURL:   "https://api.cerebras.ai/v1",
		APIKeyEnv: "CEREBRAS_API_KEY",
		Discovery: "free_tier",
		Evidence:  "https://cloud.cerebras.ai (developer free tier)",
	},
	{
		ID:        "google",
		Name:      "Google AI Studio",
		Category:  "major",
		KeyURL:    "https://aistudio.google.com/apikey",
		FreeNote:  "Gemini Flash / Flash-Lite / Gemma free tier",
		BaseURL:   "https://generativelanguage.googleapis.com/v1beta/openai",
		APIKeyEnv: "GOOGLE_API_KEY",
		Discovery: "google",
		Evidence:  "https://ai.google.dev (Gemini Flash / Flash-Lite / Gemma free tier)",
	},
	{
		ID:                  "nvidia",
		Name:                "NVIDIA NIM",
		Category:            "major",
		KeyURL:              "https://build.nvidia.com",
		FreeNote:            "Free developer prototyping API (no card)",
		BaseURL:             "https://integrate.api.nvidia.com/v1",
		APIKeyEnv:           "NVIDIA_API_KEY",
		Discovery:           "free_tier",
		ForceSingleToolCall: true,
		Evidence:            "https://build.nvidia.com (free developer prototyping API)",
	},
	{
		ID:        "cohere",
		Name:      "Cohere",
		Category:  "major",
		KeyURL:    "https://dashboard.cohere.com/api-keys",
		FreeNote:  "Free trial/developer tier (no card)",
		BaseURL:   "https://api.cohere.ai/compatibility/v1",
		APIKeyEnv: "COHERE_API_KEY",
		Discovery: "free_tier",
		Evidence:  "https://cohere.com (trial/developer free tier)",
	},
	{
		ID:        "cloudflare",
		Name:      "Cloudflare Workers AI",
		Category:  "major",
		KeyURL:    "https://dash.cloudflare.com",
		FreeNote:  "Daily free neurons (requires Account ID URL)",
		BaseURL:   "", // user supplies account-specific URL
		APIKeyEnv: "CLOUDFLARE_API_KEY",
		Discovery: "free_tier",
		Evidence:  "https://developers.cloudflare.com/workers-ai (daily free neurons)",
	},
	{
		ID:        "zhipu",
		Name:      "Zhipu (BigModel CN)",
		Category:  "major",
		KeyURL:    "https://open.bigmodel.cn/usercenter/apikeys",
		FreeNote:  "Free GLM Flash models (CN console)",
		BaseURL:   "https://open.bigmodel.cn/api/paas/v4",
		APIKeyEnv: "ZHIPU_API_KEY",
		Discovery: "free_tier",
		Evidence:  "https://open.bigmodel.cn (GLM free flash tier)",
	},
	{
		ID:        "zhipu_global",
		Name:      "Z.ai (Zhipu Global)",
		Category:  "major",
		KeyURL:    "https://z.ai/manage-apikey/apikey-list",
		FreeNote:  "Free GLM Flash models (global console)",
		BaseURL:   "https://api.z.ai/api/paas/v4",
		APIKeyEnv: "ZHIPU_GLOBAL_API_KEY",
		Discovery: "free_tier",
		Evidence:  "https://api.z.ai (GLM free flash tier)",
	},
	{
		ID:        "huggingface",
		Name:      "HuggingFace Router",
		Category:  "major",
		KeyURL:    "https://huggingface.co/settings/tokens",
		FreeNote:  "Monthly free router credits (no card)",
		BaseURL:   "https://router.huggingface.co/v1",
		APIKeyEnv: "HUGGINGFACE_API_KEY",
		Discovery: "free_tier",
		Evidence:  "https://router.huggingface.co (monthly free router credits)",
	},
	{
		ID:        "ollama",
		Name:      "Ollama Cloud",
		Category:  "major",
		KeyURL:    "https://ollama.com/settings/keys",
		FreeNote:  "Free cloud session quota (no card)",
		BaseURL:   "https://ollama.com/v1",
		APIKeyEnv: "OLLAMA_API_KEY",
		Discovery: "free_tier",
		Evidence:  "https://ollama.com (free cloud session quota)",
	},

	// ── Free-Alias Aggregators ───────────────────────────────────────────────
	{
		ID:           "orcarouter",
		Name:         "OrcaRouter",
		Category:     "aggregator",
		KeyURL:       "https://www.orcarouter.ai",
		FreeNote:     "Recurring -free models ($0, no card)",
		BaseURL:      "https://www.orcarouter.ai/api/v1",
		APIKeyEnv:    "ORCAROUTER_API_KEY",
		Discovery:    "orcarouter",
		FreeSuffixes: []string{"-free"},
		FreeExact:    []string{"orcarouter/free"},
		Evidence:     orcaEvidence,
	},
	{
		ID:           "unorouter",
		Name:         "UnoRouter",
		Category:     "aggregator",
		KeyURL:       "https://unorouter.com",
		FreeNote:     "Recurring :free models (no card)",
		BaseURL:      "https://api.unorouter.com/v1",
		APIKeyEnv:    "UNOROUTER_API_KEY",
		Discovery:    "free_alias",
		FreeSuffixes: []string{":free"},
		Evidence:     "https://unorouter.com (documented :free aliases)",
	},
	{
		ID:           "xkiro",
		Name:         "xKiro",
		Category:     "aggregator",
		KeyURL:       "https://xkiro.com",
		FreeNote:     "5M free tokens/day on :free models",
		BaseURL:      "https://api.xkiro.com/v1",
		APIKeyEnv:    "XKIRO_API_KEY",
		Discovery:    "free_alias",
		FreeSuffixes: []string{":free"},
		Evidence:     "https://xkiro.com (documented :free models)",
	},
	{
		ID:           "routeway",
		Name:         "Routeway",
		Category:     "aggregator",
		KeyURL:       "https://routeway.ai",
		FreeNote:     "Recurring :free models (rate-limited)",
		BaseURL:      "https://api.routeway.ai/v1",
		APIKeyEnv:    "ROUTEWAY_API_KEY",
		Discovery:    "free_alias",
		FreeSuffixes: []string{":free"},
		ExtraHeaders: map[string]string{
			"User-Agent": "Mozilla/5.0 OpenLLMRouter/1.0",
		},
		Evidence: "https://routeway.ai (documented :free models)",
	},
	{
		ID:           "bazaarlink",
		Name:         "BazaarLink",
		Category:     "aggregator",
		KeyURL:       "https://bazaarlink.ai",
		FreeNote:     "Zero-cost :free, -free & auto:free routes",
		BaseURL:      "https://bazaarlink.ai/api/v1",
		APIKeyEnv:    "BAZAARLINK_API_KEY",
		Discovery:    "free_alias",
		FreeSuffixes: []string{":free", "-free"},
		FreeExact:    []string{"auto:free"},
		Evidence:     "https://bazaarlink.ai (documented :free, -free and auto:free routes)",
	},
	{
		ID:           "tokenharbor",
		Name:         "Token Harbor",
		Category:     "aggregator",
		KeyURL:       "https://tokenharbor.ai",
		FreeNote:     "Zero-charge :free model aliases",
		BaseURL:      "https://tokenharbor.ai/v1",
		APIKeyEnv:    "TOKENHARBOR_API_KEY",
		Discovery:    "free_alias",
		FreeSuffixes: []string{":free"},
		Evidence:     "https://tokenharbor.ai (documented :free aliases)",
	},
	{
		ID:           "mixlayer",
		Name:         "Mixlayer",
		Category:     "aggregator",
		KeyURL:       "https://console.mixlayer.com",
		FreeNote:     "Free -free models only",
		BaseURL:      "https://mixlayer.ai/v1",
		APIKeyEnv:    "MIXLAYER_API_KEY",
		Discovery:    "free_alias",
		FreeSuffixes: []string{"-free"},
		Evidence:     "https://mixlayer.ai (documented -free models)",
	},
	{
		ID:           "nagaai",
		Name:         "NagaAI",
		Category:     "aggregator",
		KeyURL:       "https://naga.ac/dashboard/api-keys",
		FreeNote:     "Free :free models (100 req/day)",
		BaseURL:      "https://api.naga.ac/v1",
		APIKeyEnv:    "NAGAAI_API_KEY",
		Discovery:    "free_alias",
		FreeSuffixes: []string{":free"},
		Evidence:     "https://naga.ac (documented :free models)",
	},
	{
		ID:           "numes",
		Name:         "Numes",
		Category:     "aggregator",
		KeyURL:       "https://numes.ai",
		FreeNote:     "Free :free routes only",
		BaseURL:      "https://api.numes.ai/api/v1",
		APIKeyEnv:    "NUMES_API_KEY",
		Discovery:    "free_alias",
		FreeSuffixes: []string{":free"},
		Evidence:     "https://numes.ai (documented :free models)",
	},
	{
		ID:           "blaze",
		Name:         "Blaze",
		Category:     "aggregator",
		KeyURL:       "https://blazeapi.org",
		FreeNote:     "Permanent free/ prefix models",
		BaseURL:      "https://api.blazeapi.org/paid/v1",
		APIKeyEnv:    "BLAZE_API_KEY",
		Discovery:    "free_alias",
		FreePrefixes: []string{"free/"},
		Evidence:     "https://blazeapi.org (documented free/ prefix models)",
	},
	{
		ID:           "apinex",
		Name:         "APINex",
		Category:     "aggregator",
		KeyURL:       "https://apinex.bond/keys",
		FreeNote:     "Shared daily free/ prefix chat models",
		BaseURL:      "https://api.apinex.bond/v1",
		APIKeyEnv:    "APINEX_API_KEY",
		Discovery:    "free_alias",
		FreePrefixes: []string{"free/"},
		Evidence:     "https://apinex.bond (documented free/ prefix models)",
	},
	{
		ID:           "beatapi",
		Name:         "BeatAPI",
		Category:     "aggregator",
		KeyURL:       "https://beatapi.io",
		FreeNote:     "Temporary free -free models",
		BaseURL:      "https://api.beatapi.io/v1",
		APIKeyEnv:    "BEATAPI_API_KEY",
		Discovery:    "free_alias",
		FreeSuffixes: []string{"-free"},
		Evidence:     "https://beatapi.io (documented -free models)",
	},
	{
		ID:           "waterfall",
		Name:         "Waterfall",
		Category:     "aggregator",
		KeyURL:       "https://getwaterfall.org",
		FreeNote:     "Free -free models & waterfall/free-smart (no card)",
		BaseURL:      "https://api.getwaterfall.org/v1",
		APIKeyEnv:    "WATERFALL_API_KEY",
		Discovery:    "free_alias",
		FreeSuffixes: []string{"-free", ":free"},
		FreeExact:    []string{"waterfall/free-smart"},
		Evidence:     "https://getwaterfall.org (documented -free models and free-smart router)",
	},

	// ── Keyless / Anonymous Free Providers ───────────────────────────────────
	{
		ID:           "kilo",
		Name:         "Kilo AI Gateway",
		Category:     "keyless",
		KeyURL:       "https://app.kilo.ai",
		FreeNote:     "No key needed · free prompts may train",
		BaseURL:      "https://ai-gateway.kilo.ai/api/v1",
		Discovery:    "kilo",
		Keyless:      true,
		FreeSuffixes: []string{":free", "-free"},
		FreeExact:    []string{"kilo-auto/free", "openrouter/free"},
		Evidence:     kiloEvidence,
	},
	{
		ID:                   "ovh",
		Name:                 "OVH AI Endpoints",
		Category:             "keyless",
		KeyURL:               "https://endpoints.ai.cloud.ovh.net",
		FreeNote:             "No key needed · 2 req/min per IP (all chat models free anon)",
		BaseURL:              "https://oai.endpoints.kepler.ai.cloud.ovh.net/v1",
		Discovery:            "free_tier",
		Keyless:              true,
		IgnoreCatalogPricing: true,
		Evidence:             "https://endpoints.ai.cloud.ovh.net (anonymous keyless free tier)",
	},
	{
		ID:                   "aihorde",
		Name:                 "AI Horde",
		Category:             "keyless",
		KeyURL:               "https://aihorde.net/register",
		FreeNote:             "Volunteer network · no key needed (slow)",
		BaseURL:              "https://oai.aihorde.net/v1",
		DefaultAPIKey:        "0000000000",
		Discovery:            "free_tier",
		Keyless:              true,
		IgnoreCatalogPricing: true,
		Evidence:             "https://aihorde.net (volunteer-operated free inference)",
	},
	{
		ID:        "llm7",
		Name:      "LLM7",
		Category:  "keyless",
		KeyURL:    "https://llm7.io",
		FreeNote:  "100 req/hr free (anon or free token)",
		BaseURL:   "https://api.llm7.io/v1",
		APIKeyEnv: "LLM7_API_KEY",
		Discovery: "free_tier",
		Keyless:   true,
		Evidence:  "https://llm7.io (100 req/hr free tier)",
	},

	// ── Community & Recurring Free Gateways ──────────────────────────────────
	{ID: "pollinations", Name: "Pollinations", Category: "community", KeyURL: "https://enter.pollinations.ai", FreeNote: "Recurring free pollen capacity", BaseURL: "https://gen.pollinations.ai/v1", APIKeyEnv: "POLLINATIONS_API_KEY", Discovery: "free_tier", Evidence: "https://pollinations.ai (recurring shared free capacity)"},
	{ID: "agnes", Name: "Agnes AI", Category: "community", KeyURL: "https://platform.agnes-ai.com", FreeNote: "Free key, no card", BaseURL: "https://apihub.agnes-ai.com/v1", APIKeyEnv: "AGNES_API_KEY", Discovery: "free_tier", Evidence: "https://platform.agnes-ai.com"},
	{ID: "navy", Name: "NavyAI", Category: "community", KeyURL: "https://api.navy", FreeNote: "150K tokens/day free, 20 RPM", BaseURL: "https://api.navy/v1", APIKeyEnv: "NAVY_API_KEY", Discovery: "free_tier", ExtraHeaders: map[string]string{"User-Agent": "OpenLLMRouter/1.0"}, Evidence: "https://api.navy (150K tokens/day free)"},
	{ID: "nara", Name: "NaraRouter", Category: "community", KeyURL: "https://router.bynara.id", FreeNote: "Free key (Telegram verify)", BaseURL: "https://router.bynara.id/v1", APIKeyEnv: "NARA_API_KEY", Discovery: "free_tier", Evidence: "https://router.bynara.id"},
	{ID: "sealion", Name: "SEA-LION", Category: "community", KeyURL: "https://sea-lion.ai", FreeNote: "Free key (Google login, no card)", BaseURL: "https://api.sea-lion.ai/v1", APIKeyEnv: "SEALION_API_KEY", Discovery: "free_tier", Evidence: "https://sea-lion.ai"},
	{ID: "radeon", Name: "AMD Radeon Cloud", Category: "community", KeyURL: "https://developer.amd.com.cn/radeon", FreeNote: "Free shared experimental roster", BaseURL: "https://developer.amd.com.cn/radeon/api/v1", APIKeyEnv: "RADEON_API_KEY", Discovery: "free_tier", ForceSingleToolCall: true, Evidence: "https://developer.amd.com.cn/radeon"},
	{ID: "modelscope", Name: "ModelScope CN", Category: "community", KeyURL: "https://modelscope.cn/my/myaccesstoken", FreeNote: "Daily free quota (Aliyun CN)", BaseURL: "https://api-inference.modelscope.cn/v1", APIKeyEnv: "MODELSCOPE_API_KEY", Discovery: "free_tier", Evidence: "https://modelscope.cn (daily free quota)"},
	{ID: "modelscopeintl", Name: "ModelScope International", Category: "community", KeyURL: "https://modelscope.ai/my/myaccesstoken", FreeNote: "Daily free Magicubes (Alibaba ID)", BaseURL: "https://api-inference.modelscope.ai/v1", APIKeyEnv: "MODELSCOPE_INTL_API_KEY", Discovery: "free_tier", Evidence: "https://modelscope.ai (daily free Magicubes)"},
	{ID: "volcengine", Name: "Volcengine Ark", Category: "community", KeyURL: "https://console.volcengine.com/ark", FreeNote: "2M tokens/day/model (CN verify)", BaseURL: "https://ark.cn-beijing.volces.com/api/v3", APIKeyEnv: "VOLCENGINE_API_KEY", Discovery: "free_tier", Evidence: "https://www.volcengine.com/product/ark"},
	{ID: "longcat", Name: "LongCat", Category: "community", KeyURL: "https://longcat.chat/platform", FreeNote: "Daily free quota (email signup)", BaseURL: "https://api.longcat.chat/openai/v1", APIKeyEnv: "LONGCAT_API_KEY", Discovery: "free_tier", Evidence: "https://longcat.chat (daily free quota)"},
	{ID: "xfyun", Name: "iFlytek Spark", Category: "community", KeyURL: "https://console.xfyun.cn", FreeNote: "Free Spark Lite (CN verify)", BaseURL: "https://spark-api-open.xf-yun.com/v1", APIKeyEnv: "XFYUN_API_KEY", Discovery: "free_tier", Evidence: "https://xinghuo.xfyun.cn (Spark Lite free)"},
	{ID: "cheapllm", Name: "cheapllm.shop", Category: "community", KeyURL: "https://cheapllm.shop/signup", FreeNote: "Free key (no card required)", BaseURL: "https://cheapllm.shop/v1", APIKeyEnv: "CHEAPLLM_API_KEY", Discovery: "free_tier", Evidence: "https://cheapllm.shop/docs"},
	{ID: "tokenreply", Name: "TokenReply", Category: "community", KeyURL: "https://www.tokenreply.com/console/token", FreeNote: "Free models in relay", BaseURL: "https://api.tokenreply.com/v1", APIKeyEnv: "TOKENREPLY_API_KEY", Discovery: "free_tier", Evidence: "https://tokenreply.com"},
	{ID: "powertokens", Name: "PowerTokens", Category: "community", KeyURL: "https://www.powertokens.ai", FreeNote: "Free glm-4.7-flash ($0)", BaseURL: "https://api.powertokens.ai/v1", APIKeyEnv: "POWERTOKENS_API_KEY", Discovery: "free_tier", Evidence: "https://powertokens.ai"},
	{ID: "anyapi", Name: "AnyAPI", Category: "community", KeyURL: "https://anyapi.ai", FreeNote: "100K tokens/day free, no card", BaseURL: "https://api.anyapi.ai/v1", APIKeyEnv: "ANYAPI_API_KEY", Discovery: "free_tier", Evidence: "https://anyapi.ai/pricing (100K tokens/day free)"},
	{ID: "bai", Name: "B.AI", Category: "community", KeyURL: "https://api.b.ai", FreeNote: "Promotional 0-credit models", BaseURL: "https://api.b.ai/v1", APIKeyEnv: "BAI_API_KEY", Discovery: "free_tier", Evidence: "https://api.b.ai"},
	{ID: "freeinference", Name: "FreeInference", Category: "community", KeyURL: "https://freeinference.org", FreeNote: "Free inference API", BaseURL: "https://freeinference.org/v1", APIKeyEnv: "FREEINFERENCE_API_KEY", Discovery: "free_tier", IgnoreCatalogPricing: true, Evidence: "https://freeinference.org"},
	{ID: "freemodel", Name: "FreeModel", Category: "community", KeyURL: "https://freemodel.in", FreeNote: "Free coding/chat models", BaseURL: "https://freemodel.in/v1", APIKeyEnv: "FREEMODEL_API_KEY", Discovery: "free_tier", IgnoreCatalogPricing: true, Evidence: "https://freemodel.in"},
	{ID: "electronhub", Name: "ElectronHub", Category: "community", KeyURL: "https://electronhub.ai", FreeNote: "40+ :free models (shared free wallet)", BaseURL: "https://api.electronhub.ai/v1", APIKeyEnv: "ELECTRONHUB_API_KEY", Discovery: "free_alias", FreeSuffixes: []string{":free"}, Evidence: "https://electronhub.ai"},
	{ID: "router9", Name: "Router9", Category: "community", KeyURL: "https://router9.com", FreeNote: "Shared monthly free credits", BaseURL: "https://api.router9.com/v1", APIKeyEnv: "ROUTER9_API_KEY", Discovery: "free_tier", Evidence: "https://router9.com"},
	{ID: "septor", Name: "Septor Labs", Category: "community", KeyURL: "https://septorlabs.com", FreeNote: "Daily zero-price models", BaseURL: "https://api.septorlabs.com/v1", APIKeyEnv: "SEPTOR_API_KEY", Discovery: "free_tier", Evidence: "https://septorlabs.com"},
	{ID: "clod", Name: "CLOD", Category: "community", KeyURL: "https://clod.io", FreeNote: "Free tier models", BaseURL: "https://api.clod.io/v1", APIKeyEnv: "CLOD_API_KEY", Discovery: "free_tier", Evidence: "https://clod.io"},
	{ID: "gonkabroker", Name: "GonkaBroker", Category: "community", KeyURL: "https://gonkabroker.com", FreeNote: "1M shared tokens/month free", BaseURL: "https://proxy.gonkabroker.com/v1", APIKeyEnv: "GONKABROKER_API_KEY", Discovery: "free_tier", Evidence: "https://gonkabroker.com"},
	{ID: "lucidity", Name: "Lucidity", Category: "community", KeyURL: "https://lucidity.sh", FreeNote: "Free OpenAI-compatible gateway", BaseURL: "https://composite.lucidity.sh/v1", APIKeyEnv: "LUCIDITY_API_KEY", Discovery: "free_tier", Evidence: "https://lucidity.sh"},
	{ID: "airforce", Name: "Airforce API", Category: "community", KeyURL: "https://api.airforce", FreeNote: "Free tier models (tier=free only; paid_only filtered out)", BaseURL: "https://api.airforce/v1", APIKeyEnv: "AIRFORCE_API_KEY", Discovery: "free_alias", Evidence: "https://api.airforce"},
	{ID: "dreamprompting", Name: "DreamPrompting", Category: "community", KeyURL: "https://dreamprompting.com", FreeNote: "Free gateway tier", BaseURL: "https://dreamprompting.com/api/v1", APIKeyEnv: "DREAMPROMPTING_API_KEY", Discovery: "free_tier", Evidence: "https://dreamprompting.com"},
	{ID: "meganova", Name: "MegaNova", Category: "community", KeyURL: "https://meganova.ai", FreeNote: "Daily free credits", BaseURL: "https://api.meganova.ai/v1", APIKeyEnv: "MEGANOVA_API_KEY", Discovery: "free_tier", Evidence: "https://api.meganova.ai"},
	{ID: "voidai", Name: "VoidAI", Category: "community", KeyURL: "https://voidai.app/dashboard/settings", FreeNote: "Daily free credits (Discord verify)", BaseURL: "https://api.voidai.app/v1", APIKeyEnv: "VOIDAI_API_KEY", Discovery: "free_tier", Evidence: "https://api.voidai.app"},
	{ID: "munito", Name: "Munito AI", Category: "community", KeyURL: "https://munito.ai", FreeNote: "Daily free inference", BaseURL: "https://api.munito.ai/inference/v1", APIKeyEnv: "MUNITO_API_KEY", Discovery: "free_tier", Evidence: "https://api.munito.ai"},
	{ID: "kado", Name: "Kado", Category: "community", KeyURL: "https://kado.so", FreeNote: "Daily free gateway", BaseURL: "https://api.kado.so/v1", APIKeyEnv: "KADO_API_KEY", Discovery: "free_tier", Evidence: "https://api.kado.so"},
	{ID: "silvr", Name: "Silvr AI", Category: "community", KeyURL: "https://dashboard.silvrai.net", FreeNote: "$3.50 shared daily free allowance", BaseURL: "https://api.silvrai.net/v1", APIKeyEnv: "SILVR_API_KEY", Discovery: "free_tier", Evidence: "https://silvrai.net/free"},
	{ID: "simplellm", Name: "SimpleLLM", Category: "community", KeyURL: "https://app.simplellm.eu", FreeNote: "Hourly & daily free quota", BaseURL: "https://api.simplellm.eu/v1", APIKeyEnv: "SIMPLELLM_API_KEY", Discovery: "free_tier", Evidence: "https://simplellm.eu"},
	{ID: "llmtr", Name: "LLMTR", Category: "community", KeyURL: "https://llmtr.com", FreeNote: "Daily free-model quotas", BaseURL: "https://llmtr.com/v1", APIKeyEnv: "LLMTR_API_KEY", Discovery: "free_tier", Evidence: "https://llmtr.com"},
	{ID: "gizmo", Name: "Gizmo", Category: "community", KeyURL: "https://gizmoplatforms.com/developers", FreeNote: "Monthly free-model requests", BaseURL: "https://api.gizmoplatforms.com/api/v1", APIKeyEnv: "GIZMO_API_KEY", Discovery: "free_tier", Evidence: "https://gizmoplatforms.com"},
	{ID: "inferbase", Name: "Inferbase", Category: "community", KeyURL: "https://inferbase.ai", FreeNote: "Monthly & daily free allowance", BaseURL: "https://api.inferbase.ai/v1", APIKeyEnv: "INFERBASE_API_KEY", Discovery: "free_tier", Evidence: "https://inferbase.ai"},
	{ID: "kenari", Name: "Kenari", Category: "community", KeyURL: "https://kenari.id", FreeNote: "Shared daily free chat", BaseURL: "https://kenari.id/v1", APIKeyEnv: "KENARI_API_KEY", Discovery: "free_tier", Evidence: "https://kenari.id"},
	{ID: "kiosapi", Name: "KiosAPI", Category: "community", KeyURL: "https://kiosapi.id/dashboard/keys", FreeNote: "Shared daily free chat", BaseURL: "https://api.kiosapi.id/v1", APIKeyEnv: "KIOSAPI_API_KEY", Discovery: "free_tier", Evidence: "https://kiosapi.id"},
	{ID: "typhoon", Name: "Typhoon", Category: "community", KeyURL: "https://playground.opentyphoon.ai", FreeNote: "Free research API", BaseURL: "https://api.opentyphoon.ai/v1", APIKeyEnv: "TYPHOON_API_KEY", Discovery: "free_tier", Evidence: "https://opentyphoon.ai"},
	{ID: "plugsky", Name: "Plugsky", Category: "community", KeyURL: "https://plugsky.com/dashboard", FreeNote: "Free chat aliases", BaseURL: "https://plugsky.com/v1", APIKeyEnv: "PLUGSKY_API_KEY", Discovery: "free_tier", Evidence: "https://plugsky.com"},
	{ID: "nabh", Name: "Nabh Cloud", Category: "community", KeyURL: "https://app.nabh.cloud", FreeNote: "50 shared monthly credits", BaseURL: "https://api.nabh.cloud/v1", APIKeyEnv: "NABH_API_KEY", Discovery: "free_tier", Evidence: "https://nabh.cloud"},
	{ID: "zro", Name: "Zro / MoonMath", Category: "community", KeyURL: "https://zro.moonmath.ai/api-keys", FreeNote: "Shared daily free usage", BaseURL: "https://zro.moonmath.ai/v1", APIKeyEnv: "ZRO_API_KEY", Discovery: "free_tier", Evidence: "https://zro.moonmath.ai"},
	{ID: "novai", Name: "NovAI", Category: "community", KeyURL: "https://aiapi-pro.com", FreeNote: "Daily free chat quota", BaseURL: "https://aiapi-pro.com/v1", APIKeyEnv: "NOVAI_API_KEY", Discovery: "free_tier", Evidence: "https://aiapi-pro.com"},
	{ID: "llmkiwi", Name: "LLM.kiwi", Category: "community", KeyURL: "https://llm.kiwi/dashboard", FreeNote: "Free auto router, 20 RPM, no card", BaseURL: "https://api.llm.kiwi/v1", APIKeyEnv: "LLMKIWI_API_KEY", Discovery: "free_tier", Evidence: "https://llm.kiwi"},
	{ID: "meldport", Name: "Meldport", Category: "community", KeyURL: "https://console.meldport.com", FreeNote: "Monthly free tokens", BaseURL: "https://api.meldport.com/v1", APIKeyEnv: "MELDPORT_API_KEY", Discovery: "free_tier", Evidence: "https://meldport.com"},
	{ID: "blockrun", Name: "BlockRun", Category: "community", KeyURL: "https://user.blockrun.ai/dashboard/keys", FreeNote: "Zero-priced models", BaseURL: "https://api.blockrun.ai/v1", APIKeyEnv: "BLOCKRUN_API_KEY", Discovery: "free_tier", Evidence: "https://blockrun.ai"},
	{ID: "nutrient", Name: "Nutrient AI", Category: "community", KeyURL: "https://dashboard.nutrient.io", FreeNote: "Free plan (overages off)", BaseURL: "https://api.nutrient.io/ai/v1", APIKeyEnv: "NUTRIENT_API_KEY", Discovery: "free_tier", Evidence: "https://nutrient.io"},
	{ID: "requesty", Name: "Requesty", Category: "community", KeyURL: "https://www.requesty.ai", FreeNote: "Free key, no card", BaseURL: "https://router.requesty.ai/v1", APIKeyEnv: "REQUESTY_API_KEY", Discovery: "free_tier", Evidence: "https://requesty.ai"},
	{ID: "60db", Name: "60db", Category: "community", KeyURL: "https://60db.ai", FreeNote: "Shared monthly free chat credits", BaseURL: "https://api.60db.ai/v1", APIKeyEnv: "SIXTYDB_API_KEY", Discovery: "free_tier", Evidence: "https://api.60db.ai"},
	{ID: "freeai", Name: "FreeAI", Category: "community", KeyURL: "https://free.ai", FreeNote: "Free chat API", BaseURL: "https://api.free.ai", APIKeyEnv: "FREEAI_API_KEY", Discovery: "free_tier", Evidence: "https://free.ai"},
	{ID: "jamai", Name: "JamAI Base", Category: "community", KeyURL: "https://cloud.jamaibase.com", FreeNote: "Monthly free ELLM allowance", BaseURL: "https://api.jamaibase.com/api/v1", APIKeyEnv: "JAMAI_API_KEY", Discovery: "free_tier", Evidence: "https://jamaibase.com"},
	{ID: "puter", Name: "Puter", Category: "community", KeyURL: "https://puter.com", FreeNote: "Free Puter account monthly AI credits (90+ models)", BaseURL: "https://api.puter.com/puterai/openai/v1", ModelsPath: "/puterai/chat/models/details", APIKeyEnv: "PUTER_API_KEY", Discovery: "free_tier", IgnoreCatalogPricing: true, Evidence: "https://puter.com (free Puter user-pays account credits)"},
	{ID: "moondream", Name: "Moondream", Category: "community", KeyURL: "https://console.moondream.ai", FreeNote: "5,000 free vision-chat requests/day (no card)", BaseURL: "https://api.moondream.ai/v1", APIKeyEnv: "MOONDREAM_API_KEY", Discovery: "free_tier", IgnoreCatalogPricing: true, Evidence: "https://console.moondream.ai (5,000 free requests/day)"},
}

var builtinIndex = func() map[string]BuiltinProvider {
	m := make(map[string]BuiltinProvider, len(builtinList))
	for _, p := range builtinList {
		m[p.ID] = p
	}
	return m
}()

// Builtins returns a copy of all strictly-free built-in provider definitions.
func Builtins() []BuiltinProvider {
	out := make([]BuiltinProvider, len(builtinList))
	for i, p := range builtinList {
		out[i] = cloneBuiltin(p)
	}
	return out
}

// LookupBuiltin returns a built-in provider definition by ID, if known.
func LookupBuiltin(id string) (BuiltinProvider, bool) {
	p, ok := builtinIndex[id]
	if !ok {
		return BuiltinProvider{}, false
	}
	return cloneBuiltin(p), true
}

func cloneBuiltin(p BuiltinProvider) BuiltinProvider {
	if p.ExtraHeaders != nil {
		p.ExtraHeaders = maps.Clone(p.ExtraHeaders)
	}
	if p.FreeSuffixes != nil {
		p.FreeSuffixes = slices.Clone(p.FreeSuffixes)
	}
	if p.FreePrefixes != nil {
		p.FreePrefixes = slices.Clone(p.FreePrefixes)
	}
	if p.FreeExact != nil {
		p.FreeExact = slices.Clone(p.FreeExact)
	}
	return p
}

// ApplyBuiltinDefaults fills unset fields on ProviderConfig from the built-in
// registry when p.ID matches a known provider (especially when discovery == "auto").
func ApplyBuiltinDefaults(p core.ProviderConfig) core.ProviderConfig {
	b, ok := builtinIndex[p.ID]
	if !ok {
		return p
	}
	if p.Discovery == "auto" {
		p.TranslateResponses = true
		if !p.AllowHTTP {
			p.NormalizeModels = true
		}
	}
	if p.BaseURL == "" {
		p.BaseURL = b.BaseURL
	}
	if p.APIKeyEnv == "" && !b.Keyless && !p.AllowHTTP {
		p.APIKeyEnv = b.APIKeyEnv
	}
	if p.DefaultAPIKey == "" && b.DefaultAPIKey != "" {
		p.DefaultAPIKey = b.DefaultAPIKey
	}
	if p.Discovery == "" || p.Discovery == "auto" {
		p.Discovery = b.Discovery
	}
	if p.ModelsPath == "" && b.ModelsPath != "" {
		p.ModelsPath = b.ModelsPath
	}
	if !p.ForceSingleToolCall && b.ForceSingleToolCall {
		p.ForceSingleToolCall = true
	}
	if !p.IgnoreCatalogPricing && b.IgnoreCatalogPricing {
		p.IgnoreCatalogPricing = true
	}
	if len(b.ExtraHeaders) > 0 && !p.AllowHTTP {
		merged := maps.Clone(b.ExtraHeaders)
		for k, v := range p.ExtraHeaders {
			merged[k] = v
		}
		p.ExtraHeaders = merged
	}
	if len(p.FreeSuffixes) == 0 && len(b.FreeSuffixes) > 0 {
		p.FreeSuffixes = slices.Clone(b.FreeSuffixes)
	}
	if len(p.FreePrefixes) == 0 && len(b.FreePrefixes) > 0 {
		p.FreePrefixes = slices.Clone(b.FreePrefixes)
	}
	if len(p.FreeExact) == 0 && len(b.FreeExact) > 0 {
		p.FreeExact = slices.Clone(b.FreeExact)
	}
	return p
}

// ExpandBuiltinProviders merges all built-in strictly-free providers when
// cfg.UseBuiltinFreeProviders is true. Explicit entries in cfg.Providers win.
func ExpandBuiltinProviders(cfg core.Config) core.Config {
	if !cfg.UseBuiltinFreeProviders {
		return cfg
	}
	overrides := make(map[string]core.ProviderConfig, len(cfg.Providers))
	var extras []core.ProviderConfig
	for _, p := range cfg.Providers {
		if _, ok := builtinIndex[p.ID]; ok {
			overrides[p.ID] = p
		} else {
			extras = append(extras, p)
		}
	}
	out := make([]core.ProviderConfig, 0, len(builtinList)+len(extras))
	for _, b := range builtinList {
		if ov, ok := overrides[b.ID]; ok {
			if ov.BaseURL == "" && b.BaseURL == "" {
				continue
			}
			out = append(out, ApplyBuiltinDefaults(ov))
			continue
		}
		// Cloudflare needs an account-specific URL before it can be activated.
		if b.BaseURL == "" {
			continue
		}
		p := core.ProviderConfig{
			ID:                 b.ID,
			Discovery:          "auto",
			AutoEnableWithKey:  !b.Keyless,
			Enabled:            false,
			TranslateResponses: true,
			NormalizeModels:    true,
		}
		if b.ID == "orcarouter" {
			p.UnknownContextLimit = 4096
		}
		out = append(out, ApplyBuiltinDefaults(p))
	}
	out = append(out, extras...)
	cfg.Providers = out
	return cfg
}
