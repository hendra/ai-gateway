package routing

import (
	"testing"

	"github.com/ai-gateway/ai-gateway/internal/config"
)

func BenchmarkResolve(b *testing.B) {
	r := New(map[string]config.RouteConfig{"default": {Strategy: "round_robin", Targets: []config.RouteTarget{{Provider: "a", Model: "m1"}, {Provider: "b", Model: "m2"}}}})
	for i := 0; i < b.N; i++ {
		_, _ = r.Resolve("default")
	}
}
