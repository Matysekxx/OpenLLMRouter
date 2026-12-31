package catalog

import (
	"slices"
	"testing"

	"openllmrouter/internal/core"
)

func TestNormalizeCanonicalID(t *testing.T) {
	// Multiple providers serving Llama 3.3 70B should collapse to one ID.
	variants := []string{
		"meta-llama/llama-3.3-70b-instruct:free",
		"llama-3.3-70b-versatile",
		"meta/llama-3.3-70b-instruct",
		"Meta-Llama-3_3-70B-Instruct",
		"@cf/meta/llama-3.3-70b-instruct-fp8-fast",
	}
	for _, v := range variants {
		if got := NormalizeCanonicalID(v); got != "llama-3.3-70b" {
			t.Errorf("NormalizeCanonicalID(%q) = %q, want llama-3.3-70b", v, got)
		}
	}

	// Gemma 4 31B and GPT-OSS 120B across providers.
	if got := NormalizeCanonicalID("google/gemma-4-31b-it:free"); got != "gemma-4-31b" {
		t.Errorf("gemma-4-31b got %q", got)
	}
	if got := NormalizeCanonicalID("gemma4:31b"); got != "gemma-4-31b" {
		t.Errorf("gemma4:31b got %q", got)
	}
	if got := NormalizeCanonicalID("openai/gpt-oss-120b:free"); got != "gpt-oss-120b" {
		t.Errorf("gpt-oss-120b got %q", got)
	}
	if got := NormalizeCanonicalID("gpt-oss:120b"); got != "gpt-oss-120b" {
		t.Errorf("gpt-oss:120b got %q", got)
	}
	// Preserve distinct variants!
	if got := NormalizeCanonicalID("cognitivecomputations/dolphin-mistral-24b-venice-edition:free"); got != "dolphin-mistral-24b-venice-edition" {
		t.Errorf("venice edition got %q", got)
	}
}

func TestModelTags(t *testing.T) {
	tags := ModelTags("cognitivecomputations/dolphin-mistral-24b-venice-edition:free", core.Capabilities{Tools: true})
	if !slices.Contains(tags, "uncensored") || !slices.Contains(tags, "tools") {
		t.Fatalf("unexpected tags for dolphin venice: %v", tags)
	}
	codeTags := ModelTags("qwen/qwen3-coder-480b-a35b-instruct:free", core.Capabilities{Reasoning: true})
	if !slices.Contains(codeTags, "coding") || !slices.Contains(codeTags, "reasoning") {
		t.Fatalf("unexpected tags for qwen3-coder: %v", codeTags)
	}
	visTags := ModelTags("google/gemma-4-31b-it", core.Capabilities{})
	if !slices.Contains(visTags, "vision") {
		t.Fatalf("unexpected tags for gemma-4: %v", visTags)
	}
	for _, id := range []string{
		"foo/bar-obliterated",
		"foo/bar-abliterated",
		"qwen3.5-35b-heretic-v2",
		"gemma-4-26b-a4b-it-darksoul:free",
		"gemma-4-26b-a4b-it-chimerax:free",
	} {
		if !slices.Contains(ModelTags(id, core.Capabilities{}), "uncensored") {
			t.Fatalf("expected uncensored tag for %q", id)
		}
	}
}
