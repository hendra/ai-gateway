package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ai-gateway/ai-gateway/internal/config"
	"github.com/ai-gateway/ai-gateway/internal/gateway"
	"github.com/ai-gateway/ai-gateway/internal/server"
	"github.com/ai-gateway/ai-gateway/internal/storage/sqlite"
	"gopkg.in/yaml.v3"
)

var version = "0.1.0-dev"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	switch os.Args[1] {
	case "init":
		runInit(os.Args[2:])
	case "start":
		runStart(os.Args[2:])
	case "config":
		runConfig(os.Args[2:])
	case "doctor":
		runDoctor(os.Args[2:])
	case "version":
		fmt.Println(version)
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Println(`ai-gateway - lightweight self-hostable AI gateway

Usage:
  ai-gateway <command> [options]

Commands:
  init            Create a starter config file
  start           Start the gateway server
  config validate Validate a config file
  config export   Export config with secrets redacted
  doctor          Run basic environment/config checks
  version         Print version
  help            Show this help

Examples:
  ai-gateway init --config ai-gateway.yaml
  ai-gateway start --config ai-gateway.yaml
  ai-gateway config validate --config ai-gateway.yaml`)
}

func runInit(args []string) {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	cfgPath := fs.String("config", "ai-gateway.yaml", "Path to config file")
	force := fs.Bool("force", false, "Overwrite existing config")
	_ = fs.Parse(args)

	if !*force {
		if _, err := os.Stat(*cfgPath); err == nil {
			fmt.Fprintf(os.Stderr, "config already exists: %s (use --force to overwrite)\n", *cfgPath)
			os.Exit(1)
		}
	}

	const template = `server:
  host: 127.0.0.1
  port: 8080
  mode: standalone

storage:
  driver: sqlite
  dsn: ai-gateway.db

providers:
  mock:
    type: mock
    model: mock-model

routes:
  default:
    strategy: priority
    targets:
      - provider: mock
        model: mock-model

logging:
  level: info
`
	if err := os.WriteFile(*cfgPath, []byte(template), 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "write config: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("created config: %s\n", *cfgPath)
	fmt.Println("next: ai-gateway start --config " + *cfgPath)
}

func runStart(args []string) {
	fs := flag.NewFlagSet("start", flag.ExitOnError)
	cfgPath := fs.String("config", "ai-gateway.yaml", "Path to config file")
	_ = fs.Parse(args)

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "config error: %v\n", err)
		os.Exit(1)
	}

	level := parseLogLevel(cfg.Logging.Level)
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))

	var recordUsage func(context.Context, server.UsageRecord) error
	var recordTrace func(context.Context, server.TraceRecord) error
	var getTrace func(context.Context, string) (server.TraceRecord, error)
	var getUsageSummary func(context.Context) (server.UsageSummary, error)
	if cfg.Storage.Driver == "sqlite" {
		store, err := sqlite.Open(cfg.Storage.DSN)
		if err != nil {
			fmt.Fprintf(os.Stderr, "storage init error: %v\n", err)
			os.Exit(1)
		}
		defer func() { _ = store.Close() }()
		log.Info("sqlite storage ready", "dsn", cfg.Storage.DSN)
		recordUsage = func(ctx context.Context, r server.UsageRecord) error {
			return store.RecordUsage(ctx, sqlite.UsageRecord{
				RequestID:        r.RequestID,
				ProjectID:        r.ProjectID,
				Provider:         r.Provider,
				Model:            r.Model,
				PromptTokens:     r.PromptTokens,
				CompletionTokens: r.CompletionTokens,
				TotalTokens:      r.TotalTokens,
				CostMinorUnits:   r.CostMinorUnits,
				Currency:         r.Currency,
				Outcome:          r.Outcome,
				Simulated:        r.Simulated,
			})
		}
		recordTrace = func(ctx context.Context, t server.TraceRecord) error {
			return store.RecordTrace(ctx, sqlite.TraceRecord{
				RequestID:      t.RequestID,
				Route:          t.Route,
				RequestedModel: t.RequestedModel,
				Provider:       t.Provider,
				Model:          t.Model,
				Outcome:        t.Outcome,
				AttemptsJSON:   t.AttemptsJSON,
			})
		}
		getTrace = func(ctx context.Context, id string) (server.TraceRecord, error) {
			t, err := store.GetTrace(ctx, id)
			if err != nil {
				return server.TraceRecord{}, err
			}
			return server.TraceRecord{RequestID: t.RequestID, Route: t.Route, RequestedModel: t.RequestedModel, Provider: t.Provider, Model: t.Model, Outcome: t.Outcome, AttemptsJSON: t.AttemptsJSON}, nil
		}
		getUsageSummary = func(ctx context.Context) (server.UsageSummary, error) {
			s, err := store.UsageSummary(ctx)
			if err != nil {
				return server.UsageSummary{}, err
			}
			return server.UsageSummary{Requests: s.Requests, PromptTokens: s.PromptTokens, CompletionTokens: s.CompletionTokens, TotalTokens: s.TotalTokens, CostMinorUnits: s.CostMinorUnits}, nil
		}
	}

	gw, err := gateway.New(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gateway init error: %v\n", err)
		os.Exit(1)
	}

	srv := server.New(gw, log, server.Options{
		Addr:            cfg.ListenAddr(),
		ReadTimeout:     cfg.Server.ReadTimeout,
		WriteTimeout:    cfg.Server.WriteTimeout,
		RecordUsage:     recordUsage,
		RecordTrace:     recordTrace,
		GetTrace:        getTrace,
		GetUsageSummary: getUsageSummary,
		RateLimitRPM:    cfg.Server.RateLimitRPM,
		AuthEnabled:     cfg.Auth.Enabled,
		APIKeys:         cfg.Auth.APIKeys,
	})

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.ListenAndServe()
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-sigCh:
		log.Info("shutdown signal received", "signal", sig.String())
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			log.Error("graceful shutdown failed", "error", err)
			os.Exit(1)
		}
		log.Info("server stopped")
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("server error", "error", err)
			os.Exit(1)
		}
	}
}

