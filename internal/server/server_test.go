package server

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ai-gateway/ai-gateway/internal/config"
	"github.com/ai-gateway/ai-gateway/internal/gateway"
	"github.com/ai-gateway/ai-gateway/internal/limiter"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	cfg := config.Default()
	gw, err := gateway.New(cfg)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	log := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	return New(gw, log, Options{Addr: "127.0.0.1:0", ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second})
}

func TestHealth(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestChatCompletionNonStream(t *testing.T) {
	srv := newTestServer(t)
	body := `{"model":"default","messages":[{"role":"user","content":"Hello!"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp["object"] != "chat.completion" {
		t.Fatalf("object=%v", resp["object"])
	}
	choices, ok := resp["choices"].([]any)
	if !ok || len(choices) == 0 {
		t.Fatalf("choices missing: %v", resp["choices"])
	}
}

func TestChatCompletionStream(t *testing.T) {
	srv := newTestServer(t)
	body := `{"model":"default","stream":true,"messages":[{"role":"user","content":"Hello!"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("content-type=%q", ct)
	}
	scanner := bufio.NewScanner(bytes.NewReader(w.Body.Bytes()))
	var dataLines []string
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data: ") {
			dataLines = append(dataLines, strings.TrimPrefix(line, "data: "))
		}
	}
	if len(dataLines) < 2 {
		t.Fatalf("expected SSE data lines, got %v", dataLines)
	}
	if dataLines[len(dataLines)-1] != "[DONE]" {
		t.Fatalf("last SSE line=%q", dataLines[len(dataLines)-1])
	}
}

func TestChatCompletionValidationError(t *testing.T) {
	srv := newTestServer(t)
	body := `{"model":"default","messages":[]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if _, ok := resp["error"]; !ok {
		t.Fatalf("expected error object: %v", resp)
	}
}

func TestChatCompletionUnknownModel(t *testing.T) {
	srv := newTestServer(t)
	body := `{"model":"nope","messages":[{"role":"user","content":"Hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestChatCompletionCancellation(t *testing.T) {
	srv := newTestServer(t)
	body := `{"model":"default","stream":true,"messages":[{"role":"user","content":"Hello!"}]}`
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel before request executes
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body)).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	// canceled context should not panic; response may be partial/empty depending on timing.
	// The key assertion is no panic and handler returns.
	_ = w.Code
}

func TestChatCompletionOpenAICompatibleUpstream(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Fatalf("path=%s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer upstream-key" {
			t.Fatalf("auth=%q", got)
		}
		var req map[string]any
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if req["model"] != "gpt-test" {
			t.Fatalf("model=%v", req["model"])
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":      "chatcmpl_upstream_1",
			"object":  "chat.completion",
			"created": 1,
			"model":   "gpt-test",
			"choices": []map[string]any{{
				"index":         0,
				"message":       map[string]any{"role": "assistant", "content": "hello from upstream"},
				"finish_reason": "stop",
			}},
			"usage": map[string]any{"prompt_tokens": 2, "completion_tokens": 3, "total_tokens": 5},
		})
	}))
	defer upstream.Close()

	cfg := config.Default()
	cfg.Providers["openai"] = config.ProviderConfig{Type: "openai", BaseURL: upstream.URL, APIKey: "upstream-key"}
	cfg.Routes["default"] = config.RouteConfig{Strategy: "priority", Targets: []config.RouteTarget{{Provider: "openai", Model: "gpt-test"}}}
	gw, err := gateway.New(cfg)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	log := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	srv := New(gw, log, Options{Addr: "127.0.0.1:0", ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second})

	body := `{"model":"default","messages":[{"role":"user","content":"Hello!"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	choices := resp["choices"].([]any)
	msg := choices[0].(map[string]any)["message"].(map[string]any)
	if msg["content"] != "hello from upstream" {
		t.Fatalf("content=%v", msg["content"])
	}
}

func TestChatCompletionOpenAICompatibleUpstreamStream(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		chunks := []string{
			`{"id":"c1","object":"chat.completion.chunk","model":"gpt-test","choices":[{"index":0,"delta":{"role":"assistant"},"finish_reason":""}]}`,
			`{"id":"c1","object":"chat.completion.chunk","model":"gpt-test","choices":[{"index":0,"delta":{"content":"hi"},"finish_reason":""}]}`,
			`{"id":"c1","object":"chat.completion.chunk","model":"gpt-test","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		}
		for _, c := range chunks {
			_, _ = w.Write([]byte("data: " + c + "\n\n"))
			flusher.Flush()
		}
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
		flusher.Flush()
	}))
	defer upstream.Close()

	cfg := config.Default()
	cfg.Providers["up"] = config.ProviderConfig{Type: "compatible", BaseURL: upstream.URL, APIKey: "upstream-key"}
	cfg.Routes["default"] = config.RouteConfig{Strategy: "priority", Targets: []config.RouteTarget{{Provider: "up", Model: "gpt-test"}}}
	gw, err := gateway.New(cfg)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	log := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	srv := New(gw, log, Options{Addr: "127.0.0.1:0", ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second})

	body := `{"model":"default","stream":true,"messages":[{"role":"user","content":"Hello!"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "data: [DONE]") {
		t.Fatalf("missing DONE: %s", w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "\"content\":\"hi\"") {
		t.Fatalf("missing content: %s", w.Body.String())
	}
}

func TestEmbeddings(t *testing.T) {
	srv := newTestServer(t)
	body := `{"model":"default","input":"hello world"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/embeddings", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp["object"] != "list" {
		t.Fatalf("object=%v", resp["object"])
	}
	data := resp["data"].([]any)
	if len(data) != 1 {
		t.Fatalf("data len=%d", len(data))
	}
}

