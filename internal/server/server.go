package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/ai-gateway/ai-gateway/apps/dashboard"
	"github.com/ai-gateway/ai-gateway/internal/budget"
	"github.com/ai-gateway/ai-gateway/internal/gateway"
	"github.com/ai-gateway/ai-gateway/internal/limiter"
	"github.com/ai-gateway/ai-gateway/internal/providers"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

type UsageRecord struct {
	RequestID        string
	ProjectID        string
	Provider         string
	Model            string
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
	CostMinorUnits   int64
	CostKnown        bool
	Currency         string
	Outcome          string
	Simulated        bool
}

type TraceRecord struct {
	RequestID      string
	ProjectID      string
	Route          string
	RequestedModel string
	Provider       string
	Model          string
	Outcome        string
	AttemptsJSON   string
}

type UsageSummary struct {
	Requests         int64 `json:"requests"`
	PromptTokens     int64 `json:"prompt_tokens"`
	CompletionTokens int64 `json:"completion_tokens"`
	TotalTokens      int64 `json:"total_tokens"`
	CostMinorUnits   int64 `json:"estimated_cost_minor_units"`
	PricedRequests   int64 `json:"priced_requests"`
	UnpricedRequests int64 `json:"unpriced_requests"`
}

type UsageRecordRow struct {
	RequestID        string `json:"request_id"`
	ProjectID        string `json:"project_id"`
	Provider         string `json:"provider"`
	Model            string `json:"model"`
	PromptTokens     int64  `json:"prompt_tokens"`
	CompletionTokens int64  `json:"completion_tokens"`
	TotalTokens      int64  `json:"total_tokens"`
	CostMinorUnits   int64  `json:"estimated_cost_minor_units"`
	CostKnown        bool   `json:"cost_known"`
	Currency         string `json:"currency"`
	Outcome          string `json:"outcome"`
	Simulated        bool   `json:"simulated"`
	CreatedAt        string `json:"created_at"`
}

type AuthLookupResult struct {
	KeyID     string
	ProjectID string
	Revoked   bool
	Found     bool
	ExpiresAt string
}

type ProjectInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
}

type APIKeyInfo struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	Name      string `json:"name"`
	Prefix    string `json:"prefix"`
	CreatedAt string `json:"created_at"`
	RevokedAt string `json:"revoked_at,omitempty"`
	ExpiresAt string `json:"expires_at,omitempty"`
}

type APIKeyCreate struct {
	ID        string
	ProjectID string
	Name      string
	Prefix    string
	KeyHash   string
	ExpiresAt string
}

type AuditEvent struct {
	ActorType    string
	ActorID      string
	Action       string
	TargetType   string
	TargetID     string
	ProjectID    string
	MetadataJSON string
}

type AuditLogInfo struct {
	ID         string `json:"id"`
	ActorType  string `json:"actor_type"`
	ActorID    string `json:"actor_id"`
	Action     string `json:"action"`
	TargetType string `json:"target_type"`
	TargetID   string `json:"target_id"`
	ProjectID  string `json:"project_id"`
	Metadata   string `json:"metadata_json"`
	CreatedAt  string `json:"created_at"`
}

type CredentialInfo struct {
	ID         string `json:"id"`
	ProjectID  string `json:"project_id"`
	Provider   string `json:"provider"`
	Name       string `json:"name"`
	KeyVersion string `json:"key_version"`
	CreatedAt  string `json:"created_at"`
	UpdatedAt  string `json:"updated_at"`
	RevokedAt  string `json:"revoked_at,omitempty"`
}

type CredentialAdmin interface {
	Create(ctx context.Context, projectID, provider, name, secret string) (CredentialInfo, error)
	List(ctx context.Context, projectID string) ([]CredentialInfo, error)
	Rotate(ctx context.Context, id, secret string) (CredentialInfo, error)
	Revoke(ctx context.Context, id string) error
}

type Server struct {
	gateway          *gateway.Service
	log              *slog.Logger
	http             *http.Server
	tracer           trace.Tracer
	recordUsage      func(context.Context, UsageRecord) error
	recordTrace      func(context.Context, TraceRecord) error
	getTrace         func(context.Context, string) (TraceRecord, error)
	getUsageSummary  func(context.Context, string) (UsageSummary, error)
	listUsageRecords func(context.Context, string, int) ([]UsageRecordRow, error)
	lookupAPIKey     func(context.Context, string) (AuthLookupResult, error)
	listProjects     func(context.Context) ([]ProjectInfo, error)
	createProject    func(context.Context, string, string) error
	listAPIKeysAdmin func(context.Context) ([]APIKeyInfo, error)
	createAPIKey     func(context.Context, APIKeyCreate) error
	rotateAPIKey     func(context.Context, string, APIKeyCreate) (APIKeyInfo, error)
	revokeAPIKey     func(context.Context, string) error
	recordAuditLog   func(context.Context, AuditEvent) error
	listAuditLogs    func(context.Context, int) ([]AuditLogInfo, error)
	credentials      CredentialAdmin
	reserveBudgetDB  func(context.Context, string, string, int64) error
	settleBudgetDB   func(context.Context, string, int64) error
	releaseBudgetDB  func(context.Context, string) error
	rateLimiter      *rateLimiter
	limiter          limiter.Limiter
	authEnabled      bool
	apiKeys          map[string]struct{}
	adminToken       string
	adminSessions    *adminSessions
	modelAllowed     func(projectID, model string) bool
	budgets          *budget.Tracker
	budgetReserve    int64
	metrics          metrics
}

