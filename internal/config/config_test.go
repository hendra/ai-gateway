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

func TestValidateRejectsNegativeRateLimitAndConcurrency(t *testing.T) {
	cfg := Default()
	cfg.Server.RateLimitRPM = -1
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected validation error")
	}
	cfg = Default()
	cfg.Server.MaxConcurrency = -1
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected validation error")
	}
	cfg = Default()
	cfg.Storage.RedisDB = -1
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected validation error")
	}
}

func TestValidatePricingValid(t *testing.T) {
	cfg := Default()
	cfg.Pricing = []PricingConfig{{Provider: "mock", Model: "mock-model", InputPer1KMinor: 10, OutputPer1KMinor: 20, Currency: "usd"}}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidatePricingRejectsNegative(t *testing.T) {
	cfg := Default()
	cfg.Pricing = []PricingConfig{{Provider: "mock", Model: "mock-model", InputPer1KMinor: -1, OutputPer1KMinor: 0, Currency: "USD"}}
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected validation error")
	}
}

func TestValidatePricingRejectsDuplicate(t *testing.T) {
	cfg := Default()
	cfg.Pricing = []PricingConfig{
		{Provider: "mock", Model: "mock-model", InputPer1KMinor: 1, OutputPer1KMinor: 1, Currency: "USD"},
		{Provider: "Mock", Model: "MOCK-MODEL", InputPer1KMinor: 2, OutputPer1KMinor: 2, Currency: "USD"},
	}
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected validation error")
	}
}

func TestLoadNormalizesPricingCurrency(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cfg.yaml")
	content := `providers:
  mock:
    type: mock
    model: mock-model
routes:
  default:
    strategy: priority
    targets:
      - provider: mock
        model: mock-model
pricing:
  - provider: " mock "
    model: " mock-model "
    input_per_1k_minor: 1
    output_per_1k_minor: 2
    currency: ""
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(cfg.Pricing) != 1 {
		t.Fatalf("pricing len=%d", len(cfg.Pricing))
	}
	p := cfg.Pricing[0]
	if p.Provider != "mock" || p.Model != "mock-model" || p.Currency != "USD" {
		t.Fatalf("unexpected pricing: %+v", p)
	}
}

func TestValidateBudgetRequiresLimitsWhenEnabled(t *testing.T) {
	cfg := Default()
	cfg.Budgets.Enabled = true
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected validation error")
	}
}

func TestValidateBudgetAcceptsProjectLimit(t *testing.T) {
	cfg := Default()
	cfg.Budgets.Enabled = true
	cfg.Budgets.ProjectLimitsMinorUnits = map[string]int64{"p1": 1000}
	cfg.Budgets.ReservePerRequestMinorUnit = 10
	if err := cfg.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestValidateRejectsMetadataBaseURL(t *testing.T) {
	cfg := Default()
	cfg.Providers["bad"] = ProviderConfig{Type: "compatible", BaseURL: "http://169.254.169.254/latest/meta-data/"}
	cfg.Routes["r"] = RouteConfig{Strategy: "priority", Targets: []RouteTarget{{Provider: "bad", Model: "m"}}}
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected validation error")
	}
}

func TestValidateAllowsOllamaLoopback(t *testing.T) {
	cfg := Default()
	cfg.Providers["ollama"] = ProviderConfig{Type: "ollama", BaseURL: "http://127.0.0.1:11434/v1", Model: "llama3"}
	cfg.Routes["r"] = RouteConfig{Strategy: "priority", Targets: []RouteTarget{{Provider: "ollama", Model: "llama3"}}}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestModelAllowedDefaultsAllowAll(t *testing.T) {
	cfg := Default()
	if !cfg.ModelAllowed("default") {
		t.Fatal("expected model to be allowed by default")
	}
}

func TestModelAllowedBlockedWins(t *testing.T) {
	cfg := Default()
	cfg.Access.AllowedModels = []string{"default"}
	cfg.Access.BlockedModels = []string{"default"}
	if cfg.ModelAllowed("default") {
		t.Fatal("blocked model should be denied")
	}
}

func TestModelAllowedAllowlist(t *testing.T) {
	cfg := Default()
	cfg.Access.AllowedModels = []string{"gpt-4o-mini"}
	if cfg.ModelAllowed("default") {
		t.Fatal("unlisted model should be denied when allowlist is set")
	}
	if !cfg.ModelAllowed("GPT-4O-MINI") {
		t.Fatal("allowlist match should be case-insensitive")
	}
}

func TestLoadNormalizesAccessLists(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cfg.yaml")
	content := `providers:
  mock:
    type: mock
    model: mock-model
routes:
  default:
    strategy: priority
    targets:
      - provider: mock
        model: mock-model
access:
  allowed_models: [" default ", "DEFAULT", "gpt-4o-mini"]
  blocked_models: [" bad "]
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(cfg.Access.AllowedModels) != 2 {
		t.Fatalf("expected deduped allowlist, got %#v", cfg.Access.AllowedModels)
	}
	if len(cfg.Access.BlockedModels) != 1 || cfg.Access.BlockedModels[0] != "bad" {
		t.Fatalf("unexpected blocked list: %#v", cfg.Access.BlockedModels)
	}
}