func TestFallbackToSecondProvider(t *testing.T) {
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": "rate limited"}})
	}))
	defer first.Close()

	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "chatcmpl_2", "object": "chat.completion", "created": 1, "model": "gpt-ok",
			"choices": []map[string]any{{"index": 0, "message": map[string]any{"role": "assistant", "content": "from second"}, "finish_reason": "stop"}},
			"usage":   map[string]any{"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2},
		})
	}))
	defer second.Close()

	cfg := config.Default()
	cfg.Providers["p1"] = config.ProviderConfig{Type: "compatible", BaseURL: first.URL}
	cfg.Providers["p2"] = config.ProviderConfig{Type: "compatible", BaseURL: second.URL}
	cfg.Routes["default"] = config.RouteConfig{Strategy: "priority", Targets: []config.RouteTarget{{Provider: "p1", Model: "gpt-bad"}, {Provider: "p2", Model: "gpt-ok"}}}
	gw, err := gateway.New(cfg)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	srv := New(gw, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), Options{Addr: "127.0.0.1:0", ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second})

	body := `{"model":"default","messages":[{"role":"user","content":"Hello!"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	choices := resp["choices"].([]any)
	msg := choices[0].(map[string]any)["message"].(map[string]any)
	if msg["content"] != "from second" {
		t.Fatalf("content=%v", msg["content"])
	}
}

func TestFallbackUsingMockScenarios(t *testing.T) {
	cfg := config.Default()
	cfg.Providers["primary"] = config.ProviderConfig{Type: "mock", Model: "m1", Scenario: "rate_limited"}
	cfg.Providers["secondary"] = config.ProviderConfig{Type: "mock", Model: "m2", Scenario: "success"}
	cfg.Routes["default"] = config.RouteConfig{Strategy: "priority", Targets: []config.RouteTarget{{Provider: "primary", Model: "m1"}, {Provider: "secondary", Model: "m2"}}}
	gw, err := gateway.New(cfg)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	srv := New(gw, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), Options{Addr: "127.0.0.1:0", ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second})
	body := `{"model":"default","messages":[{"role":"user","content":"Hello!"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp["model"] != "m2" {
		t.Fatalf("expected fallback model m2, got %v", resp["model"])
	}
}

func TestRateLimit(t *testing.T) {
	cfg := config.Default()
	gw, err := gateway.New(cfg)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	srv := New(gw, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), Options{Addr: "127.0.0.1:0", ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, RateLimitRPM: 1})

	body := `{"model":"default","messages":[{"role":"user","content":"Hello!"}]}`
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		srv.Handler().ServeHTTP(w, req)
		if i == 0 && w.Code != http.StatusOK {
			t.Fatalf("first status=%d body=%s", w.Code, w.Body.String())
		}
		if i == 1 && w.Code != http.StatusTooManyRequests {
			t.Fatalf("second status=%d body=%s", w.Code, w.Body.String())
		}
	}
}

func TestExplainabilityHeaders(t *testing.T) {
	srv := newTestServer(t)
	body := `{"model":"default","messages":[{"role":"user","content":"Hello!"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if got := w.Header().Get("X-AI-Gateway-Route"); got != "default" {
		t.Fatalf("route header=%q", got)
	}
	if got := w.Header().Get("X-AI-Gateway-Provider"); got == "" {
		t.Fatalf("provider header missing")
	}
}

func TestAuthRequired(t *testing.T) {
	cfg := config.Default()
	gw, err := gateway.New(cfg)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	srv := New(gw, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), Options{Addr: "127.0.0.1:0", ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, AuthEnabled: true, APIKeys: []string{"secret-key"}})

	body := `{"model":"default","messages":[{"role":"user","content":"Hello!"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}

	req2 := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("Authorization", "Bearer secret-key")
	w2 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w2, req2)
	if w2.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w2.Code, w2.Body.String())
	}
}

