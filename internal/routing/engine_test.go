package routing

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"openllmrouter/internal/core"
)

var testNow = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func provider(id string) core.ProviderConfig {
	return core.ProviderConfig{ID: id, Enabled: true}
}

func offer(id, model, canonical string) core.Offering {
	return core.Offering{ProviderID: id, ModelID: model, CanonicalID: canonical,
		Tier: core.VerifiedFree, Evidence: "https://example.test/verified-free",
		VerifiedAt: testNow.Add(-time.Hour), Capabilities: core.Capabilities{Tools: true, Vision: true,
			Reasoning: true, Structured: true, Responses: true, Context: 4096}}
}

func okAttempt(o core.Offering, at time.Time, duration time.Duration) core.Attempt {
	return core.Attempt{Offering: o, At: at, Success: true, Duration: duration, Status: 200}
}

func TestCandidatesStrictFreeCapabilityAndIdentity(t *testing.T) {
	t.Setenv("ROUTER_TEST_MISSING_KEY", "")
	pa, pb, pc := provider("a"), provider("b"), provider("c")
	pb.Enabled = false
	pc.APIKeyEnv = "ROUTER_TEST_MISSING_KEY"
	e := New(core.Config{Providers: []core.ProviderConfig{pa, pb, pc}, MaxCatalogAgeSeconds: 7200})
	accepted := offer("a", "accepted", "same")
	paid := offer("a", "paid", "same")
	paid.Tier = core.Paid
	unknown := offer("a", "unknown", "same")
	unknown.Tier = core.Unknown
	trial := offer("a", "trial", "same")
	trial.Tier = core.Trial
	freemium := offer("a", "freemium", "same")
	freemium.Tier = core.Freemium
	noEvidence := offer("a", "no_evidence", "same")
	noEvidence.Evidence = ""
	stale := offer("a", "stale", "same")
	stale.VerifiedAt = testNow.Add(-3 * time.Hour)
	expired := offer("a", "expired", "same")
	expired.FreeUntil = testNow
	noDate := offer("a", "nodate", "same")
	noDate.VerifiedAt = time.Time{}
	future := offer("a", "future", "same")
	future.VerifiedAt = testNow.Add(time.Second)
	noTools := offer("a", "notools", "same")
	noTools.Capabilities.Tools = false
	small := offer("a", "small", "same")
	small.Capabilities.Context = 1024
	other := offer("a", "different", "other")
	disabled := offer("b", "disabled", "same")
	missingKey := offer("c", "missingkey", "same")
	unregistered := offer("z", "unregistered", "same")
	offers := []core.Offering{paid, unknown, trial, freemium, noEvidence, stale, expired, noDate, future, noTools, small,
		disabled, missingKey, unregistered, other, accepted, accepted}
	got := e.Candidates(offers, "same", core.Requirements{Tools: true, Context: 2048}, testNow)
	if len(got) != 1 || got[0].Key() != accepted.Key() {
		t.Fatalf("expected one eligible offering: %#v", got)
	}
	for _, o := range []core.Offering{paid, unknown, trial, freemium, noEvidence, stale, expired, noDate, future, disabled, missingKey, unregistered} {
		if e.Reserve(o, testNow) {
			t.Errorf("ineligible offering reserved: %s", o.Key())
		}
	}
	t.Setenv("ROUTER_TEST_MISSING_KEY", "mock-key")
	if !e.Reserve(missingKey, testNow) {
		t.Error("configured key should permit reservation")
	}
	if got := e.Candidates(offers, "", core.Requirements{}, testNow); len(got) != 0 {
		t.Fatal("empty canonical must never resolve")
	}
}

func TestScoringReliabilityLatencyAndColdStart(t *testing.T) {
	pa, pb, pc := provider("a"), provider("b"), provider("c")
	pb.Priority = -10
	e := New(core.Config{Providers: []core.ProviderConfig{pa, pb, pc}})
	a, b, c := offer("a", "same", "canonical"), offer("b", "same", "canonical"), offer("c", "same", "canonical")
	offers := []core.Offering{a, b, c}
	got := e.Candidates(offers, "canonical", core.Requirements{}, testNow)
	if got[0].ProviderID != "b" {
		t.Fatalf("priority tie-breaker: %#v", got)
	}
	for i := 0; i < 8; i++ {
		e.Record(okAttempt(a, testNow.Add(-time.Minute), 200*time.Millisecond))
		e.Record(okAttempt(b, testNow.Add(-time.Minute), 3500*time.Millisecond))
	}
	got = e.Candidates(offers, "canonical", core.Requirements{}, testNow)
	if got[0].ProviderID != "a" {
		t.Fatalf("measured latency should beat priority: %#v", got)
	}
	if e.Explain(a, testNow).Score >= e.Explain(b, testNow).Score {
		t.Fatal("score not ordered")
	}
	for i := 0; i < 19; i++ {
		if !e.Reserve(a, testNow) {
			t.Fatal("reserve")
		}
	}
	got = e.Candidates(offers, "canonical", core.Requirements{}, testNow)
	if got[0].ProviderID != "c" {
		t.Fatalf("20th reservation explores under-sampled: %#v", got)
	}
	if !e.Reserve(c, testNow) {
		t.Fatal("exploration reserve")
	}
	got = e.Candidates(offers, "canonical", core.Requirements{}, testNow)
	if got[0].ProviderID != "a" {
		t.Fatal("exploration should be bounded")
	}
}

