// Package core defines the contracts shared by the router components.
package core

import "time"

type Tier string

const (
	VerifiedFree Tier = "verified_free"
	Freemium     Tier = "freemium"
	Trial        Tier = "trial"
	Paid         Tier = "paid"
	Unknown      Tier = "unknown"
)

type Capabilities struct {
	Tools      bool `json:"tools"`
	Vision     bool `json:"vision"`
	Reasoning  bool `json:"reasoning"`
	Structured bool `json:"structured"`
	Responses  bool `json:"responses"`
	Context    int  `json:"context,omitempty"`
}

type ModelRule struct {
	ID        string `json:"id"`
	Canonical string `json:"canonical,omitempty"`
	Tier      Tier   `json:"tier"`
	Evidence  string `json:"evidence,omitempty"`
	// FreeUntil is optional; expired explicit declarations fail closed.
	FreeUntil    time.Time    `json:"free_until,omitempty"`
	Capabilities Capabilities `json:"capabilities"`
}

type ProviderConfig struct {
	ID                   string            `json:"id"`
	BaseURL              string            `json:"base_url"`
	APIKeyEnv            string            `json:"api_key_env,omitempty"`
	APIKey               string            `json:"-"` // runtime key from UI store; never serialized into config.json
	DefaultAPIKey        string            `json:"default_api_key,omitempty"`
	Enabled              bool              `json:"enabled"`
	AutoEnableWithKey    bool              `json:"auto_enable_with_key,omitempty"`
	Discovery            string            `json:"discovery"` // auto, openrouter, kilo, orcarouter, free_alias, free_tier, google, generic, manual
	ModelsPath           string            `json:"models_path,omitempty"`
	TranslateResponses   bool              `json:"translate_responses,omitempty"`
	ForceSingleToolCall  bool              `json:"force_single_tool_call,omitempty"`
	NormalizeModels      bool              `json:"normalize_models,omitempty"`
	IgnoreCatalogPricing bool              `json:"ignore_catalog_pricing,omitempty"`
	ExtraHeaders         map[string]string `json:"extra_headers,omitempty"`
	FreeSuffixes         []string          `json:"free_suffixes,omitempty"`
	FreePrefixes         []string          `json:"free_prefixes,omitempty"`
	FreeExact            []string          `json:"free_exact,omitempty"`
	UnknownContextLimit  int               `json:"unknown_context_limit,omitempty"` // optional conservative local cap; not provider metadata
	// Only explicit local test installations should set this.
	AllowHTTP         bool        `json:"allow_http,omitempty"`
	Rules             []ModelRule `json:"rules,omitempty"`
	RequestsPerMinute int         `json:"requests_per_minute,omitempty"`
	RequestsPerDay    int         `json:"requests_per_day,omitempty"`
	QuotaGroup        string      `json:"quota_group,omitempty"`
	Priority          int         `json:"priority,omitempty"` // lower is preferred only as a tiebreaker
}

type Config struct {
	Listen                  string           `json:"listen"`
	TokenEnv                string           `json:"token_env"`
	DataDir                 string           `json:"data_dir"`
	SyncIntervalSeconds     int              `json:"sync_interval_seconds"`
	MaxCatalogAgeSeconds    int              `json:"max_catalog_age_seconds"`
	RequestTimeoutSeconds   int              `json:"request_timeout_seconds"`
	MaxBodyBytes            int64            `json:"max_body_bytes"`
	MaxConcurrent           int              `json:"max_concurrent"`
	MaxAttempts             int              `json:"max_attempts"`
	UseBuiltinFreeProviders bool             `json:"use_builtin_free_providers,omitempty"`
	Providers               []ProviderConfig `json:"providers"`
}

type Offering struct {
	ProviderID   string       `json:"provider_id"`
	ModelID      string       `json:"model_id"`
	CanonicalID  string       `json:"canonical_id"`
	Tier         Tier         `json:"tier"`
	Evidence     string       `json:"evidence,omitempty"`
	Reason       string       `json:"reason,omitempty"`
	VerifiedAt   time.Time    `json:"verified_at,omitempty"`
	FreeUntil    time.Time    `json:"free_until,omitempty"`
	Capabilities Capabilities `json:"capabilities"`
}

func (o Offering) Key() string { return o.ProviderID + "/" + o.ModelID }

type ProviderStatus struct {
	ID           string    `json:"id"`
	LastAttempt  time.Time `json:"last_attempt,omitempty"`
	LastSuccess  time.Time `json:"last_success,omitempty"`
	Error        string    `json:"error,omitempty"`
	Count        int       `json:"count"`
	VerifiedFree int       `json:"verified_free"`
}
type Snapshot struct {
	Offerings []Offering       `json:"offerings"`
	Providers []ProviderStatus `json:"providers"`
}
type Requirements struct {
	Tools, Vision, Reasoning, Structured, Responses bool
	Context                                         int
}
type Attempt struct {
	RequestID       string        `json:"request_id,omitempty"`
	AttemptNumber   int           `json:"attempt_number,omitempty"`
	SelectionReason string        `json:"selection_reason,omitempty"`
	Offering        Offering      `json:"offering"`
	At              time.Time     `json:"at"`
	Success         bool          `json:"success"`
	Status          int           `json:"status"`
	Failure         string        `json:"failure,omitempty"` // provider, key, model, quota, request, canceled
	Duration        time.Duration `json:"duration_ns"`
	TTFB            time.Duration `json:"ttfb_ns"`
	TTFT            time.Duration `json:"ttft_ns,omitempty"`
	OutputTokens    int           `json:"output_tokens,omitempty"`
	RetryAfter      time.Duration `json:"retry_after_ns,omitempty"`
}
