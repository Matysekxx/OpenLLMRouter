package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func runStatus(args []string) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	urlFlag := fs.String("url", firstNonEmpty(os.Getenv("OLR_URL"), os.Getenv("OPENLLMROUTER_URL"), "http://127.0.0.1:8080"), "Open LLM Router URL")
	tokenFlag := fs.String("token", firstNonEmpty(os.Getenv("OLR_TOKEN"), os.Getenv("OPENLLMROUTER_API_KEY")), "Router bearer token (defaults to OLR_TOKEN or .env)")
	allowHTTP := fs.Bool("allow-http", os.Getenv("OLR_ALLOW_HTTP") == "1", "Allow non-loopback HTTP router URL")
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: olr status [flags]\n\nFlags:\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	baseURL, err := normalizeRouterBaseURL(*urlFlag, *allowHTTP)
	if err != nil {
		return err
	}
	origin := strings.TrimSuffix(baseURL, "/v1")

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(origin + "/healthz")
	if err != nil {
		return fmt.Errorf("Open LLM Router is offline at %s — start it with 'olr'", origin)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Open LLM Router at %s returned HTTP %d", origin, resp.StatusCode)
	}

	fmt.Printf("Open LLM Router: online\n")
	fmt.Printf("  Dashboard: %s/dashboard/\n", origin)
	fmt.Printf("  API base:  %s\n", baseURL)

	token := firstNonEmpty(*tokenFlag, readDotEnvToken(".env"))
	if token == "" {
		fmt.Println("  Models:    set OLR_TOKEN or pass -token to query catalog")
		return nil
	}
	_, slugs, err := fetchCodexCatalog(baseURL, token)
	if err != nil {
		fmt.Printf("  Models:    unavailable (%v)\n", err)
		return nil
	}
	autoCount := 0
	for _, s := range slugs {
		if s == "auto" || strings.HasPrefix(s, "auto:") {
			autoCount++
		}
	}
	fmt.Printf("  Models:    %d available (%d auto modes, %d models)\n", len(slugs), autoCount, len(slugs)-autoCount)
	return nil
}

func buildOpenCodeConfig(baseURL, token, model string, slugs []string) ([]byte, error) {
	models := make(map[string]map[string]string, len(slugs))
	for _, s := range slugs {
		models[s] = map[string]string{"name": s}
	}
	cfg := map[string]any{
		"$schema": "https://opencode.ai/config.json",
		"model":   "olr/" + model,
		"provider": map[string]any{
			"olr": map[string]any{
				"npm":  "@ai-sdk/openai-compatible",
				"name": "Open LLM Router",
				"options": map[string]string{
					"baseURL": baseURL,
					"apiKey":  token,
				},
				"models": models,
			},
		},
	}
	return json.MarshalIndent(cfg, "", "  ")
}

func findClientBinary(override string, names ...string) (string, error) {
	if strings.TrimSpace(override) != "" {
		return override, nil
	}
	for _, name := range names {
		if p, err := exec.LookPath(name); err == nil {
			return p, nil
		}
		if runtime.GOOS == "windows" {
			for _, ext := range []string{".exe", ".cmd", ".bat"} {
				if p, err := exec.LookPath(name + ext); err == nil {
					return p, nil
				}
			}
		}
	}
	return "", fmt.Errorf("%s not found in PATH", names[0])
}

