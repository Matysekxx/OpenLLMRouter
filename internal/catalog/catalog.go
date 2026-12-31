// Package catalog discovers provider models and admits only freshly verified,
// explicitly free offers to the request path. It never performs inference.
package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"openllmrouter/internal/core"
)

const (
	maxPages         = 100
	maxModels        = 50_000
	maxCatalogModels = 60_000
	maxPageSize      = 8 << 20
	maxCacheSize     = 64 << 20
	defaultInterval  = 30 * time.Minute
	defaultMaxAge    = 2 * time.Hour
)

type diskCatalog struct {
	Version      int               `json:"version"`
	Fingerprints map[string]string `json:"provider_fingerprints"`
	Snapshot     core.Snapshot     `json:"snapshot"`
}

// Manager serializes refreshes, publishes in-memory snapshots atomically, and retains
// the previous successful snapshot of a provider on partial discovery errors.
type Manager struct {
	cfg               core.Config
	client            *http.Client
	path              string
	fingerprints      map[string]string
	mu                sync.RWMutex
	snap              core.Snapshot
	refreshing        chan struct{}
	verifiedThisRun   map[string]bool
	blockedDuringSync map[string]bool
}

// New validates configuration. It does not contact providers until Sync or Run.
func New(cfg core.Config, client *http.Client) (*Manager, error) {
	cfg = ExpandBuiltinProviders(cfg)
	// Own the configuration snapshot, applying built-in defaults and copying slices.
	cfg.Providers = append([]core.ProviderConfig(nil), cfg.Providers...)
	for i := range cfg.Providers {
		cfg.Providers[i] = ApplyBuiltinDefaults(cfg.Providers[i])
		cfg.Providers[i].Rules = append([]core.ModelRule(nil), cfg.Providers[i].Rules...)
	}
	if cfg.DataDir == "" {
		cfg.DataDir = "data"
	}
	if client == nil {
		client = &http.Client{Timeout: 45 * time.Second}
	}
	// A redirect must never forward a bearer credential to a different origin.
	copyClient := *client
	copyClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	m := &Manager{cfg: cfg, client: &copyClient, path: filepath.Join(cfg.DataDir, "catalog.json"),
		fingerprints: make(map[string]string), refreshing: make(chan struct{}, 1), verifiedThisRun: map[string]bool{}, blockedDuringSync: map[string]bool{}}
	if len(cfg.Providers) > 256 {
		return nil, fmt.Errorf("too many configured providers")
	}
	for _, p := range cfg.Providers {
		if p.ID == "" || strings.ContainsAny(p.ID, "/: \t\r\n") || len(p.ID) > 128 {
			return nil, fmt.Errorf("invalid provider id")
		}
		if _, exists := m.fingerprints[p.ID]; exists {
			return nil, fmt.Errorf("duplicate provider id %s", p.ID)
		}
		if err := validateProvider(p); err != nil {
			return nil, fmt.Errorf("provider %s: %w", p.ID, err)
		}
		b, _ := json.Marshal(p)
		s := sha256.Sum256(b)
		m.fingerprints[p.ID] = hex.EncodeToString(s[:])
		m.snap.Providers = append(m.snap.Providers, core.ProviderStatus{ID: p.ID})
	}
	if err := os.MkdirAll(cfg.DataDir, 0700); err != nil {
		return nil, fmt.Errorf("create catalog dir: %w", err)
	}
	f, err := os.Open(m.path)
	if errors.Is(err, os.ErrNotExist) {
		sortSnapshot(&m.snap)
		return m, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open catalog cache: %w", err)
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxCacheSize+1))
	if err != nil || len(raw) > maxCacheSize {
		return nil, fmt.Errorf("unreadable or oversized catalog cache")
	}
	var d diskCatalog
	if err := json.Unmarshal(raw, &d); err != nil || d.Version != 1 || len(d.Snapshot.Offerings) > maxCatalogModels {
		return nil, fmt.Errorf("invalid catalog cache (move it aside explicitly to rebuild)")
	}
	// A config edit invalidates all previously cached prices, rules, capabilities,
	// and endpoint identities for that specific provider before any routing occurs.
	for i, s := range m.snap.Providers {
		if d.Fingerprints[s.ID] != m.fingerprints[s.ID] {
			continue
		}
		for _, old := range d.Snapshot.Providers {
			if old.ID == s.ID {
				m.snap.Providers[i] = old
				break
			}
		}
	}
	for _, o := range d.Snapshot.Offerings {
		if h, ok := m.fingerprints[o.ProviderID]; ok && h == d.Fingerprints[o.ProviderID] {
			m.snap.Offerings = append(m.snap.Offerings, o)
		}
	}
	sortSnapshot(&m.snap)
	return m, nil
}

