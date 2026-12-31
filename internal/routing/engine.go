// Package routing ranks equivalent verified-free offerings and enforces local
// request budgets and health cooldowns. It never substitutes another model.
package routing

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"time"

	"openllmrouter/internal/core"
)

const (
	maxHistory       = 512
	maxSamples       = 64
	maxWindow        = 2 * time.Hour
	defaultAge       = 24 * time.Hour
	circuitThreshold = 3
	defaultRetry     = time.Minute
)

type circuit struct {
	Failures   int       `json:"failures"`
	Until      time.Time `json:"until"`
	ProbeUntil time.Time `json:"probe_until"`
}

type budget struct {
	PerMinute int
	PerDay    int
}

type usage struct {
	Minute []time.Time `json:"minute"`
	Day    string      `json:"day"`
	Daily  int         `json:"daily"`
}

// Engine is safe for concurrent callers. One successful Reserve must be
// followed by exactly one Record, even when the request is cancelled.
type Engine struct {
	mu                 sync.Mutex
	providers          map[string]core.ProviderConfig
	groups             map[string]budget
	history            []core.Attempt
	samples            map[string][]core.Attempt
	health             map[string]circuit
	usage              map[string]usage
	maxAge, probeLease time.Duration
	path               string
	persistErr         string
	badState           bool
	reservations       uint64
}

type persisted struct {
	Version      int                `json:"version"`
	History      []core.Attempt     `json:"history"`
	Health       map[string]circuit `json:"health"`
	Usage        map[string]usage   `json:"usage"`
	Reservations uint64             `json:"reservations"`
}

func New(cfg core.Config) *Engine {
	e := &Engine{
		providers:  make(map[string]core.ProviderConfig),
		groups:     make(map[string]budget),
		samples:    make(map[string][]core.Attempt),
		health:     make(map[string]circuit),
		usage:      make(map[string]usage),
		maxAge:     defaultAge,
		probeLease: 2 * time.Minute,
	}
	if cfg.MaxCatalogAgeSeconds > 0 {
		e.maxAge = time.Duration(cfg.MaxCatalogAgeSeconds) * time.Second
	}
	if cfg.RequestTimeoutSeconds > 0 {
		e.probeLease = time.Duration(cfg.RequestTimeoutSeconds)*time.Second + 5*time.Second
	}
	for _, p := range cfg.Providers {
		e.providers[p.ID] = p
		g := groupKey(p)
		b := e.groups[g]
		// A shared group uses the most conservative explicit limit.
		b.PerMinute = minPositive(b.PerMinute, p.RequestsPerMinute)
		b.PerDay = minPositive(b.PerDay, p.RequestsPerDay)
		e.groups[g] = b
	}
	if cfg.DataDir != "" {
		e.path = filepath.Join(cfg.DataDir, "routing-state.json")
		e.load()
	}
	return e
}

func minPositive(a, b int) int {
	if b <= 0 {
		return a
	}
	if a <= 0 || b < a {
		return b
	}
	return a
}

func groupKey(p core.ProviderConfig) string {
	if p.QuotaGroup != "" {
		return "group:" + p.QuotaGroup
	}
	return "provider:" + p.ID
}
func providerCircuit(p string) string           { return "provider:" + p }
func endpointCircuit(o core.Offering) string    { return "endpoint:" + o.Key() }
func quotaCircuit(p core.ProviderConfig) string { return "quota:" + groupKey(p) }

// offeringEligible checks the same immutable restrictions again at reservation.
func (e *Engine) offeringEligible(o core.Offering, now time.Time) bool {
	p, exists := e.providers[o.ProviderID]
	return exists && p.EffectiveEnabled() && o.ProviderID != "" && o.ModelID != "" &&
		o.CanonicalID != "" && o.Tier == core.VerifiedFree && o.Evidence != "" &&
		!o.VerifiedAt.IsZero() && !o.VerifiedAt.After(now) &&
		now.Sub(o.VerifiedAt) <= e.maxAge &&
		(o.FreeUntil.IsZero() || now.Before(o.FreeUntil)) &&
		(p.APIKeyEnv == "" || p.Key() != "")
}

