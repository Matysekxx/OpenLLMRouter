package server

import (
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"openllmrouter/internal/catalog"
	"openllmrouter/internal/core"
)

// AutoMode defines a virtual routing model ("auto" or "auto:<id>") that
// dynamically selects and fails over across matching free models/providers.
type AutoMode struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Description   string   `json:"description,omitempty"`
	Builtin       bool     `json:"builtin,omitempty"`
	Strategy      string   `json:"strategy"` // "quality", "speed", "manual"
	Providers     []string `json:"providers,omitempty"`
	RequireTools  bool     `json:"require_tools,omitempty"`
	RequireVision bool     `json:"require_vision,omitempty"`
	RequireReason bool     `json:"require_reasoning,omitempty"`
	MinContext    int      `json:"min_context,omitempty"`
	IncludeTerms  []string `json:"include_terms,omitempty"`
	ExcludeTerms  []string `json:"exclude_terms,omitempty"`
	Models        []string `json:"models,omitempty"`
}

func cloneAutoMode(m AutoMode) AutoMode {
	m.Providers = slices.Clone(m.Providers)
	m.IncludeTerms = slices.Clone(m.IncludeTerms)
	m.ExcludeTerms = slices.Clone(m.ExcludeTerms)
	m.Models = slices.Clone(m.Models)
	return m
}

func (m AutoMode) ModelID() string {
	if m.ID == "" {
		return "auto"
	}
	return "auto:" + m.ID
}

var modeSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
var reservedModeIDs = map[string]bool{
	"best": true, "coding": true, "reasoning": true,
	"fast": true, "vision": true, "uncensored": true,
}

func builtinAutoModes(policy RoutingPolicy) []AutoMode {
	defStrat := "quality"
	if policy.Mode == "fast" {
		defStrat = "speed"
	} else if policy.Mode == "custom" {
		defStrat = "manual"
	}
	return []AutoMode{
		{
			ID:          "",
			Name:        "Auto (Smart Default)",
			Description: "Follows your global routing policy and pinned models with cross-provider failover.",
			Builtin:     true,
			Strategy:    defStrat,
			Models:      slices.Clone(policy.PinnedModels),
		},
		{
			ID:          "best",
			Name:        "Flagship & Best",
			Description: "Routes to the strongest and newest frontier free models available.",
			Builtin:     true,
			Strategy:    "quality",
		},
		{
			ID:           "coding",
			Name:         "Coding & Agents",
			Description:  "Prefers top code-capable and agentic free models (Coder, Devstral, DeepSeek, Qwen, GLM, Kimi).",
			Builtin:      true,
			Strategy:     "quality",
			IncludeTerms: []string{"coder", "devstral", "codestral", "deepseek", "qwen3", "qwen4", "kimi", "gpt-oss-120b", "mistral-large", "glm-5", "glm-4.7", "gemini-2.5-flash", "gemini-3", "llama-3.3-70b", "llama-4"},
		},
		{
			ID:            "reasoning",
			Name:          "Deep Reasoning",
			Description:   "Routes to thinking & reasoning models (R1, QwQ, Magistral, Cogito, GLM-5, DeepSeek V4).",
			Builtin:       true,
			Strategy:      "quality",
			IncludeTerms:  []string{"-r1", "r1-", "qwq", "thinking", "reasoning", "magistral", "cogito", "glm-5", "deepseek-v4"},
			RequireReason: false,
		},
		{
			ID:          "fast",
			Name:        "Fast & Lightweight",
			Description: "Optimizes for lowest latency and quick responses across lightweight models.",
			Builtin:     true,
			Strategy:    "speed",
		},
		{
			ID:           "vision",
			Name:         "Vision & Multimodal",
			Description:  "Routes only to image-capable / multimodal free models.",
			Builtin:      true,
			Strategy:     "quality",
			IncludeTerms: []string{"-vl", "vl-", "vision", "pixtral", "gemma-4", "gemma4", "gemini", "llama-4"},
		},
		{
			ID:           "uncensored",
			Name:         "Uncensored & Unrestricted",
			Description:  "Routes to uncensored, abliterated, Venice, Dolphin, Hermes & creative roleplay free models.",
			Builtin:      true,
			Strategy:     "quality",
			IncludeTerms: []string{"dolphin", "venice", "hermes", "uncensored", "abliterated", "stheno", "euryale", "nevoria", "sapphira", "magnum", "mythomax", "midnight", "rocinante", "violet-lotus", "lumimaid", "noromaid", "unfiltered"},
		},
	}
}