func validateProvider(p core.ProviderConfig) error {
	if _, err := baseURL(p); err != nil {
		return err
	}
	if p.Discovery != "" && p.Discovery != "generic" && p.Discovery != "openrouter" && p.Discovery != "orcarouter" && p.Discovery != "kilo" && p.Discovery != "manual" && p.Discovery != "free_alias" && p.Discovery != "free_tier" && p.Discovery != "google" {
		return fmt.Errorf("unsupported discovery mode")
	}
	if err := validatePricingMode(p); err != nil {
		return err
	}
	if strings.ContainsAny(p.APIKeyEnv, "=\r\n\x00") {
		return fmt.Errorf("invalid key environment name")
	}
	seen := map[string]bool{}
	for _, r := range p.Rules {
		if !validID(r.ID) || seen[r.ID] {
			return fmt.Errorf("invalid or duplicate exact model rule")
		}
		if r.Canonical != "" && (!validID(r.Canonical) || strings.TrimSpace(r.Evidence) == "") {
			return fmt.Errorf("explicit canonical identity requires a valid identifier and documented evidence")
		}
		if r.Tier != "" && !validTier(r.Tier) {
			return fmt.Errorf("unrecognized tier")
		}
		if r.Tier == core.VerifiedFree && strings.TrimSpace(r.Evidence) == "" {
			return fmt.Errorf("verified_free model rule requires evidence")
		}
		if r.Tier == core.VerifiedFree && !hasPricingPolicy(p) {
			if r.FreeUntil.IsZero() || r.FreeUntil.After(time.Now().Add(7*24*time.Hour)) {
				return fmt.Errorf("manual/generic verified_free rules require free_until no more than 7 days ahead")
			}
		}
		if r.Capabilities.Context < 0 {
			return fmt.Errorf("negative context")
		}
		seen[r.ID] = true
	}
	return nil
}

func validTier(s core.Tier) bool {
	return s == core.VerifiedFree || s == core.Freemium || s == core.Trial || s == core.Paid || s == core.Unknown
}
func validID(s string) bool {
	if len(s) < 1 || len(s) > 512 || strings.TrimSpace(s) != s {
		return false
	}
	for _, r := range s {
		if r <= 32 || r == 127 {
			return false
		}
	}
	return true
}

func baseURL(p core.ProviderConfig) (*url.URL, error) {
	u, err := url.Parse(p.BaseURL)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("invalid provider base URL")
	}
	if u.Scheme != "https" {
		if !(u.Scheme == "http" && p.AllowHTTP && isLoopback(u.Hostname())) {
			return nil, fmt.Errorf("HTTPS required (HTTP permitted only for explicit loopback development endpoints)")
		}
	}
	return u, nil
}
func isLoopback(s string) bool {
	if strings.EqualFold(s, "localhost") {
		return true
	}
	ip := net.ParseIP(s)
	return ip != nil && ip.IsLoopback()
}
func hasAuth(p core.ProviderConfig) bool {
	return p.APIKeyEnv == "" || p.Key() != ""
}

// UpdateProvider replaces or adds a provider configuration at runtime without
// restarting the server. It takes effect immediately for syncs and routing.
func (m *Manager) UpdateProvider(p core.ProviderConfig) error {
	p = ApplyBuiltinDefaults(p)
	p.Rules = append([]core.ModelRule(nil), p.Rules...)
	if p.ID == "" || strings.ContainsAny(p.ID, "/: \t\r\n") || len(p.ID) > 128 {
		return fmt.Errorf("invalid provider id")
	}
	if err := validateProvider(p); err != nil {
		return fmt.Errorf("provider %s: %w", p.ID, err)
	}
	b, _ := json.Marshal(p)
	s := sha256.Sum256(b)
	fp := hex.EncodeToString(s[:])

	m.mu.Lock()
	defer m.mu.Unlock()
	found := false
	for i := range m.cfg.Providers {
		if m.cfg.Providers[i].ID == p.ID {
			m.cfg.Providers[i] = p
			found = true
			break
		}
	}
	if !found {
		m.cfg.Providers = append(m.cfg.Providers, p)
		m.snap.Providers = append(m.snap.Providers, core.ProviderStatus{ID: p.ID})
	}
	m.fingerprints[p.ID] = fp
	if !p.EffectiveEnabled() {
		filtered := m.snap.Offerings[:0]
		for _, o := range m.snap.Offerings {
			if o.ProviderID != p.ID {
				filtered = append(filtered, o)
			}
		}
		m.snap.Offerings = filtered
		for i := range m.snap.Providers {
			if m.snap.Providers[i].ID == p.ID {
				m.snap.Providers[i].Error = "disabled"
				m.snap.Providers[i].Count = 0
				m.snap.Providers[i].VerifiedFree = 0
				m.snap.Providers[i].LastSuccess = time.Time{}
				break
			}
		}
		delete(m.verifiedThisRun, p.ID)
	}
	sortSnapshot(&m.snap)
	return nil
}

