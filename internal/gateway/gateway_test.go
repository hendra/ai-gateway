package gateway

import (
	"context"
	"errors"
	"testing"

	"github.com/ai-gateway/ai-gateway/internal/config"
	"github.com/ai-gateway/ai-gateway/internal/providers"
)

type fakeResolver struct {
	secret string
	found  bool
	err    error
	calls  []string
}

func (f *fakeResolver) ResolveProviderCredential(_ context.Context, projectID, providerName string) (string, bool, error) {
	f.calls = append(f.calls, projectID+"|"+providerName)
	return f.secret, f.found, f.err
}

func TestProjectCredentialResolutionRequiredWhenGlobalDisabled(t *testing.T) {
	cfg := config.Default()
	v := false
	cfg.Security.AllowGlobalProviderCredentials = &v
	svc, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	res := &fakeResolver{found: false}
	svc.SetCredentialResolver(res)
	_, _, err = svc.ChatCompletion(context.Background(), "p1", providers.ChatRequest{Model: "default", Messages: []providers.ChatMessage{{Role: "user", Content: "hi"}}})
	if err == nil {
		t.Fatal("expected error")
	}
	if len(res.calls) == 0 || res.calls[0] != "p1|mock" {
		t.Fatalf("resolver calls: %#v", res.calls)
	}
}

func TestProjectCredentialResolutionUsesProjectScopedCredential(t *testing.T) {
	cfg := config.Default()
	v := false
	cfg.Security.AllowGlobalProviderCredentials = &v
	svc, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	res := &fakeResolver{secret: "project-secret", found: true}
	svc.SetCredentialResolver(res)
	resp, _, err := svc.ChatCompletion(context.Background(), "p1", providers.ChatRequest{Model: "default", Messages: []providers.ChatMessage{{Role: "user", Content: "hi"}}})
	if err != nil {
		t.Fatalf("ChatCompletion: %v", err)
	}
	if resp.Object != "chat.completion" {
		t.Fatalf("resp=%#v", resp)
	}
	if len(res.calls) == 0 || res.calls[0] != "p1|mock" {
		t.Fatalf("resolver calls: %#v", res.calls)
	}
}

func TestProjectCredentialResolutionErrorDoesNotFallback(t *testing.T) {
	cfg := config.Default()
	v := false
	cfg.Security.AllowGlobalProviderCredentials = &v
	svc, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	res := &fakeResolver{err: errors.New("decrypt failed")}
	svc.SetCredentialResolver(res)
	_, _, err = svc.ChatCompletion(context.Background(), "p1", providers.ChatRequest{Model: "default", Messages: []providers.ChatMessage{{Role: "user", Content: "hi"}}})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestProjectProviderPolicyBlocksProvider(t *testing.T) {
	cfg := config.Default()
	cfg.Access.Projects = map[string]config.ProjectAccessPolicy{
		"p1": {AllowedProviders: []string{"other-provider"}},
	}
	svc, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, meta, err := svc.ChatCompletion(context.Background(), "p1", providers.ChatRequest{Model: "default", Messages: []providers.ChatMessage{{Role: "user", Content: "hi"}}})
	if err == nil {
		t.Fatal("expected provider policy error")
	}
	if len(meta.Attempts) == 0 || meta.Attempts[0].Reason != "provider_not_allowed" {
		t.Fatalf("attempts=%#v err=%v", meta.Attempts, err)
	}
}

func TestProjectModelPolicyBlocksResolvedModel(t *testing.T) {
	cfg := config.Default()
	cfg.Access.Projects = map[string]config.ProjectAccessPolicy{
		"p1": {BlockedModels: []string{"mock-model"}},
	}
	svc, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_, meta, err := svc.ChatCompletion(context.Background(), "p1", providers.ChatRequest{Model: "default", Messages: []providers.ChatMessage{{Role: "user", Content: "hi"}}})
	if err == nil {
		t.Fatal("expected model policy error")
	}
	if len(meta.Attempts) == 0 || meta.Attempts[0].Reason != "model_not_allowed" {
		t.Fatalf("attempts=%#v err=%v", meta.Attempts, err)
	}
}
