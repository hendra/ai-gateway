package pricing

import "testing"

func TestEstimateUnknown(t *testing.T) {
	r := New()
	e := r.Estimate("openai", "gpt-x", 100, 50)
	if e.Known {
		t.Fatal("expected unknown")
	}
	if e.Reason != "price_not_configured" {
		t.Fatalf("reason=%q", e.Reason)
	}
	if e.CostMinorUnits != 0 {
		t.Fatalf("unknown price must not produce nonzero cost: %d", e.CostMinorUnits)
	}
}

func TestEstimateNilRegistry(t *testing.T) {
	var r *Registry
	e := r.Estimate("openai", "gpt-x", 100, 50)
	if e.Known {
		t.Fatal("expected unknown")
	}
	if e.Reason != "pricing_not_configured" {
		t.Fatalf("reason=%q", e.Reason)
	}
}

func TestEstimateKnown(t *testing.T) {
	r := New()
	r.Set(ModelPrice{Provider: "openai", Model: "gpt-x", InputPer1KMinor: 10, OutputPer1KMinor: 20, Currency: "USD"})
	e := r.Estimate("openai", "gpt-x", 1000, 500)
	if !e.Known {
		t.Fatal("expected known")
	}
	// 1000/1000*10 + 500/1000*20 = 10 + 10 = 20
	if e.CostMinorUnits != 20 {
		t.Fatalf("cost=%d", e.CostMinorUnits)
	}
	if e.Currency != "USD" {
		t.Fatalf("currency=%q", e.Currency)
	}
}

func TestEstimateRoundsUp(t *testing.T) {
	r := New()
	r.Set(ModelPrice{Provider: "p", Model: "m", InputPer1KMinor: 1, OutputPer1KMinor: 1, Currency: "USD"})
	e := r.Estimate("p", "m", 1, 1)
	if e.CostMinorUnits != 2 { // ceil(1/1000)+ceil(1/1000)=1+1
		t.Fatalf("cost=%d", e.CostMinorUnits)
	}
}

func TestEstimateUnknownDoesNotPretendZeroPrice(t *testing.T) {
	r := New()
	// no price configured
	e := r.Estimate("p", "m", 1000000, 1000000)
	if e.Known {
		t.Fatal("expected unknown")
	}
	// explicit: unknown, not a known zero-cost estimate
	if e.Reason == "" {
		t.Fatal("expected reason")
	}
}