func runOpenCode(args []string) error {
	fs := flag.NewFlagSet("opencode", flag.ContinueOnError)
	urlFlag := fs.String("url", firstNonEmpty(os.Getenv("OLR_URL"), os.Getenv("OPENLLMROUTER_URL"), "http://127.0.0.1:8080"), "Open LLM Router URL")
	tokenFlag := fs.String("token", firstNonEmpty(os.Getenv("OLR_TOKEN"), os.Getenv("OPENLLMROUTER_API_KEY")), "Router bearer token (defaults to OLR_TOKEN or .env)")
	modelFlag := fs.String("model", firstNonEmpty(os.Getenv("OLR_MODEL")), "Model or Auto Mode slug (defaults to auto)")
	allowHTTP := fs.Bool("allow-http", os.Getenv("OLR_ALLOW_HTTP") == "1", "Allow non-loopback HTTP router URL")
	binFlag := fs.String("opencode-bin", os.Getenv("OLR_OPENCODE_BIN"), "Explicit path to opencode binary")
	setupOnly := fs.Bool("setup", false, "Write ./opencode.json in current directory without launching")
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: olr opencode [flags] [-- opencode-args...]\n\nFlags:\n")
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
		return errors.New("set OLR_TOKEN, pass -token, or run 'olr init' first")
	}
	baseURL, err := normalizeRouterBaseURL(*urlFlag, *allowHTTP)
	if err != nil {
		return err
	}
	_, slugs, err := fetchCodexCatalog(baseURL, token)
	if err != nil {
		return err
	}
	model, err := chooseCodexModel(slugs, strings.TrimSpace(*modelFlag))
	if err != nil {
		return err
	}
	cfgJSON, err := buildOpenCodeConfig(baseURL, token, model, slugs)
	if err != nil {
		return err
	}

	if *setupOnly {
		if err := os.WriteFile("opencode.json", append(cfgJSON, '\n'), 0600); err != nil {
			return err
		}
		fmt.Printf("Open LLM Router · wrote opencode.json (%d models, default: %s)\n", len(slugs), model)
		return nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	isoDir := filepath.Join(home, ".opencode-olr")
	if err := os.MkdirAll(isoDir, 0700); err != nil {
		return err
	}
	cfgPath := filepath.Join(isoDir, "opencode.json")
	if err := os.WriteFile(cfgPath, append(cfgJSON, '\n'), 0600); err != nil {
		return err
	}

	bin, err := findClientBinary(*binFlag, "opencode")
	if err != nil {
		return fmt.Errorf("%w — install OpenCode or run 'olr opencode -setup' to generate opencode.json", err)
	}
	fmt.Printf("Open LLM Router · %d models ready · default: %s\n", len(slugs), model)
	fmt.Printf("  Config: %s\n", cfgPath)
	fmt.Println("  Your default OpenCode config was NOT modified.")

	cmd := exec.Command(bin, fs.Args()...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	env := replaceEnvVar(os.Environ(), "OPENCODE_CONFIG", cfgPath)
	cmd.Env = replaceEnvVar(env, "OLR_TOKEN", token)
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			os.Exit(exitErr.ExitCode())
		}
		return err
	}
	return nil
}

func aiderCLIArgs(baseURL, token, model string, forwarded []string) []string {
	args := []string{
		"--openai-api-base", baseURL,
		"--openai-api-key", token,
		"--model", "openai/" + model,
	}
	return append(args, forwarded...)
}

func runAider(args []string) error {
	fs := flag.NewFlagSet("aider", flag.ContinueOnError)
	urlFlag := fs.String("url", firstNonEmpty(os.Getenv("OLR_URL"), os.Getenv("OPENLLMROUTER_URL"), "http://127.0.0.1:8080"), "Open LLM Router URL")
	tokenFlag := fs.String("token", firstNonEmpty(os.Getenv("OLR_TOKEN"), os.Getenv("OPENLLMROUTER_API_KEY")), "Router bearer token (defaults to OLR_TOKEN or .env)")
	modelFlag := fs.String("model", firstNonEmpty(os.Getenv("OLR_MODEL")), "Model or Auto Mode slug (defaults to auto)")
	allowHTTP := fs.Bool("allow-http", os.Getenv("OLR_ALLOW_HTTP") == "1", "Allow non-loopback HTTP router URL")
	binFlag := fs.String("aider-bin", os.Getenv("OLR_AIDER_BIN"), "Explicit path to aider binary")
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: olr aider [flags] [-- aider-args...]\n\nFlags:\n")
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
		return errors.New("set OLR_TOKEN, pass -token, or run 'olr init' first")
	}
	baseURL, err := normalizeRouterBaseURL(*urlFlag, *allowHTTP)
	if err != nil {
		return err
	}
	_, slugs, err := fetchCodexCatalog(baseURL, token)
	if err != nil {
		return err
	}
	model, err := chooseCodexModel(slugs, strings.TrimSpace(*modelFlag))
	if err != nil {
		return err
	}
	bin, err := findClientBinary(*binFlag, "aider")
	if err != nil {
		return fmt.Errorf("%w — install Aider (pip install aider-chat) or pass -aider-bin", err)
	}

	fmt.Printf("Open LLM Router · %d models ready · default: %s\n", len(slugs), model)
	fmt.Println("  Your default Aider config was NOT modified.")
	cmd := exec.Command(bin, aiderCLIArgs(baseURL, token, model, fs.Args())...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			os.Exit(exitErr.ExitCode())
		}
		return err
	}
	return nil
}