// UpdateProvider registers or updates a provider config in the routing engine
// when toggled or given a key via the local dashboard.
func (e *Engine) UpdateProvider(p core.ProviderConfig) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.providers[p.ID] = p
	g := groupKey(p)
	if _, ok := e.groups[g]; !ok {
		b := e.groups[g]
		b.PerMinute = p.RequestsPerMinute
		b.PerDay = p.RequestsPerDay
		e.groups[g] = b
	}
}

func meets(c core.Capabilities, r core.Requirements, localUnknownCap int) bool {
	if c.Context == 0 && localUnknownCap > 0 && !r.Tools && !r.Vision && !r.Reasoning && !r.Structured && !r.Responses {
		c.Context = localUnknownCap
	}
	return (!r.Tools || c.Tools) &&
		(!r.Vision || c.Vision) && (!r.Reasoning || c.Reasoning) &&
		(!r.Structured || c.Structured) && (!r.Responses || c.Responses) &&
		(r.Context <= 0 || c.Context >= r.Context)
}

func activeCircuit(c circuit, now time.Time) bool {
	return now.Before(c.Until) || now.Before(c.ProbeUntil)
}

func (e *Engine) availableLocked(o core.Offering, now time.Time) bool {
	if e.badState || e.persistErr != "" || !e.offeringEligible(o, now) {
		return false
	}
	p := e.providers[o.ProviderID]
	for _, k := range []string{providerCircuit(p.ID), endpointCircuit(o), quotaCircuit(p)} {
		if activeCircuit(e.health[k], now) {
			return false
		}
	}
	g := groupKey(p)
	b := e.groups[g]
	u := e.pruneUsage(e.usage[g], now)
	if b.PerMinute > 0 && len(u.Minute) >= b.PerMinute {
		return false
	}
	if b.PerDay > 0 && u.Daily >= b.PerDay {
		return false
	}
	return true
}

func (e *Engine) pruneUsage(u usage, now time.Time) usage {
	cutoff := now.Add(-time.Minute)
	filtered := make([]time.Time, 0, len(u.Minute))
	for _, t := range u.Minute {
		// If a wall clock jumps backwards, keep future timestamps conservatively.
		if t.After(cutoff) {
			filtered = append(filtered, t)
		}
	}
	u.Minute = filtered
	day := now.UTC().Format("2006-01-02")
	if u.Day == "" || day > u.Day {
		u.Day = day
		u.Daily = 0
	}
	return u
}

// Candidates returns exact canonical matches ordered by the most favorable
// measured cost. Unknown or absent capabilities do not satisfy requirements.
func (e *Engine) Candidates(offers []core.Offering, canonical string, req core.Requirements, now time.Time) []core.Offering {
	e.mu.Lock()
	defer e.mu.Unlock()
	type scored struct {
		o     core.Offering
		score ScoreBreakdown
	}
	ranked := make([]scored, 0, len(offers))
	seen := make(map[string]bool)
	for _, o := range offers {
		if canonical == "" || o.CanonicalID != canonical || seen[o.Key()] || !meets(o.Capabilities, req, e.providers[o.ProviderID].UnknownContextLimit) ||
			!e.availableLocked(o, now) {
			continue
		}
		seen[o.Key()] = true
		ranked = append(ranked, scored{o, e.explainLocked(o, now)})
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		a, b := ranked[i], ranked[j]
		// At most one of each twenty reservation slots is deliberately
		// offered to an eligible under-sampled endpoint (all hard gates still apply).
		if e.explorationDue() {
			if a.score.ColdStart != b.score.ColdStart {
				return a.score.ColdStart
			}
			if a.score.ColdStart && a.score.SampleCount != b.score.SampleCount {
				return a.score.SampleCount < b.score.SampleCount
			}
		}
		if a.score.Score != b.score.Score {
			return a.score.Score < b.score.Score
		}
		pa, pb := e.providers[a.o.ProviderID].Priority, e.providers[b.o.ProviderID].Priority
		if pa != pb {
			return pa < pb
		}
		return a.o.Key() < b.o.Key()
	})
	out := make([]core.Offering, 0, len(ranked))
	for _, v := range ranked {
		out = append(out, v.o)
	}
	return out
}