func TestTraceEndpoint(t *testing.T) {
	cfg := config.Default()
	gw, err := gateway.New(cfg)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	traces := map[string]TraceRecord{}
	srv := New(gw, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), Options{
		Addr: "127.0.0.1:0", ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second,
		RecordTrace: func(_ context.Context, tr TraceRecord) error { traces[tr.RequestID] = tr; return nil },
		GetTrace: func(_ context.Context, id string) (TraceRecord, error) {
			tr, ok := traces[id]
			if !ok {
				return TraceRecord{}, context.DeadlineExceeded
			}
			return tr, nil
		},
	})
	// make request
	body := `{"model":"default","messages":[{"role":"user","content":"Hello!"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	rid := w.Header().Get("X-Request-ID")
	if rid == "" {
		t.Fatalf("missing request id")
	}
	// fetch trace
	req2 := httptest.NewRequest(http.MethodGet, "/v1/traces/"+rid, nil)
	w2 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w2, req2)
	if w2.Code != http.StatusOK {
		t.Fatalf("trace status=%d body=%s", w2.Code, w2.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w2.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp["outcome"] != "success" {
		t.Fatalf("outcome=%v", resp["outcome"])
	}
}

func TestMetrics(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "ai_gateway_requests_total") {
		t.Fatalf("missing metric: %s", w.Body.String())
	}
}

func TestAuthWithLookup(t *testing.T) {
	cfg := config.Default()
	gw, err := gateway.New(cfg)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	srv := New(gw, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), Options{
		Addr: "127.0.0.1:0", ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second,
		AuthEnabled: true,
		LookupAPIKey: func(_ context.Context, hash string) (AuthLookupResult, error) {
			// hash for "db-key"
			sum := sha256.Sum256([]byte("db-key"))
			if hash == hex.EncodeToString(sum[:]) {
				return AuthLookupResult{Found: true, KeyID: "k1", ProjectID: "p1", Revoked: false}, nil
			}
			sum2 := sha256.Sum256([]byte("revoked-key"))
			if hash == hex.EncodeToString(sum2[:]) {
				return AuthLookupResult{Found: true, KeyID: "k2", ProjectID: "p1", Revoked: true}, nil
			}
			return AuthLookupResult{Found: false}, nil
		},
	})

	body := `{"model":"default","messages":[{"role":"user","content":"Hello!"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer db-key")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}

	req2 := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("Authorization", "Bearer revoked-key")
	w2 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w2, req2)
	if w2.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d body=%s", w2.Code, w2.Body.String())
	}
}

func TestUsageExport(t *testing.T) {
	cfg := config.Default()
	gw, err := gateway.New(cfg)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	srv := New(gw, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), Options{
		Addr: "127.0.0.1:0", ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second,
		ListUsageRecords: func(_ context.Context, projectID string, limit int) ([]UsageRecordRow, error) {
			return []UsageRecordRow{{RequestID: "r1", ProjectID: projectID, Provider: "mock", Model: "m", TotalTokens: 3, Outcome: "success"}}, nil
		},
	})
	req := httptest.NewRequest(http.MethodGet, "/v1/usage/export?project_id=p1&format=csv", nil)
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "request_id,project_id") {
		t.Fatalf("missing csv header: %s", w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "r1,p1") {
		t.Fatalf("missing row: %s", w.Body.String())
	}
}

func TestUsageRecordingIncludesCostEstimate(t *testing.T) {
	cfg := config.Default()
	// Default route uses mock provider/model "mock"/"mock-model"
	cfg.Pricing = []config.PricingConfig{{
		Provider:         "mock",
		Model:            "mock-model",
		InputPer1KMinor:  10,
		OutputPer1KMinor: 20,
		Currency:         "USD",
	}}
	gw, err := gateway.New(cfg)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	var got UsageRecord
	srv := New(gw, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), Options{
		Addr: "127.0.0.1:0", ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second,
		RecordUsage: func(_ context.Context, r UsageRecord) error { got = r; return nil },
	})
	body := `{"model":"default","messages":[{"role":"user","content":"Hello!"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if !got.CostKnown {
		t.Fatalf("expected known cost, got %+v", got)
	}
	if got.Currency != "USD" {
		t.Fatalf("currency=%q", got.Currency)
	}
	// mock usage: prompt 2, completion 5 (see mock provider)
	// ceil(2*10/1000) + ceil(5*20/1000) = 1 + 1 = 2
	if got.CostMinorUnits != 2 {
		t.Fatalf("cost_minor_units=%d record=%+v", got.CostMinorUnits, got)
	}
	if got.Provider != "mock" || got.Model != "mock-model" {
		t.Fatalf("provider/model=%s/%s", got.Provider, got.Model)
	}
}

func TestUsageRecordingUnknownPriceIsExplicit(t *testing.T) {
	cfg := config.Default() // no pricing configured
	gw, err := gateway.New(cfg)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	var got UsageRecord
	srv := New(gw, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), Options{
		Addr: "127.0.0.1:0", ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second,
		RecordUsage: func(_ context.Context, r UsageRecord) error { got = r; return nil },
	})
	body := `{"model":"default","messages":[{"role":"user","content":"Hello!"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if got.CostKnown {
		t.Fatalf("expected unknown cost when pricing missing, got %+v", got)
	}
	if got.CostMinorUnits != 0 {
		t.Fatalf("unknown cost must not be recorded as nonzero: %+v", got)
	}
}

func TestBudgetEnforcementBlocksWhenExceeded(t *testing.T) {
	cfg := config.Default()
	gw, err := gateway.New(cfg)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	srv := New(gw, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), Options{
		Addr: "127.0.0.1:0", ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second,
		BudgetEnabled:               true,
		BudgetGlobalLimitMinorUnits: 3,
		BudgetReserveMinorUnits:     2,
	})
	body := `{"model":"default","messages":[{"role":"user","content":"Hello!"}]}`
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		srv.Handler().ServeHTTP(w, req)
		if i == 0 && w.Code != http.StatusOK {
			t.Fatalf("first request status=%d body=%s", w.Code, w.Body.String())
		}
		if i == 1 && w.Code != http.StatusPaymentRequired {
			t.Fatalf("second request expected 402, got status=%d body=%s", w.Code, w.Body.String())
		}
	}
}

