package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"openllmrouter/internal/core"
)

const openRouterEvidence = "https://openrouter.ai/docs/guides/routing/model-variants/free"
const kiloEvidence = "https://kilo.ai/docs/gateway/models-and-providers ; https://kilo.ai/docs/gateway/authentication"
const orcaEvidence = "https://www.orcarouter.ai/offers ; https://docs.orcarouter.ai/routing/named-routers"

type modelItem struct {
	CanonicalSlug          string          `json:"canonical_slug"`
	HuggingFaceID          string          `json:"hugging_face_id"`
	IsFree                 bool            `json:"isFree"`
	AliasTarget            json.RawMessage `json:"alias_target"`
	AutoRouting            json.RawMessage `json:"autoRouting"`
	Router                 json.RawMessage `json:"router"`
	ExpirationDate         json.RawMessage `json:"expiration_date"`
	SupportedEndpointTypes []string        `json:"supported_endpoint_types"`
	EndpointCapabilities   []string        `json:"endpoint_capabilities"`

	ID                    string          `json:"id"`
	PuterID               string          `json:"puterId"`
	Name                  string          `json:"name"`
	Model                 string          `json:"model"`
	ModelID               string          `json:"model_id"`
	Slug                  string          `json:"slug"`
	Tier                  string          `json:"tier"`
	AccessTier            string          `json:"access_tier"`
	AccessTiers           []string        `json:"access_tiers"`
	ModelType             string          `json:"model_type"`
	Type                  string          `json:"type"`
	Modality              string          `json:"modality"`
	SupportsChat          *bool           `json:"supports_chat"`
	SupportsTools         bool            `json:"supports_tools"`
	SupportsVision        bool            `json:"supports_vision"`
	SupportsReasoning     bool            `json:"supports_reasoning"`
	ToolCall              bool            `json:"tool_call"`
	Features              []string        `json:"features"`
	PricePerMillion       *float64        `json:"pricepermilliontokens"`
	OutputPricePerMillion *float64        `json:"output_pricepermilliontokens"`
	CapabilitiesRaw       json.RawMessage `json:"capabilities"`
	Context               int             `json:"context"`
	ContextLength         int             `json:"context_length"`
	ContextWindow         int             `json:"context_window"`
	MaxModelLen           int             `json:"max_model_len"`
	MaxContextLength      int             `json:"max_context_length"`
	CtxLen                int             `json:"ctx_len"`
	InputModalities       []string        `json:"input_modalities"`
	OutputModalities      []string        `json:"output_modalities"`
	Modalities            struct {
		Input  []string `json:"input"`
		Output []string `json:"output"`
	} `json:"modalities"`
	Pricing             map[string]json.RawMessage `json:"pricing"`
	SupportedParameters []string                   `json:"supported_parameters"`
	Architecture        struct {
		InputModalities  []string `json:"input_modalities"`
		OutputModalities []string `json:"output_modalities"`
	} `json:"architecture"`
}

func (item *modelItem) resolveID() {
	if p := strings.TrimSpace(item.PuterID); p != "" {
		item.ID = p
		return
	}
	if item.ID == "" {
		for _, cand := range []string{item.Name, item.Model, item.ModelID, item.Slug} {
			if strings.TrimSpace(cand) != "" {
				item.ID = strings.TrimSpace(cand)
				break
			}
		}
	}
}

type modelPage struct {
	Data       []modelItem `json:"data"`
	Models     []modelItem `json:"models"`
	Result     []modelItem `json:"result"`
	Results    []modelItem `json:"results"`
	Items      []modelItem `json:"items"`
	TotalCount *int        `json:"total_count"`
	HasMore    bool        `json:"has_more"`
	LastID     string      `json:"last_id"`
	Next       string      `json:"next"`
	Links      struct {
		Next string `json:"next"`
	} `json:"links"`
}

func parseModelPage(body []byte) (modelPage, []modelItem, error) {
	trimmed := strings.TrimSpace(string(body))
	if strings.HasPrefix(trimmed, "[") {
		var arr []modelItem
		if err := json.Unmarshal(body, &arr); err != nil {
			return modelPage{}, nil, err
		}
		return modelPage{}, arr, nil
	}
	var result modelPage
	if err := json.Unmarshal(body, &result); err != nil {
		return modelPage{}, nil, err
	}
	switch {
	case result.Data != nil:
		return result, result.Data, nil
	case result.Models != nil:
		return result, result.Models, nil
	case result.Result != nil:
		return result, result.Result, nil
	case result.Results != nil:
		return result, result.Results, nil
	case result.Items != nil:
		return result, result.Items, nil
	default:
		return result, nil, fmt.Errorf("expected model array in response")
	}
}

