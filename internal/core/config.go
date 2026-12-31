package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func Defaults() Config {
	return Config{Listen: "127.0.0.1:8080", TokenEnv: "OLR_TOKEN", DataDir: "data", SyncIntervalSeconds: 1800, MaxCatalogAgeSeconds: 7200, RequestTimeoutSeconds: 180, MaxBodyBytes: 8 << 20, MaxConcurrent: 16, MaxAttempts: 5}
}
func LoadConfig(path string) (Config, error) {
	c := Defaults()
	f, err := os.Open(path)
	if err != nil {
		return c, err
	}
	defer f.Close()
	if st, e := f.Stat(); e != nil || st.Size() > 2<<20 {
		return c, errors.New("configuration exceeds 2 MiB or cannot be read")
	}
	d := json.NewDecoder(io.LimitReader(f, 2<<20))
	d.DisallowUnknownFields()
	if err = d.Decode(&c); err != nil {
		return c, err
	}
	var extra any
	if err = d.Decode(&extra); err != io.EOF {
		return c, errors.New("trailing configuration data")
	}
	if !filepath.IsAbs(c.DataDir) {
		c.DataDir = filepath.Join(filepath.Dir(path), c.DataDir)
	}
	return c, c.Validate()
}
func (c Config) Validate() error {
	if _, _, e := net.SplitHostPort(c.Listen); e != nil {
		return errors.New("listen must be an address with port")
	}
	if !envName.MatchString(c.TokenEnv) {
		return errors.New("invalid token_env")
	}
	if c.DataDir == "" || c.SyncIntervalSeconds < 10 || c.SyncIntervalSeconds > 86400 || c.MaxCatalogAgeSeconds < c.SyncIntervalSeconds || c.MaxCatalogAgeSeconds > 604800 || c.RequestTimeoutSeconds < 1 || c.RequestTimeoutSeconds > 3600 || c.MaxBodyBytes < 1024 || c.MaxBodyBytes > 64<<20 || c.MaxConcurrent < 1 || c.MaxConcurrent > 256 || c.MaxAttempts < 1 || c.MaxAttempts > 32 {
		return errors.New("invalid data_dir, intervals, timeout, body or concurrency limits")
	}
	if len(c.Providers) > 256 {
		return errors.New("too many providers")
	}
	seen := map[string]bool{}
	totalRPM := 0
	for _, p := range c.Providers {
		if !identifier.MatchString(p.ID) || seen[p.ID] {
			return fmt.Errorf("invalid/duplicate provider id %q", p.ID)
		}
		seen[p.ID] = true
		if p.Discovery != "generic" && p.Discovery != "openrouter" && p.Discovery != "manual" && p.Discovery != "orcarouter" && p.Discovery != "kilo" && p.Discovery != "free_alias" && p.Discovery != "free_tier" && p.Discovery != "google" && p.Discovery != "auto" {
			return fmt.Errorf("provider %s invalid discovery mode", p.ID)
		}
		if p.Discovery != "auto" {
			u, e := url.Parse(p.BaseURL)
			if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && !(u.Scheme == "http" && p.AllowHTTP && (strings.EqualFold(u.Hostname(), "localhost") || (net.ParseIP(u.Hostname()) != nil && net.ParseIP(u.Hostname()).IsLoopback())))) {
				return fmt.Errorf("provider %s requires a valid HTTPS base URL (HTTP requires allow_http)", p.ID)
			}
			switch p.Discovery {
			case "openrouter":
				if u.Scheme != "https" || !(strings.EqualFold(u.Hostname(), "openrouter.ai") || strings.EqualFold(u.Hostname(), "www.openrouter.ai")) || u.Port() != "" || strings.TrimRight(u.Path, "/") != "/api/v1" || p.APIKeyEnv == "" {
					return fmt.Errorf("provider %s OpenRouter pricing adapter requires its official HTTPS API and an API key environment name", p.ID)
				}
			case "orcarouter":
				validOrca := (strings.EqualFold(u.Hostname(), "www.orcarouter.ai") && strings.TrimRight(u.Path, "/") == "/api/v1") ||
					(strings.EqualFold(u.Hostname(), "api.orcarouter.ai") && strings.TrimRight(u.Path, "/") == "/v1")
				if u.Scheme != "https" || !validOrca || u.Port() != "" || p.APIKeyEnv == "" {
					return fmt.Errorf("provider %s OrcaRouter adapter requires its official HTTPS API and an API key environment name", p.ID)
				}
			case "kilo":
				if u.Scheme != "https" || !strings.EqualFold(u.Hostname(), "ai-gateway.kilo.ai") || u.Port() != "" || strings.TrimRight(u.Path, "/") != "/api/v1" || p.APIKeyEnv != "" {
					return fmt.Errorf("provider %s Kilo adapter requires anonymous official HTTPS API (no BYOK)", p.ID)
				}
			}
		} else if p.BaseURL != "" {
			u, e := url.Parse(p.BaseURL)
			if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && !(u.Scheme == "http" && p.AllowHTTP && (strings.EqualFold(u.Hostname(), "localhost") || (net.ParseIP(u.Hostname()) != nil && net.ParseIP(u.Hostname()).IsLoopback())))) {
				return fmt.Errorf("provider %s requires a valid HTTPS base URL (HTTP requires allow_http)", p.ID)
			}
		}
		if p.APIKeyEnv != "" && (!envName.MatchString(p.APIKeyEnv) || p.APIKeyEnv == c.TokenEnv) {
			return fmt.Errorf("provider %s invalid api_key_env", p.ID)
		}
		totalRPM += p.RequestsPerMinute
		if p.UnknownContextLimit < 0 || p.UnknownContextLimit > 8192 {
			return fmt.Errorf("provider %s unknown_context_limit must be between 0 and 8192", p.ID)
		}
		if p.RequestsPerMinute < 0 || p.RequestsPerMinute > 10000 || p.RequestsPerDay < 0 || p.RequestsPerDay > 10000000 || p.Priority < 0 {
			return fmt.Errorf("provider %s invalid limit/priority", p.ID)
		}
		if p.QuotaGroup != "" && !identifier.MatchString(p.QuotaGroup) {
			return fmt.Errorf("provider %s invalid quota_group", p.ID)
		}
		if len(p.ExtraHeaders) > 16 {
			return fmt.Errorf("provider %s too many extra_headers", p.ID)
		}
		for k, v := range p.ExtraHeaders {
			if strings.TrimSpace(k) == "" || strings.ContainsAny(k, "\r\n:") || strings.ContainsAny(v, "\r\n") || strings.EqualFold(k, "Authorization") {
				return fmt.Errorf("provider %s invalid extra header %q", p.ID, k)
			}
		}
		if (p.Discovery == "openrouter" || p.Discovery == "orcarouter" || p.Discovery == "kilo") && p.ModelsPath != "" && p.ModelsPath != "models" {
			return fmt.Errorf("provider %s official pricing discovery requires the standard models path", p.ID)
		}
		if p.ModelsPath != "" && (strings.Contains(p.ModelsPath, "..") || strings.ContainsAny(p.ModelsPath, "?#\\") || strings.Contains(p.ModelsPath, "://") || strings.HasPrefix(p.ModelsPath, "//")) {
			return fmt.Errorf("provider %s invalid models_path", p.ID)
		}
		if len(p.Rules) > 10000 {
			return fmt.Errorf("provider %s too many rules", p.ID)
		}
		rules := map[string]bool{}
		for _, r := range p.Rules {
			if strings.TrimSpace(r.ID) == "" || len(r.ID) > 512 || rules[r.ID] || len(r.Canonical) > 512 {
				return fmt.Errorf("provider %s invalid/duplicate rule", p.ID)
			}
			rules[r.ID] = true
			switch r.Tier {
			case "":
				if p.Discovery == "manual" || p.Discovery == "generic" {
					return fmt.Errorf("provider %s manual/generic rule requires explicit tier", p.ID)
				}
			case VerifiedFree, Freemium, Trial, Paid, Unknown:
			default:
				return fmt.Errorf("provider %s invalid tier", p.ID)
			}
			if r.Tier == VerifiedFree && (p.Discovery == "manual" || p.Discovery == "generic") && (r.FreeUntil.IsZero() || r.FreeUntil.After(time.Now().Add(7*24*time.Hour))) {
				return fmt.Errorf("provider %s manually verified free rule needs an explicit free_until date at most seven days ahead", p.ID)
			}
			if r.Tier == VerifiedFree && strings.TrimSpace(r.Evidence) == "" {
				return fmt.Errorf("provider %s free rule needs evidence", p.ID)
			}
			if r.Canonical != "" && strings.TrimSpace(r.Evidence) == "" {
				return fmt.Errorf("provider %s explicit canonical mapping requires evidence", p.ID)
			}
			if r.Capabilities.Context < 0 {
				return fmt.Errorf("provider %s negative context", p.ID)
			}
		}
	}
	if totalRPM > 100000 {
		return errors.New("sum of configured per-minute request limits exceeds 100000")
	}
	return nil
}
func (c Config) Timeout() time.Duration { return time.Duration(c.RequestTimeoutSeconds) * time.Second }
func (p ProviderConfig) Key() string {
	if k := strings.TrimSpace(p.APIKey); k != "" {
		return k
	}
	if p.APIKeyEnv != "" {
		if v := strings.TrimSpace(os.Getenv(p.APIKeyEnv)); v != "" {
			return v
		}
	}
	return p.DefaultAPIKey
}
func (p ProviderConfig) HasExplicitKey() bool {
	if strings.TrimSpace(p.APIKey) != "" {
		return true
	}
	return p.APIKeyEnv != "" && strings.TrimSpace(os.Getenv(p.APIKeyEnv)) != ""
}
func (p ProviderConfig) EffectiveEnabled() bool {
	if p.Enabled {
		return true
	}
	if p.AutoEnableWithKey && p.HasExplicitKey() {
		return true
	}
	return false
}
func (p ProviderConfig) Authorized() bool {
	return p.EffectiveEnabled() && (p.APIKeyEnv == "" || p.Key() != "")
}

// APIURL appends a trusted, fixed API suffix to the operator-defined base URL.
func (p ProviderConfig) APIURL(path string) string {
	return strings.TrimRight(p.BaseURL, "/") + "/" + strings.TrimLeft(path, "/")
}
