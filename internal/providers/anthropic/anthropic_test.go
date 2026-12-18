package anthropic

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ai-gateway/ai-gateway/internal/providers"
)

func TestChatCompletionContract(t *testing.T) {
	var gotBody map[string]any
	var gotKey, gotVersion string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-api-key")
		gotVersion = r.Header.Get("anthropic-version")
		if r.URL.Path != "/v1/messages" {
			t.Fatalf("path=%s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode: %v", err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "msg_1", "model": "claude-test", "role": "assistant",
			"content":     []map[string]any{{"type": "text", "text": "hello back"}},
			"stop_reason": "end_turn",
			"usage":       map[string]any{"input_tokens": 3, "output_tokens": 4},
		})
	}))
	defer srv.Close()

	p := New("anthropic", srv.URL+"/v1", "test-key")
	resp, err := p.ChatCompletion(context.Background(), providers.ChatRequest{
		Model: "claude-test",
		Messages: []providers.ChatMessage{
			{Role: "system", Content: "be helpful"},
			{Role: "user", Content: "hi"},
		},
	})
	if err != nil {
		t.Fatalf("ChatCompletion: %v", err)
	}
	if gotKey != "test-key" || gotVersion == "" {
		t.Fatalf("headers key=%q version=%q", gotKey, gotVersion)
	}
	if gotBody["system"] != "be helpful" {
		t.Fatalf("system=%v", gotBody["system"])
	}
	msgs := gotBody["messages"].([]any)
	if len(msgs) != 1 {
		t.Fatalf("messages=%v", msgs)
	}
	if resp.Choices[0].Message.Content != "hello back" {
		t.Fatalf("content=%q", resp.Choices[0].Message.Content)
	}
	if resp.Usage == nil || resp.Usage.TotalTokens != 7 {
		t.Fatalf("usage=%+v", resp.Usage)
	}
}