var googleFlashPattern = regexp.MustCompile(`^gemini-(?:(?:\d+(?:\.\d+)?|omni(?:-\d+(?:\.\d+)?)?)-)?flash(?:-lite)?(?:-(?:preview|latest|exp|\d{3,4}(?:-\d{2})?))*$`)
var googleGemmaPattern = regexp.MustCompile(`^gemma-[a-z0-9._-]+$`)

func isGoogleFreeTierChatModel(id string) bool {
	lower := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(id), "models/"))
	return googleGemmaPattern.MatchString(lower) || googleFlashPattern.MatchString(lower)
}

func isNonChatModel(id string, item modelItem) bool {
	if item.SupportsChat != nil && !*item.SupportsChat {
		return true
	}
	for _, kind := range []string{item.ModelType, item.Type, item.Modality} {
		lk := strings.ToLower(strings.TrimSpace(kind))
		switch lk {
		case "image", "audio", "tts", "embedding", "embeddings", "video", "transcription", "stt", "rerank", "moderation":
			return true
		}
	}
	for _, outs := range [][]string{item.Architecture.OutputModalities, item.OutputModalities, item.Modalities.Output} {
		if len(outs) > 0 {
			hasText := false
			for _, m := range outs {
				if strings.EqualFold(m, "text") {
					hasText = true
					break
				}
			}
			if !hasText {
				return true
			}
		}
	}
	lower := strings.ToLower(id)
	for _, tok := range []string{
		"embed", "bge-", "e5-", "rerank", "whisper", "transcrib",
		"tts", "speech", "audio", "voice", "music", "lyria",
		"dall-e", "flux", "imagen", "sdxl", "stable-diffusion",
		"midjourney", "video", "veo", "sora", "moderation",
		"guard", "shield", "safeguard", "classify", "ocr",
	} {
		if strings.Contains(lower, tok) {
			return true
		}
	}
	return false
}

func explicitTierStatus(item modelItem) (isFree, isPaid bool) {
	at := strings.ToLower(strings.TrimSpace(item.AccessTier))
	if at == "paid" || at == "premium" || at == "pro" {
		return false, true
	}
	tr := strings.ToLower(strings.TrimSpace(item.Tier))
	if tr == "paid" || tr == "pro" || tr == "premium" || tr == "turbo" {
		return false, true
	}
	if len(item.AccessTiers) > 0 {
		hasFree := false
		hasPaid := false
		for _, a := range item.AccessTiers {
			la := strings.ToLower(strings.TrimSpace(a))
			if la == "free" {
				hasFree = true
			} else if la == "paid_only" || la == "paid" || la == "premium" || la == "pro" {
				hasPaid = true
			}
		}
		if hasFree {
			isFree = true
		} else if hasPaid {
			return false, true
		}
	}
	if item.PricePerMillion != nil || item.OutputPricePerMillion != nil {
		if (item.PricePerMillion != nil && *item.PricePerMillion > 0) ||
			(item.OutputPricePerMillion != nil && *item.OutputPricePerMillion > 0) {
			return false, true
		}
		if (item.PricePerMillion != nil && *item.PricePerMillion == 0) ||
			(item.OutputPricePerMillion != nil && *item.OutputPricePerMillion == 0) {
			isFree = true
		}
	}
	if at == "free" || tr == "free" {
		isFree = true
	}
	return isFree, false
}

func matchesFreeAlias(p core.ProviderConfig, id string) bool {
	for _, exact := range p.FreeExact {
		if id == exact {
			return true
		}
	}
	for _, suffix := range p.FreeSuffixes {
		if suffix == "" {
			continue
		}
		if strings.HasSuffix(id, suffix) || strings.Contains(id, suffix+"[") {
			return true
		}
	}
	for _, prefix := range p.FreePrefixes {
		if prefix != "" && strings.HasPrefix(id, prefix) {
			return true
		}
	}
	return false
}

