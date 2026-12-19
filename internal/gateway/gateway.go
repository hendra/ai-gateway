package gateway

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"time"

	"github.com/ai-gateway/ai-gateway/internal/config"
	"github.com/ai-gateway/ai-gateway/internal/pricing"
	"github.com/ai-gateway/ai-gateway/internal/providers"
	"github.com/ai-gateway/ai-gateway/internal/providers/anthropic"
	"github.com/ai-gateway/ai-gateway/internal/providers/gemini"
	"github.com/ai-gateway/ai-gateway/internal/providers/mock"
	"github.com/ai-gateway/ai-gateway/internal/providers/ollama"
	"github.com/ai-gateway/ai-gateway/internal/providers/openai"
	"github.com/ai-gateway/ai-gateway/internal/resilience"
	"github.com/ai-gateway/ai-gateway/internal/routing"
)

type Attempt struct {
	Provider string
	Model    string
	Status   string
	Reason   string
}

type ResultMeta struct {
	Route    string
	Attempts []Attempt
}

type CredentialResolver interface {
	ResolveProviderCredential(ctx context.Context, projectID, providerName string) (string, bool, error)
}

type Service struct {
	cfg                    config.Config
	router                 *routing.Router
	providers              map[string]providers.Provider
	breakers               map[string]*resilience.CircuitBreaker
	pricing                *pricing.Registry
	credentialResolver     CredentialResolver
	allowGlobalCredentials bool
}

func New(cfg config.Config) (*Service, error) {
	allowGlobal := true
	if cfg.Security.AllowGlobalProviderCredentials != nil {
		allowGlobal = *cfg.Security.AllowGlobalProviderCredentials
	}
	svc := &Service{
		cfg:                    cfg,
		router:                 routing.New(cfg.Routes),
		providers:              map[string]providers.Provider{},
		breakers:               map[string]*resilience.CircuitBreaker{},
		pricing:                pricing.New(),
		allowGlobalCredentials: allowGlobal,
	}
	for _, p := range cfg.Pricing {
		svc.pricing.Set(pricing.ModelPrice{
			Provider:         p.Provider,
			Model:            p.Model,
			InputPer1KMinor:  pricing.MoneyMinor(p.InputPer1KMinor),
			OutputPer1KMinor: pricing.MoneyMinor(p.OutputPer1KMinor),
			Currency:         p.Currency,
		})
	}
	for name, p := range cfg.Providers {
		switch p.Type {
		case "mock":
			model := p.Model
			if model == "" {
				model = "mock-model"
			}
			latency := time.Duration(p.LatencyMS) * time.Millisecond
			svc.providers[name] = mock.NewWithScenario(name, model, p.Scenario, latency)
		case "openai", "compatible":
			svc.providers[name] = openai.New(name, p.BaseURL, p.APIKey)
		case "anthropic":
			svc.providers[name] = anthropic.New(name, p.BaseURL, p.APIKey)
		case "gemini":
			svc.providers[name] = gemini.New(name, p.BaseURL, p.APIKey)
		case "ollama":
			svc.providers[name] = ollama.New(name, p.BaseURL)
		default:
			// unsupported types are rejected by config validation
		}
		svc.breakers[name] = resilience.NewCircuitBreaker(5, 2, 30*time.Second)
	}
	return svc, nil
}

func (s *Service) SetCredentialResolver(r CredentialResolver) { s.credentialResolver = r }