func TestAuthRejectsExpiredKey(t *testing.T) {
	cfg := config.Default()
	gw, err := gateway.New(cfg)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	srv := New(gw, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), Options{
		Addr: "127.0.0.1:0", ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second,
		AuthEnabled: true,
		LookupAPIKey: func(_ context.Context, hash string) (AuthLookupResult, error) {
			sum := sha256.Sum256([]byte("expired-key"))
			if hash == hex.EncodeToString(sum[:]) {
				return AuthLookupResult{Found: true, KeyID: "k-exp", ProjectID: "p1", ExpiresAt: "2000-01-01 00:00:00"}, nil
			}
			return AuthLookupResult{Found: false}, nil
		},
	})
	body := `{"model":"default","messages":[{"role":"user","content":"Hello!"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer expired-key")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "expired") {
		t.Fatalf("body=%s", w.Body.String())
	}
}

func TestAdminProjectAndKeyCRUD(t *testing.T) {
	cfg := config.Default()
	gw, err := gateway.New(cfg)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	projects := map[string]ProjectInfo{}
	keys := map[string]APIKeyInfo{}
	srv := New(gw, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), Options{
		Addr: "127.0.0.1:0", ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second,
		AdminToken: "admin-secret",
		CreateProject: func(_ context.Context, id, name string) error {
			projects[id] = ProjectInfo{ID: id, Name: name}
			return nil
		},
		ListProjects: func(_ context.Context) ([]ProjectInfo, error) {
			out := []ProjectInfo{}
			for _, p := range projects {
				out = append(out, p)
			}
			return out, nil
		},
		CreateAPIKey: func(_ context.Context, k APIKeyCreate) error {
			keys[k.ID] = APIKeyInfo{ID: k.ID, ProjectID: k.ProjectID, Name: k.Name, Prefix: k.Prefix, ExpiresAt: k.ExpiresAt}
			return nil
		},
		ListAPIKeysAdmin: func(_ context.Context) ([]APIKeyInfo, error) {
			out := []APIKeyInfo{}
			for _, k := range keys {
				out = append(out, k)
			}
			return out, nil
		},
		RevokeAPIKey: func(_ context.Context, id string) error {
			k, ok := keys[id]
			if !ok {
				return context.DeadlineExceeded
			}
			k.RevokedAt = "now"
			keys[id] = k
			return nil
		},
	})

	// no admin token
	req := httptest.NewRequest(http.MethodPost, "/v1/admin/projects", strings.NewReader(`{"id":"p1","name":"P1"}`))
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}

	// create project
	req = httptest.NewRequest(http.MethodPost, "/v1/admin/projects", strings.NewReader(`{"id":"p1","name":"P1"}`))
	req.Header.Set("Authorization", "Bearer admin-secret")
	w = httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}

	// create key
	req = httptest.NewRequest(http.MethodPost, "/v1/admin/keys", strings.NewReader(`{"project_id":"p1","name":"k1","ttl_hours":1}`))
	req.Header.Set("Authorization", "Bearer admin-secret")
	w = httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var created map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if created["key"] == "" || created["id"] == "" {
		t.Fatalf("missing key/id: %v", created)
	}
	if created["expires_at"] == "" {
		t.Fatalf("expected expires_at: %v", created)
	}

	secret := created["key"].(string)
	// list keys
	req = httptest.NewRequest(http.MethodGet, "/v1/admin/keys", nil)
	req.Header.Set("Authorization", "Bearer admin-secret")
	w = httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"prefix"`) {
		t.Fatalf("body=%s", w.Body.String())
	}
	if strings.Contains(w.Body.String(), secret) {
		t.Fatalf("secret leaked in list: %s", w.Body.String())
	}
}