func providerEvidence(p core.ProviderConfig) string {
	if b, ok := LookupBuiltin(p.ID); ok && b.Evidence != "" {
		return b.Evidence
	}
	return "configured free-tier discovery policy (" + p.Discovery + ")"
}

func classifyFreeMode(p core.ProviderConfig, item modelItem, o *core.Offering, now time.Time) {
	evidence := providerEvidence(p)
	if isNonChatModel(item.ID, item) {
		o.Reason = "non-chat model outside scope of chat router"
		return
	}

	isFreeTier, isPaidTier := explicitTierStatus(item)
	if !p.IgnoreCatalogPricing {
		if isPaidTier {
			o.Tier = core.Paid
			o.Reason = "provider marks model as paid/premium tier"
			return
		}
		if len(item.Pricing) > 0 {
			valid, nonzero, hasNumeric := checkPricesExt(item.Pricing, false)
			if nonzero {
				o.Tier = core.Paid
				o.Reason = "positive advertised price"
				return
			}
			if !valid && p.Discovery != "free_tier" && p.Discovery != "google" && !matchesFreeAlias(p, item.ID) {
				o.Reason = "ambiguous pricing metadata"
				return
			}
			if valid && !nonzero && hasNumeric {
				isFreeTier = true
			}
		}
	}

	switch p.Discovery {
	case "free_alias":
		if !matchesFreeAlias(p, item.ID) && !isFreeTier {
			o.Reason = "model does not match documented free alias or zero pricing"
			return
		}
		o.Tier = core.VerifiedFree
		o.Evidence = evidence
		o.VerifiedAt = now
		if isFreeTier && !matchesFreeAlias(p, item.ID) {
			o.Reason = "provider reports free tier / zero pricing for model"
		} else {
			o.Reason = "model matches provider's documented free alias rule"
		}
	case "free_tier":
		o.Tier = core.VerifiedFree
		o.Evidence = evidence
		o.VerifiedAt = now
		o.Reason = "provider configured as free-tier chat endpoint"
	case "google":
		if !isGoogleFreeTierChatModel(item.ID) {
			o.Reason = "model outside documented Google AI Studio free tier (Flash/Flash-Lite/Gemma)"
			return
		}
		o.Tier = core.VerifiedFree
		o.Evidence = evidence
		o.VerifiedAt = now
		o.Reason = "matches documented Google AI Studio free-tier chat model"
	}
}

