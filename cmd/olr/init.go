package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const defaultInitConfig = `{
  "listen": "127.0.0.1:8080",
  "token_env": "OLR_TOKEN",
  "data_dir": "data",
  "sync_interval_seconds": 1800,
  "max_catalog_age_seconds": 7200,
  "request_timeout_seconds": 180,
  "max_body_bytes": 8388608,
  "max_concurrent": 8,
  "max_attempts": 6,
  "use_builtin_free_providers": true,
  "providers": [
    { "id": "kilo", "discovery": "auto", "enabled": true },
    { "id": "ovh", "discovery": "auto", "enabled": true }
  ]
}
`

func generateToken() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "olr_" + hex.EncodeToString(buf), nil
}

func upsertDotEnvKey(envPath, key, value string) error {
	var lines []string
	updated := false
	if raw, err := os.ReadFile(envPath); err == nil {
		for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
			trimmed := strings.TrimSpace(line)
			if k, _, ok := strings.Cut(trimmed, "="); ok && strings.TrimSpace(k) == key {
				lines = append(lines, key+"="+value)
				updated = true
				continue
			}
			lines = append(lines, line)
		}
		// Trim trailing empty line before appending if needed.
		for len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
	}
	if !updated {
		lines = append(lines, key+"="+value)
	}
	return os.WriteFile(envPath, []byte(strings.Join(lines, "\n")+"\n"), 0600)
}

func initWorkspace(configPath, envPath string, force bool) (token string, createdConfig, createdToken bool, err error) {
	if _, statErr := os.Stat(configPath); errors.Is(statErr, os.ErrNotExist) || force {
		if dir := filepath.Dir(configPath); dir != "" && dir != "." {
			if err = os.MkdirAll(dir, 0700); err != nil {
				return "", false, false, err
			}
		}
		if err = os.WriteFile(configPath, []byte(defaultInitConfig), 0600); err != nil {
			return "", false, false, err
		}
		createdConfig = true
	}

	token = firstNonEmpty(os.Getenv("OLR_TOKEN"), readDotEnvTokenForKey(envPath, "OLR_TOKEN"))
	if token == "" {
		token, err = generateToken()
		if err != nil {
			return "", createdConfig, false, err
		}
		if err = upsertDotEnvKey(envPath, "OLR_TOKEN", token); err != nil {
			return "", createdConfig, false, err
		}
		createdToken = true
	} else if readDotEnvTokenForKey(envPath, "OLR_TOKEN") == "" {
		if err = upsertDotEnvKey(envPath, "OLR_TOKEN", token); err != nil {
			return "", createdConfig, false, err
		}
	}
	return token, createdConfig, createdToken, nil
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func installBinary(token string) (installedPath string, note string, err error) {
	self, err := os.Executable()
	if err != nil {
		return "", "", err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", err
	}
	binDir := filepath.Join(home, ".local", "bin")
	binName := "olr"
	mode := os.FileMode(0755)
	if runtime.GOOS == "windows" {
		binName = "olr.exe"
	}
	dst := filepath.Join(binDir, binName)
	absSelf, _ := filepath.Abs(self)
	absDst, _ := filepath.Abs(dst)
	if !strings.EqualFold(absSelf, absDst) {
		if err := copyFile(self, dst, mode); err != nil {
			return "", "", err
		}
	}
	if runtime.GOOS == "windows" {
		script := fmt.Sprintf(`
$bin = %q
$tok = %q
$p = [Environment]::GetEnvironmentVariable("Path", "User")
if (-not $p) {
  [Environment]::SetEnvironmentVariable("Path", $bin, "User")
} elseif (($p -split ';') -notcontains $bin) {
  [Environment]::SetEnvironmentVariable("Path", ($p.TrimEnd(';') + ";" + $bin), "User")
}
if (-not [Environment]::GetEnvironmentVariable("OLR_TOKEN", "User")) {
  [Environment]::SetEnvironmentVariable("OLR_TOKEN", $tok, "User")
}
`, binDir, token)
		_ = exec.Command("powershell", "-NoProfile", "-Command", script).Run()
		return dst, "Open a new terminal if 'olr' is not yet recognized in PATH.", nil
	}
	if !strings.Contains(os.Getenv("PATH"), binDir) {
		note = fmt.Sprintf(`Add to your shell profile: export PATH="%s:$PATH"`, binDir)
	}
	return dst, note, nil
}

func runInit(args []string) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	configPath := fs.String("config", "config.json", "Path to router configuration file")
	envPath := fs.String("env", ".env", "Path to .env file for OLR_TOKEN")
	noInstall := fs.Bool("no-install", false, "Skip installing olr binary into ~/.local/bin and PATH")
	force := fs.Bool("force", false, "Overwrite existing config.json")
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: olr init [flags]\n\nFlags:\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	token, createdCfg, createdTok, err := initWorkspace(*configPath, *envPath, *force)
	if err != nil {
		return err
	}

	fmt.Println("Open LLM Router initialized")
	if createdCfg {
		fmt.Printf("  Config: %s (created, keyless kilo & ovh enabled)\n", *configPath)
	} else {
		fmt.Printf("  Config: %s (kept existing)\n", *configPath)
	}
	if createdTok {
		fmt.Printf("  Token:  generated and saved to %s (OLR_TOKEN)\n", *envPath)
	} else {
		fmt.Printf("  Token:  reused existing OLR_TOKEN (%s)\n", *envPath)
	}

	if !*noInstall {
		dst, note, err := installBinary(token)
		if err != nil {
			fmt.Printf("  CLI:    skipped install (%v)\n", err)
		} else {
			fmt.Printf("  CLI:    %s\n", dst)
			if note != "" {
				fmt.Printf("  Note:   %s\n", note)
			}
		}
	}

	fmt.Println("\nNext steps:")
	fmt.Println("  1. olr                  # start router & open http://127.0.0.1:8080/dashboard/")
	fmt.Println("  2. olr codex -desktop   # launch isolated Codex Desktop")
	fmt.Println("  3. olr codex            # launch isolated Codex CLI")
	fmt.Println("  4. olr opencode         # launch isolated OpenCode")
	return nil
}
