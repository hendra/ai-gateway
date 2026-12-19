package anthropic

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ai-gateway/ai-gateway/internal/netguard"
	"github.com/ai-gateway/ai-gateway/internal/providers"
)

type Provider struct {
	name    string
	baseURL string
	apiKey  string
	client  *http.Client
}

func New(name, baseURL, apiKey string) *Provider {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = "https://api.anthropic.com/v1"
	}
	allowLoopback := false
	if u, err := url.Parse(baseURL); err == nil {
		h := strings.ToLower(u.Hostname())
		if h == "localhost" || h == "127.0.0.1" || h == "::1" {
			allowLoopback = true
		}
	}
	return &Provider{name: name, baseURL: baseURL, apiKey: apiKey, client: &http.Client{Transport: netguard.NewTransport(netguard.Options{AllowLoopback: allowLoopback}), CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (p *Provider) Name() string { return p.name }

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type reqBody struct {
	Model     string    `json:"model"`
	Messages  []message `json:"messages"`
	System    string    `json:"system,omitempty"`
	MaxTokens int       `json:"max_tokens"`
	Stream    bool      `json:"stream,omitempty"`
}

type contentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type respBody struct {
	ID      string         `json:"id"`
	Model   string         `json:"model"`
	Role    string         `json:"role"`
	Content []contentBlock `json:"content"`
	Usage   struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
	StopReason string `json:"stop_reason"`
}

type errBody struct {
	Error struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

func (p *Provider) buildReq(req providers.ChatRequest) (reqBody, error) {
	out := reqBody{Model: req.Model, MaxTokens: 1024, Stream: req.Stream}
	if req.MaxTokens != nil && *req.MaxTokens > 0 {
		out.MaxTokens = *req.MaxTokens
	}
	for _, m := range req.Messages {
		role := strings.TrimSpace(m.Role)
		if role == "system" {
			if out.System != "" {
				out.System += "\n"
			}
			out.System += m.Content
			continue
		}
		if role != "user" && role != "assistant" {
			role = "user"
		}
		out.Messages = append(out.Messages, message{Role: role, Content: m.Content})
	}
	if len(out.Messages) == 0 {
		return reqBody{}, fmt.Errorf("anthropic request requires at least one non-system message")
	}
	return out, nil
}

func (p *Provider) setHeaders(r *http.Request) {
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("x-api-key", p.apiKey)
	r.Header.Set("anthropic-version", "2023-06-01")
}

func (p *Provider) ChatCompletion(ctx context.Context, req providers.ChatRequest) (providers.ChatResponse, error) {
	breq, err := p.buildReq(req)
	if err != nil {
		return providers.ChatResponse{}, err
	}
	breq.Stream = false
	b, err := json.Marshal(breq)
	if err != nil {
		return providers.ChatResponse{}, fmt.Errorf("marshal request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/messages", bytes.NewReader(b))
	if err != nil {
		return providers.ChatResponse{}, fmt.Errorf("build request: %w", err)
	}
	p.setHeaders(httpReq)
	resp, err := p.client.Do(httpReq)
	if err != nil {
		return providers.ChatResponse{}, fmt.Errorf("upstream request: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return providers.ChatResponse{}, fmt.Errorf("read upstream response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return providers.ChatResponse{}, upstreamErr(resp.StatusCode, body)
	}
	var ar respBody
	if err := json.Unmarshal(body, &ar); err != nil {
		return providers.ChatResponse{}, fmt.Errorf("decode upstream response: %w", err)
	}
	text := ""
	for _, c := range ar.Content {
		if c.Type == "text" {
			text += c.Text
		}
	}
	return providers.ChatResponse{
		ID:      ar.ID,
		Object:  "chat.completion",
		Created: time.Now().Unix(),
		Model:   ar.Model,
		Choices: []providers.ChatChoice{{Index: 0, Message: &providers.ChatMessage{Role: "assistant", Content: text}, FinishReason: mapStop(ar.StopReason)}},
		Usage:   &providers.Usage{PromptTokens: ar.Usage.InputTokens, CompletionTokens: ar.Usage.OutputTokens, TotalTokens: ar.Usage.InputTokens + ar.Usage.OutputTokens},
	}, nil
}

func mapStop(s string) string {
	switch s {
	case "end_turn", "stop_sequence":
		return "stop"
	case "max_tokens":
		return "length"
	default:
		if s == "" {
			return "stop"
		}
		return s
	}
}

func upstreamErr(status int, body []byte) error {
	var e errBody
	if json.Unmarshal(body, &e) == nil && strings.TrimSpace(e.Error.Message) != "" {
		return fmt.Errorf("upstream status %d: %s", status, e.Error.Message)
	}
	msg := strings.TrimSpace(string(body))
	if msg == "" {
		msg = http.StatusText(status)
	}
	return fmt.Errorf("upstream status %d: %s", status, msg)
}

func (p *Provider) ChatCompletionStream(ctx context.Context, req providers.ChatRequest) (<-chan providers.StreamEvent, error) {
	breq, err := p.buildReq(req)
	if err != nil {
		return nil, err
	}
	breq.Stream = true
	b, err := json.Marshal(breq)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/messages", bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	p.setHeaders(httpReq)
	httpReq.Header.Set("Accept", "text/event-stream")
	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("upstream request: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		return nil, upstreamErr(resp.StatusCode, body)
	}
	ch := make(chan providers.StreamEvent, 8)
	go func() {
		defer close(ch)
		defer resp.Body.Close()
		scanner := bufio.NewScanner(resp.Body)
		buf := make([]byte, 0, 64*1024)
		scanner.Buffer(buf, 2*1024*1024)
		eventName := ""
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" {
				eventName = ""
				continue
			}
			if strings.HasPrefix(line, "event:") {
				eventName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
				continue
			}
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if data == "[DONE]" {
				ch <- providers.StreamEvent{Done: true}
				return
			}
			switch eventName {
			case "content_block_delta":
				var ev struct {
					Delta struct {
						Type string `json:"type"`
						Text string `json:"text"`
					} `json:"delta"`
				}
				if err := json.Unmarshal([]byte(data), &ev); err == nil && ev.Delta.Text != "" {
					ch <- providers.StreamEvent{Response: &providers.ChatResponse{Object: "chat.completion.chunk", Choices: []providers.ChatChoice{{Index: 0, Delta: &providers.ChatMessage{Role: "assistant", Content: ev.Delta.Text}}}}}
				}
			case "message_stop":
				ch <- providers.StreamEvent{Done: true}
				return
			case "error":
				ch <- providers.StreamEvent{Err: fmt.Errorf("upstream stream error: %s", data)}
				return
			}
		}
		if err := scanner.Err(); err != nil {
			if errors.Is(err, context.Canceled) || ctx.Err() != nil {
				ch <- providers.StreamEvent{Err: ctx.Err()}
				return
			}
			ch <- providers.StreamEvent{Err: fmt.Errorf("read upstream stream: %w", err)}
			return
		}
		ch <- providers.StreamEvent{Done: true}
	}()
	return ch, nil
}

func (p *Provider) Embeddings(ctx context.Context, req providers.EmbeddingRequest) (providers.EmbeddingResponse, error) {
	return providers.EmbeddingResponse{}, fmt.Errorf("embeddings are not supported by anthropic provider")
}