// discover is intentionally read-only. In particular it never probes inference
// to infer price or auth; a public model listing alone cannot validate a key.
func (m *Manager) discover(ctx context.Context, p core.ProviderConfig, now time.Time) ([]core.Offering, error) {
	if !hasAuth(p) && p.Discovery != "openrouter" && p.Discovery != "orcarouter" {
		return nil, fmt.Errorf("authorization unavailable: key environment variable is empty")
	}
	rules := map[string]core.ModelRule{}
	for _, r := range p.Rules {
		rules[r.ID] = r
	}
	if p.Discovery == "manual" {
		var out []core.Offering
		for _, r := range p.Rules {
			out = append(out, offeringFromRule(p, r, now))
		}
		return out, nil
	}

	items, err := m.fetchModels(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]core.Offering, 0, len(items))
	for _, item := range items {
		o := core.Offering{ProviderID: p.ID, ModelID: item.ID, CanonicalID: p.ID + ":" + item.ID, Tier: core.Unknown, Reason: "model listing alone does not establish a free inference tier", Capabilities: item.capabilities()}
		if hasPricingPolicy(p) {
			classifyPublishedPrice(p, item, &o, now)
			if o.Tier == core.VerifiedFree {
				if p.NormalizeModels {
					if norm := NormalizeCanonicalID(item.ID); norm != "" {
						o.CanonicalID = norm
						o.Reason += "; grouped canonical ID"
					}
				} else if stable := publishedIdentity(item); stable != "" {
					o.CanonicalID = stable
					o.Reason += "; identity: matching published release slug and HF repo"
				}
			}
		} else if p.Discovery == "free_alias" || p.Discovery == "free_tier" || p.Discovery == "google" {
			classifyFreeMode(p, item, &o, now)
			if o.Tier == core.VerifiedFree {
				if p.NormalizeModels {
					if norm := NormalizeCanonicalID(item.ID); norm != "" {
						o.CanonicalID = norm
						o.Reason += "; grouped canonical ID"
					}
				} else if stable := publishedIdentity(item); stable != "" {
					o.CanonicalID = stable
					o.Reason += "; identity: matching published release slug and HF repo"
				}
			}
		}
		if r, ok := rules[item.ID]; ok {
			configured := offeringFromRule(p, r, now)
			// Identity decisions always require explicit per-model declarations. Do
			// not guess checkpoint identity from suffixes, brand names or similarity.
			if r.Canonical != "" {
				o.CanonicalID = configured.CanonicalID
			}
			if r.Capabilities != (core.Capabilities{}) {
				// Exact per-model rule can affirm capabilities absent from a
				// listing, without erasing independently advertised metadata.
				c := configured.Capabilities
				if c.Context > 0 {
					o.Capabilities.Context = c.Context
				}
				o.Capabilities.Tools = o.Capabilities.Tools || c.Tools
				o.Capabilities.Vision = o.Capabilities.Vision || c.Vision
				o.Capabilities.Structured = o.Capabilities.Structured || c.Structured
				o.Capabilities.Reasoning = o.Capabilities.Reasoning || c.Reasoning
				o.Capabilities.Responses = c.Responses || o.Capabilities.Responses
			}
			if !hasPricingPolicy(p) {
				o.Tier = configured.Tier
				o.Evidence = configured.Evidence
				o.Reason = configured.Reason
				o.VerifiedAt = configured.VerifiedAt
				o.FreeUntil = configured.FreeUntil
			} else if r.Tier != "" && r.Tier != core.VerifiedFree {
				// An operator may deny a discovered free offer, but cannot override missing
				// or nonzero upstream pricing.
				o.Tier = configured.Tier
				o.Evidence = configured.Evidence
				o.Reason = configured.Reason
				o.VerifiedAt = time.Time{}
			} else if !r.FreeUntil.IsZero() {
				if o.FreeUntil.IsZero() || r.FreeUntil.Before(o.FreeUntil) {
					o.FreeUntil = r.FreeUntil
				}
				if !now.Before(o.FreeUntil) {
					o.Tier = core.Unknown
					o.Reason = "operator declaration expired"
					o.VerifiedAt = time.Time{}
				}
			}
		}
		out = append(out, o)
	}
	return out, nil
}
func offeringFromRule(p core.ProviderConfig, r core.ModelRule, now time.Time) core.Offering {
	tier := r.Tier
	if tier == "" {
		tier = core.Unknown
	}
	o := core.Offering{ProviderID: p.ID, ModelID: r.ID, CanonicalID: p.ID + ":" + r.ID, Tier: tier,
		Evidence: r.Evidence, Reason: "explicit operator exact-model declaration; no inference probe performed", Capabilities: r.Capabilities, FreeUntil: r.FreeUntil}
	if r.Canonical != "" {
		o.CanonicalID = r.Canonical
	}
	if tier == core.VerifiedFree {
		if !r.FreeUntil.IsZero() && !now.Before(r.FreeUntil) {
			o.Tier = core.Unknown
			o.Reason = "operator declaration expired"
		} else if strings.TrimSpace(r.Evidence) == "" {
			o.Tier = core.Unknown
			o.Reason = "missing free-tier evidence"
		} else {
			o.VerifiedAt = now
		}
	}
	return o
}

