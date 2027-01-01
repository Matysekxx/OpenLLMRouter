package main

import (
	"bufio"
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

func readDotEnvToken(path string) string {
	return readDotEnvTokenForKey(path, "OLR_TOKEN")
}

func readDotEnvTokenForKey(path, key string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "export ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(k) != key {
			continue
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
			v = v[1 : len(v)-1]
		}
		return strings.TrimSpace(v)
	}
	return ""
}

func replaceEnvVar(env []string, key, value string) []string {
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, entry := range env {
		k, _, ok := strings.Cut(entry, "=")
		match := ok && (k == key || (runtime.GOOS == "windows" && strings.EqualFold(k, key)))
		if match {
			if !replaced {
				out = append(out, key+"="+value)
				replaced = true
			}
			continue
		}
		out = append(out, entry)
	}
	if !replaced {
		out = append(out, key+"="+value)
	}
	return out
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

func windowsCodexAppInstallDir() string {
	if runtime.GOOS != "windows" {
		return ""
	}
	out, err := exec.Command("powershell", "-NoProfile", "-Command", "(Get-AppxPackage OpenAI.Codex | Select-Object -First 1).InstallLocation").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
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
		if installDir := windowsCodexAppInstallDir(); installDir != "" {
			bundled := filepath.Join(installDir, "app", "resources", "codex.exe")
			if st, err := os.Stat(bundled); err == nil && !st.IsDir() {
				return bundled, nil
			}
		}
	}
	return "", errors.New("Codex CLI not found in PATH or Windows Codex app package; install Codex, set -codex-bin / OLR_CODEX_BIN, or use -setup")
}

func findCodexDesktopBinary(override string) (string, error) {
	if strings.TrimSpace(override) != "" {
		return override, nil
	}
	switch runtime.GOOS {
	case "windows":
		// Official MSIX AppExecutionAlias for OpenAI.Codex desktop app
		// (preserves MSIX package identity and inherits CODEX_HOME).
		if p, err := exec.LookPath("chatgpt-desktop.exe"); err == nil {
			return p, nil
		}
		if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
			alias := filepath.Join(localAppData, "Microsoft", "WindowsApps", "chatgpt-desktop.exe")
			if _, err := os.Stat(alias); err == nil {
				return alias, nil
			}
			matches, _ := filepath.Glob(filepath.Join(localAppData, "Microsoft", "WindowsApps", "OpenAI.Codex_*", "chatgpt-desktop.exe"))
			if len(matches) > 0 {
				return matches[0], nil
			}
		}
		if installDir := windowsCodexAppInstallDir(); installDir != "" {
			for _, name := range []string{"ChatGPT.exe", "Codex.exe"} {
				exe := filepath.Join(installDir, "app", name)
				if st, err := os.Stat(exe); err == nil && !st.IsDir() {
					return exe, nil
				}
			}
		}
	case "darwin":
		exe := "/Applications/Codex.app/Contents/MacOS/Codex"
		if st, err := os.Stat(exe); err == nil && !st.IsDir() {
			return exe, nil
		}
	}
	return "", errors.New("Codex Desktop binary not found; pass -codex-bin / OLR_CODEX_BIN or launch CLI without -desktop")
}

const (
	olrBlockStart = "# BEGIN OPEN-LLM-ROUTER"
	olrBlockEnd   = "# END OPEN-LLM-ROUTER"
)

func setupCodexFilesInDir(codexDir, baseURL, token, model string, catalogBytes []byte) (configPath, catalogPath string, err error) {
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
		`web_search = "disabled"`,
		"",
		"[model_providers.olr]",
		`name = "Open LLM Router"`,
		"base_url = " + tomlStr(baseURL),
		`wire_api = "responses"`,
		"experimental_bearer_token = " + tomlStr(token),
		"requires_openai_auth = false",
		olrBlockEnd,
	}, "\n")

	var final string
	if existing == "" {
		final = topBlock + "\n"
	} else {
		final = topBlock + "\n\n" + existing + "\n"
	}
	if err = os.WriteFile(configPath, []byte(final), 0600); err != nil {
		return "", "", err
	}
	return configPath, catalogPath, nil
}