func TestProjectAccessPolicyModelAndProvider(t *testing.T) {
	cfg := Default()
	cfg.Access.BlockedModels = []string{"blocked-global"}
	cfg.Access.Projects = map[string]ProjectAccessPolicy{
		"p1": {AllowedModels: []string{"m1"}, AllowedProviders: []string{"prov1"}},
		"p2": {BlockedProviders: []string{"prov2"}},
	}
	applyDefaults(&cfg)
	if cfg.ModelAllowedForProject("p1", "m1") != true {
		t.Fatal("p1 should allow m1")
	}
	if cfg.ModelAllowedForProject("p1", "m2") != false {
		t.Fatal("p1 should block m2")
	}
	if cfg.ModelAllowedForProject("p2", "m2") != true {
		t.Fatal("p2 inherits global allow")
	}
	if cfg.ModelAllowedForProject("p2", "blocked-global") != false {
		t.Fatal("global block applies")
	}
	if cfg.ProviderAllowedForProject("p1", "prov1") != true {
		t.Fatal("p1 allows prov1")
	}
	if cfg.ProviderAllowedForProject("p1", "prov2") != false {
		t.Fatal("p1 blocks prov2")
	}
	if cfg.ProviderAllowedForProject("p2", "prov2") != false {
		t.Fatal("p2 blocks prov2")
	}
	if cfg.ProviderAllowedForProject("p2", "prov1") != true {
		t.Fatal("p2 allows prov1")
	}
	if cfg.ProviderAllowedForProject("", "prov2") != true {
		t.Fatal("empty project allows by default")
	}
}

func TestTelemetryOTELValidation(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	t.Setenv("OTEL_SERVICE_NAME", "")
	cfg := Default()
	cfg.Telemetry.OTEL.Enabled = true
	cfg.Telemetry.OTEL.Endpoint = "localhost:4318"
	applyDefaults(&cfg)
	if err := cfg.Validate(); err != nil {
		t.Fatalf("expected valid otel config: %v", err)
	}

	bad := Default()
	bad.Telemetry.OTEL.Enabled = true
	bad.Telemetry.OTEL.Endpoint = "not a valid endpoint"
	applyDefaults(&bad)
	bad.Telemetry.OTEL.Endpoint = "not a valid endpoint"
	if err := bad.Validate(); err == nil {
		t.Fatalf("expected invalid endpoint error")
	}

	urlCfg := Default()
	urlCfg.Telemetry.OTEL.Enabled = true
	urlCfg.Telemetry.OTEL.Endpoint = "http://collector:4318"
	applyDefaults(&urlCfg)
	if err := urlCfg.Validate(); err != nil {
		t.Fatalf("expected valid URL endpoint: %v", err)
	}
}

func TestTelemetryOTELEnvFallback(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://collector:4318/v1/traces")
	t.Setenv("OTEL_SERVICE_NAME", "my-gateway")
	cfg := Default()
	cfg.Telemetry.OTEL.Enabled = true
	applyDefaults(&cfg)
	if cfg.Telemetry.OTEL.Endpoint != "http://collector:4318/v1/traces" {
		t.Fatalf("endpoint=%q", cfg.Telemetry.OTEL.Endpoint)
	}
	if cfg.Telemetry.OTEL.ServiceName != "my-gateway" {
		t.Fatalf("service_name=%q", cfg.Telemetry.OTEL.ServiceName)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}
}