func TestSharedQuotaAtomicAndPersistent(t *testing.T) {
	pa, pb := provider("a"), provider("b")
	pa.QuotaGroup = "shared"
	pb.QuotaGroup = "shared"
	pa.RequestsPerMinute = 8
	pb.RequestsPerMinute = 5
	pa.RequestsPerDay = 7
	pb.RequestsPerDay = 100
	cfg := core.Config{Providers: []core.ProviderConfig{pa, pb}, DataDir: t.TempDir()}
	e := New(cfg)
	a, b := offer("a", "same", "m"), offer("b", "same", "m")
	var granted atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			o := a
			if i%2 == 1 {
				o = b
			}
			if e.Reserve(o, testNow) {
				granted.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if granted.Load() != 5 {
		t.Fatalf("shared conservative RPM exceeded or underfilled: %d", granted.Load())
	}
	// Reload from durable state; the reservation count is not reset.
	e = New(cfg)
	if e.Reserve(a, testNow.Add(59*time.Second)) || e.Reserve(b, testNow.Add(59*time.Second)) {
		t.Fatal("RPM lost on restart")
	}
	later := testNow.Add(61 * time.Second)
	if !e.Reserve(a, later) || !e.Reserve(b, later) {
		t.Fatal("minute budget should recover")
	}
	if e.Reserve(a, later) {
		t.Fatal("daily shared budget should be exhausted")
	}
	e = New(cfg)
	if e.Reserve(b, later) {
		t.Fatal("daily budget lost on restart")
	}
	fi, err := os.Stat(filepath.Join(cfg.DataDir, "routing-state.json"))
	if err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0600) {
		t.Fatalf("state permission: %v %v", fi, err)
	}
	stats := e.statsAt(later)
	q := stats.Quotas[0]
	if q.DailyUsed != 7 || q.RequestsPerDay != 7 || q.RequestsPerMinute != 5 {
		t.Errorf("quota stats: %+v", q)
	}
}

func TestQuotaRetryAfterBlocksGroup(t *testing.T) {
	pa, pb, pc := provider("a"), provider("b"), provider("c")
	pa.QuotaGroup = "shared"
	pb.QuotaGroup = "shared"
	e := New(core.Config{Providers: []core.ProviderConfig{pa, pb, pc}})
	a, b, c := offer("a", "same", "m"), offer("b", "same", "m"), offer("c", "same", "m")
	e.Record(core.Attempt{Offering: a, At: testNow, Status: 429, Failure: "quota", RetryAfter: 2 * time.Minute})
	got := e.Candidates([]core.Offering{a, b, c}, "m", core.Requirements{}, testNow.Add(time.Second))
	if len(got) != 1 || got[0].ProviderID != "c" {
		t.Fatalf("quota should block whole group only: %#v", got)
	}
	if e.Reserve(b, testNow.Add(119*time.Second)) {
		t.Fatal("Retry-After ignored")
	}
	now := testNow.Add(121 * time.Second)
	if !e.Reserve(b, now) {
		t.Fatal("quota half-open probe rejected")
	}
	if e.Reserve(a, now) {
		t.Fatal("second simultaneous half-open probe permitted")
	}
	e.Record(okAttempt(b, now.Add(time.Second), time.Second))
	if !e.Reserve(a, now.Add(2*time.Second)) {
		t.Fatal("successful probe should restore group")
	}
}