func (g *Gateway) allAutoModes() []AutoMode {
	policy := g.runtime.routing()
	out := builtinAutoModes(policy)
	out = append(out, g.runtime.customModes()...)
	return out
}

func (g *Gateway) lookupAutoMode(model string) (AutoMode, bool) {
	if model == "auto" {
		modes := builtinAutoModes(g.runtime.routing())
		return modes[0], true
	}
	if !strings.HasPrefix(model, "auto:") {
		return AutoMode{}, false
	}
	id := strings.TrimPrefix(model, "auto:")
	for _, m := range g.allAutoModes() {
		if m.ID == id {
			return m, true
		}
	}
	return AutoMode{}, false
}

func matchesAutoModeOffering(m AutoMode, o core.Offering) bool {
	if len(m.Providers) > 0 && !slices.Contains(m.Providers, o.ProviderID) {
		return false
	}
	if m.RequireTools && !o.Capabilities.Tools {
		return false
	}
	if m.RequireVision && !o.Capabilities.Vision {
		return false
	}
	if m.RequireReason && !o.Capabilities.Reasoning {
		return false
	}
	if m.MinContext > 0 && o.Capabilities.Context < m.MinContext {
		return false
	}
	hay := strings.ToLower(o.CanonicalID + " " + o.ModelID + " " + o.ProviderID)
	for _, ex := range m.ExcludeTerms {
		ex = strings.ToLower(strings.TrimSpace(ex))
		if ex != "" && strings.Contains(hay, ex) {
			return false
		}
	}
	if len(m.IncludeTerms) > 0 {
		matched := false
		if m.ID == "reasoning" && o.Capabilities.Reasoning {
			matched = true
		}
		if m.ID == "vision" && o.Capabilities.Vision {
			matched = true
		}
		if !matched {
			for _, inc := range m.IncludeTerms {
				inc = strings.ToLower(strings.TrimSpace(inc))
				if inc != "" && strings.Contains(hay, inc) {
					matched = true
					break
				}
			}
		}
		if !matched {
			return false
		}
	}
	if m.Strategy == "manual" && len(m.Models) > 0 {
		if !slices.Contains(m.Models, o.CanonicalID) && !slices.Contains(m.Models, o.Key()) {
			return false
		}
	}
	return true
}

