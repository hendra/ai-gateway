package telemetry

import (
	"context"
	"testing"
)

func TestInitDisabledReturnsNoop(t *testing.T) {
	setup, err := Init(context.Background(), OTELConfig{Enabled: false})
	if err != nil {
		t.Fatalf("Init disabled: %v", err)
	}
	if setup.TracerProvider == nil {
		t.Fatalf("expected tracer provider")
	}
	if setup.Shutdown == nil {
		t.Fatalf("expected shutdown func")
	}
	if err := setup.Shutdown(context.Background()); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	tr := Tracer(setup.TracerProvider)
	if tr == nil {
		t.Fatalf("expected tracer")
	}
	_, span := tr.Start(context.Background(), "test")
	span.End()
}

func TestInitEnabledRequiresEndpoint(t *testing.T) {
	_, err := Init(context.Background(), OTELConfig{Enabled: true})
	if err == nil {
		t.Fatalf("expected error")
	}
}
