package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultIsValid(t *testing.T) {
	cfg := Default()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("default config should be valid: %v", err)
	}
}

func TestLoadExpandsEnv(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cfg.yaml")
	content := `server:
  host: 127.0.0.1
  port: 8080
providers:
  mock:
    type: mock
    model: ${MOCK_MODEL}
routes:
  default:
    strategy: priority
    targets:
      - provider: mock
        model: ${MOCK_MODEL}
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MOCK_MODEL", "mock-test")
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Providers["mock"].Model != "mock-test" {
		t.Fatalf("expected env-expanded model, got %q", cfg.Providers["mock"].Model)
	}
	if cfg.Routes["default"].Targets[0].Model != "mock-test" {
		t.Fatalf("expected env-expanded route model, got %q", cfg.Routes["default"].Targets[0].Model)
	}
}

func TestValidateRejectsUnknownProviderRef(t *testing.T) {
	cfg := Default()
	cfg.Routes["default"] = RouteConfig{Strategy: "priority", Targets: []RouteTarget{{Provider: "nope", Model: "m"}}}
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected validation error")
	}
}

func TestValidateRejectsMissingAPIKeyForOpenAI(t *testing.T) {
	cfg := Default()
	cfg.Providers["openai"] = ProviderConfig{Type: "openai"}
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected validation error")
	}
}

func TestValidateRejectsUnsupportedMode(t *testing.T) {
	cfg := Default()
	cfg.Server.Mode = "weird"
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected validation error")
	}
}
