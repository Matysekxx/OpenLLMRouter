package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func normalizeRouterBaseURL(raw string, allowHTTP bool) (string, error) {
	if strings.TrimSpace(raw) == "" {
		raw = "http://127.0.0.1:8080"
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("provide an HTTP(S) router URL without credentials, query, or fragment")
	}
	host := u.Hostname()
	isLoopback := strings.EqualFold(host, "localhost")
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		isLoopback = true
	}
	if u.Scheme == "http" && !isLoopback && !allowHTTP {
		return "", errors.New("use HTTPS for remote routers, or pass -allow-http / OLR_ALLOW_HTTP=1 on a trusted network")
	}
	p := strings.TrimRight(u.Path, "/")
	if !strings.HasSuffix(p, "/v1") {
		p += "/v1"
	}
	u.Path = p
	return strings.TrimRight(u.String(), "/"), nil
}

func fetchCodexCatalog(baseURL, token string) ([]byte, []string, error) {
	req, err := http.NewRequest(http.MethodGet, baseURL+"/codex/models", nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	client := &http.Client{
		Timeout: 20 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to reach router at %s: %w", baseURL, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("router catalog request failed (HTTP %d)", resp.StatusCode)
	}
	var parsed struct {
		Models []struct {
			Slug          string `json:"slug"`
			ContextWindow int    `json:"context_window"`
		} `json:"models"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, nil, fmt.Errorf("invalid catalog JSON from router: %w", err)
	}
	slugs := make([]string, 0, len(parsed.Models))
	for _, m := range parsed.Models {
		if m.Slug != "" && m.ContextWindow > 0 {
			slugs = append(slugs, m.Slug)
		}
	}
	if len(slugs) == 0 {
		return nil, nil, errors.New("router returned 0 available free models; enable a provider and sync in the dashboard first")
	}
	return body, slugs, nil
}

func chooseCodexModel(slugs []string, preferred string) (string, error) {
	if len(slugs) == 0 {
		return "", errors.New("no models available in catalog")
	}
	if preferred != "" {
		for _, s := range slugs {
			if s == preferred {
				return preferred, nil
			}
		}
		return "", fmt.Errorf("requested model %q is not in the live Codex catalog", preferred)
	}
	for _, s := range slugs {
		if s == "auto" {
			return "auto", nil
		}
	}
	return slugs[0], nil
}

func tomlStr(v string) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func codexCLIArgs(baseURL, catalogPath, model string, forwarded []string) []string {
	pairs := [][2]string{
		{"model", tomlStr(model)},
		{"model_provider", tomlStr("olr")},
		{"model_catalog_json", tomlStr(catalogPath)},
		{"model_providers.olr.name", tomlStr("Open LLM Router")},
		{"model_providers.olr.base_url", tomlStr(baseURL)},
		{"model_providers.olr.wire_api", tomlStr("responses")},
		{"model_providers.olr.env_key", tomlStr("OLR_TOKEN")},
		{"model_providers.olr.requires_openai_auth", "false"},
	}
	args := make([]string, 0, len(pairs)*2+len(forwarded))
	for _, kv := range pairs {
		args = append(args, "-c", kv[0]+"="+kv[1])
	}
	return append(args, forwarded...)
}

func findCodexBinary(override string) (string, error) {
	if strings.TrimSpace(override) != "" {
		return override, nil
	}
	if p, err := exec.LookPath("codex"); err == nil {
		return p, nil
	}
	if runtime.GOOS == "windows" {
		for _, name := range []string{"codex.exe", "codex.cmd"} {
			if p, err := exec.LookPath(name); err == nil {
				return p, nil
			}
		}
	}
	return "", errors.New("Codex CLI not found in PATH; install Codex CLI, set -codex-bin / OLR_CODEX_BIN, or use -setup for Codex Desktop")
}

const (
	olrBlockStart = "# BEGIN OPEN-LLM-ROUTER"
	olrBlockEnd   = "# END OPEN-LLM-ROUTER"
)

func setupCodexFilesInDir(codexDir, baseURL, model string, catalogBytes []byte) (configPath, catalogPath string, err error) {
	if err = os.MkdirAll(codexDir, 0700); err != nil {
		return "", "", err
	}
	catalogPath = filepath.Join(codexDir, "olr-models.json")
	if err = os.WriteFile(catalogPath, catalogBytes, 0600); err != nil {
		return "", "", err
	}
	configPath = filepath.Join(codexDir, "config.toml")
	var existing string
	if raw, readErr := os.ReadFile(configPath); readErr == nil {
		existing = string(raw)
		_ = os.WriteFile(configPath+".bak", raw, 0600)
	}

	// Strip any previous managed block
	if i := strings.Index(existing, olrBlockStart); i >= 0 {
		if j := strings.Index(existing[i:], olrBlockEnd); j >= 0 {
			end := i + j + len(olrBlockEnd)
			if end < len(existing) && existing[end] == '\r' {
				end++
			}
			if end < len(existing) && existing[end] == '\n' {
				end++
			}
			existing = existing[:i] + existing[end:]
		}
	}
	existing = strings.TrimSpace(existing)

	// Normalize path separators to forward slashes for clean TOML on Windows & Linux
	tomlCatalog := filepath.ToSlash(catalogPath)
	topBlock := strings.Join([]string{
		olrBlockStart,
		"model = " + tomlStr(model),
		`model_provider = "olr"`,
		"model_catalog_json = " + tomlStr(tomlCatalog),
		"",
		"[model_providers.olr]",
		`name = "Open LLM Router"`,
		"base_url = " + tomlStr(baseURL),
		`env_key = "OLR_TOKEN"`,
		`wire_api = "responses"`,
		"requires_openai_auth = false",
		olrBlockEnd,
	}, "\n")

	var final string
	if existing == "" {
		final = topBlock + "\n"
	} else {
		// Place top-level keys before any existing [tables] if no [table] starts at top,
		// or append cleanly if existing config has its own top-level settings.
		final = topBlock + "\n\n" + existing + "\n"
	}
	if err = os.WriteFile(configPath, []byte(final), 0600); err != nil {
		return "", "", err
	}
	return configPath, catalogPath, nil
}

func runCodex(args []string) error {
	fs := flag.NewFlagSet("codex", flag.ContinueOnError)
	urlFlag := fs.String("url", firstNonEmpty(os.Getenv("OLR_URL"), os.Getenv("OPENLLMROUTER_URL"), "http://127.0.0.1:8080"), "Open LLM Router URL")
	tokenFlag := fs.String("token", firstNonEmpty(os.Getenv("OLR_TOKEN"), os.Getenv("OPENLLMROUTER_API_KEY")), "Router bearer token (defaults to OLR_TOKEN)")
	modelFlag := fs.String("model", firstNonEmpty(os.Getenv("OLR_MODEL")), "Model or Auto Mode slug (defaults to auto)")
	allowHTTP := fs.Bool("allow-http", os.Getenv("OLR_ALLOW_HTTP") == "1" || os.Getenv("OPENLLMROUTER_ALLOW_HTTP") == "1", "Allow non-loopback HTTP router URL")
	codexBin := fs.String("codex-bin", firstNonEmpty(os.Getenv("OLR_CODEX_BIN"), os.Getenv("OPENLLMROUTER_CODEX_BIN")), "Explicit path to codex CLI binary")
	setupOnly := fs.Bool("setup", false, "Write ~/.codex/config.toml and ~/.codex/olr-models.json for Codex Desktop/CLI without launching")
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: olr codex [flags] [-- codex-args...]\n\nFlags:\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	token := strings.TrimSpace(*tokenFlag)
	if token == "" {
		return errors.New("set OLR_TOKEN (or pass -token) to your Open LLM Router access token")
	}
	baseURL, err := normalizeRouterBaseURL(*urlFlag, *allowHTTP)
	if err != nil {
		return err
	}
	catalogBytes, slugs, err := fetchCodexCatalog(baseURL, token)
	if err != nil {
		return err
	}
	model, err := chooseCodexModel(slugs, strings.TrimSpace(*modelFlag))
	if err != nil {
		return err
	}

	if *setupOnly {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		cfgPath, catPath, err := setupCodexFilesInDir(filepath.Join(home, ".codex"), baseURL, model, catalogBytes)
		if err != nil {
			return err
		}
		fmt.Printf("Open LLM Router configured for Codex (%d models, default: %s)\n", len(slugs), model)
		fmt.Printf("  Config:  %s\n", cfgPath)
		fmt.Printf("  Catalog: %s\n", catPath)
		if runtime.GOOS == "windows" {
			fmt.Println("\nIf using Codex Desktop, ensure OLR_TOKEN is set in your Windows user environment and restart Codex:")
			fmt.Println(`  [Environment]::SetEnvironmentVariable("OLR_TOKEN", "<your-token>", "User")`)
		} else {
			fmt.Println("\nEnsure OLR_TOKEN is exported in your shell before starting Codex.")
		}
		return nil
	}

	bin, err := findCodexBinary(*codexBin)
	if err != nil {
		return err
	}
	tmpDir, err := os.MkdirTemp("", "olr-codex-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)
	catPath := filepath.Join(tmpDir, "models.json")
	if err := os.WriteFile(catPath, catalogBytes, 0600); err != nil {
		return err
	}

	fmt.Printf("Open LLM Router: %d models ready, default %s\n", len(slugs), model)
	cmdArgs := codexCLIArgs(baseURL, catPath, model, fs.Args())
	cmd := exec.Command(bin, cmdArgs...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = append(os.Environ(), "OLR_TOKEN="+token)
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			os.Exit(exitErr.ExitCode())
		}
		return err
	}
	return nil
}