func TestModelAllowlistBlocksDisallowedModel(t *testing.T) {
	cfg := config.Default()
	cfg.Access.AllowedModels = []string{"default"}
	gw, err := gateway.New(cfg)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	log := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	srv := New(gw, log, Options{Addr: "127.0.0.1:0", ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, ModelAllowed: cfg.ModelAllowedForProject})
	body := `{"model":"other","messages":[{"role":"user","content":"Hello!"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "model is not allowed") {
		t.Fatalf("body=%s", w.Body.String())
	}
}

func TestAdminRotateKey(t *testing.T) {
	cfg := config.Default()
	gw, err := gateway.New(cfg)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	var rotatedOld string
	var created APIKeyCreate
	srv := New(gw, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), Options{
		Addr: "127.0.0.1:0", ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second,
		AdminToken: "admin-secret",
		RotateAPIKey: func(_ context.Context, oldID string, c APIKeyCreate) (APIKeyInfo, error) {
			rotatedOld = oldID
			created = c
			if oldID != "k_old" {
				return APIKeyInfo{}, context.DeadlineExceeded
			}
			return APIKeyInfo{ID: c.ID, ProjectID: "p1", Name: "main", Prefix: c.Prefix, ExpiresAt: c.ExpiresAt}, nil
		},
		RecordAuditLog: func(context.Context, AuditEvent) error { return nil },
	})

	body := `{"ttl_hours":24}`
	req := httptest.NewRequest(http.MethodPost, "/v1/admin/keys/k_old/rotate", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer admin-secret")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if rotatedOld != "k_old" {
		t.Fatalf("rotatedOld=%q", rotatedOld)
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp["rotated_from"] != "k_old" || resp["project_id"] != "p1" || resp["name"] != "main" {
		t.Fatalf("resp=%v", resp)
	}
	secret, _ := resp["key"].(string)
	if !strings.HasPrefix(secret, "aigw_") {
		t.Fatalf("expected secret key, got %v", resp["key"])
	}
	if created.KeyHash == "" || created.Prefix == "" {
		t.Fatalf("create callback not populated: %+v", created)
	}
	if resp["expires_at"] == "" {
		t.Fatalf("expected expires_at: %v", resp)
	}
}

func TestAdminLoginSession(t *testing.T) {
	cfg := config.Default()
	gw, err := gateway.New(cfg)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	srv := New(gw, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), Options{
		Addr: "127.0.0.1:0", ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second,
		AdminToken: "admin-secret",
		ListProjects: func(context.Context) ([]ProjectInfo, error) {
			return []ProjectInfo{{ID: "p1", Name: "P1"}}, nil
		},
	})

	// bad login
	bad := httptest.NewRequest(http.MethodPost, "/v1/admin/login", strings.NewReader(`{"token":"wrong"}`))
	bw := httptest.NewRecorder()
	srv.Handler().ServeHTTP(bw, bad)
	if bw.Code != http.StatusUnauthorized {
		t.Fatalf("bad login status=%d body=%s", bw.Code, bw.Body.String())
	}

	// good login
	login := httptest.NewRequest(http.MethodPost, "/v1/admin/login", strings.NewReader(`{"token":"admin-secret"}`))
	lw := httptest.NewRecorder()
	srv.Handler().ServeHTTP(lw, login)
	if lw.Code != http.StatusOK {
		t.Fatalf("login status=%d body=%s", lw.Code, lw.Body.String())
	}
	var loginResp map[string]any
	if err := json.Unmarshal(lw.Body.Bytes(), &loginResp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	tok, _ := loginResp["session_token"].(string)
	if !strings.HasPrefix(tok, "agsess_") {
		t.Fatalf("session token=%v", loginResp["session_token"])
	}

	// session works for admin endpoint
	req := httptest.NewRequest(http.MethodGet, "/v1/admin/projects", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("projects status=%d body=%s", w.Code, w.Body.String())
	}

	// logout
	logout := httptest.NewRequest(http.MethodPost, "/v1/admin/logout", nil)
	logout.Header.Set("Authorization", "Bearer "+tok)
	lo := httptest.NewRecorder()
	srv.Handler().ServeHTTP(lo, logout)
	if lo.Code != http.StatusOK {
		t.Fatalf("logout status=%d body=%s", lo.Code, lo.Body.String())
	}

	// session no longer works
	req2 := httptest.NewRequest(http.MethodGet, "/v1/admin/projects", nil)
	req2.Header.Set("Authorization", "Bearer "+tok)
	w2 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w2, req2)
	if w2.Code != http.StatusUnauthorized {
		t.Fatalf("after logout status=%d body=%s", w2.Code, w2.Body.String())
	}
}

type fakeCredAdmin struct {
	created CredentialInfo
	rotated CredentialInfo
	list    []CredentialInfo
}

func (f *fakeCredAdmin) Create(_ context.Context, projectID, provider, name, secret string) (CredentialInfo, error) {
	if secret == "" {
		return CredentialInfo{}, errors.New("secret is required")
	}
	f.created = CredentialInfo{ID: "cred1", ProjectID: projectID, Provider: provider, Name: name, KeyVersion: "v1"}
	return f.created, nil
}
func (f *fakeCredAdmin) List(_ context.Context, projectID string) ([]CredentialInfo, error) {
	return f.list, nil
}
func (f *fakeCredAdmin) Rotate(_ context.Context, id, secret string) (CredentialInfo, error) {
	if secret == "" {
		return CredentialInfo{}, errors.New("secret is required")
	}
	f.rotated = CredentialInfo{ID: id, ProjectID: "p1", Provider: "openai", Name: "main", KeyVersion: "v2"}
	return f.rotated, nil
}
func (f *fakeCredAdmin) Revoke(_ context.Context, id string) error { return nil }

func TestAdminCredentialCRUDDoesNotExposeSecret(t *testing.T) {
	cfg := config.Default()
	gw, err := gateway.New(cfg)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	admin := &fakeCredAdmin{list: []CredentialInfo{{ID: "cred1", ProjectID: "p1", Provider: "openai", Name: "main", KeyVersion: "v1"}}}
	srv := New(gw, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), Options{Addr: "127.0.0.1:0", ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, AdminToken: "admin-secret", Credentials: admin})

	// create
	req := httptest.NewRequest(http.MethodPost, "/v1/admin/credentials", strings.NewReader(`{"project_id":"p1","provider":"openai","name":"main","secret":"sk-live-secret"}`))
	req.Header.Set("Authorization", "Bearer admin-secret")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "sk-live-secret") {
		t.Fatalf("secret leaked: %s", w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "cred1") {
		t.Fatalf("missing id: %s", w.Body.String())
	}

	// list
	req2 := httptest.NewRequest(http.MethodGet, "/v1/admin/credentials?project_id=p1", nil)
	req2.Header.Set("Authorization", "Bearer admin-secret")
	w2 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w2, req2)
	if w2.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w2.Code, w2.Body.String())
	}
	if strings.Contains(w2.Body.String(), "sk-live-secret") {
		t.Fatalf("secret leaked in list: %s", w2.Body.String())
	}

	// rotate
	req3 := httptest.NewRequest(http.MethodPost, "/v1/admin/credentials/cred1/rotate", strings.NewReader(`{"secret":"sk-rotated"}`))
	req3.Header.Set("Authorization", "Bearer admin-secret")
	w3 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w3, req3)
	if w3.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w3.Code, w3.Body.String())
	}
	if strings.Contains(w3.Body.String(), "sk-rotated") {
		t.Fatalf("rotated secret leaked: %s", w3.Body.String())
	}
}

func TestUsageSummaryScopedToAuthenticatedProject(t *testing.T) {
	cfg := config.Default()
	gw, err := gateway.New(cfg)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	var gotProject string
	srv := New(gw, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), Options{
		Addr: "127.0.0.1:0", ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second,
		AuthEnabled: true,
		LookupAPIKey: func(_ context.Context, hash string) (AuthLookupResult, error) {
			sum := sha256.Sum256([]byte("p1-key"))
			if hash == hex.EncodeToString(sum[:]) {
				return AuthLookupResult{Found: true, KeyID: "k1", ProjectID: "p1"}, nil
			}
			return AuthLookupResult{}, nil
		},
		GetUsageSummary: func(_ context.Context, projectID string) (UsageSummary, error) {
			gotProject = projectID
			return UsageSummary{Requests: 1}, nil
		},
	})
	req := httptest.NewRequest(http.MethodGet, "/v1/usage/summary", nil)
	req.Header.Set("Authorization", "Bearer p1-key")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if gotProject != "p1" {
		t.Fatalf("expected project scope p1, got %q", gotProject)
	}
}

func TestUsageExportScopedToAuthenticatedProject(t *testing.T) {
	cfg := config.Default()
	gw, err := gateway.New(cfg)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	var gotProject string
	srv := New(gw, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), Options{
		Addr: "127.0.0.1:0", ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second,
		AuthEnabled: true,
		LookupAPIKey: func(_ context.Context, hash string) (AuthLookupResult, error) {
			sum := sha256.Sum256([]byte("p1-key"))
			if hash == hex.EncodeToString(sum[:]) {
				return AuthLookupResult{Found: true, KeyID: "k1", ProjectID: "p1"}, nil
			}
			return AuthLookupResult{}, nil
		},
		ListUsageRecords: func(_ context.Context, projectID string, _ int) ([]UsageRecordRow, error) {
			gotProject = projectID
			return []UsageRecordRow{{RequestID: "r1", ProjectID: "p1"}}, nil
		},
	})
	req := httptest.NewRequest(http.MethodGet, "/v1/usage/export?project_id=p2&format=json", nil)
	req.Header.Set("Authorization", "Bearer p1-key")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if gotProject != "p1" {
		t.Fatalf("expected forced project scope p1, got %q", gotProject)
	}
	if strings.Contains(w.Body.String(), `"project_id":"p2"`) {
		t.Fatalf("cross-tenant leak: %s", w.Body.String())
	}
}

func TestTraceGetRejectsCrossTenantProject(t *testing.T) {
	cfg := config.Default()
	gw, err := gateway.New(cfg)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	srv := New(gw, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), Options{
		Addr: "127.0.0.1:0", ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second,
		AuthEnabled: true,
		LookupAPIKey: func(_ context.Context, hash string) (AuthLookupResult, error) {
			sum := sha256.Sum256([]byte("p1-key"))
			if hash == hex.EncodeToString(sum[:]) {
				return AuthLookupResult{Found: true, KeyID: "k1", ProjectID: "p1"}, nil
			}
			return AuthLookupResult{}, nil
		},
		GetTrace: func(_ context.Context, id string) (TraceRecord, error) {
			return TraceRecord{RequestID: id, ProjectID: "p2", AttemptsJSON: "[]"}, nil
		},
	})
	req := httptest.NewRequest(http.MethodGet, "/v1/traces/req-other", nil)
	req.Header.Set("Authorization", "Bearer p1-key")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "p2") {
		t.Fatalf("leaked other project: %s", w.Body.String())
	}
}

func TestAdminSessionCanReadUsageAndTraceWhenAuthEnabled(t *testing.T) {
	cfg := config.Default()
	gw, err := gateway.New(cfg)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	srv := New(gw, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), Options{
		Addr: "127.0.0.1:0", ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second,
		AuthEnabled: true,
		AdminToken:  "admin-secret",
		LookupAPIKey: func(_ context.Context, hash string) (AuthLookupResult, error) {
			return AuthLookupResult{}, nil
		},
		ListUsageRecords: func(_ context.Context, projectID string, _ int) ([]UsageRecordRow, error) {
			return []UsageRecordRow{{RequestID: "r1", ProjectID: "p1", Provider: "mock", Model: "m"}}, nil
		},
		GetTrace: func(_ context.Context, id string) (TraceRecord, error) {
			return TraceRecord{RequestID: id, ProjectID: "p1", AttemptsJSON: "[]", Outcome: "success"}, nil
		},
	})
	loginBody := `{"token":"admin-secret"}`
	loginReq := httptest.NewRequest(http.MethodPost, "/v1/admin/login", strings.NewReader(loginBody))
	loginReq.Header.Set("Content-Type", "application/json")
	loginW := httptest.NewRecorder()
	srv.Handler().ServeHTTP(loginW, loginReq)
	if loginW.Code != http.StatusOK {
		t.Fatalf("login status=%d body=%s", loginW.Code, loginW.Body.String())
	}
	var loginResp map[string]any
	if err := json.Unmarshal(loginW.Body.Bytes(), &loginResp); err != nil {
		t.Fatalf("unmarshal login: %v", err)
	}
	session := loginResp["session_token"].(string)

	req := httptest.NewRequest(http.MethodGet, "/v1/usage/export?format=json&limit=10", nil)
	req.Header.Set("Authorization", "Bearer "+session)
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("usage status=%d body=%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"request_id":"r1"`) {
		t.Fatalf("unexpected usage body: %s", w.Body.String())
	}

	traceReq := httptest.NewRequest(http.MethodGet, "/v1/traces/r1", nil)
	traceReq.Header.Set("Authorization", "Bearer "+session)
	traceW := httptest.NewRecorder()
	srv.Handler().ServeHTTP(traceW, traceReq)
	if traceW.Code != http.StatusOK {
		t.Fatalf("trace status=%d body=%s", traceW.Code, traceW.Body.String())
	}
	if !strings.Contains(traceW.Body.String(), `"request_id":"r1"`) {
		t.Fatalf("unexpected trace body: %s", traceW.Body.String())
	}
}
func TestGlobalStaticKeyDeniedUsageAndTraceReads(t *testing.T) {
	cfg := config.Default()
	gw, err := gateway.New(cfg)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	srv := New(gw, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), Options{
		Addr: "127.0.0.1:0", ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second,
		AuthEnabled: true,
		APIKeys:     []string{"global-key"},
		GetUsageSummary: func(_ context.Context, _ string) (UsageSummary, error) {
			return UsageSummary{Requests: 1}, nil
		},
		ListUsageRecords: func(_ context.Context, _ string, _ int) ([]UsageRecordRow, error) {
			return []UsageRecordRow{{RequestID: "r1", ProjectID: "p1"}}, nil
		},
		GetTrace: func(_ context.Context, id string) (TraceRecord, error) {
			return TraceRecord{RequestID: id, ProjectID: "p1", AttemptsJSON: "[]"}, nil
		},
	})

	cases := []struct{ name, method, path string }{
		{name: "summary", method: http.MethodGet, path: "/v1/usage/summary"},
		{name: "export", method: http.MethodGet, path: "/v1/usage/export"},
		{name: "trace", method: http.MethodGet, path: "/v1/traces/req-1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.Header.Set("Authorization", "Bearer global-key")
			w := httptest.NewRecorder()
			srv.Handler().ServeHTTP(w, req)
			if w.Code != http.StatusForbidden {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
			if strings.Contains(w.Body.String(), `"p1"`) || strings.Contains(w.Body.String(), "requests") {
				t.Fatalf("unexpected data leak: %s", w.Body.String())
			}
		})
	}
}

