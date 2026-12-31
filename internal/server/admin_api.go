package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"openllmrouter/internal/catalog"
	"openllmrouter/internal/core"
)

func (g *Gateway) listProviders(w http.ResponseWriter, r *http.Request) {
	snap := g.catalog.Snapshot()
	statusMap := map[string]core.ProviderStatus{}
	for _, s := range snap.Providers {
		statusMap[s.ID] = s
	}
	builtins := catalog.Builtins()
	out := make([]object, 0, len(builtins))
	for _, b := range builtins {
		cfg, ok := g.getProviderCfg(b.ID)
		if !ok {
			cfg = catalog.ApplyBuiltinDefaults(core.ProviderConfig{
				ID:        b.ID,
				Discovery: "auto",
			})
		}
		ov, hasOv := g.runtime.getProvider(b.ID)
		keySource := "none"
		hasKey := false
		switch {
		case b.Keyless:
			keySource = "keyless"
			hasKey = true
		case hasOv && strings.TrimSpace(ov.APIKey) != "":
			keySource = "ui"
			hasKey = true
		case cfg.APIKeyEnv != "" && strings.TrimSpace(os.Getenv(cfg.APIKeyEnv)) != "":
			keySource = "env"
			hasKey = true
		}
		st := statusMap[b.ID]
		out = append(out, object{
			"id":                b.ID,
			"name":              b.Name,
			"category":          b.Category,
			"key_url":           b.KeyURL,
			"free_note":         b.FreeNote,
			"base_url":          cfg.BaseURL,
			"requires_base_url": b.BaseURL == "",
			"api_key_env":       b.APIKeyEnv,
			"keyless":           b.Keyless,
			"has_uncensored":    b.HasUncensored,
			"discovery":         b.Discovery,
			"enabled":           cfg.EffectiveEnabled(),
			"authorized":        cfg.Authorized(),
			"has_key":           hasKey,
			"key_source":        keySource,
			"count":             st.Count,
			"verified_free":     st.VerifiedFree,
			"last_attempt":      st.LastAttempt,
			"last_success":      st.LastSuccess,
			"error":             st.Error,
		})
	}
	jsonWrite(w, 200, object{"providers": out})
}

func (g *Gateway) updateProvider(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16384)
	var in struct {
		ID       string  `json:"id"`
		Enabled  *bool   `json:"enabled"`
		APIKey   *string `json:"api_key"`
		ClearKey bool    `json:"clear_key"`
		BaseURL  *string `json:"base_url"`
		Sync     bool    `json:"sync"`
	}
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(&in); err != nil || strings.TrimSpace(in.ID) == "" {
		apiError(w, 400, "invalid_provider", "Invalid provider update payload")
		return
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		apiError(w, 400, "invalid_provider", "Trailing data")
		return
	}
	b, ok := catalog.LookupBuiltin(in.ID)
	if !ok {
		apiError(w, 404, "unknown_provider", "Unknown built-in free provider")
		return
	}
	if in.BaseURL != nil && strings.TrimSpace(*in.BaseURL) != "" {
		bu := strings.TrimSpace(*in.BaseURL)
		if !strings.HasPrefix(bu, "https://") {
			apiError(w, 400, "invalid_base_url", "Provider base_url must use https://")
			return
		}
	}
	var savedOv ProviderOverride
	if err := g.runtime.setProvider(in.ID, func(ov *ProviderOverride) {
		if in.ClearKey {
			ov.APIKey = ""
		} else if in.APIKey != nil {
			k := strings.TrimSpace(*in.APIKey)
			if len(k) > 7 && strings.EqualFold(k[:7], "Bearer ") {
				k = strings.TrimSpace(k[7:])
			}
			k = strings.Trim(k, `"'`)
			if k != "" {
				ov.APIKey = k
			}
		}
		if in.BaseURL != nil {
			ov.BaseURL = strings.TrimSpace(*in.BaseURL)
		}
		if in.Enabled != nil {
			v := *in.Enabled
			ov.Enabled = &v
		} else if in.APIKey != nil && strings.TrimSpace(*in.APIKey) != "" {
			v := true
			ov.Enabled = &v
		}
		savedOv = *ov
	}); err != nil {
		apiError(w, 500, "runtime_write_failed", "Could not persist provider settings")
		return
	}

	resolved, exists := g.getProviderCfg(in.ID)
	if !exists {
		resolved = catalog.ApplyBuiltinDefaults(core.ProviderConfig{
			ID:                 b.ID,
			Discovery:          "auto",
			AutoEnableWithKey:  !b.Keyless,
			TranslateResponses: true,
		})
	}
	if savedOv.BaseURL != "" {
		resolved.BaseURL = savedOv.BaseURL
	}
	resolved.APIKey = savedOv.APIKey
	if savedOv.Enabled != nil {
		resolved.Enabled = *savedOv.Enabled
		if !*savedOv.Enabled {
			resolved.AutoEnableWithKey = false
		}
	}
	if err := g.catalog.UpdateProvider(resolved); err != nil {
		apiError(w, 400, "provider_invalid", err.Error())
		return
	}
	g.setProviderCfg(in.ID, resolved)
	g.routing.UpdateProvider(resolved)

	var syncErr string
	if in.Sync && resolved.EffectiveEnabled() && resolved.Authorized() {
		ctx, cancel := context.WithTimeout(r.Context(), 35*time.Second)
		err := g.catalog.SyncProvider(ctx, in.ID)
		cancel()
		if err != nil {
			syncErr = err.Error()
		}
	}
	jsonWrite(w, 200, object{
		"ok":         true,
		"id":         in.ID,
		"enabled":    resolved.EffectiveEnabled(),
		"authorized": resolved.Authorized(),
		"sync_error": syncErr,
	})
}