type Options struct {
	Addr                          string
	ReadTimeout                   time.Duration
	WriteTimeout                  time.Duration
	RecordUsage                   func(context.Context, UsageRecord) error
	RecordTrace                   func(context.Context, TraceRecord) error
	GetTrace                      func(context.Context, string) (TraceRecord, error)
	GetUsageSummary               func(context.Context, string) (UsageSummary, error)
	ListUsageRecords              func(context.Context, string, int) ([]UsageRecordRow, error)
	LookupAPIKey                  func(context.Context, string) (AuthLookupResult, error)
	ListProjects                  func(context.Context) ([]ProjectInfo, error)
	CreateProject                 func(context.Context, string, string) error
	ListAPIKeysAdmin              func(context.Context) ([]APIKeyInfo, error)
	CreateAPIKey                  func(context.Context, APIKeyCreate) error
	RotateAPIKey                  func(context.Context, string, APIKeyCreate) (APIKeyInfo, error)
	RevokeAPIKey                  func(context.Context, string) error
	RecordAuditLog                func(context.Context, AuditEvent) error
	ListAuditLogs                 func(context.Context, int) ([]AuditLogInfo, error)
	Credentials                   CredentialAdmin
	ReserveBudgetDB               func(context.Context, string, string, int64) error
	SettleBudgetDB                func(context.Context, string, int64) error
	ReleaseBudgetDB               func(context.Context, string) error
	RateLimitRPM                  int
	MaxConcurrency                int
	Limiter                       limiter.Limiter
	AuthEnabled                   bool
	APIKeys                       []string
	AdminToken                    string
	ModelAllowed                  func(projectID, model string) bool
	BudgetEnabled                 bool
	BudgetReserveMinorUnits       int64
	BudgetGlobalLimitMinorUnits   int64
	BudgetProjectLimitsMinorUnits map[string]int64
	Tracer                        trace.Tracer
}

type adminSessions struct {
	mu    sync.Mutex
	items map[string]time.Time
	ttl   time.Duration
}

func newAdminSessions(ttl time.Duration) *adminSessions {
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	return &adminSessions{items: map[string]time.Time{}, ttl: ttl}
}

func (s *adminSessions) create() (string, time.Time, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", time.Time{}, err
	}
	tok := "agsess_" + hex.EncodeToString(b)
	exp := time.Now().UTC().Add(s.ttl)
	s.mu.Lock()
	s.items[tok] = exp
	s.pruneLocked(time.Now().UTC())
	s.mu.Unlock()
	return tok, exp, nil
}

func (s *adminSessions) valid(tok string) bool {
	tok = strings.TrimSpace(tok)
	if tok == "" {
		return false
	}
	now := time.Now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	exp, ok := s.items[tok]
	if !ok {
		return false
	}
	if !now.Before(exp) {
		delete(s.items, tok)
		return false
	}
	return true
}

func (s *adminSessions) revoke(tok string) {
	tok = strings.TrimSpace(tok)
	if tok == "" {
		return
	}
	s.mu.Lock()
	delete(s.items, tok)
	s.mu.Unlock()
}

func (s *adminSessions) pruneLocked(now time.Time) {
	for k, exp := range s.items {
		if !now.Before(exp) {
			delete(s.items, k)
		}
	}
}

func New(gw *gateway.Service, log *slog.Logger, opts Options) *Server {
	keyMap := map[string]struct{}{}
	for _, k := range opts.APIKeys {
		k = strings.TrimSpace(k)
		if k != "" {
			keyMap[k] = struct{}{}
		}
	}
	tr := opts.Tracer
	if tr == nil {
		tr = noop.NewTracerProvider().Tracer("ai-gateway")
	}
	s := &Server{gateway: gw, log: log, tracer: tr, recordUsage: opts.RecordUsage, recordTrace: opts.RecordTrace, getTrace: opts.GetTrace, getUsageSummary: opts.GetUsageSummary, listUsageRecords: opts.ListUsageRecords, lookupAPIKey: opts.LookupAPIKey, listProjects: opts.ListProjects, createProject: opts.CreateProject, listAPIKeysAdmin: opts.ListAPIKeysAdmin, createAPIKey: opts.CreateAPIKey, rotateAPIKey: opts.RotateAPIKey, revokeAPIKey: opts.RevokeAPIKey, recordAuditLog: opts.RecordAuditLog, listAuditLogs: opts.ListAuditLogs, credentials: opts.Credentials, reserveBudgetDB: opts.ReserveBudgetDB, settleBudgetDB: opts.SettleBudgetDB, releaseBudgetDB: opts.ReleaseBudgetDB, rateLimiter: newRateLimiter(opts.RateLimitRPM), authEnabled: opts.AuthEnabled, apiKeys: keyMap, adminToken: strings.TrimSpace(opts.AdminToken), adminSessions: newAdminSessions(24 * time.Hour), modelAllowed: opts.ModelAllowed}
	s.limiter = opts.Limiter
	if s.limiter == nil && (opts.RateLimitRPM > 0 || opts.MaxConcurrency > 0) {
		s.limiter = limiter.NewInMemory(limiter.Config{RPM: opts.RateLimitRPM, Concurrency: opts.MaxConcurrency, Window: time.Minute})
	}
	if opts.BudgetEnabled {
		bt := budget.New()
		// Global scope always exists when budgets are enabled; limit 0 means unlimited.
		bt.SetLimit("global", opts.BudgetGlobalLimitMinorUnits)
		for pid, lim := range opts.BudgetProjectLimitsMinorUnits {
			pid = strings.TrimSpace(pid)
			if pid == "" {
				continue
			}
			bt.SetLimit("project:"+pid, lim)
		}
		s.budgets = bt
		s.budgetReserve = opts.BudgetReserveMinorUnits
		if s.budgetReserve < 0 {
			s.budgetReserve = 0
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /readyz", s.handleReady)
	mux.HandleFunc("GET /metrics", s.handleMetrics)
	mux.HandleFunc("GET /v1/models", s.handleModels)
	mux.HandleFunc("GET /v1/traces/{id}", s.handleGetTrace)
	mux.HandleFunc("GET /v1/usage/summary", s.handleUsageSummary)
	mux.HandleFunc("GET /v1/usage/export", s.handleUsageExport)
	mux.HandleFunc("POST /v1/chat/completions", s.handleChatCompletions)
	mux.HandleFunc("POST /v1/embeddings", s.handleEmbeddings)
	mux.HandleFunc("POST /v1/admin/login", s.handleAdminLogin)
	mux.HandleFunc("POST /v1/admin/logout", s.handleAdminLogout)
	mux.HandleFunc("GET /v1/admin/projects", s.handleAdminListProjects)
	mux.HandleFunc("POST /v1/admin/projects", s.handleAdminCreateProject)
	mux.HandleFunc("GET /v1/admin/keys", s.handleAdminListKeys)
	mux.HandleFunc("POST /v1/admin/keys", s.handleAdminCreateKey)
	mux.HandleFunc("POST /v1/admin/keys/{id}/rotate", s.handleAdminRotateKey)
	mux.HandleFunc("POST /v1/admin/keys/{id}/revoke", s.handleAdminRevokeKey)
	mux.HandleFunc("GET /v1/admin/audit-logs", s.handleAdminListAuditLogs)
	mux.HandleFunc("GET /v1/admin/credentials", s.handleAdminListCredentials)
	mux.HandleFunc("POST /v1/admin/credentials", s.handleAdminCreateCredential)
	mux.HandleFunc("POST /v1/admin/credentials/{id}/rotate", s.handleAdminRotateCredential)
	mux.HandleFunc("POST /v1/admin/credentials/{id}/revoke", s.handleAdminRevokeCredential)
	if dist, err := fs.Sub(dashboard.Dist, "dist"); err == nil {
		fileServer := http.FileServer(http.FS(dist))
		mux.Handle("GET /dashboard/", http.StripPrefix("/dashboard/", fileServer))
		mux.HandleFunc("GET /dashboard", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/dashboard/", http.StatusMovedPermanently)
		})
	}

	handler := withSecurityHeaders(withRequestID(withLogging(log, s.withAuth(s.withRateLimit(mux)))))
	s.http = &http.Server{
		Addr:              opts.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       opts.ReadTimeout,
		WriteTimeout:      opts.WriteTimeout,
	}
	return s
}

func (s *Server) ListenAndServe() error {
	s.log.Info("server listening", "addr", s.http.Addr)
	return s.http.ListenAndServe()
}

func (s *Server) Shutdown(ctx context.Context) error {
	return s.http.Shutdown(ctx)
}

func (s *Server) Handler() http.Handler { return s.http.Handler }

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ready"})
}

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	models := s.gateway.Models()
	projectID, _ := r.Context().Value(authProjectIDKey).(string)
	data := make([]map[string]any, 0, len(models))
	for _, m := range models {
		if s.modelAllowed != nil && !s.modelAllowed(projectID, m) {
			continue
		}
		data = append(data, map[string]any{
			"id":       m,
			"object":   "model",
			"owned_by": "ai-gateway",
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"object": "list", "data": data})
}

