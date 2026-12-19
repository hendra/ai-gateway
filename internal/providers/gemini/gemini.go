package gemini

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
		baseURL = "https://generativelanguage.googleapis.com/v1beta"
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

type part struct {
	Text string `json:"text"`
}

type content struct {
	Role  string `json:"role,omitempty"`
	Parts []part `json:"parts"`
}

type genReq struct {
	Contents []content `json:"contents"`
}

type genResp struct {
	Candidates []struct {
		Content struct {
			Parts []part `json:"parts"`
		} `json:"content"`
		FinishReason string `json:"finishReason"`
	} `json:"candidates"`
	UsageMetadata struct {
		PromptTokenCount     int `json:"promptTokenCount"`
		CandidatesTokenCount int `json:"candidatesTokenCount"`
		TotalTokenCount      int `json:"totalTokenCount"`
	} `json:"usageMetadata"`
}

type errResp struct {
	Error struct {
		Message string `json:"message"`
		Status  string `json:"status"`
	} `json:"error"`
}

func (p *Provider) buildReq(req providers.ChatRequest) genReq {
	out := genReq{}
	for _, m := range req.Messages {
		role := strings.TrimSpace(m.Role)
		switch role {
		case "assistant":
			role = "model"
		case "system", "user":
			role = "user"
		default:
			role = "user"
		}
		out.Contents = append(out.Contents, content{Role: role, Parts: []part{{Text: m.Content}}})
	}
	return out
}

func (p *Provider) endpoint(model, action string) string {
	model = strings.TrimPrefix(strings.TrimSpace(model), "models/")
	return fmt.Sprintf("%s/models/%s:%s", p.baseURL, model, action)
}

func (p *Provider) ChatCompletion(ctx context.Context, req providers.ChatRequest) (providers.ChatResponse, error) {
	b, err := json.Marshal(p.buildReq(req))
	if err != nil {
		return providers.ChatResponse{}, fmt.Errorf("marshal request: %w", err)
	}
	url := p.endpoint(req.Model, "generateContent")
	if p.apiKey != "" {
		url += "?key=" + p.apiKey
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return providers.ChatResponse{}, fmt.Errorf("build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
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
	var gr genResp
	if err := json.Unmarshal(body, &gr); err != nil {
		return providers.ChatResponse{}, fmt.Errorf("decode upstream response: %w", err)
	}
	text := ""
	finish := "stop"
	if len(gr.Candidates) > 0 {
		for _, pt := range gr.Candidates[0].Content.Parts {
			text += pt.Text
		}
		if gr.Candidates[0].FinishReason != "" {
			finish = strings.ToLower(gr.Candidates[0].FinishReason)
		}
	}
	return providers.ChatResponse{
		ID:      fmt.Sprintf("gemini_%d", time.Now().UnixNano()),
		Object:  "chat.completion",
		Created: time.Now().Unix(),
		Model:   req.Model,
		Choices: []providers.ChatChoice{{Index: 0, Message: &providers.ChatMessage{Role: "assistant", Content: text}, FinishReason: finish}},
		Usage:   &providers.Usage{PromptTokens: gr.UsageMetadata.PromptTokenCount, CompletionTokens: gr.UsageMetadata.CandidatesTokenCount, TotalTokens: gr.UsageMetadata.TotalTokenCount},
	}, nil
}

func (p *Provider) ChatCompletionStream(ctx context.Context, req providers.ChatRequest) (<-chan providers.StreamEvent, error) {
	b, err := json.Marshal(p.buildReq(req))
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}
	url := p.endpoint(req.Model, "streamGenerateContent") + "?alt=sse"
	if p.apiKey != "" {
		url += "&key=" + p.apiKey
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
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
		for scanner.Scan() {
			line := scanner.Text()
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if data == "" {
				continue
			}
			var gr genResp
			if err := json.Unmarshal([]byte(data), &gr); err != nil {
				ch <- providers.StreamEvent{Err: fmt.Errorf("decode upstream stream chunk: %w", err)}
				return
			}
			text := ""
			if len(gr.Candidates) > 0 {
				for _, pt := range gr.Candidates[0].Content.Parts {
					text += pt.Text
				}
			}
			if text != "" {
				ch <- providers.StreamEvent{Response: &providers.ChatResponse{Object: "chat.completion.chunk", Model: req.Model, Choices: []providers.ChatChoice{{Index: 0, Delta: &providers.ChatMessage{Role: "assistant", Content: text}}}}}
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
	return providers.EmbeddingResponse{}, fmt.Errorf("embeddings are not supported by gemini provider adapter yet")
}

func upstreamErr(status int, body []byte) error {
	var e errResp
	if json.Unmarshal(body, &e) == nil && strings.TrimSpace(e.Error.Message) != "" {
		return fmt.Errorf("upstream status %d: %s", status, e.Error.Message)
	}
	msg := strings.TrimSpace(string(body))
	if msg == "" {
		msg = http.StatusText(status)
	}
	return fmt.Errorf("upstream status %d: %s", status, msg)
}
