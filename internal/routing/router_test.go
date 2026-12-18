package routing

import (
	"testing"

	"github.com/ai-gateway/ai-gateway/internal/config"
)

func TestResolveKnownRoute(t *testing.T) {
	r := New(map[string]config.RouteConfig{
		"default": {Strategy: "priority", Targets: []config.RouteTarget{{Provider: "mock", Model: "mock-model"}}},
	})
	res, err := r.Resolve("default")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if res.Provider != "mock" || res.Model != "mock-model" || res.Route != "default" {
		t.Fatalf("unexpected resolution: %+v", res)
	}
}

func TestResolveUnknownRouteErrors(t *testing.T) {
	r := New(map[string]config.RouteConfig{
		"default": {Strategy: "priority", Targets: []config.RouteTarget{{Provider: "mock", Model: "mock-model"}}},
	})
	_, err := r.Resolve("nope")
	if err == nil {
		t.Fatal("expected error")
	}
}
