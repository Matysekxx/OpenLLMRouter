package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"net/http/httptrace"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"openllmrouter/internal/catalog"
	"openllmrouter/internal/core"
	"openllmrouter/internal/routing"
	"openllmrouter/internal/web"
)

type Gateway struct {
	cfg         core.Config
	catalog     *catalog.Manager
	routing     *routing.Engine
	client      *http.Client
	provMu      sync.RWMutex
	providers   map[string]core.ProviderConfig
	token       [32]byte
	sem         chan struct{}
	syncSem     chan struct{}
	handler     http.Handler
	preferences *preferenceStore
	runtime     *runtimeStore
	affinity    *affinityStore
}

func New(cfg core.Config, cat *catalog.Manager, router *routing.Engine, client *http.Client) (*Gateway, error) {
	if e := cfg.Validate(); e != nil {
		return nil, e
	}
	token := os.Getenv(cfg.TokenEnv)
	if len(token) < 16 {
		return nil, fmt.Errorf("%s must contain an access token of at least 16 characters", cfg.TokenEnv)
	}
	expanded := catalog.ExpandBuiltinProviders(cfg)
	g := &Gateway{cfg: expanded, catalog: cat, routing: router, client: client, token: sha256.Sum256([]byte(token)), providers: map[string]core.ProviderConfig{}, sem: make(chan struct{}, cfg.MaxConcurrent), syncSem: make(chan struct{}, 1)}
	pref, e := openPreferences(cfg.DataDir)
	if e != nil {
		return nil, e
	}
	rt, e := openRuntimeStore(cfg.DataDir)
	if e != nil {
		return nil, e
	}
	g.preferences = pref
	g.runtime = rt
	g.affinity = newAffinity()
	for _, p := range expanded.Providers {
		resolved := catalog.ApplyBuiltinDefaults(p)
		if ov, ok := rt.getProvider(p.ID); ok {
			if ov.BaseURL != "" {
				resolved.BaseURL = ov.BaseURL
			}
			if ov.APIKey != "" {
				resolved.APIKey = ov.APIKey
			}
			if ov.Enabled != nil {
				resolved.Enabled = *ov.Enabled
				if !*ov.Enabled {
					resolved.AutoEnableWithKey = false
				}
			}
			_ = cat.UpdateProvider(resolved)
		}
		g.providers[p.ID] = resolved
		router.UpdateProvider(resolved)
	}
	// Apply overrides for providers that weren't in expanded (e.g. cloudflare once base_url is saved in UI)
	for _, b := range catalog.Builtins() {
		if _, exists := g.providers[b.ID]; exists {
			continue
		}
		if ov, ok := rt.getProvider(b.ID); ok && ov.BaseURL != "" {
			resolved := catalog.ApplyBuiltinDefaults(core.ProviderConfig{
				ID:                 b.ID,
				BaseURL:            ov.BaseURL,
				APIKey:             ov.APIKey,
				Discovery:          "auto",
				AutoEnableWithKey:  !b.Keyless,
				TranslateResponses: true,
			})
			if ov.Enabled != nil {
				resolved.Enabled = *ov.Enabled
			}
			if err := cat.UpdateProvider(resolved); err == nil {
				g.providers[b.ID] = resolved
				router.UpdateProvider(resolved)
			}
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { jsonWrite(w, 200, object{"status": "ok"}) })
	mux.HandleFunc("GET /readyz", g.ready)
	mux.Handle("GET /v1/models", g.auth(http.HandlerFunc(g.models)))
	mux.Handle("POST /v1/chat/completions", g.auth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { g.generate(w, r, false) })))
	mux.Handle("POST /v1/responses", g.auth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { g.generate(w, r, true) })))
	mux.Handle("GET /admin/state", g.auth(http.HandlerFunc(g.state)))
	mux.Handle("GET /admin/config", g.auth(http.HandlerFunc(g.configView)))
	mux.Handle("GET /admin/export", g.auth(http.HandlerFunc(g.export)))
	mux.Handle("POST /admin/sync", g.auth(http.HandlerFunc(g.sync)))
	mux.Handle("POST /admin/preference", g.auth(http.HandlerFunc(g.setPreference)))
	mux.Handle("GET /admin/providers", g.auth(http.HandlerFunc(g.listProviders)))
	mux.Handle("POST /admin/providers", g.auth(http.HandlerFunc(g.updateProvider)))
	mux.Handle("GET /admin/routing", g.auth(http.HandlerFunc(g.getRoutingPolicy)))
	mux.Handle("POST /admin/routing", g.auth(http.HandlerFunc(g.setRoutingPolicy)))
	mux.Handle("GET /admin/auto-modes", g.auth(http.HandlerFunc(g.listAutoModes)))
	mux.Handle("POST /admin/auto-modes", g.auth(http.HandlerFunc(g.saveAutoMode)))
	mux.Handle("DELETE /admin/auto-modes/{id}", g.auth(http.HandlerFunc(g.deleteAutoMode)))
	mux.Handle("GET /v1/codex/models", g.auth(http.HandlerFunc(g.codexCatalog)))
	mux.Handle("GET /admin/codex-catalog", g.auth(http.HandlerFunc(g.codexCatalog)))
	ui, e := web.New()
	if e != nil {
		return nil, e
	}
	mux.Handle("/dashboard/", ui)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/dashboard/", 302) })
	g.handler = mux
	return g, nil
}
func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	g.handler.ServeHTTP(w, r)
}
func jsonWrite(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func apiError(w http.ResponseWriter, status int, code, message string) {
	kind := "invalid_request_error"
	if status == 429 {
		kind = "rate_limit_error"
	} else if status >= 500 {
		kind = "api_error"
	} else if status == 401 {
		kind = "authentication_error"
	}
	jsonWrite(w, status, object{"error": object{"message": message, "type": kind, "code": code, "param": nil}})
}
func (g *Gateway) auth(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a := r.Header.Get("Authorization")
		if !strings.HasPrefix(a, "Bearer ") || len(a) > 8192 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			apiError(w, 401, "invalid_api_key", "Valid router bearer token required")
			return
		}
		v := sha256.Sum256([]byte(strings.TrimPrefix(a, "Bearer ")))
		if subtle.ConstantTimeCompare(v[:], g.token[:]) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			apiError(w, 401, "invalid_api_key", "Valid router bearer token required")
			return
		}
		h.ServeHTTP(w, r)
	})
}
func (g *Gateway) available() []core.Offering { return g.catalog.Available(time.Now()) }
func (g *Gateway) getProviderCfg(id string) (core.ProviderConfig, bool) {
	g.provMu.RLock()
	defer g.provMu.RUnlock()
	p, ok := g.providers[id]
	return p, ok
}
func (g *Gateway) setProviderCfg(id string, p core.ProviderConfig) {
	g.provMu.Lock()
	g.providers[id] = p
	g.provMu.Unlock()
}
func (g *Gateway) modelList() []any {
	set := map[string]bool{}
	for _, o := range g.available() {
		set[o.CanonicalID] = true
	}
	ids := []string{}
	for id := range set {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	models := make([]any, 0, len(ids)+16)
	if len(ids) > 0 && g.cfg.UseBuiltinFreeProviders {
		for _, m := range g.allAutoModes() {
			models = append(models, object{"id": m.ModelID(), "object": "model", "created": 0, "owned_by": "open-llm-router"})
		}
	}
	for _, id := range ids {
		models = append(models, object{"id": id, "object": "model", "created": 0, "owned_by": "open-llm-router"})
	}
	return models
}
func (g *Gateway) models(w http.ResponseWriter, r *http.Request) {
	jsonWrite(w, 200, object{"object": "list", "data": g.modelList()})
}
func (g *Gateway) ready(w http.ResponseWriter, r *http.Request) {
	if len(g.available()) == 0 || g.routing.PersistenceError() != "" {
		jsonWrite(w, 503, object{"status": "not_ready"})
		return
	}
	jsonWrite(w, 200, object{"status": "ready"})
}
func (g *Gateway) state(w http.ResponseWriter, r *http.Request) {
	snap := g.catalog.Snapshot()
	avail := g.available()
	ranks := map[string]object{}
	for _, o := range snap.Offerings {
		tier, score := catalog.ModelQualityRank(o.ModelID)
		ranks[o.CanonicalID] = object{"tier": tier, "score": score}
	}
	jsonWrite(w, 200, object{
		"snapshot":         snap,
		"stats":            g.routing.Stats(),
		"history":          g.routing.History(),
		"available_models": g.modelList(),
		"grouped_models":   groupedModelSummaries(snap.Offerings),
		"auto_modes":       g.autoModeSummaries(avail),
		"preferences":      g.preferences.snapshot(),
		"routing_policy":   g.runtime.routing(),
		"quality_ranks":    ranks,
	})
}
func (g *Gateway) export(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Disposition", `attachment; filename="olr-statistics.json"`)
	g.state(w, r)
}
func (g *Gateway) configView(w http.ResponseWriter, r *http.Request) {
	p := []any{}
	for _, provider := range g.cfg.Providers {
		resolved, ok := g.getProviderCfg(provider.ID)
		if !ok {
			resolved = provider
		}
		p = append(p, object{
			"id":                     resolved.ID,
			"enabled":                resolved.EffectiveEnabled(),
			"auto_enable_with_key":   resolved.AutoEnableWithKey,
			"discovery":              resolved.Discovery,
			"key_configured":         resolved.Authorized(),
			"requires_key":           resolved.APIKeyEnv != "",
			"api_key_env":            resolved.APIKeyEnv,
			"translate_responses":    resolved.TranslateResponses,
			"force_single_tool_call": resolved.ForceSingleToolCall,
			"unknown_context_limit":  resolved.UnknownContextLimit,
			"priority":               resolved.Priority,
			"requests_per_minute":    resolved.RequestsPerMinute,
			"requests_per_day":       resolved.RequestsPerDay,
		})
	}
	jsonWrite(w, 200, object{"listen": g.cfg.Listen, "sync_interval_seconds": g.cfg.SyncIntervalSeconds, "max_catalog_age_seconds": g.cfg.MaxCatalogAgeSeconds, "request_timeout_seconds": g.cfg.RequestTimeoutSeconds, "max_body_bytes": g.cfg.MaxBodyBytes, "max_concurrent": g.cfg.MaxConcurrent, "max_attempts": g.cfg.MaxAttempts, "providers": p, "builtin_provider_count": len(catalog.Builtins()), "strict_free_only": true})
}
func (g *Gateway) sync(w http.ResponseWriter, r *http.Request) {
	select {
	case g.syncSem <- struct{}{}:
		defer func() { <-g.syncSem }()
	default:
		apiError(w, 429, "sync_in_progress", "Synchronization already running")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	if e := g.catalog.Sync(ctx); e != nil {
		apiError(w, 502, "sync_incomplete", "Some provider synchronizations failed; inspect provider status")
		return
	}
	jsonWrite(w, 200, object{"status": "synchronized", "snapshot": g.catalog.Snapshot()})
}
func retryAfter(h string, now time.Time) time.Duration {
	if h == "" {
		return 0
	}
	var d time.Duration
	if n, e := strconv.ParseInt(strings.TrimSpace(h), 10, 64); e == nil {
		if n < 0 {
			return 0
		}
		if n > int64(math.MaxInt64)/int64(time.Second) {
			return time.Duration(math.MaxInt64)
		}
		d = time.Duration(n) * time.Second
	} else if t, e := http.ParseTime(h); e == nil {
		d = t.Sub(now)
	}
	if d < 0 {
		return 0
	}

	return d
}
func classify(status int) (string, bool) {
	switch {
	case status == 401 || status == 403:
		return "key", true
	case status == 404:
		return "model", true
	case status == 429 || status == 402:
		return "quota", true
	case status == 408 || status == 425 || status >= 500:
		return "provider", true
	default:
		return "request", false
	}
}
func (g *Gateway) generate(w http.ResponseWriter, r *http.Request, responses bool) {
	maxAttempts := g.cfg.MaxAttempts
	if h := r.Header.Get("X-OLR-Max-Attempts"); h != "" {
		n, e := strconv.Atoi(h)
		if e != nil || n < 1 || n > maxAttempts {
			apiError(w, 400, "invalid_attempt_limit", "Attempt cap must be positive and no greater than router configuration")
			return
		}
		maxAttempts = n
	}
	id := uid("req_")
	w.Header().Set("X-Request-ID", id)
	select {
	case g.sem <- struct{}{}:
		defer func() { <-g.sem }()
	default:
		w.Header().Set("Retry-After", "1")
		apiError(w, 429, "router_busy", "Router concurrency limit reached")
		return
	}
	if ct, _, e := mime.ParseMediaType(r.Header.Get("Content-Type")); e != nil || ct != "application/json" {
		apiError(w, 415, "invalid_content_type", "application/json is required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, g.cfg.MaxBodyBytes)
	raw, e := io.ReadAll(r.Body)
	if e != nil {
		var max *http.MaxBytesError
		if errors.As(e, &max) {
			apiError(w, 413, "request_too_large", "Request exceeds configured limit")
		} else {
			apiError(w, 400, "invalid_body", "Cannot read request body")
		}
		return
	}
	p, e := parseRequest(raw, responses)
	if e != nil {
		apiError(w, 400, "invalid_request", e.Error())
		return
	}
	// Never route a synthetic or stateful conversation to a different checkpoint.
	pin, ok := g.affinity.lookup(p.affinityKeys, p.model)
	if !ok {
		apiError(w, 400, "reasoning_affinity_unknown", "Prior reasoning is not recognized or expired; resend visible history without opaque reasoning")
		return
	}
	available := g.available()
	autoMode, isAuto := g.lookupAutoMode(p.model)
	policy := g.runtime.routing()
	disabled := map[string]bool{}
	for _, d := range policy.DisabledModels {
		disabled[d] = true
	}
	matching := false
	eligible := make([]core.Offering, 0, len(available))
	for _, o := range available {
		if !isAuto && o.CanonicalID != p.model {
			continue
		}
		if isAuto && p.model == "auto" && disabled[o.CanonicalID] {
			continue
		}
		if isAuto && !matchesAutoModeOffering(autoMode, o) {
			continue
		}
		matching = true
		if pin.ProviderID != "" && (pin.ProviderID != o.ProviderID || pin.ModelID != o.ModelID) {
			continue
		}
		cfg, _ := g.getProviderCfg(o.ProviderID)
		if responses && !o.Capabilities.Responses && (!cfg.TranslateResponses || p.bridgeError != nil) {
			continue
		}
		eligible = append(eligible, o)
	}
	if !matching {
		apiError(w, 404, "model_not_found", "Model is not currently verified and available in the free catalog")
		return
	}
	if len(eligible) == 0 && pin.ProviderID != "" {
		apiError(w, 503, "reasoning_endpoint_unavailable", "Original endpoint for opaque reasoning is no longer available; cross-provider replay is unsafe")
		return
	}
	if len(eligible) == 0 && responses && p.bridgeError != nil {
		apiError(w, 400, "unsupported_responses_request", p.bridgeError.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), g.cfg.Timeout())
	defer cancel()
	if deadline, ok := ctx.Deadline(); ok {
		_ = http.NewResponseController(w).SetWriteDeadline(deadline.Add(2 * time.Second))
	}
	var candidates []core.Offering
	if isAuto {
		candidates = g.filterAndRankAutoMode(autoMode, eligible, p.req, time.Now())
	} else {
		candidates = g.routing.Candidates(eligible, p.model, p.req, time.Now())
	}
	if len(candidates) == 0 {
		apiError(w, 503, "no_eligible_endpoint", "No free endpoint currently meets the capabilities, context, health or quota requirements")
		return
	}
	attempted := 0
	if !isAuto {
		candidates = g.preferences.order(p.model, candidates)
	}
	for _, o := range candidates {
		if ctx.Err() != nil || attempted >= maxAttempts {
			break
		}
		// Refresh the exact offering just before every reservation; a catalog refresh
		// may have removed it or discovered a price/capability change.
		fresh := false
		for _, current := range g.available() {
			if current.ProviderID == o.ProviderID && current.ModelID == o.ModelID && current.CanonicalID == o.CanonicalID {
				o = current
				fresh = true
				break
			}
		}
		if !fresh {
			continue
		}
		cfg, ok := g.getProviderCfg(o.ProviderID)
		if !ok || !cfg.Authorized() {
			continue
		}
		if responses && !o.Capabilities.Responses && (!cfg.TranslateResponses || p.bridgeError != nil) {
			continue
		}
		if len(g.routing.Candidates([]core.Offering{o}, o.CanonicalID, p.req, time.Now())) == 0 {
			continue
		}
		reason := g.preferenceReason(o.CanonicalID, o)
		if isAuto {
			tier, score := catalog.ModelQualityRank(o.ModelID)
			reason = fmt.Sprintf("auto (%s): %s rank %d -> %s", p.model, tier, score, o.Key())
		}
		if pin.ProviderID != "" {
			reason = "native opaque reasoning pinned to original endpoint"
		}
		if !g.routing.Reserve(o, time.Now()) {
			continue
		}
		attempted++
		a := core.Attempt{Offering: o, RequestID: id, AttemptNumber: attempted, SelectionReason: reason}
		start := time.Now()
		bridge := responses && !o.Capabilities.Responses
		path := "chat/completions"
		if responses && !bridge {
			path = "responses"
		}
		data := p.body
		if bridge {
			data = p.bridge
		}
		reqBody := withModel(data, o.ModelID)
		if cfg.ForceSingleToolCall {
			reqBody = withSingleToolCall(reqBody)
		}
		upstream, e := http.NewRequestWithContext(ctx, http.MethodPost, cfg.APIURL(path), strings.NewReader(string(reqBody)))
		if e != nil {
			a.Failure = "provider"
			g.record(a, start)
			continue
		}
		upstream.Header.Set("Content-Type", "application/json")
		if p.stream {
			upstream.Header.Set("Accept", "text/event-stream")
		} else {
			upstream.Header.Set("Accept", "application/json")
		}
		for k, v := range cfg.ExtraHeaders {
			upstream.Header.Set(k, v)
		}
		if key := cfg.Key(); key != "" {
			upstream.Header.Set("Authorization", "Bearer "+key)
		}
		// Upstream extensions are never copied from client HTTP headers.
		var firstByte atomic.Int64
		trace := &httptrace.ClientTrace{GotFirstResponseByte: func() { firstByte.CompareAndSwap(0, int64(time.Since(start))) }}
		upstream = upstream.WithContext(httptrace.WithClientTrace(upstream.Context(), trace))
		res, e := g.client.Do(upstream)
		if e != nil {
			if ctx.Err() != nil {
				a.Failure = "canceled"
			} else {
				a.Failure = "provider"
			}
			g.record(a, start)
			if ctx.Err() != nil {
				break
			}
			continue
		}
		a.TTFB = time.Duration(firstByte.Load())
		a.Status = res.StatusCode
		a.RetryAfter = retryAfter(res.Header.Get("Retry-After"), time.Now())
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			a.Failure, _ = classify(res.StatusCode)
			_, retry := classify(res.StatusCode)
			_ = res.Body.Close()
			g.record(a, start)
			if retry {
				continue
			}
			status := res.StatusCode
			if status < 400 || status > 499 {
				status = 502
			}
			apiError(w, status, "upstream_rejected_request", "The upstream rejected this request; no provider error body is exposed")
			return
		}
		if p.stream {
			s := streamResponse(w, res, p, p.model, bridge, &a, start)
			_ = res.Body.Close()
			a.Success = s.err == nil
			if a.Success && responses && !bridge {
				g.affinity.remember(s.affinities, o)
			}
			if !a.Success {
				if ctx.Err() != nil {
					a.Failure = "canceled"
				} else {
					a.Failure = "provider"
				}
			}
			g.record(a, start)
			if s.committed {
				return
			}
			if ctx.Err() != nil {
				break
			}
			continue
		}
		payload, e := io.ReadAll(io.LimitReader(res.Body, (32<<20)+1))
		_ = res.Body.Close()
		if e != nil || len(payload) > 32<<20 {
			a.Failure = "provider"
			g.record(a, start)
			continue
		}
		if bridge {
			payload, a.OutputTokens, e = bridgeNonStream(payload, p.model, p.body)
		} else {
			var obj object
			obj, e = parseObject(payload)
			if e == nil {
				if obj["error"] != nil {
					e = errors.New("upstream JSON error")
				}
				if responses {
					if stringField(obj, "object") != "response" || obj["output"] == nil || stringField(obj, "status") == "failed" || stringField(obj, "status") == "in_progress" {
						e = errors.New("invalid Responses object")
					}
				} else if obj["choices"] == nil {
					e = errors.New("invalid chat completion")
				}
				observeUsage(obj, &a)
				if e == nil && responses {
					g.affinity.remember(reasoningKeys(obj["output"]), o)
				}
			}
		}
		if e != nil {
			a.Failure = "provider"
			g.record(a, start)
			continue
		}
		a.Success = true
		g.record(a, start)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-OLR-Provider", o.ProviderID)
		w.WriteHeader(200)
		_, _ = w.Write(payload)
		return
	}
	if r.Context().Err() != nil {
		return
	}
	if ctx.Err() != nil {
		apiError(w, 504, "request_timeout", "Overall routing deadline exceeded")
		return
	}
	if attempted == 0 {
		apiError(w, 429, "no_quota", "All eligible endpoints are currently unavailable or out of quota")
		return
	}
	apiError(w, 503, "upstreams_unavailable", "All eligible free endpoints failed before a response was committed")
}
func (g *Gateway) record(a core.Attempt, start time.Time) {
	a.At = time.Now()
	a.Duration = time.Since(start)
	g.routing.Record(a)
}