type denyLimiter struct {
	rpmDenied  bool
	concDenied bool
}

func (d denyLimiter) Allow(context.Context, string) (limiter.Result, error) {
	if d.rpmDenied {
		return limiter.Result{Allowed: false, Limit: 1, Remaining: 0, ResetAt: time.Now().Add(time.Minute), RetryAfter: time.Minute}, nil
	}
	return limiter.Result{Allowed: true, Limit: 10, Remaining: 9, ResetAt: time.Now().Add(time.Minute)}, nil
}
func (d denyLimiter) Acquire(context.Context, string) (limiter.ReleaseFunc, limiter.Result, error) {
	if d.concDenied {
		return nil, limiter.Result{Allowed: false, Limit: 1, Remaining: 0, RetryAfter: time.Second}, nil
	}
	return func(context.Context) error { return nil }, limiter.Result{Allowed: true, Limit: 10, Remaining: 9}, nil
}

func TestRateLimitDeniedByLimiter(t *testing.T) {
	cfg := config.Default()
	gw, err := gateway.New(cfg)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	log := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	srv := New(gw, log, Options{Addr: "127.0.0.1:0", ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, Limiter: denyLimiter{rpmDenied: true}})
	body := `{"model":"default","messages":[{"role":"user","content":"Hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	errObj := resp["error"].(map[string]any)
	if errObj["type"] != "rate_limit_error" {
		t.Fatalf("type=%v", errObj["type"])
	}
	if !strings.Contains(errObj["message"].(string), "rate limit exceeded") {
		t.Fatalf("msg=%v", errObj["message"])
	}
}

func TestConcurrencyLimitDeniedByLimiter(t *testing.T) {
	cfg := config.Default()
	gw, err := gateway.New(cfg)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	log := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	srv := New(gw, log, Options{Addr: "127.0.0.1:0", ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, Limiter: denyLimiter{concDenied: true}})
	body := `{"model":"default","messages":[{"role":"user","content":"Hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	errObj := resp["error"].(map[string]any)
	if errObj["type"] != "rate_limit_error" {
		t.Fatalf("type=%v", errObj["type"])
	}
	if !strings.Contains(errObj["message"].(string), "concurrency limit exceeded") {
		t.Fatalf("msg=%v", errObj["message"])
	}
}

func TestChatCompletionCreatesSpan(t *testing.T) {
	exporter := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })

	cfg := config.Default()
	gw, err := gateway.New(cfg)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	log := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	srv := New(gw, log, Options{Addr: "127.0.0.1:0", ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, Tracer: tp.Tracer("test")})

	body := `{"model":"default","messages":[{"role":"user","content":"Hello secret prompt!"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}

	spans := exporter.GetSpans()
	found := false
	for _, sp := range spans {
		if sp.Name != "gateway.chat_completions" {
			continue
		}
		found = true
		for _, attr := range sp.Attributes {
			k := string(attr.Key)
			v := attr.Value.Emit()
			if strings.Contains(strings.ToLower(k), "prompt") || strings.Contains(strings.ToLower(k), "message") || strings.Contains(strings.ToLower(k), "authorization") {
				t.Fatalf("span attribute %q must not contain sensitive key", k)
			}
			if strings.Contains(v, "secret prompt") || strings.Contains(v, "Bearer") {
				t.Fatalf("span attribute %q leaked sensitive value: %s", k, v)
			}
		}
	}
	if !found {
		t.Fatalf("expected gateway.chat_completions span, got %d spans", len(spans))
	}
}

func TestEmbeddingsCreatesSpan(t *testing.T) {
	exporter := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })

	cfg := config.Default()
	gw, err := gateway.New(cfg)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	log := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	srv := New(gw, log, Options{Addr: "127.0.0.1:0", ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, Tracer: tp.Tracer("test")})

	body := `{"model":"default","input":"hello"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/embeddings", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}

	spans := exporter.GetSpans()
	found := false
	for _, sp := range spans {
		if sp.Name == "gateway.embeddings" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected gateway.embeddings span, got %d spans", len(spans))
	}
}