// SyncProvider refreshes a single provider's catalog immediately.
func (m *Manager) SyncProvider(ctx context.Context, id string) error {
	m.mu.RLock()
	var target *core.ProviderConfig
	for i := range m.cfg.Providers {
		if m.cfg.Providers[i].ID == id {
			cp := m.cfg.Providers[i]
			target = &cp
			break
		}
	}
	m.mu.RUnlock()
	if target == nil {
		return fmt.Errorf("unknown provider %q", id)
	}
	now := time.Now().UTC()
	if !target.EffectiveEnabled() {
		return m.UpdateProvider(*target)
	}
	timeout := 45 * time.Second
	if m.cfg.RequestTimeoutSeconds > 0 && m.cfg.RequestTimeoutSeconds < 120 {
		timeout = time.Duration(m.cfg.RequestTimeoutSeconds) * time.Second
	}
	pc, cancel := context.WithTimeout(ctx, timeout)
	offers, err := m.discover(pc, *target, now)
	cancel()

	m.mu.Lock()
	var status core.ProviderStatus
	statusIdx := -1
	for i, s := range m.snap.Providers {
		if s.ID == id {
			status = s
			statusIdx = i
			break
		}
	}
	status.ID = id
	status.LastAttempt = now
	if err != nil {
		status.Error = err.Error()
		if strings.HasPrefix(err.Error(), "authorization unavailable") {
			delete(m.verifiedThisRun, id)
		}
	} else {
		status.Error = ""
		status.LastSuccess = now
		status.Count = len(offers)
		status.VerifiedFree = 0
		for _, o := range offers {
			if o.Tier == core.VerifiedFree && (o.FreeUntil.IsZero() || now.Before(o.FreeUntil)) {
				status.VerifiedFree++
			}
		}
		var nextOffers []core.Offering
		for _, o := range m.snap.Offerings {
			if o.ProviderID != id {
				nextOffers = append(nextOffers, o)
			}
		}
		nextOffers = append(nextOffers, offers...)
		m.snap.Offerings = nextOffers
		m.verifiedThisRun[id] = true
		delete(m.blockedDuringSync, id)
	}
	if statusIdx >= 0 {
		m.snap.Providers[statusIdx] = status
	} else {
		m.snap.Providers = append(m.snap.Providers, status)
	}
	sortSnapshot(&m.snap)
	snapCopy := copySnapshot(m.snap)
	m.mu.Unlock()
	_ = m.persist(snapCopy)
	return err
}

func (m *Manager) Snapshot() core.Snapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return copySnapshot(m.snap)
}
func copySnapshot(s core.Snapshot) core.Snapshot {
	return core.Snapshot{Offerings: append([]core.Offering{}, s.Offerings...), Providers: append([]core.ProviderStatus{}, s.Providers...)}
}

func (m *Manager) maxAge() time.Duration {
	if m.cfg.MaxCatalogAgeSeconds > 0 {
		return time.Duration(m.cfg.MaxCatalogAgeSeconds) * time.Second
	}
	return defaultMaxAge
}
func (m *Manager) interval() time.Duration {
	if m.cfg.SyncIntervalSeconds > 0 {
		return time.Duration(m.cfg.SyncIntervalSeconds) * time.Second
	}
	return defaultInterval
}