func parseLogLevel(v string) slog.Level {
	switch v {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func runConfig(args []string) {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "usage: ai-gateway config <validate|export> --config <path>")
		os.Exit(2)
	}
	switch args[0] {
	case "validate":
		fs := flag.NewFlagSet("config validate", flag.ExitOnError)
		cfgPath := fs.String("config", "ai-gateway.yaml", "Path to config file")
		_ = fs.Parse(args[1:])
		cfg, err := config.Load(*cfgPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "invalid config: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("config ok: %s (providers=%d routes=%d mode=%s)\n", *cfgPath, len(cfg.Providers), len(cfg.Routes), cfg.Server.Mode)
	case "export":
		fs := flag.NewFlagSet("config export", flag.ExitOnError)
		cfgPath := fs.String("config", "ai-gateway.yaml", "Path to config file")
		_ = fs.Parse(args[1:])
		cfg, err := config.Load(*cfgPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "invalid config: %v\n", err)
			os.Exit(1)
		}
		for name, p := range cfg.Providers {
			if p.APIKey != "" {
				p.APIKey = "[REDACTED]"
				cfg.Providers[name] = p
			}
		}
		if len(cfg.Auth.APIKeys) > 0 {
			redacted := make([]string, 0, len(cfg.Auth.APIKeys))
			for range cfg.Auth.APIKeys {
				redacted = append(redacted, "[REDACTED]")
			}
			cfg.Auth.APIKeys = redacted
		}
		b, err := yaml.Marshal(cfg)
		if err != nil {
			fmt.Fprintf(os.Stderr, "marshal config: %v\n", err)
			os.Exit(1)
		}
		fmt.Print(string(b))
	default:
		fmt.Fprintf(os.Stderr, "unknown config command: %s\n", args[0])
		os.Exit(2)
	}
}

func runDoctor(args []string) {
	fs := flag.NewFlagSet("doctor", flag.ExitOnError)
	cfgPath := fs.String("config", "ai-gateway.yaml", "Path to config file")
	_ = fs.Parse(args)

	fmt.Println("ai-gateway doctor")
	fmt.Printf("version: %s\n", version)
	if _, err := os.Stat(*cfgPath); err != nil {
		fmt.Printf("config: missing (%s)\n", *cfgPath)
		fmt.Println("hint: run `ai-gateway init --config " + *cfgPath + "`")
		return
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Printf("config: invalid (%v)\n", err)
		os.Exit(1)
	}
	fmt.Printf("config: ok (%s)\n", *cfgPath)
	fmt.Printf("mode: %s\n", cfg.Server.Mode)
	fmt.Printf("listen: %s\n", cfg.ListenAddr())
	fmt.Printf("storage: %s (%s)\n", cfg.Storage.Driver, cfg.Storage.DSN)
	fmt.Printf("providers: %d\n", len(cfg.Providers))
	fmt.Printf("routes: %d\n", len(cfg.Routes))
}