func runCodex(args []string) error {
	home, homeErr := os.UserHomeDir()
	defaultCodexHome := ""
	if homeErr == nil && home != "" {
		defaultCodexHome = filepath.Join(home, ".codex-olr")
	}

	fs := flag.NewFlagSet("codex", flag.ContinueOnError)
	urlFlag := fs.String("url", firstNonEmpty(os.Getenv("OLR_URL"), os.Getenv("OPENLLMROUTER_URL"), "http://127.0.0.1:8080"), "Open LLM Router URL")
	tokenFlag := fs.String("token", firstNonEmpty(os.Getenv("OLR_TOKEN"), os.Getenv("OPENLLMROUTER_API_KEY")), "Router bearer token (defaults to OLR_TOKEN or .env)")
	modelFlag := fs.String("model", firstNonEmpty(os.Getenv("OLR_MODEL")), "Model or Auto Mode slug (defaults to auto)")
	allowHTTP := fs.Bool("allow-http", os.Getenv("OLR_ALLOW_HTTP") == "1" || os.Getenv("OPENLLMROUTER_ALLOW_HTTP") == "1", "Allow non-loopback HTTP router URL")
	codexBin := fs.String("codex-bin", firstNonEmpty(os.Getenv("OLR_CODEX_BIN"), os.Getenv("OPENLLMROUTER_CODEX_BIN")), "Explicit path to codex CLI or Desktop binary")
	codexHomeFlag := fs.String("codex-home", firstNonEmpty(os.Getenv("OLR_CODEX_HOME"), defaultCodexHome), "Isolated CODEX_HOME directory used for launching (leaves ~/.codex untouched)")
	desktop := fs.Bool("desktop", false, "Launch Codex Desktop app in isolated CODEX_HOME instead of CLI")
	setupOnly := fs.Bool("setup", false, "Write ~/.codex/config.toml and ~/.codex/olr-models.json permanently without launching")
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
	token := firstNonEmpty(*tokenFlag, readDotEnvToken(".env"))
	if token == "" {
		return errors.New("set OLR_TOKEN (or pass -token / define OLR_TOKEN in .env) to your Open LLM Router access token")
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
		if home == "" {
			if homeErr != nil {
				return homeErr
			}
			return errors.New("could not determine user home directory")
		}
		cfgPath, catPath, err := setupCodexFilesInDir(filepath.Join(home, ".codex"), baseURL, token, model, catalogBytes)
		if err != nil {
			return err
		}
		fmt.Printf("Open LLM Router permanently configured for Codex (%d models, default: %s)\n", len(slugs), model)
		fmt.Printf("  Config:  %s\n", cfgPath)
		fmt.Printf("  Catalog: %s\n", catPath)
		fmt.Println("\nRestart Codex Desktop/CLI to load the updated catalog. Your previous config was backed up to config.toml.bak.")
		return nil
	}

	codexHome := strings.TrimSpace(*codexHomeFlag)
	if codexHome == "" {
		return errors.New("could not determine isolated CODEX_HOME; pass -codex-home")
	}
	cfgPath, catPath, err := setupCodexFilesInDir(codexHome, baseURL, token, model, catalogBytes)
	if err != nil {
		return err
	}
	childEnv := replaceEnvVar(os.Environ(), "CODEX_HOME", codexHome)
	childEnv = replaceEnvVar(childEnv, "OLR_TOKEN", token)

	if *desktop {
		bin, err := findCodexDesktopBinary(*codexBin)
		if err != nil {
			return err
		}
		userDataDir := filepath.Join(codexHome, "desktop-user-data")
		if err := os.MkdirAll(userDataDir, 0700); err != nil {
			return err
		}
		cmdArgs := append([]string{"--user-data-dir=" + userDataDir}, fs.Args()...)
		cmd := exec.Command(bin, cmdArgs...)
		cmd.Env = childEnv
		if err := cmd.Start(); err != nil {
			return err
		}
		fmt.Printf("Open LLM Router: launched isolated Codex Desktop (%d models, default: %s)\n", len(slugs), model)
		fmt.Printf("  CODEX_HOME: %s\n", codexHome)
		fmt.Printf("  Config:     %s\n", cfgPath)
		fmt.Printf("  Catalog:    %s\n", catPath)
		fmt.Println("  Your default ~/.codex profile was NOT modified.")
		return nil
	}

	bin, err := findCodexBinary(*codexBin)
	if err != nil {
		return err
	}
	fmt.Printf("Open LLM Router: %d models ready, default %s (isolated CODEX_HOME: %s)\n", len(slugs), model, codexHome)
	cmd := exec.Command(bin, fs.Args()...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = childEnv
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			os.Exit(exitErr.ExitCode())
		}
		return err
	}
	return nil
}
