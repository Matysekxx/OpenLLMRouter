package catalog

import "strings"

// ModelQualityRank classifies a free model ID into "flagship", "strong", or
// "fast" with a deterministic score (higher = stronger/newer) used by the
// auto / auto:best / auto:fast virtual routers.
func ModelQualityRank(modelID string) (tier string, score int) {
	id := strings.ToLower(modelID)

	// Flagship / frontier-class free models
	flagshipPatterns := []struct {
		substr string
		score  int
	}{
		{"deepseek-v4.1", 100},
		{"deepseek-v4-pro", 98},
		{"deepseek-v4", 95},
		{"deepseek-r1", 93},
		{"deepseek-v3.2", 91},
		{"deepseek-v3", 89},
		{"qwen4", 96},
		{"qwen3-coder-480b", 95},
		{"qwen3-235b", 94},
		{"qwen-3-235b", 94},
		{"qwen3.8", 92},
		{"nemotron-3-ultra", 94},
		{"nemotron-3-super-120b", 90},
		{"nemotron-3-120b", 89},
		{"llama-4-maverick", 92},
		{"llama-3.1-405b", 91},
		{"hermes-3-llama-3.1-405b", 91},
		{"mistral-large-3", 95},
		{"mistral-large", 90},
		{"devstral-2", 92},
		{"devstral", 88},
		{"kimi-k3", 97},
		{"kimi-k2.6", 94},
		{"kimi-k2", 91},
		{"glm-5.3", 95},
		{"glm-5.2", 93},
		{"glm-5.1", 92},
		{"glm-5", 90},
		{"minimax-m3", 93},
		{"minimax-m2", 89},
		{"cogito-2.1:671b", 92},
		{"gemini-3.5-flash", 92},
		{"gemini-3-flash", 89},
		{"gemini-2.5-flash", 86},
		{"gpt-oss-120b", 88},
		{"command-a", 87},
	}
	for _, p := range flagshipPatterns {
		if strings.Contains(id, p.substr) {
			return "flagship", p.score
		}
	}

	// Strong mid-size models (24B–70B, coder/reasoning)
	strongPatterns := []struct {
		substr string
		score  int
	}{
		{"llama-3.3-70b", 80},
		{"llama-3.1-70b", 76},
		{"70b", 74},
		{"codestral", 79},
		{"qwen3-coder", 80},
		{"qwen3-32b", 77},
		{"qwen3-30b", 75},
		{"qwen", 70},
		{"gemma-4-31b", 78},
		{"gemma-4-26b", 75},
		{"gemma-3-27b", 73},
		{"gemma-4", 72},
		{"mistral-medium", 78},
		{"mistral-small-3", 74},
		{"mistral-small", 70},
		{"magistral", 76},
		{"glm-4.7", 77},
		{"glm-4.6", 74},
		{"glm-4", 70},
		{"nemotron-3-nano-30b", 72},
		{"step-3.7-flash", 76},
		{"mimo-v2.5", 75},
		{"32b", 73},
		{"27b", 72},
		{"24b", 70},
		{"command-r-plus", 75},
		{"command-r", 68},
		{"r1", 72},
		{"reasoning", 70},
		{"thinking", 70},
	}
	for _, p := range strongPatterns {
		if strings.Contains(id, p.substr) {
			return "strong", p.score
		}
	}

	// Fast / lightweight models (mini, nano, lite, flash, 1B–20B)
	fastPatterns := []struct {
		substr string
		score  int
	}{
		{"gpt-oss-20b", 62},
		{"llama-4-scout", 64},
		{"llama-3.1-8b", 55},
		{"ministral-8b", 56},
		{"flash-lite", 58},
		{"flash", 60},
		{"12b", 54},
		{"8b", 50},
		{"mini", 48},
		{"nano", 45},
		{"3b", 40},
		{"1.2b", 35},
	}
	for _, p := range fastPatterns {
		if strings.Contains(id, p.substr) {
			return "fast", p.score
		}
	}
	return "fast", 50
}