func (item modelItem) capabilities() core.Capabilities {
	c := core.Capabilities{
		Context:   item.ContextLength,
		Tools:     item.SupportsTools || item.ToolCall,
		Vision:    item.SupportsVision,
		Reasoning: item.SupportsReasoning,
	}
	if raw := strings.TrimSpace(string(item.CapabilitiesRaw)); len(raw) > 0 {
		switch raw[0] {
		case '{':
			var obj struct {
				Tools     bool `json:"tools"`
				Vision    bool `json:"vision"`
				Reasoning bool `json:"reasoning"`
			}
			if json.Unmarshal(item.CapabilitiesRaw, &obj) == nil {
				c.Tools = c.Tools || obj.Tools
				c.Vision = c.Vision || obj.Vision
				c.Reasoning = c.Reasoning || obj.Reasoning
			}
		case '[':
			var arr []string
			if json.Unmarshal(item.CapabilitiesRaw, &arr) == nil {
				for _, capName := range arr {
					switch strings.ToLower(strings.TrimSpace(capName)) {
					case "reasoning":
						c.Reasoning = true
					case "vision", "vu":
						c.Vision = true
					case "tools", "function-calling":
						c.Tools = true
					}
				}
			}
		}
	}
	for _, f := range item.Features {
		switch strings.ToLower(strings.TrimSpace(f)) {
		case "function-calling", "tools":
			c.Tools = true
		case "structured-outputs":
			c.Structured = true
		case "reasoning":
			c.Reasoning = true
		}
	}
	for _, v := range []int{item.Context, item.ContextWindow, item.MaxModelLen, item.MaxContextLength, item.CtxLen} {
		if c.Context <= 0 && v > 0 {
			c.Context = v
		}
	}
	if c.Context < 0 {
		c.Context = 0
	}
	for _, p := range item.SupportedParameters {
		switch p {
		case "tools", "tool_choice":
			c.Tools = true
		case "reasoning", "include_reasoning":
			c.Reasoning = true
		case "structured_outputs", "response_format":
			c.Structured = true
		}
	}
	for _, ins := range [][]string{item.Architecture.InputModalities, item.InputModalities, item.Modalities.Input} {
		for _, v := range ins {
			if strings.EqualFold(v, "image") {
				c.Vision = true
			}
		}
	}
	// The response wire protocol is an endpoint property, never inferred from
	// chat capability metadata; administrators may declare it in a model rule.
	return c
}

// A release-date canonical slug paired with the model's exact public repo
// constitutes stronger identity evidence than a similar name. Require both;
// a repo alone may host mutable weights or multiple variants. Never collapse
// aliases/models simply because they share an ID string or base family.
var releaseSlugPattern = regexp.MustCompile(`^[a-zA-Z0-9._-]+/[a-zA-Z0-9._-]+-[0-9]{8}$`)
var hfRepoPattern = regexp.MustCompile(`^[a-zA-Z0-9._-]+/[a-zA-Z0-9._-]+$`)

func publishedIdentity(item modelItem) string {
	if !releaseSlugPattern.MatchString(item.CanonicalSlug) || !hfRepoPattern.MatchString(item.HuggingFaceID) || isPresent(item.AliasTarget) || isPresent(item.AutoRouting) || isPresent(item.Router) {
		return ""
	}
	if _, e := time.Parse("20060102", item.CanonicalSlug[len(item.CanonicalSlug)-8:]); e != nil {
		return ""
	}
	id := "checkpoint:" + item.CanonicalSlug + "#" + item.HuggingFaceID
	if !validID(id) {
		return ""
	}
	return id
}

func hasPricingPolicy(p core.ProviderConfig) bool {
	return p.Discovery == "openrouter" || p.Discovery == "kilo" || p.Discovery == "orcarouter"
}

func validatePricingMode(p core.ProviderConfig) error {
	if !hasPricingPolicy(p) {
		return nil
	}
	base, err := baseURL(p)
	if err != nil {
		return err
	}
	host := strings.ToLower(base.Hostname())
	isTest := p.AllowHTTP && isLoopback(host)
	if !isTest {
		// A known-provider price policy is valid only for the documented service.
		// Nonstandard ports and paths could represent a different endpoint policy.
		if base.Port() != "" && base.Port() != "443" {
			return fmt.Errorf("known price policy requires the official HTTPS port")
		}
		switch p.Discovery {
		case "openrouter":
			if (host != "openrouter.ai" && host != "www.openrouter.ai") || strings.TrimRight(base.Path, "/") != "/api/v1" {
				return fmt.Errorf("openrouter pricing policy requires https://openrouter.ai/api/v1")
			}
		case "kilo":
			if host != "ai-gateway.kilo.ai" || strings.TrimRight(base.Path, "/") != "/api/v1" {
				return fmt.Errorf("kilo pricing policy requires https://ai-gateway.kilo.ai/api/v1")
			}
		case "orcarouter":
			validOrca := (host == "www.orcarouter.ai" && strings.TrimRight(base.Path, "/") == "/api/v1") ||
				(host == "api.orcarouter.ai" && strings.TrimRight(base.Path, "/") == "/v1")
			if !validOrca {
				return fmt.Errorf("orcarouter pricing policy requires https://www.orcarouter.ai/api/v1")
			}
		}
		if p.ModelsPath != "" && p.ModelsPath != "models" {
			return fmt.Errorf("known price policy does not permit a custom model-list path")
		}
		if p.Discovery != "kilo" && p.APIKeyEnv == "" {
			return fmt.Errorf("this provider requires an API key environment name")
		}
	}
	if p.Discovery == "kilo" && p.APIKeyEnv != "" {
		return fmt.Errorf("kilo free-only mode must use documented anonymous access (no key or BYOK)")
	}
	return nil
}

