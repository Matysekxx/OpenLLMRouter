package catalog

import (
	"regexp"
	"strings"

	"openllmrouter/internal/core"
)

var (
	multiDashRe           = regexp.MustCompile(`-{2,}`)
	verUnderscRe          = regexp.MustCompile(`(\d)_(\d)`)
	trailingStripSuffixes = []string{
		"-instruct", "-it", "-chat", "-versatile", "-instant",
		"-fp8-fast", "-fp8", "-bf16", "-int8", "-awq", "-gguf",
		"-hf", "-latest", "-03-2025", "-08-2025", "-08-2024",
		"-2506", "-2507", "-2512", "-turbo",
	}
	familyReplacements = []struct {
		old string
		new string
	}{
		{"meta-llama-", "llama-"},
		{"gemma4-", "gemma-4-"},
		{"gemma3-", "gemma-3-"},
		{"gemma2-", "gemma-2-"},
		{"llama3.3-", "llama-3.3-"},
		{"llama3.2-", "llama-3.2-"},
		{"llama3.1-", "llama-3.1-"},
		{"llama3-", "llama-3-"},
		{"qwen-3-", "qwen3-"},
		{"qwen-2.5-", "qwen2.5-"},
	}
)

// NormalizeCanonicalID maps provider-specific model IDs representing the same
// underlying model checkpoint into one shared canonical ID so multiple
// providers stack under a single model with automatic failover.
func NormalizeCanonicalID(modelID string) string {
	raw := strings.ToLower(strings.TrimSpace(modelID))
	if raw == "" {
		return ""
	}
	s := raw

	// Strip common leading prefixes
	for _, pfx := range []string{
		"models/",
		"free/",
		"~",
		"@cf/",
		"accounts/fireworks/models/",
		"accounts/together/models/",
	} {
		s = strings.TrimPrefix(s, pfx)
	}

	// Strip trailing free tier aliases
	for _, sfx := range []string{":free", "-free"} {
		if strings.HasSuffix(s, sfx) && len(s) > len(sfx)+3 {
			s = strings.TrimSuffix(s, sfx)
		}
	}

	// Take the model segment after the last '/'
	if idx := strings.LastIndex(s, "/"); idx >= 0 && idx+1 < len(s) {
		s = s[idx+1:]
	}

	// Normalize separators (keep decimal versions like 3_3 -> 3.3)
	s = verUnderscRe.ReplaceAllString(s, "$1.$2")
	s = strings.ReplaceAll(s, "_", "-")
	s = strings.ReplaceAll(s, ":", "-")
	s = multiDashRe.ReplaceAllString(s, "-")

	// Normalize minor family spellings
	for _, rep := range familyReplacements {
		if strings.HasPrefix(s, rep.old) {
			s = rep.new + strings.TrimPrefix(s, rep.old)
			break
		}
	}

	// Iteratively strip trailing provider packaging/serving suffixes without
	// touching specialty variants (coder, thinking, reasoning, vision, venice, sizes).
	for {
		changed := false
		for _, sfx := range trailingStripSuffixes {
			if strings.HasSuffix(s, sfx) && len(s)-len(sfx) >= 4 {
				s = strings.TrimSuffix(s, sfx)
				changed = true
			}
		}
		if !changed {
			break
		}
	}

	s = multiDashRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-.")
	if s == "" || !validID(s) {
		return raw
	}
	return s
}

// UncensoredKeywords is the shared list used by both model tagging and the
// built-in auto:uncensored router mode.
var UncensoredKeywords = []string{
	"uncensored", "abliterated", "obliterated", "lorablated", "heretic",
	"unfiltered", "dolphin", "venice", "hermes", "stheno", "euryale",
	"nevoria", "sapphira", "magnum", "mythomax", "midnight", "rocinante",
	"violet-lotus", "lumimaid", "noromaid", "darksoul", "chimerax",
	"lexi", "nsfw", "roleplay", "erotica",
}

// ModelTags returns specialty capability tags for a model (used in UI filters
// and built-in auto modes).
func ModelTags(modelID string, caps core.Capabilities) []string {
	id := strings.ToLower(modelID)
	var tags []string
	add := func(t string) {
		for _, existing := range tags {
			if existing == t {
				return
			}
		}
		tags = append(tags, t)
	}

	for _, kw := range []string{"coder", "codestral", "devstral", "starcoder", "code", "deepseek-v4", "deepseek-v3", "kimi-k2", "gpt-oss-120b", "mistral-large"} {
		if strings.Contains(id, kw) {
			add("coding")
			break
		}
	}
	if caps.Reasoning {
		add("reasoning")
	} else {
		for _, kw := range []string{"-r1", "r1-", "qwq", "thinking", "reasoning", "magistral", "cogito", "deepseek-r1"} {
			if strings.Contains(id, kw) {
				add("reasoning")
				break
			}
		}
	}
	if caps.Vision {
		add("vision")
	} else {
		for _, kw := range []string{"-vl", "vl-", "vision", "pixtral", "gemma-4", "gemma4", "gemini", "llama-4"} {
			if strings.Contains(id, kw) {
				add("vision")
				break
			}
		}
	}
	for _, kw := range UncensoredKeywords {
		if strings.Contains(id, kw) {
			add("uncensored")
			break
		}
	}
	if caps.Tools {
		add("tools")
	}
	return tags
}
