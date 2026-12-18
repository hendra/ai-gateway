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
}
