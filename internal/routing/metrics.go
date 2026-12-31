package routing

import (
	"fmt"
	"math"
	"sort"
	"time"

	"openllmrouter/internal/core"
)

// Metrics describes recent observed upstream attempts, not provider-reported
// usage. A nil latency/token-rate field means no qualifying sample.
type Metrics struct {
	Attempts               int       `json:"attempts"`
	EligibleAttempts       int       `json:"eligible_attempts"`
	Successes              int       `json:"successes"`
	Failures               int       `json:"failures"`
	SuccessRate            *float64  `json:"success_rate,omitempty"` // fraction [0,1]
	LastAttempt            time.Time `json:"last_attempt,omitempty"`
	P50MS                  *float64  `json:"p50_ms,omitempty"`
	P95MS                  *float64  `json:"p95_ms,omitempty"`
	TTFBP50MS              *float64  `json:"ttfb_p50_ms,omitempty"`
	TTFBP95MS              *float64  `json:"ttfb_p95_ms,omitempty"`
	TTFTP50MS              *float64  `json:"ttft_p50_ms,omitempty"`
	TTFTP95MS              *float64  `json:"ttft_p95_ms,omitempty"`
	EWMAResponseMS         *float64  `json:"ewma_response_ms,omitempty"`
	TokensPerSecond        *float64  `json:"tokens_per_second,omitempty"`
	TokensPerSecondSamples int       `json:"tokens_per_second_samples"`
	OutputTokens           int64     `json:"output_tokens"`
	RateLimits             int       `json:"rate_limits"`
	ServerErrors           int       `json:"server_errors"`
}

type ScoreBreakdown struct {
	Score                float64 `json:"score"` // lower is preferred
	LatencyCostMS        float64 `json:"latency_cost_ms"`
	ReliabilityPenaltyMS float64 `json:"reliability_penalty_ms"`
	SampleCount          int     `json:"sample_count"`
	ColdStart            bool    `json:"cold_start"`
	ExplorationDue       bool    `json:"exploration_due"`
	Metrics              Metrics `json:"metrics"`
}

type OfferingStats struct {
	ProviderID    string         `json:"provider_id"`
	ModelID       string         `json:"model_id"`
	CanonicalID   string         `json:"canonical_id"`
	CooldownUntil time.Time      `json:"cooldown_until,omitempty"`
	Score         ScoreBreakdown `json:"score"`
}
type AggregateStats struct {
	ID            string    `json:"id"`
	Metrics       Metrics   `json:"metrics"`
	CooldownUntil time.Time `json:"cooldown_until,omitempty"`
}
type QuotaStats struct {
	Group                        string    `json:"group"`
	RequestsPerMinute            int       `json:"requests_per_minute,omitempty"`
	RequestsPerDay               int       `json:"requests_per_day,omitempty"`
	MinuteUsed                   int       `json:"minute_used"`
	DailyUsed                    int       `json:"daily_used"`
	DayUTC                       string    `json:"day_utc"`
	MinuteTracked                bool      `json:"minute_tracked"`
	CooldownUntil                time.Time `json:"cooldown_until,omitempty"`
	EstimatedSecondsToDailyLimit *float64  `json:"estimated_seconds_to_daily_limit,omitempty"`
}
type Statistics struct {
	AsOf                  time.Time        `json:"as_of"`
	RecentWindowSeconds   int              `json:"recent_window_seconds"`
	MaxSamplesPerOffering int              `json:"max_samples_per_offering"`
	MaxHistory            int              `json:"max_history"`
	Offerings             []OfferingStats  `json:"offerings"`
	Providers             []AggregateStats `json:"providers"`
	Models                []AggregateStats `json:"models"`
	Quotas                []QuotaStats     `json:"quotas"`
	PersistError          string           `json:"persist_error,omitempty"`
}

func statEligible(a core.Attempt) bool {
	return a.Success || (a.Failure != "request" && a.Failure != "canceled")
}

func recent(a core.Attempt, now time.Time) bool {
	return !a.At.After(now) && now.Sub(a.At) <= maxWindow
}

