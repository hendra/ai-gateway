package gemini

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
	var gotPath, gotKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotKey = r.URL.Query().Get("key")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode: %v", err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []map[string]any{{
				"content":      map[string]any{"parts": []map[string]any{{"text": "hello from gemini"}}},
				"finishReason": "STOP",
			}},
			"usageMetadata": map[string]any{"promptTokenCount": 2, "candidatesTokenCount": 3, "totalTokenCount": 5},
		})
	}))
	defer srv.Close()

	p := New("gemini", srv.URL+"/v1beta", "gkey")
	resp, err := p.ChatCompletion(context.Background(), providers.ChatRequest{
		Model:    "gemini-test",
		Messages: []providers.ChatMessage{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("ChatCompletion: %v", err)
	}
	if gotPath != "/v1beta/models/gemini-test:generateContent" {
		t.Fatalf("path=%s", gotPath)
	}
	if gotKey != "gkey" {
		t.Fatalf("key=%q", gotKey)
	}
	contents := gotBody["contents"].([]any)
	if len(contents) != 1 {
		t.Fatalf("contents=%v", contents)
	}
	if resp.Choices[0].Message.Content != "hello from gemini" {
		t.Fatalf("content=%q", resp.Choices[0].Message.Content)
	}
	if resp.Usage == nil || resp.Usage.TotalTokens != 5 {
		t.Fatalf("usage=%+v", resp.Usage)
	}
}