type chatCompletionRequest struct {
	Model       string                  `json:"model"`
	Messages    []providers.ChatMessage `json:"messages"`
	Stream      bool                    `json:"stream"`
	Temperature *float64                `json:"temperature,omitempty"`
	MaxTokens   *int                    `json:"max_tokens,omitempty"`
}

func (s *Server) handleChatCompletions(w http.ResponseWriter, r *http.Request) {
	s.metrics.requestsTotal.Add(1)
	ctx, span := s.tracer.Start(r.Context(), "gateway.chat_completions")
	r = r.WithContext(ctx)
	defer span.End()
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20) // 2 MiB
	defer r.Body.Close()

	var req chatCompletionRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request_error", "Invalid JSON request: "+err.Error())
		return
	}
	// ensure no trailing junk
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		writeAPIError(w, http.StatusBadRequest, "invalid_request_error", "Invalid JSON request: trailing data")
		return
	}
	if strings.TrimSpace(req.Model) == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_request_error", "model is required")
		return
	}
	projectID, _ := r.Context().Value(authProjectIDKey).(string)
	if s.modelAllowed != nil && !s.modelAllowed(projectID, req.Model) {
		writeAPIError(w, http.StatusForbidden, "access_denied", "model is not allowed")
		return
	}
	if len(req.Messages) == 0 {
		writeAPIError(w, http.StatusBadRequest, "invalid_request_error", "messages is required")
		return
	}
	for i, m := range req.Messages {
		if strings.TrimSpace(m.Role) == "" {
			writeAPIError(w, http.StatusBadRequest, "invalid_request_error", fmt.Sprintf("messages[%d].role is required", i))
			return
		}
		if strings.TrimSpace(m.Content) == "" {
			writeAPIError(w, http.StatusBadRequest, "invalid_request_error", fmt.Sprintf("messages[%d].content is required", i))
			return
		}
	}

	chatReq := providers.ChatRequest{
		Model:       req.Model,
		Messages:    req.Messages,
		Stream:      req.Stream,
		Temperature: req.Temperature,
		MaxTokens:   req.MaxTokens,
	}
	span.SetAttributes(attribute.String("ai.model", req.Model), attribute.Bool("ai.stream", req.Stream))

	if req.Stream {
		s.metrics.streamRequests.Add(1)
		s.handleStream(w, r, chatReq)
		return
	}

	hold, err := s.reserveBudget(r.Context())
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "budget_exceeded")
		writeAPIError(w, http.StatusPaymentRequired, "budget_exceeded", err.Error())
		return
	}
	resp, meta, err := s.gateway.ChatCompletion(r.Context(), projectID, chatReq)
	if err != nil {
		s.releaseBudget(hold)
		s.recordTraceBestEffort(r.Context(), requestIDFromContext(r.Context()), req.Model, meta, "error", "")
		span.RecordError(err)
		span.SetStatus(codes.Error, "completion_failed")
		s.writeGatewayError(w, err)
		return
	}
	s.setRouteHeaders(w, meta)
	rid := requestIDFromContext(r.Context())
	rec := s.recordUsageBestEffort(r.Context(), rid, meta, resp.Usage, "success", resp.Model)
	s.settleBudget(hold, rec)
	s.recordTraceBestEffort(r.Context(), rid, req.Model, meta, "success", resp.Model)
	span.SetAttributes(attribute.String("ai.provider", providerFromMeta(meta)), attribute.String("ai.resolved_model", resp.Model), attribute.String("ai.outcome", "success"))
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleStream(w http.ResponseWriter, r *http.Request, req providers.ChatRequest) {
	span := trace.SpanFromContext(r.Context())
	hold, err := s.reserveBudget(r.Context())
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "budget_exceeded")
		writeAPIError(w, http.StatusPaymentRequired, "budget_exceeded", err.Error())
		return
	}
	projectID, _ := r.Context().Value(authProjectIDKey).(string)
	ch, meta, err := s.gateway.ChatCompletionStream(r.Context(), projectID, req)
	if err != nil {
		s.releaseBudget(hold)
		s.recordTraceBestEffort(r.Context(), requestIDFromContext(r.Context()), req.Model, meta, "error", "")
		span.RecordError(err)
		span.SetStatus(codes.Error, "stream_setup_failed")
		s.writeGatewayError(w, err)
		return
	}
	s.recordTraceBestEffort(r.Context(), requestIDFromContext(r.Context()), req.Model, meta, "success", req.Model)
	// Streaming usage is not yet accounted; settle conservatively at reserved amount.
	s.settleBudget(hold, UsageRecord{CostKnown: false})
	span.SetAttributes(attribute.String("ai.provider", providerFromMeta(meta)), attribute.String("ai.outcome", "stream_started"))

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeAPIError(w, http.StatusInternalServerError, "server_error", "streaming not supported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	s.setRouteHeaders(w, meta)
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			if ev.Err != nil {
				// If stream already started, emit an error event then DONE. Client sees error.
				_ = writeSSE(w, map[string]any{"error": map[string]any{"message": ev.Err.Error(), "type": "server_error"}})
				_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
				flusher.Flush()
				return
			}
			if ev.Done {
				_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
				flusher.Flush()
				return
			}
			if ev.Response != nil {
				if err := writeSSE(w, ev.Response); err != nil {
					return
				}
				flusher.Flush()
			}
		}
	}
}