func (s *Service) providerForRequest(ctx context.Context, providerName, projectID string) (providers.Provider, error) {
	p, ok := s.cfg.Providers[providerName]
	if !ok {
		return nil, fmt.Errorf("provider %q is not configured", providerName)
	}
	if s.credentialResolver != nil && strings.TrimSpace(projectID) != "" {
		secret, found, err := s.credentialResolver.ResolveProviderCredential(ctx, projectID, providerName)
		if err != nil {
			return nil, fmt.Errorf("provider credential resolution failed for %q", providerName)
		}
		if found {
			return s.buildProvider(providerName, p, secret)
		}
		if !s.allowGlobalCredentials {
			return nil, fmt.Errorf("no project credential configured for provider %q", providerName)
		}
	}
	if !s.allowGlobalCredentials && strings.TrimSpace(projectID) != "" && s.credentialResolver != nil {
		return nil, fmt.Errorf("no project credential configured for provider %q", providerName)
	}
	prov, ok := s.providers[providerName]
	if !ok {
		return nil, fmt.Errorf("provider %q is not available", providerName)
	}
	return prov, nil
}

func (s *Service) buildProvider(name string, p config.ProviderConfig, apiKey string) (providers.Provider, error) {
	switch p.Type {
	case "mock":
		model := p.Model
		if model == "" {
			model = "mock-model"
		}
		latency := time.Duration(p.LatencyMS) * time.Millisecond
		return mock.NewWithScenario(name, model, p.Scenario, latency), nil
	case "openai", "compatible":
		return openai.New(name, p.BaseURL, apiKey), nil
	case "anthropic":
		return anthropic.New(name, p.BaseURL, apiKey), nil
	case "gemini":
		return gemini.New(name, p.BaseURL, apiKey), nil
	case "ollama":
		return ollama.New(name, p.BaseURL), nil
	default:
		return nil, fmt.Errorf("provider %q has unsupported type %q", name, p.Type)
	}
}

func (s *Service) ChatCompletion(ctx context.Context, projectID string, req providers.ChatRequest) (providers.ChatResponse, ResultMeta, error) {
	resolutions, err := s.router.ResolveAll(req.Model)
	if err != nil {
		return providers.ChatResponse{}, ResultMeta{}, err
	}
	meta := ResultMeta{Route: resolutions[0].Route}
	var lastErr error
	for _, res := range resolutions {
		if !s.cfg.ProviderAllowedForProject(projectID, res.Provider) {
			lastErr = fmt.Errorf("provider %q is not allowed for this project", res.Provider)
			meta.Attempts = append(meta.Attempts, Attempt{Provider: res.Provider, Model: res.Model, Status: "skipped", Reason: "provider_not_allowed"})
			continue
		}
		if !s.cfg.ModelAllowedForProject(projectID, res.Model) {
			lastErr = fmt.Errorf("model %q is not allowed for this project", res.Model)
			meta.Attempts = append(meta.Attempts, Attempt{Provider: res.Provider, Model: res.Model, Status: "skipped", Reason: "model_not_allowed"})
			continue
		}
		if br := s.breakers[res.Provider]; br != nil && !br.Allow() {
			lastErr = fmt.Errorf("provider %q circuit breaker open", res.Provider)
			meta.Attempts = append(meta.Attempts, Attempt{Provider: res.Provider, Model: res.Model, Status: "skipped", Reason: "circuit_open"})
			continue
		}
		prov, err := s.providerForRequest(ctx, res.Provider, projectID)
		if err != nil {
			lastErr = err
			meta.Attempts = append(meta.Attempts, Attempt{Provider: res.Provider, Model: res.Model, Status: "skipped", Reason: err.Error()})
			continue
		}
		r := req
		r.Model = res.Model
		var resp providers.ChatResponse
		maxAttempts := 2
		for attempt := 1; attempt <= maxAttempts; attempt++ {
			resp, err = prov.ChatCompletion(ctx, r)
			if err == nil {
				if br := s.breakers[res.Provider]; br != nil {
					br.RecordSuccess()
				}
				meta.Attempts = append(meta.Attempts, Attempt{Provider: res.Provider, Model: res.Model, Status: "success"})
				return resp, meta, nil
			}
			lastErr = err
			if !isRetryable(err) || ctx.Err() != nil || attempt == maxAttempts {
				break
			}
			// bounded retry with jittered backoff
			backoff := time.Duration(50+rand.Intn(100)) * time.Millisecond
			select {
			case <-time.After(backoff):
			case <-ctx.Done():
				return providers.ChatResponse{}, meta, ctx.Err()
			}
		}
		if br := s.breakers[res.Provider]; br != nil && isRetryable(err) {
			br.RecordFailure()
		}
		meta.Attempts = append(meta.Attempts, Attempt{Provider: res.Provider, Model: res.Model, Status: "error", Reason: err.Error()})
		if !isRetryable(err) || ctx.Err() != nil {
			return providers.ChatResponse{}, meta, err
		}
		// retryable: try next target
	}
	if lastErr == nil {
		lastErr = errors.New("no provider attempts were made")
	}
	return providers.ChatResponse{}, meta, lastErr
}