func TestCircuitKeyModelAndProviderDistinct(t *testing.T) {
	cfg := core.Config{Providers: []core.ProviderConfig{provider("a"), provider("b")}}
	a, other, b := offer("a", "same", "m"), offer("a", "other", "m"), offer("b", "same", "m")
	e := New(cfg)
	e.Record(core.Attempt{Offering: a, At: testNow, Status: 404, Failure: "model"})
	if e.Reserve(a, testNow) || !e.Reserve(other, testNow) || !e.Reserve(b, testNow) {
		t.Fatal("model failure must be endpoint scoped")
	}
	e = New(cfg)
	e.Record(core.Attempt{Offering: a, At: testNow, Status: 401, Failure: "key"})
	if e.Reserve(a, testNow) || e.Reserve(other, testNow) || !e.Reserve(b, testNow) {
		t.Fatal("key failure must be provider scoped")
	}
	e = New(cfg)
	for i := 0; i < circuitThreshold; i++ {
		e.Record(core.Attempt{Offering: a, At: testNow, Status: 503, Failure: "provider"})
	}
	if e.Reserve(a, testNow) || e.Reserve(other, testNow) || !e.Reserve(b, testNow) {
		t.Fatal("provider circuit scope")
	}
	now := testNow.Add(31 * time.Second)
	if !e.Reserve(a, now) || e.Reserve(other, now) {
		t.Fatal("single half-open provider probe")
	}
	e.Record(okAttempt(a, now.Add(time.Second), time.Second))
	if !e.Reserve(other, now.Add(time.Second)) {
		t.Fatal("successful probe should restore provider")
	}
}

func TestRequestAndCancellationDoNotPoisonHealth(t *testing.T) {
	e := New(core.Config{Providers: []core.ProviderConfig{provider("a")}})
	a := offer("a", "same", "m")
	for i := 0; i < 10; i++ {
		failure := "request"
		if i%2 == 1 {
			failure = "canceled"
		}
		e.Record(core.Attempt{Offering: a, At: testNow, Status: 400, Failure: failure})
	}
	if !e.Reserve(a, testNow) {
		t.Fatal("client errors must not poison provider")
	}
	score := e.Explain(a, testNow)
	if score.Metrics.EligibleAttempts != 0 || score.Metrics.Attempts != 10 || score.Metrics.SuccessRate != nil {
		t.Fatalf("metrics should count client errors only in audit: %+v", score.Metrics)
	}
}

func TestMetricsTTFBTTFTAndPercentiles(t *testing.T) {
	e := New(core.Config{Providers: []core.ProviderConfig{provider("a")}})
	o := offer("a", "same", "m")
	for _, sec := range []int{1, 2, 3, 4, 5} {
		a := okAttempt(o, testNow, time.Duration(sec)*time.Second)
		a.TTFB = 50 * time.Millisecond
		if sec > 1 {
			a.TTFT = time.Second
			a.OutputTokens = (sec - 1) * 20
		}
		e.Record(a)
	}
	e.Record(core.Attempt{Offering: o, At: testNow, Status: 429, Failure: "quota"})
	e.Record(okAttempt(o, testNow.Add(-maxWindow-time.Minute), time.Hour))
	m := e.Explain(o, testNow).Metrics
	if m.P50MS == nil || *m.P50MS != 3000 || m.P95MS == nil || *m.P95MS != 5000 {
		t.Fatalf("percentiles: %+v", m)
	}
	if m.TTFBP50MS == nil || *m.TTFBP50MS != 50 || m.TTFTP50MS == nil || *m.TTFTP50MS != 1000 {
		t.Fatalf("TTFB/TTFT: %+v", m)
	}
	if m.TokensPerSecond == nil || *m.TokensPerSecond != 20 || m.TokensPerSecondSamples != 4 {
		t.Fatalf("tokens/s: %+v", m)
	}
	if m.RateLimits != 1 || m.Attempts != 6 || m.EligibleAttempts != 6 || m.SuccessRate == nil || *m.SuccessRate != float64(5)/6 {
		t.Fatalf("usage/reliability stats: %+v", m)
	}
	// A real TTFB does not imply a known first-token time.
	another := offer("a", "another", "m")
	a := okAttempt(another, testNow, time.Second)
	a.TTFB = 100 * time.Millisecond
	a.OutputTokens = 10
	e.Record(a)
	onlyTTFB := e.Explain(another, testNow).Metrics
	if onlyTTFB.TTFTP50MS != nil || onlyTTFB.TokensPerSecond != nil {
		t.Fatal("unknown TTFT/tok/s fabricated")
	}
}