func (s *Server) writeGatewayError(w http.ResponseWriter, err error) {
	s.metrics.requestErrors.Add(1)
	msg := err.Error()
	status := http.StatusBadGateway
	typ := "provider_error"
	switch {
	case strings.Contains(msg, "unknown model or route"):
		status = http.StatusBadRequest
		typ = "invalid_request_error"
	case strings.Contains(msg, "no route configured"):
		status = http.StatusBadRequest
		typ = "invalid_request_error"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		status = http.StatusGatewayTimeout
		typ = "timeout_error"
	}
	writeAPIError(w, status, typ, msg)
}

func writeSSE(w http.ResponseWriter, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "data: %s\n\n", b)
	return err
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeAPIError(w http.ResponseWriter, status int, typ, message string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]any{
			"message": message,
			"type":    typ,
			"param":   nil,
			"code":    nil,
		},
	})
}

type contextKey string

const requestIDKey contextKey = "request_id"
const authProjectIDKey contextKey = "auth_project_id"
const authKeyIDKey contextKey = "auth_key_id"
const authGlobalKey contextKey = "auth_global_key"
const authAdminKey contextKey = "auth_admin"

func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func withRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rid := r.Header.Get("X-Request-ID")
		if rid == "" {
			rid = fmt.Sprintf("req_%d", time.Now().UnixNano())
		}
		w.Header().Set("X-Request-ID", rid)
		ctx := context.WithValue(r.Context(), requestIDKey, rid)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func withLogging(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: 200}
		next.ServeHTTP(sw, r)
		log.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", sw.status,
			"duration_ms", time.Since(start).Milliseconds(),
			"request_id", r.Header.Get("X-Request-ID"),
		)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *statusWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (s *Server) handleEmbeddings(w http.ResponseWriter, r *http.Request) {
	s.metrics.requestsTotal.Add(1)
	ctx, span := s.tracer.Start(r.Context(), "gateway.embeddings")
	r = r.WithContext(ctx)
	defer span.End()
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	defer r.Body.Close()

	var req providers.EmbeddingRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request_error", "Invalid JSON request: "+err.Error())
		return
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		writeAPIError(w, http.StatusBadRequest, "invalid_request_error", "Invalid JSON request: trailing data")
		return
	}
	if strings.TrimSpace(req.Model) == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_request_error", "model is required")
		return
	}
	projectID, _ := r.Context().Value(authProjectIDKey).(string)
	if s.modelAllowed != nil && !s.modelAllowed(projectID, req.Model) {
		writeAPIError(w, http.StatusForbidden, "access_denied", "model is not allowed")
		return
	}
	if req.Input == nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request_error", "input is required")
		return
	}
	span.SetAttributes(attribute.String("ai.model", req.Model), attribute.Bool("ai.stream", false))
	hold, err := s.reserveBudget(r.Context())
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "budget_exceeded")
		writeAPIError(w, http.StatusPaymentRequired, "budget_exceeded", err.Error())
		return
	}
	resp, meta, err := s.gateway.Embeddings(r.Context(), projectID, req)
	if err != nil {
		s.releaseBudget(hold)
		s.recordTraceBestEffort(r.Context(), requestIDFromContext(r.Context()), req.Model, meta, "error", "")
		span.RecordError(err)
		span.SetStatus(codes.Error, "embedding_failed")
		s.writeGatewayError(w, err)
		return
	}
	s.setRouteHeaders(w, meta)
	rid := requestIDFromContext(r.Context())
	rec := s.recordUsageBestEffort(r.Context(), rid, meta, &resp.Usage, "success", resp.Model)
	s.settleBudget(hold, rec)
	s.recordTraceBestEffort(r.Context(), rid, req.Model, meta, "success", resp.Model)
	span.SetAttributes(attribute.String("ai.provider", providerFromMeta(meta)), attribute.String("ai.resolved_model", resp.Model), attribute.String("ai.outcome", "success"))
	writeJSON(w, http.StatusOK, resp)
}

func requestIDFromContext(ctx context.Context) string {
	v, _ := ctx.Value(requestIDKey).(string)
	return v
}

func providerFromMeta(meta gateway.ResultMeta) string {
	for i := len(meta.Attempts) - 1; i >= 0; i-- {
		if meta.Attempts[i].Status == "success" {
			return meta.Attempts[i].Provider
		}
	}
	if len(meta.Attempts) > 0 {
		return meta.Attempts[len(meta.Attempts)-1].Provider
	}
	return ""
}

type budgetHold struct {
	global         *budget.Reservation
	project        *budget.Reservation
	projectScope   string
	globalDBID     string
	projectDBID    string
	projectDBScope string
}

