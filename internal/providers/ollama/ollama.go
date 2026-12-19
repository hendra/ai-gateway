package ollama

import (
	"context"
	"strings"

	"github.com/ai-gateway/ai-gateway/internal/providers"
	"github.com/ai-gateway/ai-gateway/internal/providers/openai"
)

type Provider struct {
	inner *openai.Provider
}

func New(name, baseURL string) *Provider {
	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		baseURL = "http://127.0.0.1:11434/v1"
	}
	return &Provider{inner: openai.New(name, baseURL, "")}
}

func (p *Provider) Name() string { return p.inner.Name() }

func (p *Provider) ChatCompletion(ctx context.Context, req providers.ChatRequest) (providers.ChatResponse, error) {
	return p.inner.ChatCompletion(ctx, req)
}

func (p *Provider) ChatCompletionStream(ctx context.Context, req providers.ChatRequest) (<-chan providers.StreamEvent, error) {
	return p.inner.ChatCompletionStream(ctx, req)
}

func (p *Provider) Embeddings(ctx context.Context, req providers.EmbeddingRequest) (providers.EmbeddingResponse, error) {
	return p.inner.Embeddings(ctx, req)
}
