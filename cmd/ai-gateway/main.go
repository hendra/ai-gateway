package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/ai-gateway/ai-gateway/internal/config"
	"github.com/ai-gateway/ai-gateway/internal/configmgr"
	"github.com/ai-gateway/ai-gateway/internal/credentials"
	"github.com/ai-gateway/ai-gateway/internal/gateway"
	"github.com/ai-gateway/ai-gateway/internal/limiter"
	"github.com/ai-gateway/ai-gateway/internal/secrets"
	"github.com/ai-gateway/ai-gateway/internal/server"
	"github.com/ai-gateway/ai-gateway/internal/storage/postgres"
	"github.com/ai-gateway/ai-gateway/internal/storage/sqlite"
	"github.com/ai-gateway/ai-gateway/internal/telemetry"
	"github.com/redis/go-redis/v9"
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
	case "keys":
		runKeys(os.Args[2:])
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
  keys create     Create a virtual API key (stored in SQLite)
  keys list       List virtual API keys
  keys rotate     Rotate a virtual API key (new secret, old key revoked)
  keys revoke     Revoke a virtual API key
  doctor          Run basic environment/config checks
  version         Print version
  help            Show this help

Examples:
  ai-gateway init --config ai-gateway.yaml
  ai-gateway start --config ai-gateway.yaml
  ai-gateway config validate --config ai-gateway.yaml`)
}

type credentialManagerAdapter struct{ m *credentials.Manager }

func (a *credentialManagerAdapter) Create(ctx context.Context, projectID, provider, name, secret string) (server.CredentialInfo, error) {
	info, err := a.m.Create(ctx, projectID, provider, name, secret)
	if err != nil {
		return server.CredentialInfo{}, err
	}
	return server.CredentialInfo{ID: info.ID, ProjectID: info.ProjectID, Provider: info.Provider, Name: info.Name, KeyVersion: info.KeyVersion, CreatedAt: info.CreatedAt, UpdatedAt: info.UpdatedAt, RevokedAt: info.RevokedAt}, nil
}
func (a *credentialManagerAdapter) List(ctx context.Context, projectID string) ([]server.CredentialInfo, error) {
	items, err := a.m.List(ctx, projectID)
	if err != nil {
		return nil, err
	}
	out := make([]server.CredentialInfo, 0, len(items))
	for _, info := range items {
		out = append(out, server.CredentialInfo{ID: info.ID, ProjectID: info.ProjectID, Provider: info.Provider, Name: info.Name, KeyVersion: info.KeyVersion, CreatedAt: info.CreatedAt, UpdatedAt: info.UpdatedAt, RevokedAt: info.RevokedAt})
	}
	return out, nil
}
func (a *credentialManagerAdapter) Rotate(ctx context.Context, id, secret string) (server.CredentialInfo, error) {
	info, err := a.m.Rotate(ctx, id, secret)
	if err != nil {
		return server.CredentialInfo{}, err
	}
	return server.CredentialInfo{ID: info.ID, ProjectID: info.ProjectID, Provider: info.Provider, Name: info.Name, KeyVersion: info.KeyVersion, CreatedAt: info.CreatedAt, UpdatedAt: info.UpdatedAt, RevokedAt: info.RevokedAt}, nil
}
func (a *credentialManagerAdapter) Revoke(ctx context.Context, id string) error {
	return a.m.Revoke(ctx, id)
}

func (a *credentialManagerAdapter) ResolveProviderCredential(ctx context.Context, projectID, providerName string) (string, bool, error) {
	secret, err := a.m.Resolve(ctx, projectID, providerName)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", false, nil
		}
		return "", false, err
	}
	return secret, true, nil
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

	otelSetup, err := telemetry.Init(context.Background(), telemetry.OTELConfig{
		Enabled:     cfg.Telemetry.OTEL.Enabled,
		Endpoint:    cfg.Telemetry.OTEL.Endpoint,
		Insecure:    cfg.Telemetry.OTEL.Insecure,
		ServiceName: cfg.Telemetry.OTEL.ServiceName,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "telemetry init error: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = otelSetup.Shutdown(context.Background()) }()
	if cfg.Telemetry.OTEL.Enabled {
		log.Info("otel tracing enabled", "endpoint", cfg.Telemetry.OTEL.Endpoint)
	}

	var keyring *secrets.Keyring
	if strings.TrimSpace(cfg.Security.MasterKey) != "" {
		mk, err := secrets.DecodeMasterKey(cfg.Security.MasterKey)
		if err != nil {
			fmt.Fprintf(os.Stderr, "security.master_key error: %v\n", err)
			os.Exit(1)
		}
		enc, err := secrets.NewVersioned(cfg.Security.MasterKeyVersion, mk)
		if err != nil {
			fmt.Fprintf(os.Stderr, "security master key init error: %v\n", err)
			os.Exit(1)
		}
		kr, err := secrets.NewKeyring(enc)
		if err != nil {
			fmt.Fprintf(os.Stderr, "keyring init error: %v\n", err)
			os.Exit(1)
		}
		keyring = kr
	}

	var recordUsage func(context.Context, server.UsageRecord) error
	var recordTrace func(context.Context, server.TraceRecord) error
	var getTrace func(context.Context, string) (server.TraceRecord, error)
	var getUsageSummary func(context.Context, string) (server.UsageSummary, error)
	var listUsageRecords func(context.Context, string, int) ([]server.UsageRecordRow, error)
	var lookupAPIKey func(context.Context, string) (server.AuthLookupResult, error)
	var listProjects func(context.Context) ([]server.ProjectInfo, error)
	var createProject func(context.Context, string, string) error
	var listAPIKeysAdmin func(context.Context) ([]server.APIKeyInfo, error)
	var createAPIKey func(context.Context, server.APIKeyCreate) error
	var rotateAPIKey func(context.Context, string, server.APIKeyCreate) (server.APIKeyInfo, error)
	var revokeAPIKey func(context.Context, string) error
	var recordAuditLog func(context.Context, server.AuditEvent) error
	var listAuditLogs func(context.Context, int) ([]server.AuditLogInfo, error)
	var reserveBudgetDB func(context.Context, string, string, int64) error
	var settleBudgetDB func(context.Context, string, int64) error
	var releaseBudgetDB func(context.Context, string) error
	var credAdmin server.CredentialAdmin
	var credResolver gateway.CredentialResolver
	if cfg.Storage.Driver == "sqlite" {
		store, err := sqlite.Open(cfg.Storage.DSN)
		if err != nil {
			fmt.Fprintf(os.Stderr, "storage init error: %v\n", err)
			os.Exit(1)
		}
		defer func() { _ = store.Close() }()
		log.Info("sqlite storage ready", "dsn", cfg.Storage.DSN)
		if keyring != nil {
			adapter := &credentialManagerAdapter{m: credentials.NewManager(store, keyring)}
			credAdmin = adapter
			credResolver = adapter
		}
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
				CostKnown:        r.CostKnown,
				Currency:         r.Currency,
				Outcome:          r.Outcome,
				Simulated:        r.Simulated,
			})
		}
		recordTrace = func(ctx context.Context, t server.TraceRecord) error {
			return store.RecordTrace(ctx, sqlite.TraceRecord{
				RequestID:      t.RequestID,
				ProjectID:      t.ProjectID,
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
			return server.TraceRecord{RequestID: t.RequestID, ProjectID: t.ProjectID, Route: t.Route, RequestedModel: t.RequestedModel, Provider: t.Provider, Model: t.Model, Outcome: t.Outcome, AttemptsJSON: t.AttemptsJSON}, nil
		}
		getUsageSummary = func(ctx context.Context, projectID string) (server.UsageSummary, error) {
			s, err := store.UsageSummaryForProject(ctx, projectID)
			if err != nil {
				return server.UsageSummary{}, err
			}
			return server.UsageSummary{Requests: s.Requests, PromptTokens: s.PromptTokens, CompletionTokens: s.CompletionTokens, TotalTokens: s.TotalTokens, CostMinorUnits: s.CostMinorUnits, PricedRequests: s.PricedRequests, UnpricedRequests: s.UnpricedRequests}, nil
		}
		listUsageRecords = func(ctx context.Context, projectID string, limit int) ([]server.UsageRecordRow, error) {
			rows, err := store.ListUsageRecords(ctx, projectID, limit)
			if err != nil {
				return nil, err
			}
			out := make([]server.UsageRecordRow, 0, len(rows))
			for _, r := range rows {
				out = append(out, server.UsageRecordRow{RequestID: r.RequestID, ProjectID: r.ProjectID, Provider: r.Provider, Model: r.Model, PromptTokens: r.PromptTokens, CompletionTokens: r.CompletionTokens, TotalTokens: r.TotalTokens, CostMinorUnits: r.CostMinorUnits, CostKnown: r.CostKnown, Currency: r.Currency, Outcome: r.Outcome, Simulated: r.Simulated, CreatedAt: r.CreatedAt})
			}
			return out, nil
		}
		lookupAPIKey = func(ctx context.Context, hash string) (server.AuthLookupResult, error) {
			k, err := store.LookupAPIKey(ctx, hash)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return server.AuthLookupResult{Found: false}, nil
				}
				return server.AuthLookupResult{}, err
			}
			return server.AuthLookupResult{KeyID: k.ID, ProjectID: k.ProjectID, Revoked: strings.TrimSpace(k.RevokedAt) != "", ExpiresAt: k.ExpiresAt, Found: true}, nil
		}
		listProjects = func(ctx context.Context) ([]server.ProjectInfo, error) {
			items, err := store.ListProjects(ctx)
			if err != nil {
				return nil, err
			}
			out := make([]server.ProjectInfo, 0, len(items))
			for _, p := range items {
				out = append(out, server.ProjectInfo{ID: p.ID, Name: p.Name, CreatedAt: p.CreatedAt})
			}
			return out, nil
		}
		createProject = func(ctx context.Context, id, name string) error { return store.CreateProject(ctx, id, name) }
		listAPIKeysAdmin = func(ctx context.Context) ([]server.APIKeyInfo, error) {
			items, err := store.ListAPIKeys(ctx)
			if err != nil {
				return nil, err
			}
			out := make([]server.APIKeyInfo, 0, len(items))
			for _, k := range items {
				out = append(out, server.APIKeyInfo{ID: k.ID, ProjectID: k.ProjectID, Name: k.Name, Prefix: k.Prefix, CreatedAt: k.CreatedAt, RevokedAt: k.RevokedAt, ExpiresAt: k.ExpiresAt})
			}
			return out, nil
		}
		createAPIKey = func(ctx context.Context, k server.APIKeyCreate) error {
			return store.CreateAPIKey(ctx, sqlite.APIKey{ID: k.ID, ProjectID: k.ProjectID, Name: k.Name, Prefix: k.Prefix, KeyHash: k.KeyHash, ExpiresAt: k.ExpiresAt})
		}
		rotateAPIKey = func(ctx context.Context, oldID string, k server.APIKeyCreate) (server.APIKeyInfo, error) {
			nk, err := store.RotateAPIKey(ctx, oldID, sqlite.APIKey{ID: k.ID, ProjectID: k.ProjectID, Name: k.Name, Prefix: k.Prefix, KeyHash: k.KeyHash, ExpiresAt: k.ExpiresAt})
			if err != nil {
				return server.APIKeyInfo{}, err
			}
			return server.APIKeyInfo{ID: nk.ID, ProjectID: nk.ProjectID, Name: nk.Name, Prefix: nk.Prefix, CreatedAt: nk.CreatedAt, RevokedAt: nk.RevokedAt, ExpiresAt: nk.ExpiresAt}, nil
		}
		revokeAPIKey = func(ctx context.Context, id string) error { return store.RevokeAPIKey(ctx, id) }
		recordAuditLog = func(ctx context.Context, e server.AuditEvent) error {
			return store.RecordAuditLog(ctx, sqlite.AuditLog{ID: fmt.Sprintf("aud_%d", time.Now().UnixNano()), ActorType: e.ActorType, ActorID: e.ActorID, Action: e.Action, TargetType: e.TargetType, TargetID: e.TargetID, ProjectID: e.ProjectID, Metadata: e.MetadataJSON})
		}
		listAuditLogs = func(ctx context.Context, limit int) ([]server.AuditLogInfo, error) {
			items, err := store.ListAuditLogs(ctx, limit)
			if err != nil {
				return nil, err
			}
			out := make([]server.AuditLogInfo, 0, len(items))
			for _, a := range items {
				out = append(out, server.AuditLogInfo{ID: a.ID, ActorType: a.ActorType, ActorID: a.ActorID, Action: a.Action, TargetType: a.TargetType, TargetID: a.TargetID, ProjectID: a.ProjectID, Metadata: a.Metadata, CreatedAt: a.CreatedAt})
			}
			return out, nil
		}
		if cfg.Budgets.Enabled {
			if err := store.UpsertBudgetLimit(context.Background(), "global", cfg.Budgets.GlobalLimitMinorUnits); err != nil {
				fmt.Fprintf(os.Stderr, "budget init error: %v\n", err)
				os.Exit(1)
			}
			for pid, lim := range cfg.Budgets.ProjectLimitsMinorUnits {
				pid = strings.TrimSpace(pid)
				if pid == "" {
					continue
				}
				if err := store.UpsertBudgetLimit(context.Background(), "project:"+pid, lim); err != nil {
					fmt.Fprintf(os.Stderr, "budget init error: %v\n", err)
					os.Exit(1)
				}
			}
			if _, err := store.ReconcileBudgetReservations(context.Background()); err != nil {
				fmt.Fprintf(os.Stderr, "budget reconcile error: %v\n", err)
				os.Exit(1)
			}
			ttl := time.Duration(cfg.Budgets.ReservationTTLSec) * time.Second
			if ttl <= 0 {
				ttl = 10 * time.Minute
			}
			expired, err := store.ExpireBudgetReservations(context.Background(), ttl)
			if err != nil {
				fmt.Fprintf(os.Stderr, "budget expiry sweep error: %v\n", err)
				os.Exit(1)
			}
			if expired > 0 {
				log.Info("expired stale budget reservations", "count", expired)
			}
			go func(ttl time.Duration) {
				ticker := time.NewTicker(1 * time.Minute)
				defer ticker.Stop()
				for range ticker.C {
					n, err := store.ExpireBudgetReservations(context.Background(), ttl)
					if err != nil {
						log.Warn("budget expiry sweep failed", "error", err)
						continue
					}
					if n > 0 {
						log.Info("expired stale budget reservations", "count", n)
					}
				}
			}(ttl)
			reserveBudgetDB = func(ctx context.Context, id, scope string, amount int64) error {
				return store.ReserveBudget(ctx, id, scope, amount)
			}
			settleBudgetDB = func(ctx context.Context, id string, actual int64) error { return store.SettleBudget(ctx, id, actual) }
			releaseBudgetDB = func(ctx context.Context, id string) error { return store.ReleaseBudget(ctx, id) }
		}
	} else if cfg.Storage.Driver == "postgres" {
		store, err := postgres.Open(cfg.Storage.DSN)
		if err != nil {
			fmt.Fprintf(os.Stderr, "storage init error: %v\n", err)
			os.Exit(1)
		}
		defer func() { _ = store.Close() }()
		log.Info("postgres storage ready")
		if keyring != nil {
			adapter := &credentialManagerAdapter{m: credentials.NewManager(store, keyring)}
			credAdmin = adapter
			credResolver = adapter
		}
		recordUsage = func(ctx context.Context, r server.UsageRecord) error {
			return store.RecordUsage(ctx, postgres.UsageRecord{RequestID: r.RequestID, ProjectID: r.ProjectID, Provider: r.Provider, Model: r.Model, PromptTokens: r.PromptTokens, CompletionTokens: r.CompletionTokens, TotalTokens: r.TotalTokens, CostMinorUnits: r.CostMinorUnits, CostKnown: r.CostKnown, Currency: r.Currency, Outcome: r.Outcome, Simulated: r.Simulated})
		}
		recordTrace = func(ctx context.Context, t server.TraceRecord) error {
			return store.RecordTrace(ctx, postgres.TraceRecord{RequestID: t.RequestID, ProjectID: t.ProjectID, Route: t.Route, RequestedModel: t.RequestedModel, Provider: t.Provider, Model: t.Model, Outcome: t.Outcome, AttemptsJSON: t.AttemptsJSON})
		}
		getTrace = func(ctx context.Context, id string) (server.TraceRecord, error) {
			t, err := store.GetTrace(ctx, id)
			if err != nil {
				return server.TraceRecord{}, err
			}
			return server.TraceRecord{RequestID: t.RequestID, ProjectID: t.ProjectID, Route: t.Route, RequestedModel: t.RequestedModel, Provider: t.Provider, Model: t.Model, Outcome: t.Outcome, AttemptsJSON: t.AttemptsJSON}, nil
		}
		getUsageSummary = func(ctx context.Context, projectID string) (server.UsageSummary, error) {
			su, err := store.UsageSummaryForProject(ctx, projectID)
			if err != nil {
				return server.UsageSummary{}, err
			}
			return server.UsageSummary{Requests: su.Requests, PromptTokens: su.PromptTokens, CompletionTokens: su.CompletionTokens, TotalTokens: su.TotalTokens, CostMinorUnits: su.CostMinorUnits, PricedRequests: su.PricedRequests, UnpricedRequests: su.UnpricedRequests}, nil
		}
		listUsageRecords = func(ctx context.Context, projectID string, limit int) ([]server.UsageRecordRow, error) {
			rows, err := store.ListUsageRecords(ctx, projectID, limit)
			if err != nil {
				return nil, err
			}
			out := make([]server.UsageRecordRow, 0, len(rows))
			for _, r := range rows {
				out = append(out, server.UsageRecordRow{RequestID: r.RequestID, ProjectID: r.ProjectID, Provider: r.Provider, Model: r.Model, PromptTokens: r.PromptTokens, CompletionTokens: r.CompletionTokens, TotalTokens: r.TotalTokens, CostMinorUnits: r.CostMinorUnits, CostKnown: r.CostKnown, Currency: r.Currency, Outcome: r.Outcome, Simulated: r.Simulated, CreatedAt: r.CreatedAt})
			}
			return out, nil
		}
		lookupAPIKey = func(ctx context.Context, hash string) (server.AuthLookupResult, error) {
			k, err := store.LookupAPIKey(ctx, hash)
			if err != nil {
				return server.AuthLookupResult{Found: false}, nil
			}
			return server.AuthLookupResult{KeyID: k.ID, ProjectID: k.ProjectID, Revoked: strings.TrimSpace(k.RevokedAt) != "", ExpiresAt: k.ExpiresAt, Found: true}, nil
		}
		listProjects = func(ctx context.Context) ([]server.ProjectInfo, error) {
			items, err := store.ListProjects(ctx)
			if err != nil {
				return nil, err
			}
			out := make([]server.ProjectInfo, 0, len(items))
			for _, p := range items {
				out = append(out, server.ProjectInfo{ID: p.ID, Name: p.Name, CreatedAt: p.CreatedAt})
			}
			return out, nil
		}
		createProject = func(ctx context.Context, id, name string) error { return store.CreateProject(ctx, id, name) }
		listAPIKeysAdmin = func(ctx context.Context) ([]server.APIKeyInfo, error) {
			items, err := store.ListAPIKeys(ctx)
			if err != nil {
				return nil, err
			}
			out := make([]server.APIKeyInfo, 0, len(items))
			for _, k := range items {
				out = append(out, server.APIKeyInfo{ID: k.ID, ProjectID: k.ProjectID, Name: k.Name, Prefix: k.Prefix, CreatedAt: k.CreatedAt, RevokedAt: k.RevokedAt, ExpiresAt: k.ExpiresAt})
			}
			return out, nil
		}
		createAPIKey = func(ctx context.Context, k server.APIKeyCreate) error {
			return store.CreateAPIKey(ctx, postgres.APIKey{ID: k.ID, ProjectID: k.ProjectID, Name: k.Name, Prefix: k.Prefix, KeyHash: k.KeyHash, ExpiresAt: k.ExpiresAt})
		}
		rotateAPIKey = func(ctx context.Context, oldID string, k server.APIKeyCreate) (server.APIKeyInfo, error) {
			nk, err := store.RotateAPIKey(ctx, oldID, postgres.APIKey{ID: k.ID, ProjectID: k.ProjectID, Name: k.Name, Prefix: k.Prefix, KeyHash: k.KeyHash, ExpiresAt: k.ExpiresAt})
			if err != nil {
				return server.APIKeyInfo{}, err
			}
			return server.APIKeyInfo{ID: nk.ID, ProjectID: nk.ProjectID, Name: nk.Name, Prefix: nk.Prefix, CreatedAt: nk.CreatedAt, RevokedAt: nk.RevokedAt, ExpiresAt: nk.ExpiresAt}, nil
		}
		revokeAPIKey = func(ctx context.Context, id string) error { return store.RevokeAPIKey(ctx, id) }
		recordAuditLog = func(ctx context.Context, e server.AuditEvent) error {
			return store.RecordAuditLog(ctx, postgres.AuditLog{ID: fmt.Sprintf("aud_%d", time.Now().UnixNano()), ActorType: e.ActorType, ActorID: e.ActorID, Action: e.Action, TargetType: e.TargetType, TargetID: e.TargetID, ProjectID: e.ProjectID, Metadata: e.MetadataJSON})
		}
		listAuditLogs = func(ctx context.Context, limit int) ([]server.AuditLogInfo, error) {
			items, err := store.ListAuditLogs(ctx, limit)
			if err != nil {
				return nil, err
			}
			out := make([]server.AuditLogInfo, 0, len(items))
			for _, a := range items {
				out = append(out, server.AuditLogInfo{ID: a.ID, ActorType: a.ActorType, ActorID: a.ActorID, Action: a.Action, TargetType: a.TargetType, TargetID: a.TargetID, ProjectID: a.ProjectID, Metadata: a.Metadata, CreatedAt: a.CreatedAt})
			}
			return out, nil
		}
		if cfg.Budgets.Enabled {
			if err := store.UpsertBudgetLimit(context.Background(), "global", cfg.Budgets.GlobalLimitMinorUnits); err != nil {
				fmt.Fprintf(os.Stderr, "budget init error: %v\n", err)
				os.Exit(1)
			}
			for pid, lim := range cfg.Budgets.ProjectLimitsMinorUnits {
				pid = strings.TrimSpace(pid)
				if pid == "" {
					continue
				}
				if err := store.UpsertBudgetLimit(context.Background(), "project:"+pid, lim); err != nil {
					fmt.Fprintf(os.Stderr, "budget init error: %v\n", err)
					os.Exit(1)
				}
			}
			if _, err := store.ReconcileBudgetReservations(context.Background()); err != nil {
				fmt.Fprintf(os.Stderr, "budget reconcile error: %v\n", err)
				os.Exit(1)
			}
			ttl := time.Duration(cfg.Budgets.ReservationTTLSec) * time.Second
			if ttl <= 0 {
				ttl = 10 * time.Minute
			}
			expired, err := store.ExpireBudgetReservations(context.Background(), ttl)
			if err != nil {
				fmt.Fprintf(os.Stderr, "budget expiry sweep error: %v\n", err)
				os.Exit(1)
			}
			if expired > 0 {
				log.Info("expired stale budget reservations", "count", expired)
			}
			go func(ttl time.Duration) {
				ticker := time.NewTicker(1 * time.Minute)
				defer ticker.Stop()
				for range ticker.C {
					n, err := store.ExpireBudgetReservations(context.Background(), ttl)
					if err != nil {
						log.Warn("budget expiry sweep failed", "error", err)
						continue
					}
					if n > 0 {
						log.Info("expired stale budget reservations", "count", n)
					}
				}
			}(ttl)
			reserveBudgetDB = func(ctx context.Context, id, scope string, amount int64) error {
				return store.ReserveBudget(ctx, id, scope, amount)
			}
			settleBudgetDB = func(ctx context.Context, id string, actual int64) error { return store.SettleBudget(ctx, id, actual) }
			releaseBudgetDB = func(ctx context.Context, id string) error { return store.ReleaseBudget(ctx, id) }
		}
	}

	gw, err := gateway.New(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gateway init error: %v\n", err)
		os.Exit(1)
	}
	if credResolver != nil {
		gw.SetCredentialResolver(credResolver)
	}

	var lim limiter.Limiter
	if cfg.Storage.RedisAddr != "" {
		rdb := redis.NewClient(&redis.Options{Addr: cfg.Storage.RedisAddr, Password: cfg.Storage.RedisPassword, DB: cfg.Storage.RedisDB})
		if err := rdb.Ping(context.Background()).Err(); err != nil {
			fmt.Fprintf(os.Stderr, "redis limiter init error: %v\n", err)
			os.Exit(1)
		}
		lim = limiter.NewRedis(rdb, limiter.Config{RPM: cfg.Server.RateLimitRPM, Concurrency: cfg.Server.MaxConcurrency, Window: time.Minute, KeyPrefix: "aigw:"})
		log.Info("redis limiter enabled", "addr", cfg.Storage.RedisAddr)
	} else if cfg.Server.RateLimitRPM > 0 || cfg.Server.MaxConcurrency > 0 {
		lim = limiter.NewInMemory(limiter.Config{RPM: cfg.Server.RateLimitRPM, Concurrency: cfg.Server.MaxConcurrency, Window: time.Minute})
	}

	srv := server.New(gw, log, server.Options{
		Addr:                          cfg.ListenAddr(),
		ReadTimeout:                   cfg.Server.ReadTimeout,
		WriteTimeout:                  cfg.Server.WriteTimeout,
		Tracer:                        telemetry.Tracer(otelSetup.TracerProvider),
		RecordUsage:                   recordUsage,
		RecordTrace:                   recordTrace,
		GetTrace:                      getTrace,
		GetUsageSummary:               getUsageSummary,
		ListUsageRecords:              listUsageRecords,
		LookupAPIKey:                  lookupAPIKey,
		ListProjects:                  listProjects,
		CreateProject:                 createProject,
		ListAPIKeysAdmin:              listAPIKeysAdmin,
		CreateAPIKey:                  createAPIKey,
		RotateAPIKey:                  rotateAPIKey,
		RevokeAPIKey:                  revokeAPIKey,
		RecordAuditLog:                recordAuditLog,
		ListAuditLogs:                 listAuditLogs,
		Credentials:                   credAdmin,
		ReserveBudgetDB:               reserveBudgetDB,
		SettleBudgetDB:                settleBudgetDB,
		ReleaseBudgetDB:               releaseBudgetDB,
		RateLimitRPM:                  cfg.Server.RateLimitRPM,
		MaxConcurrency:                cfg.Server.MaxConcurrency,
		Limiter:                       lim,
		AuthEnabled:                   cfg.Auth.Enabled,
		APIKeys:                       cfg.Auth.APIKeys,
		AdminToken:                    cfg.Admin.Token,
		ModelAllowed:                  cfg.ModelAllowedForProject,
		BudgetEnabled:                 cfg.Budgets.Enabled,
		BudgetReserveMinorUnits:       cfg.Budgets.ReservePerRequestMinorUnit,
		BudgetGlobalLimitMinorUnits:   cfg.Budgets.GlobalLimitMinorUnits,
		BudgetProjectLimitsMinorUnits: cfg.Budgets.ProjectLimitsMinorUnits,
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
		fmt.Fprintln(os.Stderr, "usage: ai-gateway config <validate|export|plan|diff|apply|rollback> --config <path>")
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
		if strings.TrimSpace(cfg.Admin.Token) != "" {
			cfg.Admin.Token = "[REDACTED]"
		}
		b, err := yaml.Marshal(cfg)
		if err != nil {
			fmt.Fprintf(os.Stderr, "marshal config: %v\n", err)
			os.Exit(1)
		}
		fmt.Print(string(b))
	case "plan", "diff":
		fs := flag.NewFlagSet("config plan", flag.ExitOnError)
		active := fs.String("active", "ai-gateway.yaml", "Active config path")
		next := fs.String("config", "", "New config path")
		_ = fs.Parse(args[1:])
		if strings.TrimSpace(*next) == "" {
			fmt.Fprintln(os.Stderr, "--config is required")
			os.Exit(2)
		}
		if _, err := config.Load(*next); err != nil {
			fmt.Fprintf(os.Stderr, "invalid config: %v\n", err)
			os.Exit(1)
		}
		out, err := configmgr.Plan(*active, *next)
		if err != nil {
			fmt.Fprintf(os.Stderr, "plan error: %v\n", err)
			os.Exit(1)
		}
		fmt.Print(out)
	case "apply":
		fs := flag.NewFlagSet("config apply", flag.ExitOnError)
		active := fs.String("active", "ai-gateway.yaml", "Active config path")
		next := fs.String("config", "", "New config path")
		historyDir := fs.String("history-dir", ".ai-gateway/config-history", "Config history directory")
		_ = fs.Parse(args[1:])
		if strings.TrimSpace(*next) == "" {
			fmt.Fprintln(os.Stderr, "--config is required")
			os.Exit(2)
		}
		if _, err := config.Load(*next); err != nil {
			fmt.Fprintf(os.Stderr, "invalid config: %v\n", err)
			os.Exit(1)
		}
		entry, err := configmgr.Apply(*next, *active, *historyDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "apply error: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("applied config: %s (sha256=%s)\n", *active, entry.SHA256)
	case "rollback":
		fs := flag.NewFlagSet("config rollback", flag.ExitOnError)
		active := fs.String("active", "ai-gateway.yaml", "Active config path")
		historyDir := fs.String("history-dir", ".ai-gateway/config-history", "Config history directory")
		_ = fs.Parse(args[1:])
		entry, err := configmgr.Rollback(*active, *historyDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "rollback error: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("rolled back config: %s (restored %s)\n", *active, entry.Version)
	default:
		fmt.Fprintf(os.Stderr, "unknown config subcommand: %s\n", args[0])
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

func runKeys(args []string) {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "usage: ai-gateway keys <create|list|revoke> --config <path>")
		os.Exit(2)
	}
	switch args[0] {
	case "create":
		fs := flag.NewFlagSet("keys create", flag.ExitOnError)
		cfgPath := fs.String("config", "ai-gateway.yaml", "Path to config file")
		project := fs.String("project", "default", "Project ID")
		name := fs.String("name", "default-key", "Key name")
		ttlHours := fs.Int("ttl-hours", 0, "Optional key TTL in hours (0 = no expiry)")
		_ = fs.Parse(args[1:])
		cfg, err := config.Load(*cfgPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "config error: %v\n", err)
			os.Exit(1)
		}
		raw := make([]byte, 24)
		if _, err := rand.Read(raw); err != nil {
			fmt.Fprintf(os.Stderr, "generate key: %v\n", err)
			os.Exit(1)
		}
		secret := "aigw_" + hex.EncodeToString(raw)
		sum := sha256.Sum256([]byte(secret))
		hash := hex.EncodeToString(sum[:])
		id := "key_" + hex.EncodeToString(raw[:8])
		prefix := secret[:12]
		expiresAt := ""
		if *ttlHours > 0 {
			expiresAt = time.Now().UTC().Add(time.Duration(*ttlHours) * time.Hour).Format("2006-01-02 15:04:05")
		}
		switch cfg.Storage.Driver {
		case "sqlite":
			store, err := sqlite.Open(cfg.Storage.DSN)
			if err != nil {
				fmt.Fprintf(os.Stderr, "storage error: %v\n", err)
				os.Exit(1)
			}
			defer func() { _ = store.Close() }()
			if err := store.CreateProject(context.Background(), *project, *project); err != nil {
				fmt.Fprintf(os.Stderr, "create project: %v\n", err)
				os.Exit(1)
			}
			if err := store.CreateAPIKey(context.Background(), sqlite.APIKey{ID: id, ProjectID: *project, Name: *name, Prefix: prefix, KeyHash: hash, ExpiresAt: expiresAt}); err != nil {
				fmt.Fprintf(os.Stderr, "create key: %v\n", err)
				os.Exit(1)
			}
		case "postgres":
			store, err := postgres.Open(cfg.Storage.DSN)
			if err != nil {
				fmt.Fprintf(os.Stderr, "storage error: %v\n", err)
				os.Exit(1)
			}
			defer func() { _ = store.Close() }()
			if err := store.CreateProject(context.Background(), *project, *project); err != nil {
				fmt.Fprintf(os.Stderr, "create project: %v\n", err)
				os.Exit(1)
			}
			if err := store.CreateAPIKey(context.Background(), postgres.APIKey{ID: id, ProjectID: *project, Name: *name, Prefix: prefix, KeyHash: hash, ExpiresAt: expiresAt}); err != nil {
				fmt.Fprintf(os.Stderr, "create key: %v\n", err)
				os.Exit(1)
			}
		default:
			fmt.Fprintf(os.Stderr, "unsupported storage driver: %s\n", cfg.Storage.Driver)
			os.Exit(1)
		}
		fmt.Println("API key created (show once):")
		fmt.Println("id:", id)
		fmt.Println("project:", *project)
		if expiresAt != "" {
			fmt.Println("expires_at:", expiresAt)
		}
		fmt.Println("key:", secret)
	case "list":
		fs := flag.NewFlagSet("keys list", flag.ExitOnError)
		cfgPath := fs.String("config", "ai-gateway.yaml", "Path to config file")
		_ = fs.Parse(args[1:])
		cfg, err := config.Load(*cfgPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "config error: %v\n", err)
			os.Exit(1)
		}
		type keyRow struct{ ID, ProjectID, Name, Prefix, RevokedAt, ExpiresAt string }
		var rows []keyRow
		switch cfg.Storage.Driver {
		case "sqlite":
			store, err := sqlite.Open(cfg.Storage.DSN)
			if err != nil {
				fmt.Fprintf(os.Stderr, "storage error: %v\n", err)
				os.Exit(1)
			}
			defer func() { _ = store.Close() }()
			keys, err := store.ListAPIKeys(context.Background())
			if err != nil {
				fmt.Fprintf(os.Stderr, "list keys: %v\n", err)
				os.Exit(1)
			}
			for _, k := range keys {
				rows = append(rows, keyRow{k.ID, k.ProjectID, k.Name, k.Prefix, k.RevokedAt, k.ExpiresAt})
			}
		case "postgres":
			store, err := postgres.Open(cfg.Storage.DSN)
			if err != nil {
				fmt.Fprintf(os.Stderr, "storage error: %v\n", err)
				os.Exit(1)
			}
			defer func() { _ = store.Close() }()
			keys, err := store.ListAPIKeys(context.Background())
			if err != nil {
				fmt.Fprintf(os.Stderr, "list keys: %v\n", err)
				os.Exit(1)
			}
			for _, k := range keys {
				rows = append(rows, keyRow{k.ID, k.ProjectID, k.Name, k.Prefix, k.RevokedAt, k.ExpiresAt})
			}
		default:
			fmt.Fprintf(os.Stderr, "unsupported storage driver: %s\n", cfg.Storage.Driver)
			os.Exit(1)
		}
		if len(rows) == 0 {
			fmt.Println("no keys")
			return
		}
		for _, k := range rows {
			status := "active"
			if strings.TrimSpace(k.RevokedAt) != "" {
				status = "revoked"
			} else if strings.TrimSpace(k.ExpiresAt) != "" {
				if t, err := time.ParseInLocation("2006-01-02 15:04:05", strings.TrimSpace(k.ExpiresAt), time.UTC); err == nil && !time.Now().UTC().Before(t) {
					status = "expired"
				}
			}
			fmt.Printf("%s\t%s\t%s\t%s\t%s\t%s\n", k.ID, k.ProjectID, k.Name, k.Prefix, status, k.ExpiresAt)
		}
	case "revoke":
		fs := flag.NewFlagSet("keys revoke", flag.ExitOnError)
		cfgPath := fs.String("config", "ai-gateway.yaml", "Path to config file")
		id := fs.String("id", "", "Key ID")
		_ = fs.Parse(args[1:])
		if strings.TrimSpace(*id) == "" {
			fmt.Fprintln(os.Stderr, "--id is required")
			os.Exit(2)
		}
		cfg, err := config.Load(*cfgPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "config error: %v\n", err)
			os.Exit(1)
		}
		err = nil
		switch cfg.Storage.Driver {
		case "sqlite":
			store, e := sqlite.Open(cfg.Storage.DSN)
			if e != nil {
				fmt.Fprintf(os.Stderr, "storage error: %v\n", e)
				os.Exit(1)
			}
			defer func() { _ = store.Close() }()
			err = store.RevokeAPIKey(context.Background(), *id)
		case "postgres":
			store, e := postgres.Open(cfg.Storage.DSN)
			if e != nil {
				fmt.Fprintf(os.Stderr, "storage error: %v\n", e)
				os.Exit(1)
			}
			defer func() { _ = store.Close() }()
			err = store.RevokeAPIKey(context.Background(), *id)
		default:
			fmt.Fprintf(os.Stderr, "unsupported storage driver: %s\n", cfg.Storage.Driver)
			os.Exit(1)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "revoke key: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("revoked:", *id)
	case "rotate":
		fs := flag.NewFlagSet("keys rotate", flag.ExitOnError)
		cfgPath := fs.String("config", "ai-gateway.yaml", "Path to config file")
		id := fs.String("id", "", "Existing key ID to rotate")
		ttlHours := fs.Int("ttl-hours", 0, "Optional key TTL in hours (0 = no expiry)")
		_ = fs.Parse(args[1:])
		if strings.TrimSpace(*id) == "" {
			fmt.Fprintln(os.Stderr, "--id is required")
			os.Exit(2)
		}
		cfg, err := config.Load(*cfgPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "config error: %v\n", err)
			os.Exit(1)
		}
		raw := make([]byte, 24)
		if _, err := rand.Read(raw); err != nil {
			fmt.Fprintf(os.Stderr, "generate key: %v\n", err)
			os.Exit(1)
		}
		secret := "aigw_" + hex.EncodeToString(raw)
		sum := sha256.Sum256([]byte(secret))
		hash := hex.EncodeToString(sum[:])
		newID := "key_" + hex.EncodeToString(raw[:8])
		prefix := secret[:12]
		expiresAt := ""
		if *ttlHours > 0 {
			expiresAt = time.Now().UTC().Add(time.Duration(*ttlHours) * time.Hour).Format("2006-01-02 15:04:05")
		}
		var nkID, nkProject, nkName string
		switch cfg.Storage.Driver {
		case "sqlite":
			store, err := sqlite.Open(cfg.Storage.DSN)
			if err != nil {
				fmt.Fprintf(os.Stderr, "storage error: %v\n", err)
				os.Exit(1)
			}
			defer func() { _ = store.Close() }()
			nk, err := store.RotateAPIKey(context.Background(), *id, sqlite.APIKey{ID: newID, Prefix: prefix, KeyHash: hash, ExpiresAt: expiresAt})
			if err != nil {
				fmt.Fprintf(os.Stderr, "rotate key: %v\n", err)
				os.Exit(1)
			}
			nkID, nkProject, nkName = nk.ID, nk.ProjectID, nk.Name
		case "postgres":
			store, err := postgres.Open(cfg.Storage.DSN)
			if err != nil {
				fmt.Fprintf(os.Stderr, "storage error: %v\n", err)
				os.Exit(1)
			}
			defer func() { _ = store.Close() }()
			nk, err := store.RotateAPIKey(context.Background(), *id, postgres.APIKey{ID: newID, Prefix: prefix, KeyHash: hash, ExpiresAt: expiresAt})
			if err != nil {
				fmt.Fprintf(os.Stderr, "rotate key: %v\n", err)
				os.Exit(1)
			}
			nkID, nkProject, nkName = nk.ID, nk.ProjectID, nk.Name
		default:
			fmt.Fprintf(os.Stderr, "unsupported storage driver: %s\n", cfg.Storage.Driver)
			os.Exit(1)
		}
		fmt.Println("API key rotated (show once):")
		fmt.Println("old_id:", *id)
		fmt.Println("id:", nkID)
		fmt.Println("project:", nkProject)
		fmt.Println("name:", nkName)
		if expiresAt != "" {
			fmt.Println("expires_at:", expiresAt)
		}
		fmt.Println("key:", secret)
	default:
		fmt.Fprintf(os.Stderr, "unknown keys command: %s\n", args[0])
		os.Exit(2)
	}
}