func (s *Server) reserveBudget(ctx context.Context) (*budgetHold, error) {
	if s.budgets == nil && s.reserveBudgetDB == nil {
		return nil, nil
	}
	amount := s.budgetReserve
	if amount <= 0 {
		amount = 1
	}
	hold := &budgetHold{}
	projectID, _ := ctx.Value(authProjectIDKey).(string)

	// Prefer durable DB budget when configured.
	if s.reserveBudgetDB != nil {
		rid := requestIDFromContext(ctx)
		if rid == "" {
			rid = fmt.Sprintf("%d", time.Now().UnixNano())
		}
		globalID := "bdr_" + rid + "_g"
		if err := s.reserveBudgetDB(ctx, globalID, "global", amount); err != nil {
			return nil, err
		}
		hold.globalDBID = globalID
		if strings.TrimSpace(projectID) != "" {
			scope := "project:" + projectID
			projectIDRes := "bdr_" + rid + "_p"
			if err := s.reserveBudgetDB(ctx, projectIDRes, scope, amount); err != nil {
				if s.releaseBudgetDB != nil {
					_ = s.releaseBudgetDB(ctx, globalID)
				}
				return nil, err
			}
			hold.projectDBID = projectIDRes
			hold.projectDBScope = scope
		}
		return hold, nil
	}

	// In-memory fallback.
	g, err := s.budgets.Reserve("global", amount)
	if err != nil {
		return nil, err
	}
	hold.global = g
	if strings.TrimSpace(projectID) != "" {
		scope := "project:" + projectID
		// auto-create limit-less scope? no: only reserve if scope configured
		if _, ok := s.budgets.State(scope); ok {
			p, err := s.budgets.Reserve(scope, amount)
			if err != nil {
				_ = s.budgets.Release(g)
				return nil, err
			}
			hold.project = p
			hold.projectScope = scope
		}
	}
	return hold, nil
}

func (s *Server) settleBudget(hold *budgetHold, rec UsageRecord) {
	if hold == nil {
		return
	}
	actual := rec.CostMinorUnits
	if !rec.CostKnown {
		// Unknown cost must not be treated as zero; settle conservatively at reserved amount.
		actual = s.budgetReserve
		if actual <= 0 {
			actual = 1
		}
	}
	if s.settleBudgetDB != nil {
		if hold.projectDBID != "" {
			_ = s.settleBudgetDB(context.Background(), hold.projectDBID, actual)
		}
		if hold.globalDBID != "" {
			_ = s.settleBudgetDB(context.Background(), hold.globalDBID, actual)
		}
		return
	}
	if s.budgets == nil {
		return
	}
	if hold.project != nil {
		_ = s.budgets.Settle(hold.project, actual)
	}
	if hold.global != nil {
		_ = s.budgets.Settle(hold.global, actual)
	}
}

func (s *Server) releaseBudget(hold *budgetHold) {
	if hold == nil {
		return
	}
	if s.releaseBudgetDB != nil {
		if hold.projectDBID != "" {
			_ = s.releaseBudgetDB(context.Background(), hold.projectDBID)
		}
		if hold.globalDBID != "" {
			_ = s.releaseBudgetDB(context.Background(), hold.globalDBID)
		}
		return
	}
	if s.budgets == nil {
		return
	}
	if hold.project != nil {
		_ = s.budgets.Release(hold.project)
	}
	if hold.global != nil {
		_ = s.budgets.Release(hold.global)
	}
}

func (s *Server) recordUsageBestEffort(ctx context.Context, requestID string, meta gateway.ResultMeta, usage *providers.Usage, outcome, model string) UsageRecord {
	providerName := ""
	if len(meta.Attempts) > 0 {
		providerName = meta.Attempts[len(meta.Attempts)-1].Provider
	}
	projectID, _ := ctx.Value(authProjectIDKey).(string)
	rec := UsageRecord{
		RequestID: requestID,
		ProjectID: projectID,
		Provider:  providerName,
		Model:     model,
		Outcome:   outcome,
		Currency:  "USD",
	}
	if usage != nil {
		rec.PromptTokens = usage.PromptTokens
		rec.CompletionTokens = usage.CompletionTokens
		rec.TotalTokens = usage.TotalTokens
		est := s.gateway.EstimateCost(providerName, model, rec.PromptTokens, rec.CompletionTokens)
		rec.CostMinorUnits = est.CostMinorUnits
		rec.CostKnown = est.Known
		if est.Currency != "" {
			rec.Currency = est.Currency
		}
	} else {
		// Usage missing: cost cannot be reliably estimated.
		rec.CostKnown = false
		rec.Currency = "USD"
	}
	if s.recordUsage != nil {
		// best effort, do not block response
		_ = s.recordUsage(ctx, rec)
	}
	return rec
}

func (s *Server) setRouteHeaders(w http.ResponseWriter, meta gateway.ResultMeta) {
	if meta.Route != "" {
		w.Header().Set("X-AI-Gateway-Route", meta.Route)
	}
	for i := len(meta.Attempts) - 1; i >= 0; i-- {
		a := meta.Attempts[i]
		if a.Status == "success" {
			w.Header().Set("X-AI-Gateway-Provider", a.Provider)
			w.Header().Set("X-AI-Gateway-Model", a.Model)
			break
		}
	}
	if len(meta.Attempts) > 0 {
		w.Header().Set("X-AI-Gateway-Attempts", fmt.Sprintf("%d", len(meta.Attempts)))
	}
}