func classifyPublishedPrice(p core.ProviderConfig, item modelItem, o *core.Offering, now time.Time) {
	switch p.Discovery {
	case "openrouter":
		o.Evidence = openRouterEvidence
	case "kilo":
		o.Evidence = kiloEvidence
	case "orcarouter":
		o.Evidence = orcaEvidence
	}
	o.Reason = "missing or ambiguous per-request pricing metadata"
	if len(item.Pricing) == 0 {
		return
	}
	// All advertised fees must be numeric zero. A price policy never lets an
	// operator override positive or unknown pricing with a manually free rule.
	strictAddons := p.Discovery != "orcarouter"
	valid, nonzero, _ := checkPricesExt(item.Pricing, strictAddons)
	if nonzero {
		o.Tier = core.Paid
		o.Reason = "positive advertised price"
		return
	}
	if !valid {
		return
	}

	switch p.Discovery {
	case "openrouter":
		if item.Pricing["prompt"] == nil || item.Pricing["completion"] == nil {
			return
		}
		if !strings.HasSuffix(item.ID, ":free") {
			o.Reason = "zero-price entry without documented no-credit :free variant; virtual routers are not pinned checkpoints"
			return
		}
	case "kilo":
		if item.Pricing["prompt"] == nil || item.Pricing["completion"] == nil || !item.IsFree {
			return
		}
		if !p.NormalizeModels && strings.HasPrefix(item.ID, "nvidia/") {
			o.Tier = core.Trial
			o.Reason = "NVIDIA free endpoints are trial-use-only under Kilo documentation"
			return
		}
		// isFree: true is the provider's own live entitlement field. Anonymous
		// access cannot spend account credits or invoke a configured BYOK key.
	case "orcarouter":
		// Orca returns request/prompt/completion = 0 for ordinary free catalog aliases.
		if !strings.HasSuffix(item.ID, "-free") {
			o.Reason = "not a documented ordinary -free ID with zero pricing"
			return
		}
		if item.Pricing["request"] == nil && (item.Pricing["prompt"] == nil || item.Pricing["completion"] == nil) {
			return
		}
		if len(item.EndpointCapabilities) > 0 || !p.NormalizeModels {
			chat := false
			for _, c := range item.EndpointCapabilities {
				if c == "chat_completions" {
					chat = true
				}
				if c == "responses" || c == "openai_responses" {
					o.Capabilities.Responses = true
				}
			}
			if !chat {
				o.Reason = "Orca model does not advertise chat completions"
				return
			}
		}
	}
	if len(item.Architecture.OutputModalities) > 0 {
		if len(item.Architecture.OutputModalities) != 1 || item.Architecture.OutputModalities[0] != "text" {
			o.Reason = "non-text-output model outside scope of chat router"
			return
		}
	}
	// Preserve meta-routers in the dashboard, do not route them as pinned checkpoints.
	// When NormalizeModels is enabled (production auto mode), allow rolling ~*:free aliases.
	isMetaRouter := item.ID == "openrouter/free" || item.ID == "kilo-auto/free" || item.ID == "orcarouter/free"
	isRolling := isPresent(item.AutoRouting) || isPresent(item.Router) || (isPresent(item.AliasTarget) && !p.NormalizeModels) || (strings.HasPrefix(item.ID, "~") && !p.NormalizeModels)
	if isMetaRouter || isRolling {
		o.Reason = "zero-priced virtual or rolling alias; excluded from pinned-checkpoint routing"
		return
	}
	if isPresent(item.ExpirationDate) {
		var value string
		if json.Unmarshal(item.ExpirationDate, &value) != nil {
			o.Reason = "unparseable advertised expiration date"
			return
		}
		until, err := time.Parse(time.RFC3339, value)
		if err != nil {
			until, err = time.Parse("2006-01-02", value)
		}
		if err != nil {
			o.Reason = "unparseable advertised expiration date"
			return
		}
		o.FreeUntil = until
		if !now.Before(until) {
			o.Reason = "advertised free offer expired"
			return
		}
	}
	o.Tier = core.VerifiedFree
	o.VerifiedAt = now
	o.Reason = "official live price policy establishes free model inference; no paid add-ons; no inference probe"
	if p.Discovery == "kilo" {
		o.Reason += "; anonymous access; prompts may be logged for training"
	}
	if p.Discovery == "orcarouter" {
		o.Reason += "; account eligibility and rotating lineup restrictions apply"
	}
}