func percentile(values []float64, p float64) *float64 {
	if len(values) == 0 {
		return nil
	}
	sort.Float64s(values)
	index := int(math.Ceil(p*float64(len(values)))) - 1
	if index < 0 {
		index = 0
	}
	v := values[index]
	return &v
}

func durationMS(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

func metrics(samples []core.Attempt, now time.Time) Metrics {
	var m Metrics
	var duration, ttfb, ttft []float64
	var ewma, rateSum float64
	var ewmaSamples int
	for _, a := range samples {
		if !recent(a, now) {
			continue
		}
		m.Attempts++
		if a.At.After(m.LastAttempt) {
			m.LastAttempt = a.At
		}
		if statEligible(a) {
			m.EligibleAttempts++
			if a.Success {
				m.Successes++
			} else {
				m.Failures++
			}
		}
		if a.Status == 429 || a.Failure == "quota" {
			m.RateLimits++
		}
		if a.Status >= 500 && a.Status <= 599 {
			m.ServerErrors++
		}
		if !a.Success {
			continue
		}
		if a.Duration > 0 {
			d := durationMS(a.Duration)
			duration = append(duration, d)
			if ewmaSamples == 0 {
				ewma = d
			} else {
				ewma = .2*d + .8*ewma
			}
			ewmaSamples++
		}
		if a.TTFB > 0 {
			ttfb = append(ttfb, durationMS(a.TTFB))
		}
		if a.TTFT > 0 {
			ttft = append(ttft, durationMS(a.TTFT))
		}
		if a.OutputTokens > 0 {
			m.OutputTokens += int64(a.OutputTokens)
			// Measure generation rate only when the caller provides a real
			// first-token observation and upstream output-token usage.
			if a.TTFT > 0 && a.Duration > a.TTFT {
				rateSum += float64(a.OutputTokens) / ((a.Duration - a.TTFT).Seconds())
				m.TokensPerSecondSamples++
			}
		}
	}
	if m.EligibleAttempts > 0 {
		rate := float64(m.Successes) / float64(m.EligibleAttempts)
		m.SuccessRate = &rate
	}
	if ewmaSamples > 0 {
		m.EWMAResponseMS = &ewma
	}
	if m.TokensPerSecondSamples > 0 {
		v := rateSum / float64(m.TokensPerSecondSamples)
		m.TokensPerSecond = &v
	}
	m.P50MS = percentile(duration, .5)
	m.P95MS = percentile(duration, .95)
	m.TTFBP50MS = percentile(ttfb, .5)
	m.TTFBP95MS = percentile(ttfb, .95)
	m.TTFTP50MS = percentile(ttft, .5)
	m.TTFTP95MS = percentile(ttft, .95)
	return m
}

func (e *Engine) explainLocked(o core.Offering, now time.Time) ScoreBreakdown {
	m := metrics(e.samples[o.Key()], now)
	// An unobserved endpoint has a neutral prior; at low sample counts blend
	// observed latency with that prior to prevent a lucky single request
	// from completely dominating. Scores are in equivalent milliseconds.
	n := float64(m.EligibleAttempts)
	latency := 1500.0
	if m.EWMAResponseMS != nil {
		observed := *m.EWMAResponseMS
		if m.P95MS != nil {
			observed = .7*observed + .3*(*m.P95MS)
		}
		priorWeight := math.Max(0, 3-float64(m.Successes))
		latency = (observed*float64(m.Successes) + 1500*priorWeight) /
			(float64(m.Successes) + priorWeight)
	}
	// Beta(4,1) prior; recent provider errors, including 429, matter more
	// than small latency differences.
	rate := (float64(m.Successes) + 4) / (n + 5)
	reliability := 4000 * (1 - rate)
	return ScoreBreakdown{Score: latency + reliability, LatencyCostMS: latency,
		ReliabilityPenaltyMS: reliability, SampleCount: m.EligibleAttempts,
		ColdStart: m.EligibleAttempts < 3, ExplorationDue: e.explorationDue(), Metrics: m}
}

// Explain returns the transparent score components independent of eligibility.
// A lower score is preferred. The circuit, capability and quota gates take
// precedence over the score.
func (e *Engine) Explain(o core.Offering, now time.Time) ScoreBreakdown {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.explainLocked(o, now)
}

// SelectionReason formats the current ranking evidence for an attempt audit
// entry. Call before Reserve to retain the exploration-slot indication.
func (e *Engine) SelectionReason(o core.Offering, now time.Time) string {
	score := e.Explain(o, now)
	mode := "measured ranking"
	if score.ExplorationDue && score.ColdStart {
		mode = "eligible cold-start exploration slot"
	} else if score.ColdStart {
		mode = "cold-start prior"
	}
	return fmt.Sprintf("%s; verified-free exact canonical; score %.1f (latency %.1f ms + reliability penalty %.1f ms, %d recent eligible observations)",
		mode, score.Score, score.LatencyCostMS, score.ReliabilityPenaltyMS, score.SampleCount)
}

func (e *Engine) Stats() Statistics { return e.statsAt(time.Now()) }

func (e *Engine) statsAt(now time.Time) Statistics {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := Statistics{AsOf: now, RecentWindowSeconds: int(maxWindow.Seconds()),
		MaxSamplesPerOffering: maxSamples, MaxHistory: maxHistory, PersistError: e.persistErr,
		Offerings: []OfferingStats{}, Providers: []AggregateStats{}, Models: []AggregateStats{}, Quotas: []QuotaStats{}}
	byProvider := make(map[string][]core.Attempt)
	byCanonical := make(map[string][]core.Attempt)
	for _, a := range e.history {
		if recent(a, now) {
			byProvider[a.Offering.ProviderID] = append(byProvider[a.Offering.ProviderID], a)
			byCanonical[a.Offering.CanonicalID] = append(byCanonical[a.Offering.CanonicalID], a)
		}
	}
	for id := range e.providers {
		s.Providers = append(s.Providers, AggregateStats{ID: id, Metrics: metrics(byProvider[id], now),
			CooldownUntil: e.health[providerCircuit(id)].Until})
	}
	for id, samples := range byCanonical {
		s.Models = append(s.Models, AggregateStats{ID: id, Metrics: metrics(samples, now)})
	}
	for _, samples := range e.samples {
		if len(samples) == 0 {
			continue
		}
		o := samples[len(samples)-1].Offering
		s.Offerings = append(s.Offerings, OfferingStats{ProviderID: o.ProviderID, ModelID: o.ModelID,
			CanonicalID: o.CanonicalID, Score: e.explainLocked(o, now), CooldownUntil: e.health[endpointCircuit(o)].Until})
	}
	for g, b := range e.groups {
		u := e.pruneUsage(e.usage[g], now)
		q := QuotaStats{Group: g, RequestsPerMinute: b.PerMinute, RequestsPerDay: b.PerDay,
			MinuteUsed: len(u.Minute), DailyUsed: u.Daily, DayUTC: u.Day, MinuteTracked: b.PerMinute > 0,
			CooldownUntil: e.health["quota:"+g].Until}
		if b.PerDay > 0 && u.Daily > 0 && u.Day == now.UTC().Format("2006-01-02") {
			start := now.UTC().Truncate(24 * time.Hour)
			elapsed := now.Sub(start).Seconds()
			// Estimate only after five minutes of observation and at least
			// one reservation. This is a linear projection, not provider data.
			if elapsed >= 300 {
				remaining := math.Max(0, float64(b.PerDay-u.Daily))
				seconds := remaining * elapsed / float64(u.Daily)
				if seconds <= start.Add(24*time.Hour).Sub(now).Seconds() {
					q.EstimatedSecondsToDailyLimit = &seconds
				}
			}
		}
		s.Quotas = append(s.Quotas, q)
	}
	sort.Slice(s.Providers, func(i, j int) bool { return s.Providers[i].ID < s.Providers[j].ID })
	sort.Slice(s.Models, func(i, j int) bool { return s.Models[i].ID < s.Models[j].ID })
	sort.Slice(s.Offerings, func(i, j int) bool {
		a, b := s.Offerings[i], s.Offerings[j]
		if a.ProviderID != b.ProviderID {
			return a.ProviderID < b.ProviderID
		}
		return a.ModelID < b.ModelID
	})
	sort.Slice(s.Quotas, func(i, j int) bool { return s.Quotas[i].Group < s.Quotas[j].Group })
	return s
}