// Available excludes stale, expired, disabled, missing-key and unverified offers.
// Listing can be anonymous only when the config intentionally declares no API key.
func (m *Manager) Available(now time.Time) []core.Offering {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s := m.snap
	providers := map[string]core.ProviderConfig{}
	for _, p := range m.cfg.Providers {
		providers[p.ID] = p
	}
	statuses := map[string]core.ProviderStatus{}
	for _, status := range s.Providers {
		statuses[status.ID] = status
	}
	out := []core.Offering{}
	for _, o := range s.Offerings {
		p, ok := providers[o.ProviderID]
		st := statuses[o.ProviderID]
		if !ok || !p.EffectiveEnabled() || !m.verifiedThisRun[o.ProviderID] || m.blockedDuringSync[o.ProviderID] || !hasAuth(p) || st.LastSuccess.IsZero() || st.LastSuccess.After(now) || now.Sub(st.LastSuccess) > m.maxAge() || strings.HasPrefix(st.Error, "authorization unavailable") || o.Tier != core.VerifiedFree || o.Evidence == "" || o.VerifiedAt.IsZero() || o.VerifiedAt.After(now) || now.Sub(o.VerifiedAt) > m.maxAge() || (!o.FreeUntil.IsZero() && !now.Before(o.FreeUntil)) {
			continue
		}
		out = append(out, o)
	}
	return out
}

type refreshResult struct {
	p      core.ProviderConfig
	offers []core.Offering
	now    time.Time
	err    error
}

// Sync replaces each successful provider catalog, including an empty successful
// list. A failing provider keeps its last successful results and records failure.
// It returns aggregate failures to the caller without discarding other successes.
func (m *Manager) Sync(ctx context.Context) error {
	select {
	case m.refreshing <- struct{}{}:
		defer func() { <-m.refreshing }()
	case <-ctx.Done():
		return ctx.Err()
	}
	prev := m.Snapshot()
	m.mu.RLock()
	providersCopy := append([]core.ProviderConfig(nil), m.cfg.Providers...)
	m.mu.RUnlock()
	result := core.Snapshot{Offerings: []core.Offering{}, Providers: []core.ProviderStatus{}}
	statusMap := map[string]core.ProviderStatus{}
	prevMap := map[string][]core.Offering{}
	for _, s := range prev.Providers {
		statusMap[s.ID] = s
	}
	for _, o := range prev.Offerings {
		prevMap[o.ProviderID] = append(prevMap[o.ProviderID], o)
	}
	work := make(chan core.ProviderConfig)
	results := make(chan refreshResult, 4)
	workers := 4
	if len(providersCopy) < workers {
		workers = len(providersCopy)
	}
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for p := range work {
				now := time.Now().UTC()
				if !p.EffectiveEnabled() {
					results <- refreshResult{p: p, now: now}
					continue
				}
				timeout := 45 * time.Second
				if m.cfg.RequestTimeoutSeconds > 0 && m.cfg.RequestTimeoutSeconds < 120 {
					timeout = time.Duration(m.cfg.RequestTimeoutSeconds) * time.Second
				}
				pc, cancel := context.WithTimeout(ctx, timeout)
				offers, err := m.discover(pc, p, now)
				cancel()
				results <- refreshResult{p: p, offers: offers, now: now, err: err}
			}
		}()
	}
	go func() {
		for _, p := range providersCopy {
			work <- p
		}
		close(work)
		wg.Wait()
		close(results)
	}()
	var errs []error
	success := map[string]bool{}
	oversized := false
	for r := range results {
		s := statusMap[r.p.ID]
		s.ID = r.p.ID
		s.LastAttempt = r.now
		offers := r.offers
		if !r.p.EffectiveEnabled() {
			s.Error = "disabled"
			s.LastSuccess = time.Time{}
			offers = nil
		} else if r.err != nil {
			s.Error = r.err.Error()
			errs = append(errs, fmt.Errorf("%s: %w", r.p.ID, r.err))
			offers = prevMap[r.p.ID]
		} else {
			s.Error = ""
			s.LastSuccess = r.now
			success[r.p.ID] = true
		}
		// Prevent a known reclassification/retirement from being routed while slower
		// providers are still refreshing. A transient transport failure retains the
		// prior fresh snapshot for providers verified in this process.
		if !r.p.EffectiveEnabled() || (r.err != nil && strings.HasPrefix(r.err.Error(), "authorization unavailable")) || (r.err == nil && withdrawsFree(prevMap[r.p.ID], offers)) {
			m.mu.Lock()
			m.blockedDuringSync[r.p.ID] = true
			m.mu.Unlock()
		}
		s.Count = len(offers)
		s.VerifiedFree = 0
		for _, o := range offers {
			if o.Tier == core.VerifiedFree && (o.FreeUntil.IsZero() || r.now.Before(o.FreeUntil)) {
				s.VerifiedFree++
			}
		}
		result.Providers = append(result.Providers, s)
		if len(result.Offerings)+len(offers) > maxCatalogModels {
			oversized = true
		}
		if !oversized {
			result.Offerings = append(result.Offerings, offers...)
		}
	}
	if oversized {
		// Retain prior rows for inspection, but do not continue serving their prices.
		for i := range prev.Providers {
			prev.Providers[i].Error = "aggregate catalog exceeds safety limit; routing paused until successful refresh"
			prev.Providers[i].LastSuccess = time.Time{}
		}
		m.mu.Lock()
		m.snap = prev
		m.verifiedThisRun = map[string]bool{}
		m.blockedDuringSync = map[string]bool{}
		m.mu.Unlock()
		_ = m.persist(prev)
		return errors.Join(append(errs, fmt.Errorf("aggregate catalog exceeds %d entry safety limit; previous cache retained but routing paused", maxCatalogModels))...)
	}
	sortSnapshot(&result)
	// Publish the new in-memory decisions even if persistence fails. A
	// successful price refresh that discovers a paid offer must shut off the
	// old free route immediately, not leave it active due to a disk error.
	m.mu.Lock()
	m.snap = result
	for id := range success {
		m.verifiedThisRun[id] = true
	}
	m.blockedDuringSync = map[string]bool{}
	m.mu.Unlock()
	if err := m.persist(result); err != nil {
		return errors.Join(append(errs, err)...)
	}
	return errors.Join(errs...)
}

