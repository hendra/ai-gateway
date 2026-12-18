package routing

import (
	"fmt"

	"github.com/ai-gateway/ai-gateway/internal/config"
)

type Resolution struct {
	Route    string
	Provider string
	Model    string
}

type Router struct {
	routes map[string]config.RouteConfig
}

func New(routes map[string]config.RouteConfig) *Router {
	return &Router{routes: routes}
}

func (r *Router) Resolve(requestedModel string) (Resolution, error) {
	// direct route name match
	if route, ok := r.routes[requestedModel]; ok {
		if len(route.Targets) == 0 {
			return Resolution{}, fmt.Errorf("route %q has no targets", requestedModel)
		}
		t := route.Targets[0]
		return Resolution{Route: requestedModel, Provider: t.Provider, Model: t.Model}, nil
	}
	// default route fallback
	if route, ok := r.routes["default"]; ok && len(route.Targets) > 0 {
		t := route.Targets[0]
		model := t.Model
		// if caller asked for a specific model name that is not a route, keep provider from default but use requested model
		// only when requestedModel is empty; otherwise treat unknown alias as error to avoid silent misroute.
		if requestedModel == "" {
			return Resolution{Route: "default", Provider: t.Provider, Model: model}, nil
		}
		return Resolution{}, fmt.Errorf("unknown model or route %q", requestedModel)
	}
	return Resolution{}, fmt.Errorf("no route configured for model %q", requestedModel)
}