func isPresent(raw json.RawMessage) bool {
	s := strings.TrimSpace(string(raw))
	return s != "" && s != "null" && s != "false" && s != "\"\""
}

var nonPriceKeys = map[string]bool{
	"currency": true, "currency_unit": true, "unit": true,
	"billing_mode": true, "type": true, "note": true,
	"description": true, "coefficient": true, "meters": true,
	"discount": true,
}

var optionalAddonKeys = map[string]bool{
	"web_search": true, "internal_reasoning": true, "audio": true,
	"image": true, "input_cache_read": true, "input_cache_write": true,
}

func extractNestedPrice(raw json.RawMessage) (string, bool) {
	trimmed := strings.TrimSpace(string(raw))
	if !strings.HasPrefix(trimmed, "{") {
		return "", false
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return "", false
	}
	for _, field := range []string{"price_per_million_t", "price", "cost", "amount"} {
		if v, ok := obj[field]; ok {
			s := strings.TrimSpace(string(v))
			if strings.HasPrefix(s, "\"") {
				_ = json.Unmarshal(v, &s)
			}
			return s, true
		}
	}
	return "", false
}

func checkPrices(prices map[string]json.RawMessage) (valid, nonzero bool) {
	v, nz, _ := checkPricesExt(prices, true)
	return v, nz
}

func checkPricesExt(prices map[string]json.RawMessage, strictAddons bool) (valid, nonzero, hasNumeric bool) {
	valid = true
	for key, raw := range prices {
		lk := strings.ToLower(key)
		if nonPriceKeys[lk] {
			continue
		}
		if !strictAddons && optionalAddonKeys[lk] {
			continue
		}
		s := strings.TrimSpace(string(raw))
		if strings.HasPrefix(s, "{") {
			extracted, ok := extractNestedPrice(raw)
			if !ok {
				valid = false
				continue
			}
			s = extracted
		} else if strings.HasPrefix(s, "\"") {
			if err := json.Unmarshal(raw, &s); err != nil {
				valid = false
				continue
			}
		}
		if s == "-1" {
			// OrcaRouter uses "-1" for dynamic/unknown meta-router pricing.
			valid = false
			continue
		}
		// Only JSON decimal/scientific numbers, no rational fractions or NaN.
		if !decimalPrice(s) {
			valid = false
			continue
		}
		n, ok := new(big.Rat).SetString(s)
		if !ok || n.Sign() < 0 {
			valid = false
			continue
		}
		hasNumeric = true
		if n.Sign() > 0 {
			nonzero = true
		}
	}
	return
}

func decimalPrice(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	// JSON decoder rejects non-decimal grammar; prevents SetString with giant
	// exponent causing an unbounded allocation. Cap exponent at modest magnitude.
	if i := strings.IndexAny(s, "eE"); i >= 0 && len(s)-i > 5 {
		return false
	}
	var n json.Number
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	if err := dec.Decode(&n); err != nil {
		return false
	}
	if string(n) != s {
		return false
	}
	return true
}

