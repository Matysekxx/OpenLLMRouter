package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"openllmrouter/internal/catalog"
	"openllmrouter/internal/core"
	"openllmrouter/internal/routing"
	"openllmrouter/internal/server"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

const appVersion = "1.0.0"

func printHelp(w io.Writer) {
	fmt.Fprintf(w, `Open LLM Router %s (%s/%s)
Self-hosted free-only LLM gateway with automatic failover and isolated client launchers.

Usage:
  olr [command] [flags]

Commands:
  init       Create config.json, generate OLR_TOKEN in .env, and install olr in PATH
  serve      Start the router server (default when no command is given)
  status     Check if the router is running and show active model counts
  codex      Launch Codex CLI (or -desktop) in isolated ~/.codex-olr profile
  opencode   Launch OpenCode in isolated ~/.opencode-olr profile (or -setup)
  aider      Launch Aider routed through Open LLM Router
  version    Print version information
  help       Show this help message

Quick start:
  olr init
  olr
  olr codex -desktop
  olr opencode
  olr aider

Examples:
  olr status
  olr codex -model auto:coding -- --full-auto
  olr opencode -setup
  olr serve -config custom.json

Run 'olr <command> -h' for command-specific flags.
`, appVersion, runtime.GOOS, runtime.GOARCH)
}

func runServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	path := fs.String("config", "config.json", "router JSON configuration")
	check := fs.Bool("check-config", false, "validate configuration without running server")
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: olr serve [flags]\n\nFlags:\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if _, err := os.Stat(*path); errors.Is(err, os.ErrNotExist) && !*check {
		return fmt.Errorf("%s not found — run 'olr init' to initialize Open LLM Router", *path)
	}
	cfg, e := core.LoadConfig(*path)
	if e != nil {
		return fmt.Errorf("config: %w", e)
	}
	if *check {
		fmt.Println("Configuration valid")
		return nil
	}
	// Load token from .env (CWD or alongside config) if not already exported.
	if os.Getenv(cfg.TokenEnv) == "" {
		candidates := []string{".env"}
		if dir := filepath.Dir(*path); dir != "" && dir != "." {
			candidates = append(candidates, filepath.Join(dir, ".env"))
		}
		for _, envPath := range candidates {
			if tok := readDotEnvTokenForKey(envPath, cfg.TokenEnv); tok != "" {
				_ = os.Setenv(cfg.TokenEnv, tok)
				break
			}
		}
	}
	if e = os.MkdirAll(cfg.DataDir, 0700); e != nil {
		return e
	}
	client := core.HTTPClient()
	defer client.CloseIdleConnections()
	cat, e := catalog.New(cfg, client)
	if e != nil {
		return e
	}
	router := routing.New(cfg)
	app, e := server.New(cfg, cat, router, client)
	if e != nil {
		return e
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go cat.Run(ctx)
	s := &http.Server{Addr: cfg.Listen, Handler: app, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10}
	done := make(chan error, 1)
	go func() {
		fmt.Printf("Open LLM Router %s listening on http://%s\n", appVersion, cfg.Listen)
		fmt.Printf("  Dashboard: http://%s/dashboard/\n", cfg.Listen)
		fmt.Printf("  API base:  http://%s/v1\n", cfg.Listen)
		done <- s.ListenAndServe()
	}()
	select {
	case e := <-done:
		if errors.Is(e, http.ErrServerClosed) {
			return nil
		}
		return e
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return s.Shutdown(shutdown)
}

func run() error {
	if len(os.Args) > 1 {
		cmd := os.Args[1]
		switch cmd {
		case "help", "-h", "--help":
			printHelp(os.Stdout)
			return nil
		case "version", "-v", "--version":
			fmt.Printf("olr %s (%s/%s)\n", appVersion, runtime.GOOS, runtime.GOARCH)
			return nil
		case "init":
			return runInit(os.Args[2:])
		case "status":
			return runStatus(os.Args[2:])
		case "codex":
			return runCodex(os.Args[2:])
		case "opencode":
			return runOpenCode(os.Args[2:])
		case "aider":
			return runAider(os.Args[2:])
		case "serve":
			return runServe(os.Args[2:])
		default:
			if !strings.HasPrefix(cmd, "-") {
				return fmt.Errorf("unknown command %q — run 'olr help' for usage", cmd)
			}
		}
	}
	return runServe(os.Args[1:])
}

func main() {
	if e := run(); e != nil {
		log.SetFlags(0)
		log.Fatal(e)
	}
}