func withdrawsFree(old, new []core.Offering) bool {
	free := map[string]core.Offering{}
	for _, o := range new {
		if o.Tier == core.VerifiedFree {
			free[o.ModelID] = o
		}
	}
	for _, o := range old {
		if o.Tier == core.VerifiedFree {
			n, ok := free[o.ModelID]
			if !ok || n.CanonicalID != o.CanonicalID || n.Capabilities != o.Capabilities {
				return true
			}
		}
	}
	return false
}
func sortSnapshot(s *core.Snapshot) {
	sort.Slice(s.Providers, func(i, j int) bool { return s.Providers[i].ID < s.Providers[j].ID })
	sort.Slice(s.Offerings, func(i, j int) bool {
		a, b := s.Offerings[i], s.Offerings[j]
		if a.ProviderID != b.ProviderID {
			return a.ProviderID < b.ProviderID
		}
		return a.ModelID < b.ModelID
	})
}

func (m *Manager) persist(s core.Snapshot) error {
	d := diskCatalog{Version: 1, Fingerprints: m.fingerprints, Snapshot: s}
	b, err := json.Marshal(d)
	if err != nil {
		return fmt.Errorf("encode catalog: %w", err)
	}
	if len(b) > maxCacheSize {
		return fmt.Errorf("catalog cache exceeds size limit")
	}
	f, err := os.CreateTemp(filepath.Dir(m.path), ".catalog-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary catalog: %w", err)
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err = f.Write(b); err != nil {
		return fmt.Errorf("write catalog: %w", err)
	}
	if err = f.Sync(); err != nil {
		return fmt.Errorf("sync catalog: %w", err)
	}
	if err = f.Close(); err != nil {
		return fmt.Errorf("close catalog: %w", err)
	}
	if err = os.Rename(f.Name(), m.path); err != nil {
		return fmt.Errorf("replace catalog: %w", err)
	}
	// Best-effort directory sync; a crash before this call may lose the rename.
	if dir, e := os.Open(filepath.Dir(m.path)); e == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}

// Run syncs immediately, then schedules each next refresh after the previous
// one completes. Failed syncs back off exponentially (bounded by 4 intervals).
func (m *Manager) Run(ctx context.Context) {
	delay := time.Duration(0)
	for {
		if delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				return
			}
		}
		err := m.Sync(ctx)
		if ctx.Err() != nil {
			return
		}
		if err == nil || delay == 0 {
			delay = m.interval()
		} else {
			delay *= 2
			if delay > 4*m.interval() {
				delay = 4 * m.interval()
			}
		}
	}
}
