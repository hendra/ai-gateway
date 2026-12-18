package routing

import (
	"fmt"
	"sort"
	"sync/atomic"

	"github.com/ai-gateway/ai-gateway/internal/config"
)

type Resolution struct {
	Route    string
	Provider string
	Model    string
}

type Router struct {
	routes  map[string]config.RouteConfig
	counter atomic.Uint64
}

func New(routes map[string]config.RouteConfig) *Router {
	return &Router{routes: routes}
}

func (r *Router) Resolve(requestedModel string) (Resolution, error) {
	res, err := r.ResolveAll(requestedModel)
	if err != nil {
		return Resolution{}, err
	}
	if len(res) == 0 {
		return Resolution{}, fmt.Errorf("no targets for route %q", requestedModel)
	}
	return res[0], nil
}

func (r *Router) ResolveAll(requestedModel string) ([]Resolution, error) {
	routeName, route, ok := r.lookup(requestedModel)
	if !ok {
		return nil, fmt.Errorf("unknown model or route %q", requestedModel)
	}
	if len(route.Targets) == 0 {
		return nil, fmt.Errorf("route %q has no targets", routeName)
	}

	targets := make([]config.RouteTarget, len(route.Targets))
	copy(targets, route.Targets)

	switch route.Strategy {
	case "", "priority":
		// keep order
	case "round_robin":
		n := uint64(len(targets))
		start := r.counter.Add(1) - 1
		rotated := make([]config.RouteTarget, 0, len(targets))
		for i := uint64(0); i < n; i++ {
			rotated = append(rotated, targets[(start+i)%n])
		}
		targets = rotated
	case "weighted":
		// expand by weight, then stable order by weight desc for primary selection
		// simple approach: sort by weight desc; for ties keep original order
		sort.SliceStable(targets, func(i, j int) bool {
			wi, wj := targets[i].Weight, targets[j].Weight
			if wi <= 0 {
				wi = 1
			}
			if wj <= 0 {
				wj = 1
			}
			return wi > wj
		})
	default:
		// unknown strategy treated as priority (config validation should catch)
	}

	out := make([]Resolution, 0, len(targets))
	for _, t := range targets {
		out = append(out, Resolution{Route: routeName, Provider: t.Provider, Model: t.Model})
	}
	return out, nil
}

func (r *Router) lookup(requestedModel string) (string, config.RouteConfig, bool) {
	if route, ok := r.routes[requestedModel]; ok {
		return requestedModel, route, true
	}
	if requestedModel == "" {
		if route, ok := r.routes["default"]; ok {
			return "default", route, true
		}
	}
	return "", config.RouteConfig{}, false
}