func (s *Service) ChatCompletionStream(ctx context.Context, projectID string, req providers.ChatRequest) (<-chan providers.StreamEvent, ResultMeta, error) {
	resolutions, err := s.router.ResolveAll(req.Model)
	if err != nil {
		return nil, ResultMeta{}, err
	}
	meta := ResultMeta{Route: resolutions[0].Route}
	var lastErr error
	for _, res := range resolutions {
		if !s.cfg.ProviderAllowedForProject(projectID, res.Provider) {
			lastErr = fmt.Errorf("provider %q is not allowed for this project", res.Provider)
			meta.Attempts = append(meta.Attempts, Attempt{Provider: res.Provider, Model: res.Model, Status: "skipped", Reason: "provider_not_allowed"})
			continue
		}
		if !s.cfg.ModelAllowedForProject(projectID, res.Model) {
			lastErr = fmt.Errorf("model %q is not allowed for this project", res.Model)
			meta.Attempts = append(meta.Attempts, Attempt{Provider: res.Provider, Model: res.Model, Status: "skipped", Reason: "model_not_allowed"})
			continue
		}
		if br := s.breakers[res.Provider]; br != nil && !br.Allow() {
			lastErr = fmt.Errorf("provider %q circuit breaker open", res.Provider)
			meta.Attempts = append(meta.Attempts, Attempt{Provider: res.Provider, Model: res.Model, Status: "skipped", Reason: "circuit_open"})
			continue
		}
		prov, err := s.providerForRequest(ctx, res.Provider, projectID)
		if err != nil {
			lastErr = err
			meta.Attempts = append(meta.Attempts, Attempt{Provider: res.Provider, Model: res.Model, Status: "skipped", Reason: err.Error()})
			continue
		}
		r := req
		r.Model = res.Model
		ch, err := prov.ChatCompletionStream(ctx, r)
		if err == nil {
			if br := s.breakers[res.Provider]; br != nil {
				br.RecordSuccess()
			}
			meta.Attempts = append(meta.Attempts, Attempt{Provider: res.Provider, Model: res.Model, Status: "success"})
			return ch, meta, nil
		}
		lastErr = err
		if br := s.breakers[res.Provider]; br != nil && isRetryable(err) {
			br.RecordFailure()
		}
		meta.Attempts = append(meta.Attempts, Attempt{Provider: res.Provider, Model: res.Model, Status: "error", Reason: err.Error()})
		if !isRetryable(err) || ctx.Err() != nil {
			return nil, meta, err
		}
	}
	if lastErr == nil {
		lastErr = errors.New("no provider attempts were made")
	}
	return nil, meta, lastErr
}

