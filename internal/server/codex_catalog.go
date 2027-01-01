package server

import (
	"fmt"
	"net/http"
	"sort"
	"strings"

	"openllmrouter/internal/catalog"
	"openllmrouter/internal/core"
)

// groupedModelSummaries aggregates verified-free offerings by CanonicalID so
// one model shows all providers serving it with automatic failover.
func groupedModelSummaries(offerings []core.Offering) []object {
	type group struct {
		canonicalID string
		offerings   []core.Offering
		providers   map[string]bool
		maxContext  int
		caps        core.Capabilities
		tier        string
		score       int
		tags        map[string]bool
	}
	groups := map[string]*group{}
	for _, o := range offerings {
		if o.Tier != core.VerifiedFree {
			continue
		}
		g, ok := groups[o.CanonicalID]
		if !ok {
			tier, score := catalog.ModelQualityRank(o.CanonicalID)
			g = &group{
				canonicalID: o.CanonicalID,
				providers:   map[string]bool{},
				tier:        tier,
				score:       score,
				tags:        map[string]bool{},
			}
			groups[o.CanonicalID] = g
		}
		g.offerings = append(g.offerings, o)
		g.providers[o.ProviderID] = true
		if o.Capabilities.Context > g.maxContext {
			g.maxContext = o.Capabilities.Context
		}
		g.caps.Tools = g.caps.Tools || o.Capabilities.Tools
		g.caps.Vision = g.caps.Vision || o.Capabilities.Vision
		g.caps.Reasoning = g.caps.Reasoning || o.Capabilities.Reasoning
		g.caps.Structured = g.caps.Structured || o.Capabilities.Structured
		g.caps.Responses = g.caps.Responses || o.Capabilities.Responses
		if _, sc := catalog.ModelQualityRank(o.ModelID); sc > g.score {
			g.tier, g.score = catalog.ModelQualityRank(o.ModelID)
		}
		for _, t := range catalog.ModelTags(o.ModelID, o.Capabilities) {
			g.tags[t] = true
		}
		for _, t := range catalog.ModelTags(o.CanonicalID, o.Capabilities) {
			g.tags[t] = true
		}
	}

	out := make([]object, 0, len(groups))
	for _, g := range groups {
		provs := make([]string, 0, len(g.providers))
		for p := range g.providers {
			provs = append(provs, p)
		}
		sort.Strings(provs)
		tags := make([]string, 0, len(g.tags))
		for t := range g.tags {
			tags = append(tags, t)
		}
		sort.Strings(tags)
		g.caps.Context = g.maxContext

		sort.Slice(g.offerings, func(i, j int) bool {
			if g.offerings[i].ProviderID != g.offerings[j].ProviderID {
				return g.offerings[i].ProviderID < g.offerings[j].ProviderID
			}
			return g.offerings[i].ModelID < g.offerings[j].ModelID
		})
		offList := make([]object, 0, len(g.offerings))
		for _, o := range g.offerings {
			offList = append(offList, object{
				"provider_id":  o.ProviderID,
				"model_id":     o.ModelID,
				"canonical_id": o.CanonicalID,
				"capabilities": o.Capabilities,
				"reason":       o.Reason,
			})
		}

		out = append(out, object{
			"canonical_id":   g.canonicalID,
			"providers":      provs,
			"provider_count": len(provs),
			"offerings":      offList,
			"tier":           g.tier,
			"score":          g.score,
			"tags":           tags,
			"max_context":    g.maxContext,
			"capabilities":   g.caps,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		si := out[i]["score"].(int)
		sj := out[j]["score"].(int)
		if si != sj {
			return si > sj
		}
		pi := out[i]["provider_count"].(int)
		pj := out[j]["provider_count"].(int)
		if pi != pj {
			return pi > pj
		}
		return out[i]["canonical_id"].(string) < out[j]["canonical_id"].(string)
	})
	return out
}

func codexEntry(slug, displayName, description string, priority, contextWindow int, vision bool) object {
	if contextWindow <= 0 {
		contextWindow = 65536
	}
	modalities := []string{"text"}
	if vision {
		modalities = []string{"text", "image"}
	}
	return object{
		"slug":                                 slug,
		"display_name":                         displayName,
		"description":                          description,
		"default_reasoning_level":              nil,
		"supported_reasoning_levels":           []any{},
		"shell_type":                           "unified_exec",
		"visibility":                           "list",
		"supported_in_api":                     true,
		"priority":                             priority,
		"additional_speed_tiers":               []string{},
		"service_tiers":                        []any{},
		"availability_nux":                     nil,
		"upgrade":                              nil,
		"include_skills_usage_instructions":    false,
		"include_plugin_usage_instructions":    false,
		"include_apps_usage_instructions":      false,
		"supports_reasoning_summary_parameter": false,
		"default_reasoning_summary":            "none",
		"support_verbosity":                    false,
		"default_verbosity":                    nil,
		"apply_patch_tool_type":                nil,
		"web_search_tool_type":                 "text",
		"truncation_policy":                    object{"mode": "bytes", "limit": 10000},
		"supports_image_detail_original":       false,
		"comp_hash":                            nil,
		"effective_context_window_percent":     95,
		"experimental_supported_tools":         []string{},
		"supports_search_tool":                 false,
		"supports_experimental_context":        false,
		"supports_reasoning_effort_updates":    false,
		"node_repl_auto_review_required":       false,
		"node_repl_disabled":                   false,
		"context_window":                       contextWindow,
		"max_context_window":                   contextWindow,
		"input_modalities":                     modalities,
		"base_instructions":                    codexBaseInstructions,
	}
}

func (g *Gateway) buildCodexCatalog(available []core.Offering) object {
	modes := g.allAutoModes()
	models := make([]object, 0, len(modes)+len(available))

	priority := 1
	for _, m := range modes {
		maxCtx := 0
		matched := 0
		for _, o := range available {
			if !matchesAutoModeOffering(m, o) {
				continue
			}
			matched++
			if o.Capabilities.Context > maxCtx {
				maxCtx = o.Capabilities.Context
			}
		}
		if maxCtx <= 0 {
			maxCtx = 128000
		}
		desc := m.Description
		if matched > 0 {
			desc = fmt.Sprintf("%s (%d matching offerings)", m.Description, matched)
		}
		models = append(models, codexEntry(m.ModelID(), m.Name, desc, priority, maxCtx, true))
		priority++
	}

	grouped := groupedModelSummaries(available)
	for _, gm := range grouped {
		id := gm["canonical_id"].(string)
		provs := gm["providers"].([]string)
		maxCtx := gm["max_context"].(int)
		caps := gm["capabilities"].(core.Capabilities)
		desc := fmt.Sprintf("Free via %d provider(s): %s", len(provs), strings.Join(provs, ", "))
		models = append(models, codexEntry(id, id, desc, 99, maxCtx, caps.Vision))
	}

	return object{"models": models}
}

func (g *Gateway) codexCatalog(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", `attachment; filename="olr-models.json"`)
	}
	jsonWrite(w, 200, g.buildCodexCatalog(g.available()))
}