func TestHistoryAndEndpointSamplesBounded(t *testing.T) {
	e := New(core.Config{Providers: []core.ProviderConfig{provider("a")}})
	for i := 0; i < maxHistory+20; i++ {
		o := offer("a", fmt.Sprintf("m%d", i), "m")
		e.Record(okAttempt(o, testNow, time.Second))
	}
	if len(e.History()) != maxHistory || len(e.samples) != maxHistory {
		t.Fatalf("bounded history/sample keys: %d/%d", len(e.History()), len(e.samples))
	}
	if e.History()[0].Offering.Evidence != "" {
		t.Fatal("evidence should not be retained in request history")
	}
	same := offer("a", "one", "m")
	for i := 0; i < maxSamples+1; i++ {
		e.Record(okAttempt(same, testNow, time.Second))
	}
	if len(e.samples[same.Key()]) != maxSamples {
		t.Fatal("per-offering max exceeded")
	}
}

func TestCorruptStateFailsClosed(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "routing-state.json"), []byte("not json"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := core.Config{Providers: []core.ProviderConfig{provider("a")}, DataDir: dir}
	e := New(cfg)
	o := offer("a", "same", "m")
	if e.Reserve(o, testNow) || len(e.Candidates([]core.Offering{o}, "m", core.Requirements{}, testNow)) != 0 {
		t.Fatal("corrupt durable quota state must fail closed")
	}
	if e.Stats().PersistError == "" {
		t.Fatal("state failure not visible")
	}
}

func TestPersistenceFailureFailsClosed(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("not a dir"), 0600); err != nil {
		t.Fatal(err)
	}
	e := New(core.Config{Providers: []core.ProviderConfig{provider("a")}, DataDir: file})
	if e.Reserve(offer("a", "same", "m"), testNow) {
		t.Fatal("durable reservation should fail")
	}
	if e.Stats().PersistError == "" {
		t.Fatal("persistence failure not visible")
	}
}

func TestProviderRetryAfterOverridesThresholdAndNeverShortens(t *testing.T) {
	e := New(core.Config{Providers: []core.ProviderConfig{provider("a"), provider("b")}})
	a, sameProvider, b := offer("a", "m1", "m"), offer("a", "m2", "m"), offer("b", "m", "m")
	e.Record(core.Attempt{Offering: a, At: testNow, Status: 503, Failure: "provider", RetryAfter: 2 * time.Minute})
	if e.Reserve(sameProvider, testNow.Add(time.Second)) || !e.Reserve(b, testNow.Add(time.Second)) {
		t.Fatal("positive Retry-After on 503 must immediately block the provider, not other providers")
	}
	// This attempt might already have been in flight. Its shorter Retry-After
	// and concurrent successful completion cannot cancel a prior valid cooldown.
	e.Record(core.Attempt{Offering: sameProvider, At: testNow.Add(time.Second), Status: 503, Failure: "provider", RetryAfter: time.Second})
	e.Record(okAttempt(sameProvider, testNow.Add(2*time.Second), time.Second))
	if e.Reserve(a, testNow.Add(119*time.Second)) {
		t.Fatal("cooldown shortened")
	}
	now := testNow.Add(121 * time.Second)
	if !e.Reserve(a, now) || e.Reserve(sameProvider, now) {
		t.Fatal("expected a single provider recovery probe")
	}
	e.Record(okAttempt(a, now.Add(time.Second), time.Second))
	if !e.Reserve(sameProvider, now.Add(time.Second)) {
		t.Fatal("provider recovery failed")
	}
}

func TestCanceledAttemptDoesNotApplyRetryAfter(t *testing.T) {
	e := New(core.Config{Providers: []core.ProviderConfig{provider("a")}})
	a := offer("a", "m", "m")
	e.Record(core.Attempt{Offering: a, At: testNow, Failure: "canceled", RetryAfter: time.Hour})
	if !e.Reserve(a, testNow) {
		t.Fatal("cancellation with stale retry header must not poison provider")
	}
}
func TestUnknownContextExplicitLocalSimpleChatLimit(t *testing.T) {
	now := time.Now()
	cfg := core.Defaults()
	cfg.DataDir = t.TempDir()
	cfg.Providers = []core.ProviderConfig{{ID: "p", Enabled: true, UnknownContextLimit: 4096}}
	e := New(cfg)
	o := core.Offering{ProviderID: "p", ModelID: "u", CanonicalID: "x", Tier: core.VerifiedFree, Evidence: "fixture", VerifiedAt: now}
	if len(e.Candidates([]core.Offering{o}, "x", core.Requirements{Context: 1024}, now)) != 1 {
		t.Fatal("explicit local simple-chat cap rejected")
	}
	if len(e.Candidates([]core.Offering{o}, "x", core.Requirements{Context: 5000}, now)) != 0 {
		t.Fatal("local cap ignored")
	}
	if len(e.Candidates([]core.Offering{o}, "x", core.Requirements{Context: 100, Tools: true}, now)) != 0 {
		t.Fatal("unknown capability treated as known")
	}
}
