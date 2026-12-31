package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"openllmrouter/internal/core"
)

type preference struct {
	ProviderID string `json:"provider_id"`
	ModelID    string `json:"model_id"`
}
type preferenceStore struct {
	mu     sync.Mutex
	path   string
	values map[string]preference
}

func openPreferences(dir string) (*preferenceStore, error) {
	p := &preferenceStore{path: filepath.Join(dir, "preferences.json"), values: map[string]preference{}}
	f, e := os.Open(p.path)
	if errors.Is(e, os.ErrNotExist) {
		return p, nil
	}
	if e != nil {
		return nil, e
	}
	defer f.Close()
	if st, e := f.Stat(); e != nil || st.Size() > 2<<20 {
		return nil, errors.New("invalid preference store size")
	}
	d := json.NewDecoder(f)
	if e = d.Decode(&p.values); e != nil || p.values == nil || len(p.values) > 4096 {
		return nil, errors.New("invalid preference store")
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return nil, errors.New("trailing preference data")
	}
	return p, nil
}
func (p *preferenceStore) snapshot() map[string]preference {
	p.mu.Lock()
	defer p.mu.Unlock()
	m := map[string]preference{}
	for k, v := range p.values {
		m[k] = v
	}
	return m
}
func (p *preferenceStore) apply(model string, v preference) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	m := make(map[string]preference, len(p.values))
	for k, v := range p.values {
		m[k] = v
	}
	if v.ProviderID == "" {
		delete(m, model)
	} else {
		m[model] = v
	}
	if len(m) > 4096 {
		return errors.New("preference limit reached")
	}
	b, e := json.MarshalIndent(m, "", "  ")
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(p.path), ".preferences-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if e = f.Chmod(0600); e == nil {
		_, e = f.Write(b)
	}
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e == nil {
		e = ce
	}
	if e != nil {
		return e
	}
	if e = os.Rename(f.Name(), p.path); e != nil {
		return e
	}
	p.values = m
	return nil
}
func (p *preferenceStore) order(model string, offers []core.Offering) []core.Offering {
	p.mu.Lock()
	v := p.values[model]
	p.mu.Unlock()
	for i, o := range offers {
		if o.ProviderID == v.ProviderID && o.ModelID == v.ModelID && i > 0 {
			copy(offers[1:i+1], offers[:i])
			offers[0] = o
			break
		}
	}
	return offers
}
func (g *Gateway) setPreference(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	var in struct {
		Model      string `json:"model"`
		ProviderID string `json:"provider_id"`
		ModelID    string `json:"model_id"`
	}
	if e := d.Decode(&in); e != nil || in.Model == "" || len(in.Model) > 512 || len(in.ProviderID) > 64 || len(in.ModelID) > 512 || (in.ProviderID == "") != (in.ModelID == "") {
		apiError(w, 400, "invalid_preference", "Invalid model or provider preference")
		return
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		apiError(w, 400, "invalid_preference", "Trailing data")
		return
	}
	if in.ProviderID != "" {
		ok := false
		for _, o := range g.available() {
			if o.CanonicalID == in.Model && o.ProviderID == in.ProviderID && o.ModelID == in.ModelID {
				ok = true
				break
			}
		}
		if !ok {
			apiError(w, 400, "invalid_preference", "Preference must identify an available verified-free offering of the exact model")
			return
		}
	}
	if e := g.preferences.apply(in.Model, preference{in.ProviderID, in.ModelID}); e != nil {
		apiError(w, 500, "preference_write_failed", "Could not persist preference")
		return
	}
	jsonWrite(w, 200, object{"preferences": g.preferences.snapshot()})
}
func (g *Gateway) preferenceReason(model string, o core.Offering) string {
	p := g.preferences.snapshot()[model]
	if p.ProviderID == o.ProviderID && p.ModelID == o.ModelID {
		return "explicit endpoint preference (still passed health/quota/capability checks)"
	}
	score := g.routing.Explain(o, time.Now())
	return fmt.Sprintf("ranked free endpoint: score %.1f, %d recent samples, latency %.1fms, reliability penalty %.1fms", score.Score, score.SampleCount, score.LatencyCostMS, score.ReliabilityPenaltyMS)
}