// Reserve atomically counts the request and locks an optional half-open health
// probe. Failed requests count against the budget because they may be billable
// requests from the provider's quota perspective.
func (e *Engine) explorationDue() bool { return e.reservations%20 == 19 }

func (e *Engine) Reserve(o core.Offering, now time.Time) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.availableLocked(o, now) {
		return false
	}
	p := e.providers[o.ProviderID]
	g := groupKey(p)
	b := e.groups[g]
	u := e.pruneUsage(e.usage[g], now)
	// Keep individual timestamps only where required by a configured budget.
	if b.PerMinute > 0 {
		u.Minute = append(u.Minute, now)
	}
	if u.Daily < math.MaxInt {
		u.Daily++
	}
	e.usage[g] = u
	e.reservations++
	for _, k := range []string{providerCircuit(p.ID), endpointCircuit(o), quotaCircuit(p)} {
		c := e.health[k]
		if !c.Until.IsZero() && !now.Before(c.Until) {
			c.ProbeUntil = now.Add(e.probeLease)
			e.health[k] = c
		}
	}
	// Reserve must be durable before an upstream call. On error fail closed;
	// a conservative extra reservation is preferable to overshooting a limit.
	e.saveLocked()
	return e.persistErr == ""
}

func (e *Engine) setCooldown(k string, now time.Time, delay time.Duration, threshold bool, retryAfter time.Duration) {
	c := e.health[k]
	if c.Failures < math.MaxInt {
		c.Failures++
	}
	c.ProbeUntil = time.Time{}
	if threshold && c.Failures < circuitThreshold && c.Until.IsZero() {
		// Retry-After is an explicit upstream signal; honor it immediately
		// without waiting for the normal consecutive-failure threshold.
		if retryAfter <= 0 {
			e.health[k] = c
			return
		}
		delay = retryAfter
	} else if threshold {
		// Exponential delay from 30 seconds; clamp retries to 5 minutes.
		steps := c.Failures - circuitThreshold
		if steps < 0 {
			steps = 0
		}
		if steps > 4 {
			steps = 4
		}
		delay *= time.Duration(1 << steps)
		if delay > 5*time.Minute {
			delay = 5 * time.Minute
		}
	}
	// Never use a circuit's default cooldown if the upstream explicitly
	// requested a longer one, nor reduce an existing active cooldown.
	if retryAfter > delay {
		delay = retryAfter
	}
	until := now.Add(delay)
	if until.After(c.Until) {
		c.Until = until
	}
	e.health[k] = c
}

func (e *Engine) recoverCircuit(k string, now time.Time, success bool) {
	c := e.health[k]
	if !now.Before(c.Until) {
		if success {
			delete(e.health, k)
			return
		}
		c.ProbeUntil = time.Time{}
		if c != (circuit{}) {
			e.health[k] = c
		}
	}
}

// Record updates health and rolling metrics. User request errors/cancellation
// are retained for audit but do not penalize the provider.
func (e *Engine) Record(a core.Attempt) {
	e.mu.Lock()
	defer e.mu.Unlock()
	p, known := e.providers[a.Offering.ProviderID]
	if !known {
		return
	}
	now := a.At
	if now.IsZero() {
		now = time.Now()
		a.At = now
	}
	// Retain identifiers and measured metadata only; the price-evidence
	// and rejection diagnostic strings belong to the catalog, not request logs.
	a.Offering.Evidence = ""
	a.Offering.Reason = ""
	e.appendAttempt(a)
	pk, ek, qk := providerCircuit(p.ID), endpointCircuit(a.Offering), quotaCircuit(p)
	if a.Success {
		e.recoverCircuit(pk, now, true)
		e.recoverCircuit(ek, now, true)
		e.recoverCircuit(qk, now, true)
	} else {
		// Release half-open probes even if the request itself was rejected.
		e.recoverCircuit(pk, now, false)
		e.recoverCircuit(ek, now, false)
		e.recoverCircuit(qk, now, false)
		switch a.Failure {
		case "canceled", "request":
		case "quota":
			retry := a.RetryAfter
			if retry <= 0 {
				retry = defaultRetry
			}
			e.setCooldown(qk, now, retry, false, a.RetryAfter)
		case "key":
			e.setCooldown(pk, now, 10*time.Minute, false, a.RetryAfter)
		case "model":
			e.setCooldown(ek, now, 5*time.Minute, false, a.RetryAfter)
		default:
			e.setCooldown(pk, now, 30*time.Second, true, a.RetryAfter)
			e.setCooldown(ek, now, 30*time.Second, true, 0)
		}
	}
	e.saveLocked()
}

