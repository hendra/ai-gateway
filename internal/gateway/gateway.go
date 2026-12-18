package gateway

import (
	"context"
	"fmt"

	"github.com/ai-gateway/ai-gateway/internal/config"
	"github.com/ai-gateway/ai-gateway/internal/providers"
	"github.com/ai-gateway/ai-gateway/internal/providers/mock"
	"github.com/ai-gateway/ai-gateway/internal/providers/openai"
	"github.com/ai-gateway/ai-gateway/internal/routing"
)

type Service struct {
	cfg       config.Config
	router    *routing.Router
	providers map[string]providers.Provider
}

func New(cfg config.Config) (*Service, error) {
	svc := &Service{
		cfg:       cfg,
		router:    routing.New(cfg.Routes),
		providers: map[string]providers.Provider{},
	}
	for name, p := range cfg.Providers {
		switch p.Type {
		case "mock":
			model := p.Model
			if model == "" {
				model = "mock-model"
			}
			svc.providers[name] = mock.New(name, model)
		case "openai", "compatible":
			svc.providers[name] = openai.New(name, p.BaseURL, p.APIKey)
		default:
			// unsupported types are rejected by config validation
		}
	}
	return svc, nil
}

func (s *Service) ChatCompletion(ctx context.Context, req providers.ChatRequest) (providers.ChatResponse, routing.Resolution, error) {
	res, prov, err := s.resolve(req.Model)
	if err != nil {
		return providers.ChatResponse{}, routing.Resolution{}, err
	}
	req.Model = res.Model
	resp, err := prov.ChatCompletion(ctx, req)
	if err != nil {
		return providers.ChatResponse{}, res, err
	}
	return resp, res, nil
}

func (s *Service) ChatCompletionStream(ctx context.Context, req providers.ChatRequest) (<-chan providers.StreamEvent, routing.Resolution, error) {
	res, prov, err := s.resolve(req.Model)
	if err != nil {
		return nil, routing.Resolution{}, err
	}
	req.Model = res.Model
	ch, err := prov.ChatCompletionStream(ctx, req)
	if err != nil {
		return nil, res, err
	}
	return ch, res, nil
}

func (s *Service) resolve(requested string) (routing.Resolution, providers.Provider, error) {
	res, err := s.router.Resolve(requested)
	if err != nil {
		return routing.Resolution{}, nil, err
	}
	prov, ok := s.providers[res.Provider]
	if !ok {
		return res, nil, fmt.Errorf("provider %q is not available (type may not be implemented in this build)", res.Provider)
	}
	return res, prov, nil
}

func (s *Service) Models() []string {
	out := make([]string, 0, len(s.cfg.Routes))
	for name := range s.cfg.Routes {
		out = append(out, name)
	}
	return out
}