func (m *Manager) fetchModels(ctx context.Context, p core.ProviderConfig) ([]modelItem, error) {
	base, err := baseURL(p)
	if err != nil {
		return nil, err
	}
	// By default append /models to the API base, which usually includes /v1.
	// Explicit leading '/' is origin-relative; other paths are base-relative.
	next := *base
	if p.ModelsPath == "" {
		next.Path = strings.TrimRight(next.Path, "/") + "/models"
		next.RawPath = ""
	} else {
		// Resolve against normalized directory to support arbitrary explicit API
		// paths and query parameters while preserving same-origin authorization.
		d := *base
		d.Path = strings.TrimRight(d.Path, "/") + "/"
		d.RawPath = ""
		rel, e := url.Parse(p.ModelsPath)
		if e != nil {
			return nil, fmt.Errorf("invalid model-list path")
		}
		next = *d.ResolveReference(rel)
	}
	var out []modelItem
	initialPath := next.Path
	visited := map[string]bool{}
	ids := map[string]bool{}
	var totalCount *int
	for page := 0; page < maxPages; page++ {
		if !sameOrigin(base, &next) || (hasPricingPolicy(p) && next.Path != initialPath) {
			return nil, fmt.Errorf("cross-origin model listing/pagination refused")
		}
		key := next.String()
		if visited[key] {
			return nil, fmt.Errorf("model pagination cycle")
		}
		visited[key] = true
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, key, nil)
		if err != nil {
			return nil, fmt.Errorf("invalid catalog request")
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "OpenLLMRouter/1.0")
		for k, v := range p.ExtraHeaders {
			req.Header.Set(k, v)
		}
		if key := p.Key(); key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		resp, err := m.client.Do(req)
		if err != nil {
			// Avoid leaking HTTP response details, query parameters, or credentials.
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, fmt.Errorf("model listing transport failure")
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxPageSize+1))
		_ = resp.Body.Close()
		if resp.StatusCode == 401 || resp.StatusCode == 403 || resp.StatusCode == 402 {
			if msg := extractUpstreamError(body); msg != "" {
				return nil, fmt.Errorf("authorization unavailable: model listing status %d (%s)", resp.StatusCode, msg)
			}
			return nil, fmt.Errorf("authorization unavailable: model listing status %d", resp.StatusCode)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("model listing HTTP status %d", resp.StatusCode)
		}
		if readErr != nil || len(body) > maxPageSize {
			return nil, fmt.Errorf("model listing response exceeds limit or unreadable")
		}
		result, pageItems, e := parseModelPage(body)
		if e != nil || pageItems == nil {
			return nil, fmt.Errorf("invalid model listing (expected model array)")
		}
		if result.TotalCount != nil {
			if *result.TotalCount < 0 || *result.TotalCount > maxModels {
				return nil, fmt.Errorf("advertised catalog count outside safety limits")
			}
			if totalCount != nil && *totalCount != *result.TotalCount {
				return nil, fmt.Errorf("advertised catalog total changed during pagination")
			}
			v := *result.TotalCount
			totalCount = &v
		}
		for _, item := range pageItems {
			item.resolveID()
			if !validID(item.ID) || ids[item.ID] {
				if p.Discovery == "free_alias" || p.Discovery == "free_tier" || p.Discovery == "google" {
					continue
				}
				return nil, fmt.Errorf("invalid or duplicate model id across catalog pages")
			}
			ids[item.ID] = true
			out = append(out, item)
			if len(out) > maxModels {
				return nil, fmt.Errorf("model count exceeds configured discovery safety limit")
			}
		}
		n := result.Next
		if n == "" {
			n = result.Links.Next
		}
		if n != "" {
			rel, e := url.Parse(n)
			if e != nil {
				return nil, fmt.Errorf("invalid next-page reference")
			}
			next = *next.ResolveReference(rel)
			continue
		}
		if result.HasMore {
			cursor := result.LastID
			if cursor == "" && len(result.Data) > 0 {
				cursor = result.Data[len(result.Data)-1].ID
			}
			if cursor == "" {
				return nil, fmt.Errorf("pagination declares more results without a cursor")
			}
			q := next.Query()
			q.Set("after", cursor)
			next.RawQuery = q.Encode()
			continue
		}
		if totalCount != nil && *totalCount != len(out) {
			return nil, fmt.Errorf("catalog size does not match advertised total")
		}
		return out, nil
	}
	return nil, fmt.Errorf("catalog exceeds page limit")
}
func sameOrigin(base, next *url.URL) bool {
	return base.Scheme == next.Scheme && strings.EqualFold(base.Host, next.Host) && next.User == nil && next.Fragment == ""
}

func extractUpstreamError(body []byte) string {
	var parsed struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
		Detail  string `json:"detail"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return ""
	}
	msg := parsed.Error.Message
	if msg == "" {
		msg = parsed.Message
	}
	if msg == "" {
		msg = parsed.Detail
	}
	msg = strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(msg), "\r", " "), "\n", " ")
	if len(msg) > 140 {
		msg = msg[:140] + "…"
	}
	return msg
}