// Limit the endpoint sample map to keys retained in the bounded history.
// When a key is evicted, rebuild its samples so aggregates cannot silently
// include more history than is actually persisted.
func (e *Engine) appendAttempt(a core.Attempt) {
	var evicted string
	if len(e.history) >= maxHistory {
		evicted = e.history[0].Offering.Key()
	}
	e.history = appendBounded(e.history, a, maxHistory)
	key := a.Offering.Key()
	e.samples[key] = appendBounded(e.samples[key], a, maxSamples)
	if evicted != "" {
		var retained []core.Attempt
		for _, other := range e.history {
			if other.Offering.Key() == evicted {
				retained = appendBounded(retained, other, maxSamples)
			}
		}
		if len(retained) == 0 {
			delete(e.samples, evicted)
			ckey := "endpoint:" + evicted
			if !activeCircuit(e.health[ckey], a.At) {
				delete(e.health, ckey)
			}
		} else {
			e.samples[evicted] = retained
		}
	}
}

func appendBounded(s []core.Attempt, a core.Attempt, limit int) []core.Attempt {
	if len(s) >= limit {
		copy(s, s[len(s)-limit+1:])
		s = s[:limit-1]
	}
	return append(s, a)
}

func (e *Engine) History() []core.Attempt {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]core.Attempt, 0, len(e.history))
	for i := len(e.history) - 1; i >= 0; i-- {
		out = append(out, e.history[i])
	}
	return out
}

func (e *Engine) load() {
	const maxStateBytes = 16 * 1024 * 1024
	f, err := os.Open(e.path)
	if os.IsNotExist(err) {
		return
	}
	if err != nil {
		e.badState = true
		e.persistErr = "unable to open routing state"
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.Size() > maxStateBytes {
		e.badState = true
		e.persistErr = "invalid routing state size"
		return
	}
	var state persisted
	if err := json.NewDecoder(f).Decode(&state); err != nil || state.Version != 1 {
		e.badState = true
		e.persistErr = "invalid routing state; restore a backup"
		return
	}
	e.reservations = state.Reservations
	if state.Health != nil {
		e.health = state.Health
	}
	if state.Usage != nil {
		e.usage = state.Usage
	}
	for _, a := range state.History {
		if _, exists := e.providers[a.Offering.ProviderID]; !exists {
			continue
		}
		e.appendAttempt(a)
	}
}

func (e *Engine) saveLocked() {
	if e.path == "" || e.badState {
		return
	}
	dir := filepath.Dir(e.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		e.persistErr = "unable to create state directory"
		return
	}
	f, err := os.CreateTemp(dir, ".routing-state-*")
	if err != nil {
		e.persistErr = "unable to create routing state"
		return
	}
	defer os.Remove(f.Name())
	state := persisted{Version: 1, History: e.history, Health: e.health, Usage: e.usage, Reservations: e.reservations}
	if err = f.Chmod(0600); err == nil {
		err = json.NewEncoder(f).Encode(state)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(f.Name(), e.path)
	}
	if err == nil {
		// Persist the rename itself across a machine shutdown, where supported.
		if runtime.GOOS != "windows" {
			if d, dirErr := os.Open(dir); dirErr == nil {
				err = d.Sync()
				_ = d.Close()
			} else {
				err = dirErr
			}
		}
	}
	if err != nil {
		e.persistErr = "unable to persist routing state"
		return
	}
	e.persistErr = ""
}

// PersistenceError reports a fail-closed routing-state error without computing
// the full statistics snapshot; a readiness handler can call this directly.
func (e *Engine) PersistenceError() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.persistErr
}

func (e *Engine) String() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return fmt.Sprintf("routing engine: %d providers, %d recent attempts", len(e.providers), len(e.history))
}