func (s *Server) withAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Admin endpoints require admin token or valid admin session when configured.
		if strings.HasPrefix(r.URL.Path, "/v1/admin/") {
			if r.URL.Path == "/v1/admin/login" {
				next.ServeHTTP(w, r)
				return
			}
			if s.adminToken == "" {
				writeAPIError(w, http.StatusUnauthorized, "authentication_error", "admin token not configured")
				return
			}
			auth := r.Header.Get("Authorization")
			const prefix = "Bearer "
			tok := ""
			if strings.HasPrefix(auth, prefix) {
				tok = strings.TrimSpace(strings.TrimPrefix(auth, prefix))
			}
			if tok == "" || (tok != s.adminToken && (s.adminSessions == nil || !s.adminSessions.valid(tok))) {
				writeAPIError(w, http.StatusUnauthorized, "authentication_error", "invalid admin credentials")
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		if !s.authEnabled {
			next.ServeHTTP(w, r)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/v1/") {
			next.ServeHTTP(w, r)
			return
		}
		auth := r.Header.Get("Authorization")
		const prefix = "Bearer "
		if !strings.HasPrefix(auth, prefix) {
			writeAPIError(w, http.StatusUnauthorized, "authentication_error", "missing bearer token")
			return
		}
		token := strings.TrimSpace(strings.TrimPrefix(auth, prefix))
		if token == "" {
			writeAPIError(w, http.StatusUnauthorized, "authentication_error", "missing bearer token")
			return
		}
		// Allow admin token/session for read/admin-adjacent API endpoints (usage/traces)
		// when auth is enabled. This keeps dashboard usable without creating a separate API key.
		if s.adminToken != "" && token == s.adminToken {
			ctx := context.WithValue(r.Context(), authAdminKey, true)
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}
		if s.adminSessions != nil && s.adminSessions.valid(token) {
			ctx := context.WithValue(r.Context(), authAdminKey, true)
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}
		if _, ok := s.apiKeys[token]; ok {
			ctx := context.WithValue(r.Context(), authGlobalKey, true)
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}
		if s.lookupAPIKey != nil {
			sum := sha256.Sum256([]byte(token))
			hash := hex.EncodeToString(sum[:])
			res, err := s.lookupAPIKey(r.Context(), hash)
			if err == nil && res.Found {
				if res.Revoked {
					writeAPIError(w, http.StatusUnauthorized, "authentication_error", "api key revoked")
					return
				}
				if strings.TrimSpace(res.ExpiresAt) != "" {
					if exp, parseErr := parseSQLiteTime(res.ExpiresAt); parseErr == nil && !time.Now().UTC().Before(exp) {
						writeAPIError(w, http.StatusUnauthorized, "authentication_error", "api key expired")
						return
					}
				}
				ctx := context.WithValue(r.Context(), authProjectIDKey, res.ProjectID)
				ctx = context.WithValue(ctx, authKeyIDKey, res.KeyID)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}
		}
		writeAPIError(w, http.StatusUnauthorized, "authentication_error", "invalid api key")
	})
}

func parseSQLiteTime(v string) (time.Time, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return time.Time{}, fmt.Errorf("empty time")
	}
	// SQLite datetime('now') format.
	if t, err := time.ParseInLocation("2006-01-02 15:04:05", v, time.UTC); err == nil {
		return t, nil
	}
	// RFC3339 fallback.
	return time.Parse(time.RFC3339, v)
}

func (s *Server) recordTraceBestEffort(ctx context.Context, requestID string, requestedModel string, meta gateway.ResultMeta, outcome string, finalModel string) {
	if s.recordTrace == nil {
		return
	}
	providerName := ""
	for i := len(meta.Attempts) - 1; i >= 0; i-- {
		if meta.Attempts[i].Status == "success" {
			providerName = meta.Attempts[i].Provider
			break
		}
	}
	if providerName == "" && len(meta.Attempts) > 0 {
		providerName = meta.Attempts[len(meta.Attempts)-1].Provider
	}
	attemptsJSON := "[]"
	if b, err := json.Marshal(meta.Attempts); err == nil {
		attemptsJSON = string(b)
	}
	projectID, _ := ctx.Value(authProjectIDKey).(string)
	_ = s.recordTrace(ctx, TraceRecord{
		RequestID:      requestID,
		ProjectID:      projectID,
		Route:          meta.Route,
		RequestedModel: requestedModel,
		Provider:       providerName,
		Model:          finalModel,
		Outcome:        outcome,
		AttemptsJSON:   attemptsJSON,
	})
}

func (s *Server) handleGetTrace(w http.ResponseWriter, r *http.Request) {
	if s.getTrace == nil {
		writeAPIError(w, http.StatusNotFound, "not_found", "trace store not configured")
		return
	}
	if s.authEnabled {
		if global, _ := r.Context().Value(authGlobalKey).(bool); global {
			writeAPIError(w, http.StatusForbidden, "authorization_error", "project-scoped API key required")
			return
		}
	}
	id := r.PathValue("id")
	if strings.TrimSpace(id) == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_request_error", "trace id is required")
		return
	}
	t, err := s.getTrace(r.Context(), id)
	if err != nil {
		writeAPIError(w, http.StatusNotFound, "not_found", "trace not found")
		return
	}
	if projectID, _ := r.Context().Value(authProjectIDKey).(string); projectID != "" && t.ProjectID != "" && t.ProjectID != projectID {
		writeAPIError(w, http.StatusNotFound, "not_found", "trace not found")
		return
	}
	var attempts any
	_ = json.Unmarshal([]byte(t.AttemptsJSON), &attempts)
	writeJSON(w, http.StatusOK, map[string]any{
		"request_id":      t.RequestID,
		"project_id":      t.ProjectID,
		"route":           t.Route,
		"requested_model": t.RequestedModel,
		"provider":        t.Provider,
		"model":           t.Model,
		"outcome":         t.Outcome,
		"attempts":        attempts,
	})
}

func (s *Server) handleUsageSummary(w http.ResponseWriter, r *http.Request) {
	if s.getUsageSummary == nil {
		writeAPIError(w, http.StatusNotFound, "not_found", "usage store not configured")
		return
	}
	if s.authEnabled {
		if global, _ := r.Context().Value(authGlobalKey).(bool); global {
			writeAPIError(w, http.StatusForbidden, "authorization_error", "project-scoped API key required")
			return
		}
	}
	projectID := ""
	if authProjectID, _ := r.Context().Value(authProjectIDKey).(string); authProjectID != "" {
		projectID = authProjectID
	}
	summary, err := s.getUsageSummary(r.Context(), projectID)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "server_error", "failed to read usage summary")
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

