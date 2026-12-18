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
	name    string
	model   string
	latency time.Duration
	fail    bool
}

func New(name, model string) *Provider {
	return &Provider{name: name, model: model}
}

func (p *Provider) Name() string { return p.name }

func (p *Provider) ChatCompletion(ctx context.Context, req providers.ChatRequest) (providers.ChatResponse, error) {
	if p.fail {
		return providers.ChatResponse{}, errors.New("mock provider failure")
	}
	if err := ctx.Err(); err != nil {
		return providers.ChatResponse{}, err
	}
	if p.latency > 0 {
		select {
		case <-time.After(p.latency):
		case <-ctx.Done():
			return providers.ChatResponse{}, ctx.Err()
		}
	}
	content := reply(req.Messages)
	return providers.ChatResponse{
		ID:      fmt.Sprintf("chatcmpl_mock_%d", time.Now().UnixNano()),
		Object:  "chat.completion",
		Created: time.Now().Unix(),
		Model:   p.modelOr(req.Model),
		Choices: []providers.ChatChoice{{
			Index:        0,
			Message:      providers.ChatMessage{Role: "assistant", Content: content},
			FinishReason: "stop",
		}},
		Usage: providers.Usage{PromptTokens: estimateTokens(req.Messages), CompletionTokens: estimateTokens([]providers.ChatMessage{{Content: content}}), TotalTokens: estimateTokens(req.Messages) + estimateTokens([]providers.ChatMessage{{Content: content}})},
	}, nil
}

func (p *Provider) ChatCompletionStream(ctx context.Context, req providers.ChatRequest) (<-chan providers.StreamEvent, error) {
	if p.fail {
		return nil, errors.New("mock provider failure")
	}
	ch := make(chan providers.StreamEvent, 8)
	go func() {
		defer close(ch)
		content := reply(req.Messages)
		parts := strings.Fields(content)
		id := fmt.Sprintf("chatcmpl_mock_%d", time.Now().UnixNano())
		created := time.Now().Unix()
		model := p.modelOr(req.Model)
		// role delta
		role := "assistant"
		ch <- providers.StreamEvent{Response: &providers.ChatResponse{
			ID: id, Object: "chat.completion.chunk", Created: created, Model: model,
			Choices: []providers.ChatChoice{{Index: 0, Delta: providers.ChatMessage{Role: role}, FinishReason: ""}},
		}}
		for i, part := range parts {
			if err := ctx.Err(); err != nil {
				ch <- providers.StreamEvent{Err: err}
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
				Choices: []providers.ChatChoice{{Index: 0, Delta: providers.ChatMessage{Content: text}, FinishReason: ""}},
			}}
		}
		ch <- providers.StreamEvent{Response: &providers.ChatResponse{
			ID: id, Object: "chat.completion.chunk", Created: created, Model: model,
			Choices: []providers.ChatChoice{{Index: 0, Delta: providers.ChatMessage{}, FinishReason: "stop"}},
		}}
		ch <- providers.StreamEvent{Done: true}
	}()
	return ch, nil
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