func (g *Gateway) getRoutingPolicy(w http.ResponseWriter, r *http.Request) {
	jsonWrite(w, 200, g.runtime.routing())
}

func (g *Gateway) setRoutingPolicy(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
	var in RoutingPolicy
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(&in); err != nil {
		apiError(w, 400, "invalid_routing", "Invalid routing policy JSON")
		return
	}
	if in.Mode == "" {
		in.Mode = "best"
	}
	if in.Mode != "best" && in.Mode != "fast" && in.Mode != "custom" {
		apiError(w, 400, "invalid_routing", "mode must be best, fast, or custom")
		return
	}
	if err := g.runtime.setRouting(in); err != nil {
		apiError(w, 500, "routing_write_failed", "Could not persist routing policy")
		return
	}
	jsonWrite(w, 200, g.runtime.routing())
}

// orderAutoCandidates filters and ranks verified-free offerings for virtual
// models ("auto", "auto:best", "auto:fast") according to the user's policy.
func (g *Gateway) orderAutoCandidates(eligible []core.Offering, virtualModel string, policy RoutingPolicy, req core.Requirements, now time.Time) []core.Offering {
	pinIdx := map[string]int{}
	for i, id := range policy.PinnedModels {
		pinIdx[id] = i
	}
	mode := policy.Mode
	if virtualModel == "auto:best" {
		mode = "best"
	} else if virtualModel == "auto:fast" {
		mode = "fast"
	}

	type scored struct {
		o     core.Offering
		pin   int
		tier  string
		qRank int
		score float64
	}
	var list []scored
	for _, o := range eligible {
		if len(g.routing.Candidates([]core.Offering{o}, o.CanonicalID, req, now)) == 0 {
			continue
		}
		pin := 1_000_000
		if idx, ok := pinIdx[o.CanonicalID]; ok {
			pin = idx
		}
		if mode == "custom" && pin == 1_000_000 {
			continue
		}
		tier, qRank := catalog.ModelQualityRank(o.ModelID)
		sb := g.routing.Explain(o, now)
		list = append(list, scored{o: o, pin: pin, tier: tier, qRank: qRank, score: sb.Score})
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if virtualModel == "auto" && a.pin != b.pin {
			return a.pin < b.pin
		}
		if mode == "fast" {
			aFast := 0
			if a.tier != "fast" {
				aFast = 1
			}
			bFast := 0
			if b.tier != "fast" {
				bFast = 1
			}
			if aFast != bFast {
				return aFast < bFast
			}
			if a.score != b.score {
				return a.score < b.score
			}
			return a.qRank > b.qRank
		}
		// Default "best": highest model quality rank first, then best routing score.
		if a.qRank != b.qRank {
			return a.qRank > b.qRank
		}
		return a.score < b.score
	})
	out := make([]core.Offering, len(list))
	for i, s := range list {
		out[i] = s.o
	}
	return out
}
