package catalog

import (
	"maps"
	"slices"

	"openllmrouter/internal/core"
)

// BuiltinProvider defines default connection and free-tier discovery metadata
// for a supported LLM/chat provider.
type BuiltinProvider struct {
	ID                  string            `json:"id"`
	Name                string            `json:"name"`
	BaseURL             string            `json:"base_url"`
	APIKeyEnv           string            `json:"api_key_env,omitempty"`
	DefaultAPIKey       string            `json:"default_api_key,omitempty"`
	Discovery           string            `json:"discovery"` // openrouter, kilo, orcarouter, free_alias, free_tier, google
	ModelsPath          string            `json:"models_path,omitempty"`
	Keyless             bool              `json:"keyless,omitempty"`
	ForceSingleToolCall bool              `json:"force_single_tool_call,omitempty"`
	ExtraHeaders        map[string]string `json:"extra_headers,omitempty"`
	FreeSuffixes        []string          `json:"free_suffixes,omitempty"`
	FreePrefixes        []string          `json:"free_prefixes,omitempty"`
	FreeExact           []string          `json:"free_exact,omitempty"`
	Evidence            string            `json:"evidence"`
}

// BuiltinProviders returns all built-in free/free-tier chat LLM providers.
var builtinList = []BuiltinProvider{
	// ── Pricing-aware & free-alias aggregators ───────────────────────────────
	{
		ID:           "openrouter",
		Name:         "OpenRouter",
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
		ID:           "kilo",
		Name:         "Kilo AI Gateway",
		BaseURL:      "https://ai-gateway.kilo.ai/api/v1",
		Discovery:    "kilo",
		Keyless:      true,
		FreeSuffixes: []string{":free", "-free"},
		FreeExact:    []string{"kilo-auto/free", "openrouter/free"},
		Evidence:     kiloEvidence,
	},
	{
		ID:           "orcarouter",
		Name:         "OrcaRouter",
		BaseURL:      "https://api.orcarouter.ai/v1",
		APIKeyEnv:    "ORCAROUTER_API_KEY",
		Discovery:    "orcarouter",
		FreeSuffixes: []string{"-free"},
		FreeExact:    []string{"orcarouter/free"},
		Evidence:     orcaEvidence,
	},
	{
		ID:           "unorouter",
		Name:         "UnoRouter",
		BaseURL:      "https://api.unorouter.com/v1",
		APIKeyEnv:    "UNOROUTER_API_KEY",
		Discovery:    "free_alias",
		FreeSuffixes: []string{":free"},
		Evidence:     "https://unorouter.com (documented :free aliases)",
	},
	{
		ID:           "xkiro",
		Name:         "xKiro",
		BaseURL:      "https://api.xkiro.com/v1",
		APIKeyEnv:    "XKIRO_API_KEY",
		Discovery:    "free_alias",
		FreeSuffixes: []string{":free"},
		Evidence:     "https://xkiro.com (documented :free models)",
	},
	{
		ID:           "routeway",
		Name:         "Routeway",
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
		BaseURL:      "https://bazaarlink.ai/api/v1",
		APIKeyEnv:    "BAZAARLINK_API_KEY",
		Discovery:    "free_alias",
		FreeSuffixes: []string{":free"},
		FreeExact:    []string{"auto:free"},
		Evidence:     "https://bazaarlink.ai (documented :free and auto:free routes)",
	},
	{
		ID:           "tokenharbor",
		Name:         "Token Harbor",
		BaseURL:      "https://tokenharbor.ai/v1",
		APIKeyEnv:    "TOKENHARBOR_API_KEY",
		Discovery:    "free_alias",
		FreeSuffixes: []string{":free"},
		Evidence:     "https://tokenharbor.ai (documented :free aliases)",
	},
	{
		ID:           "mixlayer",
		Name:         "Mixlayer",
		BaseURL:      "https://mixlayer.ai/v1",
		APIKeyEnv:    "MIXLAYER_API_KEY",
		Discovery:    "free_alias",
		FreeSuffixes: []string{"-free"},
		Evidence:     "https://mixlayer.ai (documented -free models)",
	},
	{
		ID:           "nagaai",
		Name:         "NagaAI",
		BaseURL:      "https://api.naga.ac/v1",
		APIKeyEnv:    "NAGAAI_API_KEY",
		Discovery:    "free_alias",
		FreeSuffixes: []string{":free"},
		Evidence:     "https://naga.ac (documented :free models)",
	},
	{
		ID:           "numes",
		Name:         "Numes",
		BaseURL:      "https://api.numes.ai/api/v1",
		APIKeyEnv:    "NUMES_API_KEY",
		Discovery:    "free_alias",
		FreeSuffixes: []string{":free"},
		Evidence:     "https://numes.ai (documented :free models)",
	},
	{
		ID:           "blaze",
		Name:         "Blaze",
		BaseURL:      "https://api.blazeapi.org/paid/v1",
		APIKeyEnv:    "BLAZE_API_KEY",
		Discovery:    "free_alias",
		FreePrefixes: []string{"free/"},
		Evidence:     "https://blazeapi.org (documented free/ prefix models)",
	},
	{
		ID:           "apinex",
		Name:         "APINex",
		BaseURL:      "https://api.apinex.bond/v1",
		APIKeyEnv:    "APINEX_API_KEY",
		Discovery:    "free_alias",
		FreePrefixes: []string{"free/"},
		Evidence:     "https://apinex.bond (documented free/ prefix models)",
	},
	{
		ID:           "beatapi",
		Name:         "BeatAPI",
		BaseURL:      "https://api.beatapi.io/v1",
		APIKeyEnv:    "BEATAPI_API_KEY",
		Discovery:    "free_alias",
		FreeSuffixes: []string{"-free"},
		Evidence:     "https://beatapi.io (documented -free models)",
	},

	// ── Major free-tier & developer APIs ─────────────────────────────────────
	{
		ID:        "mistral",
		Name:      "Mistral AI",
		BaseURL:   "https://api.mistral.ai/v1",
		APIKeyEnv: "MISTRAL_API_KEY",
		Discovery: "free_tier",
		Evidence:  "https://console.mistral.ai (La Plateforme free experiment tier)",
	},
	{
		ID:        "groq",
		Name:      "Groq",
		BaseURL:   "https://api.groq.com/openai/v1",
		APIKeyEnv: "GROQ_API_KEY",
		Discovery: "free_tier",
		Evidence:  "https://console.groq.com (developer free tier)",
	},
	{
		ID:        "cerebras",
		Name:      "Cerebras",
		BaseURL:   "https://api.cerebras.ai/v1",
		APIKeyEnv: "CEREBRAS_API_KEY",
		Discovery: "free_tier",
		Evidence:  "https://cloud.cerebras.ai (developer free tier)",
	},
	{
		ID:                  "nvidia",
		Name:                "NVIDIA NIM",
		BaseURL:             "https://integrate.api.nvidia.com/v1",
		APIKeyEnv:           "NVIDIA_API_KEY",
		Discovery:           "free_tier",
		ForceSingleToolCall: true,
		Evidence:            "https://build.nvidia.com (free developer prototyping API)",
	},
	{
		ID:        "google",
		Name:      "Google AI Studio",
		BaseURL:   "https://generativelanguage.googleapis.com/v1beta/openai",
		APIKeyEnv: "GOOGLE_API_KEY",
		Discovery: "google",
		Evidence:  "https://ai.google.dev (Gemini Flash / Flash-Lite / Gemma free tier)",
	},
	{
		ID:        "cohere",
		Name:      "Cohere",
		BaseURL:   "https://api.cohere.ai/compatibility/v1",
		APIKeyEnv: "COHERE_API_KEY",
		Discovery: "free_tier",
		Evidence:  "https://cohere.com (trial/developer free tier)",
	},
	{
		ID:        "cloudflare",
		Name:      "Cloudflare Workers AI",
		BaseURL:   "", // user supplies account-specific URL
		APIKeyEnv: "CLOUDFLARE_API_KEY",
		Discovery: "free_tier",
		Evidence:  "https://developers.cloudflare.com/workers-ai (daily free neurons)",
	},
	{
		ID:        "zhipu",
		Name:      "Zhipu (BigModel CN)",
		BaseURL:   "https://open.bigmodel.cn/api/paas/v4",
		APIKeyEnv: "ZHIPU_API_KEY",
		Discovery: "free_tier",
		Evidence:  "https://open.bigmodel.cn (GLM free flash tier)",
	},
	{
		ID:        "zhipu_global",
		Name:      "Z.ai (Zhipu Global)",
		BaseURL:   "https://api.z.ai/api/paas/v4",
		APIKeyEnv: "ZHIPU_GLOBAL_API_KEY",
		Discovery: "free_tier",
		Evidence:  "https://api.z.ai (GLM free flash tier)",
	},
	{
		ID:        "huggingface",
		Name:      "HuggingFace Router",
		BaseURL:   "https://router.huggingface.co/v1",
		APIKeyEnv: "HUGGINGFACE_API_KEY",
		Discovery: "free_tier",
		Evidence:  "https://router.huggingface.co (monthly free router credits)",
	},
	{
		ID:        "ollama",
		Name:      "Ollama Cloud",
		BaseURL:   "https://ollama.com/v1",
		APIKeyEnv: "OLLAMA_API_KEY",
		Discovery: "free_tier",
		Evidence:  "https://ollama.com (free cloud session quota)",
	},
	{
		ID:        "ovh",
		Name:      "OVH AI Endpoints",
		BaseURL:   "https://oai.endpoints.kepler.ai.cloud.ovh.net/v1",
		Discovery: "free_tier",
		Keyless:   true,
		Evidence:  "https://endpoints.ai.cloud.ovh.net (anonymous keyless free tier)",
	},
	{
		ID:            "aihorde",
		Name:          "AI Horde",
		BaseURL:       "https://oai.aihorde.net/v1",
		DefaultAPIKey: "0000000000",
		Discovery:     "free_tier",
		Keyless:       true,
		Evidence:      "https://aihorde.net (volunteer-operated free inference)",
	},
	{
		ID:        "llm7",
		Name:      "LLM7",
		BaseURL:   "https://api.llm7.io/v1",
		APIKeyEnv: "LLM7_API_KEY",
		Discovery: "free_tier",
		Evidence:  "https://llm7.io (100 req/hr free tier)",
	},
	{
		ID:        "pollinations",
		Name:      "Pollinations",
		BaseURL:   "https://gen.pollinations.ai/v1",
		APIKeyEnv: "POLLINATIONS_API_KEY",
		Discovery: "free_tier",
		Evidence:  "https://pollinations.ai (recurring shared free capacity)",
	},

	// ── Additional OpenAI-compatible free/freemium gateways ──────────────────
	{ID: "agnes", Name: "Agnes AI", BaseURL: "https://apihub.agnes-ai.com/v1", APIKeyEnv: "AGNES_API_KEY", Discovery: "free_tier", Evidence: "https://platform.agnes-ai.com"},
	{ID: "navy", Name: "NavyAI", BaseURL: "https://api.navy/v1", APIKeyEnv: "NAVY_API_KEY", Discovery: "free_tier", ExtraHeaders: map[string]string{"User-Agent": "OpenLLMRouter/1.0"}, Evidence: "https://api.navy (150K tokens/day free)"},
	{ID: "nara", Name: "NaraRouter", BaseURL: "https://router.bynara.id/v1", APIKeyEnv: "NARA_API_KEY", Discovery: "free_tier", Evidence: "https://router.bynara.id"},
	{ID: "sealion", Name: "SEA-LION", BaseURL: "https://api.sea-lion.ai/v1", APIKeyEnv: "SEALION_API_KEY", Discovery: "free_tier", Evidence: "https://sea-lion.ai"},
	{ID: "radeon", Name: "AMD Radeon Cloud", BaseURL: "https://developer.amd.com.cn/radeon/api/v1", APIKeyEnv: "RADEON_API_KEY", Discovery: "free_tier", ForceSingleToolCall: true, Evidence: "https://developer.amd.com.cn/radeon"},
	{ID: "modelscope", Name: "ModelScope CN", BaseURL: "https://api-inference.modelscope.cn/v1", APIKeyEnv: "MODELSCOPE_API_KEY", Discovery: "free_tier", Evidence: "https://modelscope.cn (daily free quota)"},
	{ID: "modelscope_intl", Name: "ModelScope International", BaseURL: "https://api-inference.modelscope.ai/v1", APIKeyEnv: "MODELSCOPE_INTL_API_KEY", Discovery: "free_tier", Evidence: "https://modelscope.ai (daily free Magicubes)"},
	{ID: "volcengine", Name: "Volcengine Ark", BaseURL: "https://ark.cn-beijing.volces.com/api/v3", APIKeyEnv: "VOLCENGINE_API_KEY", Discovery: "free_tier", Evidence: "https://www.volcengine.com/product/ark"},
	{ID: "longcat", Name: "LongCat", BaseURL: "https://api.longcat.chat/openai/v1", APIKeyEnv: "LONGCAT_API_KEY", Discovery: "free_tier", Evidence: "https://longcat.chat (daily free quota)"},
	{ID: "xfyun", Name: "iFlytek Spark", BaseURL: "https://spark-api-open.xf-yun.com/v1", APIKeyEnv: "XFYUN_API_KEY", Discovery: "free_tier", Evidence: "https://xinghuo.xfyun.cn (Spark Lite free)"},
	{ID: "cheapllm", Name: "cheapllm.shop", BaseURL: "https://cheapllm.shop/v1", APIKeyEnv: "CHEAPLLM_API_KEY", Discovery: "free_tier", Evidence: "https://cheapllm.shop/docs"},
	{ID: "tokenreply", Name: "TokenReply", BaseURL: "https://api.tokenreply.com/v1", APIKeyEnv: "TOKENREPLY_API_KEY", Discovery: "free_tier", Evidence: "https://tokenreply.com"},
	{ID: "powertokens", Name: "PowerTokens", BaseURL: "https://api.powertokens.ai/v1", APIKeyEnv: "POWERTOKENS_API_KEY", Discovery: "free_tier", Evidence: "https://powertokens.ai"},
	{ID: "anyapi", Name: "AnyAPI", BaseURL: "https://api.anyapi.ai/v1", APIKeyEnv: "ANYAPI_API_KEY", Discovery: "free_tier", Evidence: "https://anyapi.ai/pricing (100K tokens/day free)"},
	{ID: "bai", Name: "B.AI", BaseURL: "https://api.b.ai/v1", APIKeyEnv: "BAI_API_KEY", Discovery: "free_tier", Evidence: "https://api.b.ai"},
	{ID: "freeinference", Name: "FreeInference", BaseURL: "https://freeinference.org/v1", APIKeyEnv: "FREEINFERENCE_API_KEY", Discovery: "free_tier", Evidence: "https://freeinference.org"},
	{ID: "freemodel", Name: "FreeModel", BaseURL: "https://freemodel.in/v1", APIKeyEnv: "FREEMODEL_API_KEY", Discovery: "free_tier", Evidence: "https://freemodel.in"},
	{ID: "electronhub", Name: "ElectronHub", BaseURL: "https://api.electronhub.ai/v1", APIKeyEnv: "ELECTRONHUB_API_KEY", Discovery: "free_tier", Evidence: "https://electronhub.ai"},
	{ID: "experiential", Name: "Experiential Labs", BaseURL: "https://api.experientiallabs.ai/v1", APIKeyEnv: "EXPERIENTIAL_API_KEY", Discovery: "free_tier", Evidence: "https://experientiallabs.ai"},
	{ID: "router9", Name: "Router9", BaseURL: "https://api.router9.com/v1", APIKeyEnv: "ROUTER9_API_KEY", Discovery: "free_tier", Evidence: "https://router9.com"},
	{ID: "septor", Name: "Septor Labs", BaseURL: "https://api.septorlabs.com/v1", APIKeyEnv: "SEPTOR_API_KEY", Discovery: "free_tier", Evidence: "https://septorlabs.com"},
	{ID: "clod", Name: "CLOD", BaseURL: "https://api.clod.io/v1", APIKeyEnv: "CLOD_API_KEY", Discovery: "free_tier", Evidence: "https://clod.io"},
	{ID: "gonkabroker", Name: "GonkaBroker", BaseURL: "https://proxy.gonkabroker.com/v1", APIKeyEnv: "GONKABROKER_API_KEY", Discovery: "free_tier", Evidence: "https://gonkabroker.com"},
	{ID: "lucidity", Name: "Lucidity", BaseURL: "https://composite.lucidity.sh/v1", APIKeyEnv: "LUCIDITY_API_KEY", Discovery: "free_tier", Evidence: "https://lucidity.sh"},
	{ID: "airforce", Name: "Airforce API", BaseURL: "https://api.airforce/v1", APIKeyEnv: "AIRFORCE_API_KEY", Discovery: "free_tier", Evidence: "https://api.airforce"},
	{ID: "dreamprompting", Name: "DreamPrompting", BaseURL: "https://dreamprompting.com/api/v1", APIKeyEnv: "DREAMPROMPTING_API_KEY", Discovery: "free_tier", Evidence: "https://dreamprompting.com"},
	{ID: "waterfall", Name: "Waterfall", BaseURL: "https://api.getwaterfall.org/v1", APIKeyEnv: "WATERFALL_API_KEY", Discovery: "free_tier", Evidence: "https://getwaterfall.org"},
	{ID: "meganova", Name: "MegaNova", BaseURL: "https://api.meganova.ai/v1", APIKeyEnv: "MEGANOVA_API_KEY", Discovery: "free_tier", Evidence: "https://api.meganova.ai"},
	{ID: "voidai", Name: "VoidAI", BaseURL: "https://api.voidai.app/v1", APIKeyEnv: "VOIDAI_API_KEY", Discovery: "free_tier", Evidence: "https://api.voidai.app"},
	{ID: "munito", Name: "Munito AI", BaseURL: "https://api.munito.ai/inference/v1", APIKeyEnv: "MUNITO_API_KEY", Discovery: "free_tier", Evidence: "https://api.munito.ai"},
	{ID: "kado", Name: "Kado", BaseURL: "https://api.kado.so/v1", APIKeyEnv: "KADO_API_KEY", Discovery: "free_tier", Evidence: "https://api.kado.so"},
	{ID: "silvr", Name: "Silvr AI", BaseURL: "https://api.silvrai.net/v1", APIKeyEnv: "SILVR_API_KEY", Discovery: "free_tier", Evidence: "https://silvrai.net/free"},
	{ID: "simplellm", Name: "SimpleLLM", BaseURL: "https://api.simplellm.eu/v1", APIKeyEnv: "SIMPLELLM_API_KEY", Discovery: "free_tier", Evidence: "https://simplellm.eu"},
	{ID: "llmtr", Name: "LLMTR", BaseURL: "https://llmtr.com/v1", APIKeyEnv: "LLMTR_API_KEY", Discovery: "free_tier", Evidence: "https://llmtr.com"},
	{ID: "gizmo", Name: "Gizmo", BaseURL: "https://api.gizmoplatforms.com/api/v1", APIKeyEnv: "GIZMO_API_KEY", Discovery: "free_tier", Evidence: "https://gizmoplatforms.com"},
	{ID: "inferbase", Name: "Inferbase", BaseURL: "https://api.inferbase.ai/v1", APIKeyEnv: "INFERBASE_API_KEY", Discovery: "free_tier", Evidence: "https://inferbase.ai"},
	{ID: "kenari", Name: "Kenari", BaseURL: "https://kenari.id/v1", APIKeyEnv: "KENARI_API_KEY", Discovery: "free_tier", Evidence: "https://kenari.id"},
	{ID: "kiosapi", Name: "KiosAPI", BaseURL: "https://api.kiosapi.id/v1", APIKeyEnv: "KIOSAPI_API_KEY", Discovery: "free_tier", Evidence: "https://kiosapi.id"},
	{ID: "typhoon", Name: "Typhoon", BaseURL: "https://api.opentyphoon.ai/v1", APIKeyEnv: "TYPHOON_API_KEY", Discovery: "free_tier", Evidence: "https://opentyphoon.ai"},
	{ID: "plugsky", Name: "Plugsky", BaseURL: "https://plugsky.com/v1", APIKeyEnv: "PLUGSKY_API_KEY", Discovery: "free_tier", Evidence: "https://plugsky.com"},
	{ID: "speka", Name: "Speka", BaseURL: "https://speka.me/v1", APIKeyEnv: "SPEKA_API_KEY", Discovery: "free_tier", Evidence: "https://speka.me"},
	{ID: "nabh", Name: "Nabh Cloud", BaseURL: "https://api.nabh.cloud/v1", APIKeyEnv: "NABH_API_KEY", Discovery: "free_tier", Evidence: "https://nabh.cloud"},
	{ID: "zro", Name: "Zro", BaseURL: "https://zro.moonmath.ai/v1", APIKeyEnv: "ZRO_API_KEY", Discovery: "free_tier", Evidence: "https://zro.moonmath.ai"},
	{ID: "novai", Name: "NovAI", BaseURL: "https://aiapi-pro.com/v1", APIKeyEnv: "NOVAI_API_KEY", Discovery: "free_tier", Evidence: "https://aiapi-pro.com"},
	{ID: "llmkiwi", Name: "LLM.kiwi", BaseURL: "https://api.llm.kiwi/v1", APIKeyEnv: "LLMKIWI_API_KEY", Discovery: "free_tier", Evidence: "https://llm.kiwi"},
	{ID: "meldport", Name: "Meldport", BaseURL: "https://api.meldport.com/v1", APIKeyEnv: "MELDPORT_API_KEY", Discovery: "free_tier", Evidence: "https://meldport.com"},
	{ID: "blockrun", Name: "BlockRun", BaseURL: "https://api.blockrun.ai/v1", APIKeyEnv: "BLOCKRUN_API_KEY", Discovery: "free_tier", Evidence: "https://blockrun.ai"},
	{ID: "nutrient", Name: "Nutrient AI", BaseURL: "https://api.nutrient.io/ai/v1", APIKeyEnv: "NUTRIENT_API_KEY", Discovery: "free_tier", Evidence: "https://nutrient.io"},
	{ID: "opencode", Name: "OpenCode Zen", BaseURL: "https://opencode.ai/zen/v1", APIKeyEnv: "OPENCODE_API_KEY", Discovery: "free_tier", Evidence: "https://opencode.ai/zen"},
	{ID: "requesty", Name: "Requesty", BaseURL: "https://router.requesty.ai/v1", APIKeyEnv: "REQUESTY_API_KEY", Discovery: "free_tier", Evidence: "https://requesty.ai"},
	{ID: "dahl", Name: "Dahl Inference", BaseURL: "https://inference.dahl.global/v1", APIKeyEnv: "DAHL_API_KEY", Discovery: "free_tier", Evidence: "https://inference.dahl.global"},
	{ID: "siliconflow", Name: "SiliconFlow", BaseURL: "https://api.siliconflow.com/v1", APIKeyEnv: "SILICONFLOW_API_KEY", Discovery: "free_tier", Evidence: "https://siliconflow.com"},
	{ID: "reka", Name: "Reka", BaseURL: "https://api.reka.ai/v1", APIKeyEnv: "REKA_API_KEY", Discovery: "free_tier", Evidence: "https://api.reka.ai"},
	{ID: "60db", Name: "60db", BaseURL: "https://api.60db.ai/v1", APIKeyEnv: "SIXTYDB_API_KEY", Discovery: "free_tier", Evidence: "https://api.60db.ai"},
	{ID: "aclide", Name: "Aclide", BaseURL: "https://aclide.com/v1", APIKeyEnv: "ACLIDE_API_KEY", Discovery: "free_tier", Evidence: "https://aclide.com"},
	{ID: "freeai", Name: "FreeAI", BaseURL: "https://api.free.ai", APIKeyEnv: "FREEAI_API_KEY", Discovery: "free_tier", Evidence: "https://free.ai"},
	{ID: "iteracompute", Name: "IteraCompute", BaseURL: "https://api.iteracompute.com/v1", APIKeyEnv: "ITERACOMPUTE_API_KEY", Discovery: "free_tier", Evidence: "https://iteracompute.com"},
	{ID: "ainative", Name: "AINative Studio", BaseURL: "https://api.ainative.studio/api/v1", APIKeyEnv: "AINATIVE_API_KEY", Discovery: "free_tier", Evidence: "https://ainative.studio"},
	{ID: "aion", Name: "Aion Labs", BaseURL: "https://api.aionlabs.ai/v1", APIKeyEnv: "AION_API_KEY", Discovery: "free_tier", Evidence: "https://aionlabs.ai"},
	{ID: "qianfan", Name: "Baidu Qianfan", BaseURL: "https://qianfan.baidubce.com/v2", APIKeyEnv: "QIANFAN_API_KEY", Discovery: "free_tier", Evidence: "https://cloud.baidu.com"},
	{ID: "modelscopeintl", Name: "ModelScope International", BaseURL: "https://api-inference.modelscope.ai/v1", APIKeyEnv: "MODELSCOPE_INTL_API_KEY", Discovery: "free_tier", Evidence: "https://modelscope.ai"},
	{ID: "jamai", Name: "JamAI", BaseURL: "https://api.jamaibase.com/api/v1", APIKeyEnv: "JAMAI_API_KEY", Discovery: "free_tier", Evidence: "https://jamaibase.com"},
	{ID: "moondream", Name: "Moondream", BaseURL: "https://api.moondream.ai/v1", APIKeyEnv: "MOONDREAM_API_KEY", Discovery: "free_tier", Evidence: "https://moondream.ai"},
	{ID: "sail", Name: "Sail Research", BaseURL: "https://api.sailresearch.com/v1", APIKeyEnv: "SAIL_API_KEY", Discovery: "free_tier", Evidence: "https://sailresearch.com"},
	{ID: "openai", Name: "OpenAI", BaseURL: "https://api.openai.com/v1", APIKeyEnv: "OPENAI_API_KEY", Discovery: "free_tier", Evidence: "https://platform.openai.com"},
	{ID: "deepseek", Name: "DeepSeek", BaseURL: "https://api.deepseek.com/v1", APIKeyEnv: "DEEPSEEK_API_KEY", Discovery: "free_tier", Evidence: "https://platform.deepseek.com"},
	{ID: "xai", Name: "xAI (Grok)", BaseURL: "https://api.x.ai/v1", APIKeyEnv: "XAI_API_KEY", Discovery: "free_tier", Evidence: "https://x.ai"},
	{ID: "together", Name: "Together AI", BaseURL: "https://api.together.xyz/v1", APIKeyEnv: "TOGETHER_API_KEY", Discovery: "free_tier", Evidence: "https://together.ai"},
	{ID: "fireworks", Name: "Fireworks AI", BaseURL: "https://api.fireworks.ai/inference/v1", APIKeyEnv: "FIREWORKS_API_KEY", Discovery: "free_tier", Evidence: "https://fireworks.ai"},
	{ID: "deepinfra", Name: "DeepInfra", BaseURL: "https://api.deepinfra.com/v1/openai", APIKeyEnv: "DEEPINFRA_API_KEY", Discovery: "free_tier", Evidence: "https://deepinfra.com"},
	{ID: "perplexity", Name: "Perplexity", BaseURL: "https://api.perplexity.ai", APIKeyEnv: "PERPLEXITY_API_KEY", Discovery: "free_tier", Evidence: "https://perplexity.ai"},
	{ID: "scaleway", Name: "Scaleway Generative APIs", BaseURL: "https://api.scaleway.ai/v1", APIKeyEnv: "SCALEWAY_API_KEY", Discovery: "free_tier", Evidence: "https://scaleway.com"},
	{ID: "hyperbolic", Name: "Hyperbolic", BaseURL: "https://api.hyperbolic.xyz/v1", APIKeyEnv: "HYPERBOLIC_API_KEY", Discovery: "free_tier", Evidence: "https://hyperbolic.xyz"},
}

var builtinIndex = func() map[string]BuiltinProvider {
	m := make(map[string]BuiltinProvider, len(builtinList))
	for _, p := range builtinList {
		m[p.ID] = p
	}
	return m
}()

// Builtins returns a copy of all built-in provider definitions.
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
