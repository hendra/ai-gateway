package openai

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
		baseURL = "https://api.openai.com/v1"
	}
	allowLoopback := false
	if u, err := url.Parse(baseURL); err == nil {
		h := strings.ToLower(u.Hostname())
		if h == "localhost" || h == "127.0.0.1" || h == "::1" {
			allowLoopback = true
		}
	}
	return &Provider{
		name:    name,
		baseURL: baseURL,
		apiKey:  apiKey,
		client: &http.Client{
			Timeout:   0, // request context controls timeout
			Transport: netguard.NewTransport(netguard.Options{AllowLoopback: allowLoopback}),
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (p *Provider) Name() string { return p.name }

func (p *Provider) ChatCompletion(ctx context.Context, req providers.ChatRequest) (providers.ChatResponse, error) {
	req.Stream = false
	body, err := json.Marshal(req)
	if err != nil {
		return providers.ChatResponse{}, fmt.Errorf("marshal request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return providers.ChatResponse{}, fmt.Errorf("build request: %w", err)
	}
	p.setHeaders(httpReq)

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return providers.ChatResponse{}, fmt.Errorf("upstream request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return providers.ChatResponse{}, fmt.Errorf("read upstream response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return providers.ChatResponse{}, upstreamError(resp.StatusCode, respBody)
	}

	var out providers.ChatResponse
	if err := json.Unmarshal(respBody, &out); err != nil {
		return providers.ChatResponse{}, fmt.Errorf("decode upstream response: %w", err)
	}
	return out, nil
}

func (p *Provider) ChatCompletionStream(ctx context.Context, req providers.ChatRequest) (<-chan providers.StreamEvent, error) {
	req.Stream = true
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/chat/completions", bytes.NewReader(body))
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
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		return nil, upstreamError(resp.StatusCode, respBody)
	}

	ch := make(chan providers.StreamEvent, 8)
	go func() {
		defer close(ch)
		defer resp.Body.Close()
		scanner := bufio.NewScanner(resp.Body)
		// allow larger SSE lines
		buf := make([]byte, 0, 64*1024)
		scanner.Buffer(buf, 2*1024*1024)
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" || strings.HasPrefix(line, ":") {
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
			var chunk providers.ChatResponse
			if err := json.Unmarshal([]byte(data), &chunk); err != nil {
				ch <- providers.StreamEvent{Err: fmt.Errorf("decode upstream stream chunk: %w", err)}
				return
			}
			ch <- providers.StreamEvent{Response: &chunk}
		}
		if err := scanner.Err(); err != nil {
			if errors.Is(err, context.Canceled) || ctx.Err() != nil {
				ch <- providers.StreamEvent{Err: ctx.Err()}
				return
			}
			ch <- providers.StreamEvent{Err: fmt.Errorf("read upstream stream: %w", err)}
			return
		}
		if ctx.Err() != nil {
			ch <- providers.StreamEvent{Err: ctx.Err()}
			return
		}
		// Some providers close without [DONE]; treat as done.
		ch <- providers.StreamEvent{Done: true}
	}()
	return ch, nil
}

func (p *Provider) setHeaders(req *http.Request) {
	req.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(p.apiKey) != "" {
		req.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
}

func upstreamError(status int, body []byte) error {
	msg := strings.TrimSpace(string(body))
	if msg == "" {
		msg = http.StatusText(status)
	}
	// Try to extract message from OpenAI-style error
	var parsed struct {
		Error struct {
			Message string `json:"message"`
			Type    string `json:"type"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &parsed); err == nil && parsed.Error.Message != "" {
		msg = parsed.Error.Message
	}
	return fmt.Errorf("upstream status %d: %s", status, msg)
}

func (p *Provider) Embeddings(ctx context.Context, req providers.EmbeddingRequest) (providers.EmbeddingResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return providers.EmbeddingResponse{}, fmt.Errorf("marshal request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/embeddings", bytes.NewReader(body))
	if err != nil {
		return providers.EmbeddingResponse{}, fmt.Errorf("build request: %w", err)
	}
	p.setHeaders(httpReq)

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return providers.EmbeddingResponse{}, fmt.Errorf("upstream request: %w", err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return providers.EmbeddingResponse{}, fmt.Errorf("read upstream response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return providers.EmbeddingResponse{}, upstreamError(resp.StatusCode, respBody)
	}
	var out providers.EmbeddingResponse
	if err := json.Unmarshal(respBody, &out); err != nil {
		return providers.EmbeddingResponse{}, fmt.Errorf("decode upstream response: %w", err)
	}
	return out, nil
}