func (s *Server) handleUsageExport(w http.ResponseWriter, r *http.Request) {
	if s.listUsageRecords == nil {
		writeAPIError(w, http.StatusNotFound, "not_found", "usage store not configured")
		return
	}
	if s.authEnabled {
		if global, _ := r.Context().Value(authGlobalKey).(bool); global {
			writeAPIError(w, http.StatusForbidden, "authorization_error", "project-scoped API key required")
			return
		}
	}
	projectID := strings.TrimSpace(r.URL.Query().Get("project_id"))
	if authProjectID, _ := r.Context().Value(authProjectIDKey).(string); authProjectID != "" {
		projectID = authProjectID
	}
	limit := 100
	if v := strings.TrimSpace(r.URL.Query().Get("limit")); v != "" {
		fmt.Sscanf(v, "%d", &limit)
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	rows, err := s.listUsageRecords(r.Context(), projectID, limit)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "server_error", "failed to read usage records")
		return
	}
	format := strings.TrimSpace(r.URL.Query().Get("format"))
	if format == "csv" {
		w.Header().Set("Content-Type", "text/csv")
		w.Header().Set("Content-Disposition", "attachment; filename=usage-export.csv")
		_, _ = fmt.Fprintln(w, "request_id,project_id,provider,model,prompt_tokens,completion_tokens,total_tokens,estimated_cost_minor_units,cost_known,currency,outcome,simulated,created_at")
		for _, row := range rows {
			_, _ = fmt.Fprintf(w, "%s,%s,%s,%s,%d,%d,%d,%d,%t,%s,%s,%t,%s\n",
				csvEscape(row.RequestID), csvEscape(row.ProjectID), csvEscape(row.Provider), csvEscape(row.Model), row.PromptTokens, row.CompletionTokens, row.TotalTokens, row.CostMinorUnits, row.CostKnown, csvEscape(row.Currency), csvEscape(row.Outcome), row.Simulated, csvEscape(row.CreatedAt))
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": rows})
}

func csvEscape(v string) string {
	if v == "" {
		return ""
	}
	if strings.ContainsAny(v, ",\"\n\r") {
		return "\"" + strings.ReplaceAll(v, "\"", "\"\"") + "\""
	}
	return v
}

func (s *Server) audit(ctx context.Context, action, targetType, targetID, projectID string, meta map[string]any) {
	if s.recordAuditLog == nil {
		return
	}
	b, _ := json.Marshal(meta)
	_ = s.recordAuditLog(ctx, AuditEvent{
		ActorType:    "admin_token",
		Action:       action,
		TargetType:   targetType,
		TargetID:     targetID,
		ProjectID:    projectID,
		MetadataJSON: string(b),
	})
}

func (s *Server) handleAdminLogin(w http.ResponseWriter, r *http.Request) {
	if s.adminToken == "" {
		writeAPIError(w, http.StatusUnauthorized, "authentication_error", "admin token not configured")
		return
	}
	var req struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request_error", "invalid JSON body")
		return
	}
	if strings.TrimSpace(req.Token) == "" || req.Token != s.adminToken {
		writeAPIError(w, http.StatusUnauthorized, "authentication_error", "invalid admin token")
		return
	}
	tok, exp, err := s.adminSessions.create()
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "server_error", "failed to create session")
		return
	}
	s.audit(r.Context(), "admin.login", "admin_session", "session", "", map[string]any{"expires_at": exp.UTC().Format(time.RFC3339)})
	writeJSON(w, http.StatusOK, map[string]any{"session_token": tok, "expires_at": exp.UTC().Format(time.RFC3339), "token_type": "Bearer"})
}

func (s *Server) handleAdminLogout(w http.ResponseWriter, r *http.Request) {
	auth := r.Header.Get("Authorization")
	const prefix = "Bearer "
	tok := ""
	if strings.HasPrefix(auth, prefix) {
		tok = strings.TrimSpace(strings.TrimPrefix(auth, prefix))
	}
	if tok != "" && s.adminSessions != nil && tok != s.adminToken {
		s.adminSessions.revoke(tok)
	}
	s.audit(r.Context(), "admin.logout", "admin_session", "session", "", map[string]any{})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAdminListProjects(w http.ResponseWriter, r *http.Request) {
	if s.listProjects == nil {
		writeAPIError(w, http.StatusNotImplemented, "not_implemented", "project store not configured")
		return
	}
	items, err := s.listProjects(r.Context())
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "server_error", "failed to list projects")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": items})
}

func (s *Server) handleAdminCreateProject(w http.ResponseWriter, r *http.Request) {
	if s.createProject == nil {
		writeAPIError(w, http.StatusNotImplemented, "not_implemented", "project store not configured")
		return
	}
	var req struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request_error", "invalid JSON body")
		return
	}
	req.ID = strings.TrimSpace(req.ID)
	req.Name = strings.TrimSpace(req.Name)
	if req.ID == "" || req.Name == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_request_error", "id and name are required")
		return
	}
	if err := s.createProject(r.Context(), req.ID, req.Name); err != nil {
		writeAPIError(w, http.StatusInternalServerError, "server_error", "failed to create project")
		return
	}
	s.audit(r.Context(), "project.create", "project", req.ID, req.ID, map[string]any{"name": req.Name})
	writeJSON(w, http.StatusCreated, map[string]any{"id": req.ID, "name": req.Name})
}

func (s *Server) handleAdminListKeys(w http.ResponseWriter, r *http.Request) {
	if s.listAPIKeysAdmin == nil {
		writeAPIError(w, http.StatusNotImplemented, "not_implemented", "key store not configured")
		return
	}
	items, err := s.listAPIKeysAdmin(r.Context())
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "server_error", "failed to list keys")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": items})
}