func (g *Gateway) filterAndRankAutoMode(mode AutoMode, eligible []core.Offering, req core.Requirements, now time.Time) []core.Offering {
	pinIdx := map[string]int{}
	for i, id := range mode.Models {
		pinIdx[id] = i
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
		if !matchesAutoModeOffering(mode, o) {
			continue
		}
		if len(g.routing.Candidates([]core.Offering{o}, o.CanonicalID, req, now)) == 0 {
			continue
		}
		pin := 1_000_000
		if idx, ok := pinIdx[o.CanonicalID]; ok {
			pin = idx
		} else if idx, ok := pinIdx[o.Key()]; ok {
			pin = idx
		}
		tier, qRank := catalog.ModelQualityRank(o.ModelID)
		sb := g.routing.Explain(o, now)
		list = append(list, scored{o: o, pin: pin, tier: tier, qRank: qRank, score: sb.Score})
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.pin != b.pin {
			return a.pin < b.pin
		}
		if mode.Strategy == "speed" {
			af, bf := 1, 1
			if a.tier == "fast" {
				af = 0
			}
			if b.tier == "fast" {
				bf = 0
			}
			if af != bf {
				return af < bf
			}
			if a.score != b.score {
				return a.score < b.score
			}
			return a.qRank > b.qRank
		}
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

func (g *Gateway) autoModeSummaries(available []core.Offering) []object {
	modes := g.allAutoModes()
	out := make([]object, 0, len(modes))
	for _, m := range modes {
		modelSet := map[string]bool{}
		provSet := map[string]bool{}
		modelProvCounts := map[string]map[string]bool{}
		for _, o := range available {
			if !matchesAutoModeOffering(m, o) {
				continue
			}
			modelSet[o.CanonicalID] = true
			provSet[o.ProviderID] = true
			if modelProvCounts[o.CanonicalID] == nil {
				modelProvCounts[o.CanonicalID] = map[string]bool{}
			}
			modelProvCounts[o.CanonicalID][o.ProviderID] = true
		}
		type prevItem struct {
			id    string
			score int
			provs int
		}
		var prev []prevItem
		for id, ps := range modelProvCounts {
			_, sc := catalog.ModelQualityRank(id)
			prev = append(prev, prevItem{id: id, score: sc, provs: len(ps)})
		}
		sort.Slice(prev, func(i, j int) bool {
			if prev[i].score != prev[j].score {
				return prev[i].score > prev[j].score
			}
			if prev[i].provs != prev[j].provs {
				return prev[i].provs > prev[j].provs
			}
			return prev[i].id < prev[j].id
		})
		preview := make([]object, 0, 6)
		for i := 0; i < len(prev) && i < 6; i++ {
			preview = append(preview, object{"id": prev[i].id, "providers": prev[i].provs})
		}
		out = append(out, object{
			"id":                      m.ID,
			"model_id":                m.ModelID(),
			"name":                    m.Name,
			"description":             m.Description,
			"builtin":                 m.Builtin,
			"strategy":                m.Strategy,
			"providers":               m.Providers,
			"require_tools":           m.RequireTools,
			"require_vision":          m.RequireVision,
			"require_reasoning":       m.RequireReason,
			"min_context":             m.MinContext,
			"include_terms":           m.IncludeTerms,
			"exclude_terms":           m.ExcludeTerms,
			"models":                  m.Models,
			"matched_models_count":    len(modelSet),
			"matched_providers_count": len(provSet),
			"preview_models":          preview,
		})
	}
	return out
}

func (g *Gateway) listAutoModes(w http.ResponseWriter, r *http.Request) {
	jsonWrite(w, 200, object{"modes": g.autoModeSummaries(g.available())})
}

func (g *Gateway) saveAutoMode(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 128<<10)
	var in AutoMode
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(&in); err != nil {
		apiError(w, 400, "invalid_mode", "Invalid auto mode JSON")
		return
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		apiError(w, 400, "invalid_mode", "Trailing data")
		return
	}
	in.ID = strings.ToLower(strings.TrimSpace(in.ID))
	in.ID = strings.TrimPrefix(in.ID, "auto:")
	if !modeSlugRe.MatchString(in.ID) {
		apiError(w, 400, "invalid_mode_id", "Mode ID must match ^[a-z0-9][a-z0-9_-]{0,31}$")
		return
	}
	if reservedModeIDs[in.ID] {
		apiError(w, 400, "reserved_mode_id", "Cannot overwrite a built-in auto mode ID; choose a new slug")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		in.Name = in.ID
	}
	if in.Strategy != "quality" && in.Strategy != "speed" && in.Strategy != "manual" {
		in.Strategy = "quality"
	}
	in.Providers = dedupeStrings(in.Providers, 64)
	in.IncludeTerms = dedupeStrings(in.IncludeTerms, 64)
	in.ExcludeTerms = dedupeStrings(in.ExcludeTerms, 64)
	in.Models = dedupeStrings(in.Models, 128)
	if err := g.runtime.upsertCustomMode(in); err != nil {
		apiError(w, 500, "mode_write_failed", "Could not persist custom auto mode")
		return
	}
	jsonWrite(w, 200, object{"ok": true, "model_id": in.ModelID(), "modes": g.autoModeSummaries(g.available())})
}

func (g *Gateway) deleteAutoMode(w http.ResponseWriter, r *http.Request) {
	id := strings.ToLower(strings.TrimSpace(r.PathValue("id")))
	id = strings.TrimPrefix(id, "auto:")
	if id == "" || reservedModeIDs[id] {
		apiError(w, 400, "invalid_mode_id", "Cannot delete a built-in auto mode")
		return
	}
	ok, err := g.runtime.deleteCustomMode(id)
	if err != nil {
		apiError(w, 500, "mode_delete_failed", "Could not delete custom auto mode")
		return
	}
	if !ok {
		apiError(w, 404, "mode_not_found", "Custom auto mode not found")
		return
	}
	jsonWrite(w, 200, object{"ok": true, "modes": g.autoModeSummaries(g.available())})
}
