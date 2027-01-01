package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"openllmrouter/internal/catalog"
	"openllmrouter/internal/core"
	"openllmrouter/internal/routing"
	"openllmrouter/internal/server"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func run() error {
	if len(os.Args) > 1 && os.Args[1] == "codex" {
		return runCodex(os.Args[2:])
	}
	path := flag.String("config", "config.json", "router JSON configuration")
	check := flag.Bool("check-config", false, "validate configuration without running server")
	flag.Parse()
	cfg, e := core.LoadConfig(*path)
	if e != nil {
		return fmt.Errorf("config: %w", e)
	}
	if *check {
		fmt.Println("Configuration valid")
		return nil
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
	go func() { log.Printf("Open LLM Router listening on %s", cfg.Listen); done <- s.ListenAndServe() }()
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
func main() {
	if e := run(); e != nil {
		log.Fatal(e)
	}
}