func (s *Server) handleAdminCreateKey(w http.ResponseWriter, r *http.Request) {
	if s.createAPIKey == nil || s.createProject == nil {
		writeAPIError(w, http.StatusNotImplemented, "not_implemented", "key store not configured")
		return
	}
	var req struct {
		ProjectID string `json:"project_id"`
		Name      string `json:"name"`
		TTLHours  int    `json:"ttl_hours"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request_error", "invalid JSON body")
		return
	}
	req.ProjectID = strings.TrimSpace(req.ProjectID)
	req.Name = strings.TrimSpace(req.Name)
	if req.ProjectID == "" || req.Name == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_request_error", "project_id and name are required")
		return
	}
	if err := s.createProject(r.Context(), req.ProjectID, req.ProjectID); err != nil {
		writeAPIError(w, http.StatusInternalServerError, "server_error", "failed to ensure project")
		return
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		writeAPIError(w, http.StatusInternalServerError, "server_error", "failed to generate key")
		return
	}
	secret := "aigw_" + hex.EncodeToString(raw)
	sum := sha256.Sum256([]byte(secret))
	hash := hex.EncodeToString(sum[:])
	id := "key_" + hex.EncodeToString(raw[:8])
	prefix := secret[:12]
	expiresAt := ""
	if req.TTLHours > 0 {
		expiresAt = time.Now().UTC().Add(time.Duration(req.TTLHours) * time.Hour).Format("2006-01-02 15:04:05")
	}
	if err := s.createAPIKey(r.Context(), APIKeyCreate{ID: id, ProjectID: req.ProjectID, Name: req.Name, Prefix: prefix, KeyHash: hash, ExpiresAt: expiresAt}); err != nil {
		writeAPIError(w, http.StatusInternalServerError, "server_error", "failed to create key")
		return
	}
	s.audit(r.Context(), "api_key.create", "api_key", id, req.ProjectID, map[string]any{"name": req.Name, "prefix": prefix, "expires_at": expiresAt})
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "project_id": req.ProjectID, "name": req.Name, "prefix": prefix, "expires_at": expiresAt, "key": secret})
}

func (s *Server) handleAdminRotateKey(w http.ResponseWriter, r *http.Request) {
	if s.rotateAPIKey == nil {
		writeAPIError(w, http.StatusNotImplemented, "not_implemented", "key rotation not configured")
		return
	}
	oldID := strings.TrimSpace(r.PathValue("id"))
	if oldID == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_request_error", "id is required")
		return
	}
	var req struct {
		TTLHours int `json:"ttl_hours"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req) // optional body
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		writeAPIError(w, http.StatusInternalServerError, "server_error", "failed to generate key")
		return
	}
	secret := "aigw_" + hex.EncodeToString(raw)
	sum := sha256.Sum256([]byte(secret))
	hash := hex.EncodeToString(sum[:])
	newID := "key_" + hex.EncodeToString(raw[:8])
	prefix := secret[:12]
	expiresAt := ""
	if req.TTLHours > 0 {
		expiresAt = time.Now().UTC().Add(time.Duration(req.TTLHours) * time.Hour).Format("2006-01-02 15:04:05")
	}
	info, err := s.rotateAPIKey(r.Context(), oldID, APIKeyCreate{ID: newID, Prefix: prefix, KeyHash: hash, ExpiresAt: expiresAt})
	if err != nil {
		status := http.StatusNotFound
		if strings.Contains(err.Error(), "revoked") {
			status = http.StatusConflict
		}
		writeAPIError(w, status, "not_found", "api key not found or already revoked")
		return
	}
	s.audit(r.Context(), "api_key.rotate", "api_key", newID, info.ProjectID, map[string]any{"rotated_from": oldID, "prefix": prefix, "expires_at": expiresAt})
	writeJSON(w, http.StatusCreated, map[string]any{"id": newID, "project_id": info.ProjectID, "name": info.Name, "prefix": prefix, "expires_at": expiresAt, "key": secret, "rotated_from": oldID})
}

func (s *Server) handleAdminRevokeKey(w http.ResponseWriter, r *http.Request) {
	if s.revokeAPIKey == nil {
		writeAPIError(w, http.StatusNotImplemented, "not_implemented", "key store not configured")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_request_error", "id is required")
		return
	}
	if err := s.revokeAPIKey(r.Context(), id); err != nil {
		writeAPIError(w, http.StatusNotFound, "not_found", "api key not found or already revoked")
		return
	}
	s.audit(r.Context(), "api_key.revoke", "api_key", id, "", map[string]any{})
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "revoked": true})
}

func (s *Server) handleAdminListAuditLogs(w http.ResponseWriter, r *http.Request) {
	if s.listAuditLogs == nil {
		writeAPIError(w, http.StatusNotImplemented, "not_implemented", "audit log listing not configured")
		return
	}
	limit := 100
	if v := strings.TrimSpace(r.URL.Query().Get("limit")); v != "" {
		fmt.Sscanf(v, "%d", &limit)
	}
	items, err := s.listAuditLogs(r.Context(), limit)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "server_error", "failed to list audit logs")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": items})
}

func (s *Server) handleAdminListCredentials(w http.ResponseWriter, r *http.Request) {
	if s.credentials == nil {
		writeAPIError(w, http.StatusNotImplemented, "not_implemented", "credential store not configured")
		return
	}
	projectID := strings.TrimSpace(r.URL.Query().Get("project_id"))
	items, err := s.credentials.List(r.Context(), projectID)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "server_error", "failed to list credentials")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": items})
}

func (s *Server) handleAdminCreateCredential(w http.ResponseWriter, r *http.Request) {
	if s.credentials == nil {
		writeAPIError(w, http.StatusNotImplemented, "not_implemented", "credential store not configured")
		return
	}
	var req struct {
		ProjectID string `json:"project_id"`
		Provider  string `json:"provider"`
		Name      string `json:"name"`
		Secret    string `json:"secret"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request_error", "invalid JSON body")
		return
	}
	info, err := s.credentials.Create(r.Context(), req.ProjectID, req.Provider, req.Name, req.Secret)
	if err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "required") || strings.Contains(err.Error(), "not configured") {
			status = http.StatusBadRequest
		}
		writeAPIError(w, status, "invalid_request_error", err.Error())
		return
	}
	s.audit(r.Context(), "credential.create", "provider_credential", info.ID, info.ProjectID, map[string]any{"provider": info.Provider, "name": info.Name, "key_version": info.KeyVersion})
	writeJSON(w, http.StatusCreated, info)
}

func (s *Server) handleAdminRotateCredential(w http.ResponseWriter, r *http.Request) {
	if s.credentials == nil {
		writeAPIError(w, http.StatusNotImplemented, "not_implemented", "credential store not configured")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_request_error", "id is required")
		return
	}
	var req struct {
		Secret string `json:"secret"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request_error", "invalid JSON body")
		return
	}
	info, err := s.credentials.Rotate(r.Context(), id, req.Secret)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request_error", err.Error())
		return
	}
	s.audit(r.Context(), "credential.rotate", "provider_credential", info.ID, info.ProjectID, map[string]any{"provider": info.Provider, "key_version": info.KeyVersion})
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) handleAdminRevokeCredential(w http.ResponseWriter, r *http.Request) {
	if s.credentials == nil {
		writeAPIError(w, http.StatusNotImplemented, "not_implemented", "credential store not configured")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_request_error", "id is required")
		return
	}
	if err := s.credentials.Revoke(r.Context(), id); err != nil {
		writeAPIError(w, http.StatusNotFound, "not_found", "credential not found or already revoked")
		return
	}
	s.audit(r.Context(), "credential.revoke", "provider_credential", id, "", map[string]any{})
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "revoked": true})
}
