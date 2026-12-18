package mock

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ai-gateway/ai-gateway/internal/providers"
)

type Provider struct {
	name     string
	model    string
	latency  time.Duration
	scenario string
}

func New(name, model string) *Provider {
	return &Provider{name: name, model: model, scenario: "success"}
}

func NewWithScenario(name, model, scenario string, latency time.Duration) *Provider {
	if scenario == "" {
		scenario = "success"
	}
	return &Provider{name: name, model: model, scenario: scenario, latency: latency}
}

func (p *Provider) Name() string { return p.name }

func (p *Provider) ChatCompletion(ctx context.Context, req providers.ChatRequest) (providers.ChatResponse, error) {
	if err := p.applyScenario(ctx, false); err != nil {
		return providers.ChatResponse{}, err
	}
	content := reply(req.Messages)
	promptTokens := estimateTokens(req.Messages)
	completionTokens := estimateTokens([]providers.ChatMessage{{Content: content}})
	return providers.ChatResponse{
		ID:      fmt.Sprintf("chatcmpl_mock_%d", time.Now().UnixNano()),
		Object:  "chat.completion",
		Created: time.Now().Unix(),
		Model:   p.modelOr(req.Model),
		Choices: []providers.ChatChoice{{
			Index:        0,
			Message:      &providers.ChatMessage{Role: "assistant", Content: content},
			FinishReason: "stop",
		}},
		Usage: &providers.Usage{PromptTokens: promptTokens, CompletionTokens: completionTokens, TotalTokens: promptTokens + completionTokens},
	}, nil
}

func (p *Provider) ChatCompletionStream(ctx context.Context, req providers.ChatRequest) (<-chan providers.StreamEvent, error) {
	if err := p.applyScenario(ctx, true); err != nil {
		return nil, err
	}
	ch := make(chan providers.StreamEvent, 8)
	go func() {
		defer close(ch)
		content := reply(req.Messages)
		parts := strings.Fields(content)
		id := fmt.Sprintf("chatcmpl_mock_%d", time.Now().UnixNano())
		created := time.Now().Unix()
		model := p.modelOr(req.Model)
		role := "assistant"
		ch <- providers.StreamEvent{Response: &providers.ChatResponse{
			ID: id, Object: "chat.completion.chunk", Created: created, Model: model,
			Choices: []providers.ChatChoice{{Index: 0, Delta: &providers.ChatMessage{Role: role}}},
		}}
		for i, part := range parts {
			if err := ctx.Err(); err != nil {
				ch <- providers.StreamEvent{Err: err}
				return
			}
			if p.scenario == "interrupted_stream" && i == 2 {
				ch <- providers.StreamEvent{Err: errors.New("upstream stream interrupted")}
				return
			}
			if p.latency > 0 {
				select {
				case <-time.After(p.latency):
				case <-ctx.Done():
					ch <- providers.StreamEvent{Err: ctx.Err()}
					return
				}
			}
			text := part
			if i < len(parts)-1 {
				text += " "
			}
			ch <- providers.StreamEvent{Response: &providers.ChatResponse{
				ID: id, Object: "chat.completion.chunk", Created: created, Model: model,
				Choices: []providers.ChatChoice{{Index: 0, Delta: &providers.ChatMessage{Content: text}}},
			}}
		}
		ch <- providers.StreamEvent{Response: &providers.ChatResponse{
			ID: id, Object: "chat.completion.chunk", Created: created, Model: model,
			Choices: []providers.ChatChoice{{Index: 0, Delta: &providers.ChatMessage{}, FinishReason: "stop"}},
		}}
		ch <- providers.StreamEvent{Done: true}
	}()
	return ch, nil
}

func (p *Provider) Embeddings(ctx context.Context, req providers.EmbeddingRequest) (providers.EmbeddingResponse, error) {
	if err := p.applyScenario(ctx, false); err != nil {
		return providers.EmbeddingResponse{}, err
	}
	inputs := normalizeInputs(req.Input)
	data := make([]providers.EmbeddingData, 0, len(inputs))
	for i, in := range inputs {
		data = append(data, providers.EmbeddingData{
			Object:    "embedding",
			Index:     i,
			Embedding: deterministicVector(in, 8),
		})
	}
	return providers.EmbeddingResponse{
		Object: "list",
		Data:   data,
		Model:  p.modelOr(req.Model),
		Usage:  providers.Usage{PromptTokens: len(inputs), TotalTokens: len(inputs)},
	}, nil
}

func (p *Provider) applyScenario(ctx context.Context, stream bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	switch p.scenario {
	case "", "success", "streaming_success":
		// ok
	case "rate_limited":
		return errors.New("upstream status 429: rate limited")
	case "server_error":
		return errors.New("upstream status 500: internal server error")
	case "timeout":
		// simulate slow upstream until context timeout
		if p.latency > 0 {
			select {
			case <-time.After(p.latency):
			case <-ctx.Done():
				return ctx.Err()
			}
		} else {
			select {
			case <-time.After(5 * time.Second):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return errors.New("upstream status 504: timeout")
	default:
		// unknown scenario: fail closed for tests/simulation
		return fmt.Errorf("mock scenario %q not supported", p.scenario)
	}

	if p.latency > 0 {
		select {
		case <-time.After(p.latency):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	_ = stream
	return nil
}

func (p *Provider) modelOr(req string) string {
	if p.model != "" {
		return p.model
	}
	if req != "" {
		return req
	}
	return "mock-model"
}

func reply(msgs []providers.ChatMessage) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" && strings.TrimSpace(msgs[i].Content) != "" {
			return "Hello! You said: " + strings.TrimSpace(msgs[i].Content)
		}
	}
	return "Hello from ai-gateway mock provider."
}

func estimateTokens(msgs []providers.ChatMessage) int {
	n := 0
	for _, m := range msgs {
		n += len(strings.Fields(m.Content))
	}
	if n == 0 {
		return 1
	}
	return n
}

func normalizeInputs(input any) []string {
	switch v := input.(type) {
	case string:
		return []string{v}
	case []any:
		out := make([]string, 0, len(v))
		for _, it := range v {
			if s, ok := it.(string); ok {
				out = append(out, s)
			}
		}
		if len(out) == 0 {
			return []string{fmt.Sprint(v)}
		}
		return out
	default:
		return []string{fmt.Sprint(v)}
	}
}

func deterministicVector(s string, n int) []float64 {
	v := make([]float64, n)
	if n == 0 {
		return v
	}
	var sum uint32
	for i := 0; i < len(s); i++ {
		sum += uint32(s[i]) * uint32(i+1)
	}
	for i := 0; i < n; i++ {
		v[i] = float64(((sum+uint32(i)*31)%1000))/1000.0 - 0.5
	}
	return v
}
