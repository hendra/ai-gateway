package pricing

import (
	"fmt"
	"math"
	"strings"
)

type MoneyMinor int64

type ModelPrice struct {
	Provider         string
	Model            string
	InputPer1KMinor  MoneyMinor
	OutputPer1KMinor MoneyMinor
	Currency         string
}

type Registry struct {
	prices map[string]ModelPrice
}

func New() *Registry {
	return &Registry{prices: map[string]ModelPrice{}}
}

func key(provider, model string) string {
	return strings.ToLower(strings.TrimSpace(provider)) + "::" + strings.ToLower(strings.TrimSpace(model))
}

func (r *Registry) Set(p ModelPrice) {
	if r == nil {
		return
	}
	if r.prices == nil {
		r.prices = map[string]ModelPrice{}
	}
	p.Provider = strings.TrimSpace(p.Provider)
	p.Model = strings.TrimSpace(p.Model)
	p.Currency = strings.ToUpper(strings.TrimSpace(p.Currency))
	if p.Currency == "" {
		p.Currency = "USD"
	}
	r.prices[key(p.Provider, p.Model)] = p
}

func (r *Registry) Get(provider, model string) (ModelPrice, bool) {
	if r == nil {
		return ModelPrice{}, false
	}
	p, ok := r.prices[key(provider, model)]
	return p, ok
}

type Estimate struct {
	Known          bool
	CostMinorUnits int64
	Currency       string
	Reason         string
}

func (r *Registry) Estimate(provider, model string, promptTokens, completionTokens int) Estimate {
	if r == nil {
		return Estimate{Known: false, Currency: "USD", Reason: "pricing_not_configured"}
	}
	p, ok := r.Get(provider, model)
	if !ok {
		return Estimate{Known: false, Currency: "USD", Reason: "price_not_configured"}
	}
	// minor units are per 1k tokens, integer math with ceiling to avoid undercharging.
	in := int64(promptTokens) * int64(p.InputPer1KMinor)
	out := int64(completionTokens) * int64(p.OutputPer1KMinor)
	total := divCeil(in, 1000) + divCeil(out, 1000)
	return Estimate{Known: true, CostMinorUnits: total, Currency: p.Currency}
}

func divCeil(n, d int64) int64 {
	if d == 0 || n <= 0 {
		return 0
	}
	return (n + d - 1) / d
}

func (m MoneyMinor) Validate() error {
	if m < 0 || int64(m) > math.MaxInt64/2 {
		return fmt.Errorf("invalid money amount")
	}
	return nil
}