func (s *Service) Embeddings(ctx context.Context, projectID string, req providers.EmbeddingRequest) (providers.EmbeddingResponse, ResultMeta, error) {
	resolutions, err := s.router.ResolveAll(req.Model)
	if err != nil {
		return providers.EmbeddingResponse{}, ResultMeta{}, err
	}
	meta := ResultMeta{Route: resolutions[0].Route}
	var lastErr error
	for _, res := range resolutions {
		if !s.cfg.ProviderAllowedForProject(projectID, res.Provider) {
			lastErr = fmt.Errorf("provider %q is not allowed for this project", res.Provider)
			meta.Attempts = append(meta.Attempts, Attempt{Provider: res.Provider, Model: res.Model, Status: "skipped", Reason: "provider_not_allowed"})
			continue
		}
		if !s.cfg.ModelAllowedForProject(projectID, res.Model) {
			lastErr = fmt.Errorf("model %q is not allowed for this project", res.Model)
			meta.Attempts = append(meta.Attempts, Attempt{Provider: res.Provider, Model: res.Model, Status: "skipped", Reason: "model_not_allowed"})
			continue
		}
		if br := s.breakers[res.Provider]; br != nil && !br.Allow() {
			lastErr = fmt.Errorf("provider %q circuit breaker open", res.Provider)
			meta.Attempts = append(meta.Attempts, Attempt{Provider: res.Provider, Model: res.Model, Status: "skipped", Reason: "circuit_open"})
			continue
		}
		prov, err := s.providerForRequest(ctx, res.Provider, projectID)
		if err != nil {
			lastErr = err
			meta.Attempts = append(meta.Attempts, Attempt{Provider: res.Provider, Model: res.Model, Status: "skipped", Reason: err.Error()})
			continue
		}
		r := req
		r.Model = res.Model
		resp, err := prov.Embeddings(ctx, r)
		if err == nil {
			if br := s.breakers[res.Provider]; br != nil {
				br.RecordSuccess()
			}
			meta.Attempts = append(meta.Attempts, Attempt{Provider: res.Provider, Model: res.Model, Status: "success"})
			return resp, meta, nil
		}
		lastErr = err
		if br := s.breakers[res.Provider]; br != nil && isRetryable(err) {
			br.RecordFailure()
		}
		meta.Attempts = append(meta.Attempts, Attempt{Provider: res.Provider, Model: res.Model, Status: "error", Reason: err.Error()})
		if !isRetryable(err) || ctx.Err() != nil {
			return providers.EmbeddingResponse{}, meta, err
		}
	}
	if lastErr == nil {
		lastErr = errors.New("no provider attempts were made")
	}
	return providers.EmbeddingResponse{}, meta, lastErr
}

func (s *Service) Models() []string {
	out := make([]string, 0, len(s.cfg.Routes))
	for name := range s.cfg.Routes {
		out = append(out, name)
	}
	sortStrings(out)
	return out
}

func sortStrings(s []string) {
	for i := 0; i < len(s); i++ {
		for j := i + 1; j < len(s); j++ {
			if s[j] < s[i] {
				s[i], s[j] = s[j], s[i]
			}
		}
	}
}

func (s *Service) EstimateCost(provider, model string, promptTokens, completionTokens int) pricing.Estimate {
	if s == nil || s.pricing == nil {
		return pricing.Estimate{Known: false, Currency: "USD", Reason: "pricing_not_configured"}
	}
	return s.pricing.Estimate(provider, model, promptTokens, completionTokens)
}

func isRetryable(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	// Do not retry obvious client/auth/config errors.
	if strings.Contains(msg, "status 400") ||
		strings.Contains(msg, "status 401") ||
		strings.Contains(msg, "status 403") ||
		strings.Contains(msg, "status 404") ||
		strings.Contains(msg, "unknown model or route") {
		return false
	}
	// Retry common transient upstream failures.
	if strings.Contains(msg, "status 408") ||
		strings.Contains(msg, "status 409") ||
		strings.Contains(msg, "status 429") ||
		strings.Contains(msg, "status 500") ||
		strings.Contains(msg, "status 502") ||
		strings.Contains(msg, "status 503") ||
		strings.Contains(msg, "status 504") ||
		strings.Contains(msg, "upstream request") ||
		strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "timeout") {
		return true
	}
	// For ambiguous/internal upstream errors, be conservative and do not retry by default.
	return false
}
