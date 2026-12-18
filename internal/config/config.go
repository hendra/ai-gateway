package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Server    ServerConfig              `yaml:"server"`
	Storage   StorageConfig             `yaml:"storage"`
	Auth      AuthConfig                `yaml:"auth"`
	Providers map[string]ProviderConfig `yaml:"providers"`
	Routes    map[string]RouteConfig    `yaml:"routes"`
	Pricing   []PricingConfig           `yaml:"pricing"`
	Budgets   BudgetsConfig             `yaml:"budgets"`
	Logging   LoggingConfig             `yaml:"logging"`
}

type PricingConfig struct {
	Provider         string `yaml:"provider"`
	Model            string `yaml:"model"`
	InputPer1KMinor  int64  `yaml:"input_per_1k_minor"`
	OutputPer1KMinor int64  `yaml:"output_per_1k_minor"`
	Currency         string `yaml:"currency"`
}

type BudgetsConfig struct {
	Enabled                    bool             `yaml:"enabled"`
	Currency                   string           `yaml:"currency"`
	GlobalLimitMinorUnits      int64            `yaml:"global_limit_minor_units"`
	ReservePerRequestMinorUnit int64            `yaml:"reserve_per_request_minor_units"`
	ProjectLimitsMinorUnits    map[string]int64 `yaml:"project_limits"`
}

type AuthConfig struct {
	Enabled bool     `yaml:"enabled"`
	APIKeys []string `yaml:"api_keys"`
}

type ServerConfig struct {
	Host         string        `yaml:"host"`
	Port         int           `yaml:"port"`
	Mode         string        `yaml:"mode"`
	ReadTimeout  time.Duration `yaml:"read_timeout"`
	WriteTimeout time.Duration `yaml:"write_timeout"`
	RateLimitRPM int           `yaml:"rate_limit_rpm"`
}

type StorageConfig struct {
	Driver string `yaml:"driver"`
	DSN    string `yaml:"dsn"`
}

type ProviderConfig struct {
	Type      string `yaml:"type"`
	APIKey    string `yaml:"api_key"`
	BaseURL   string `yaml:"base_url"`
	Model     string `yaml:"model"`
	Scenario  string `yaml:"scenario"`
	LatencyMS int    `yaml:"latency_ms"`
}

type RouteConfig struct {
	Strategy string        `yaml:"strategy"`
	Targets  []RouteTarget `yaml:"targets"`
}

type RouteTarget struct {
	Provider string `yaml:"provider"`
	Model    string `yaml:"model"`
	Weight   int    `yaml:"weight"`
}

type LoggingConfig struct {
	Level string `yaml:"level"`
}

func Default() Config {
	return Config{
		Server: ServerConfig{
			Host:         "127.0.0.1",
			Port:         8080,
			Mode:         "standalone",
			ReadTimeout:  30 * time.Second,
			WriteTimeout: 120 * time.Second,
		},
		Storage: StorageConfig{Driver: "sqlite", DSN: "ai-gateway.db"},
		Providers: map[string]ProviderConfig{
			"mock": {Type: "mock", Model: "mock-model"},
		},
		Routes: map[string]RouteConfig{
			"default": {Strategy: "priority", Targets: []RouteTarget{{Provider: "mock", Model: "mock-model"}}},
		},
		Logging: LoggingConfig{Level: "info"},
	}
}

func Load(path string) (Config, error) {
	cfg := Default()
	b, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	expanded := os.ExpandEnv(string(b))
	if err := yaml.Unmarshal([]byte(expanded), &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}
	applyDefaults(&cfg)
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func applyDefaults(cfg *Config) {
	d := Default()
	if cfg.Server.Host == "" {
		cfg.Server.Host = d.Server.Host
	}
	if cfg.Server.Port == 0 {
		cfg.Server.Port = d.Server.Port
	}
	if cfg.Server.Mode == "" {
		cfg.Server.Mode = d.Server.Mode
	}
	if cfg.Server.ReadTimeout == 0 {
		cfg.Server.ReadTimeout = d.Server.ReadTimeout
	}
	if cfg.Server.WriteTimeout == 0 {
		cfg.Server.WriteTimeout = d.Server.WriteTimeout
	}
	if cfg.Storage.Driver == "" {
		cfg.Storage.Driver = d.Storage.Driver
	}
	if cfg.Storage.DSN == "" {
		cfg.Storage.DSN = d.Storage.DSN
	}
	if cfg.Logging.Level == "" {
		cfg.Logging.Level = d.Logging.Level
	}
	for i := range cfg.Pricing {
		cfg.Pricing[i].Provider = strings.TrimSpace(cfg.Pricing[i].Provider)
		cfg.Pricing[i].Model = strings.TrimSpace(cfg.Pricing[i].Model)
		cfg.Pricing[i].Currency = strings.ToUpper(strings.TrimSpace(cfg.Pricing[i].Currency))
		if cfg.Pricing[i].Currency == "" {
			cfg.Pricing[i].Currency = "USD"
		}
	}
	cfg.Budgets.Currency = strings.ToUpper(strings.TrimSpace(cfg.Budgets.Currency))
	if cfg.Budgets.Currency == "" {
		cfg.Budgets.Currency = "USD"
	}
	for k, v := range cfg.Budgets.ProjectLimitsMinorUnits {
		nk := strings.TrimSpace(k)
		if nk != k {
			delete(cfg.Budgets.ProjectLimitsMinorUnits, k)
			cfg.Budgets.ProjectLimitsMinorUnits[nk] = v
		}
	}
}

func (c Config) Validate() error {
	var errs []string
	if c.Server.Port < 1 || c.Server.Port > 65535 {
		errs = append(errs, "server.port must be between 1 and 65535")
	}
	switch c.Server.Mode {
	case "standalone", "distributed":
	default:
		errs = append(errs, "server.mode must be standalone or distributed")
	}
	switch c.Storage.Driver {
	case "sqlite", "postgres":
	default:
		errs = append(errs, "storage.driver must be sqlite or postgres")
	}
	if c.Server.Mode == "standalone" && c.Storage.Driver != "sqlite" {
		errs = append(errs, "standalone mode requires sqlite storage")
	}
	if len(c.Providers) == 0 {
		errs = append(errs, "at least one provider is required")
	}
	for name, p := range c.Providers {
		if name == "" {
			errs = append(errs, "provider name cannot be empty")
		}
		switch p.Type {
		case "mock", "openai", "anthropic", "gemini", "ollama", "compatible":
		default:
			errs = append(errs, fmt.Sprintf("provider %q has unsupported type %q", name, p.Type))
		}
		if p.Type == "openai" && strings.TrimSpace(p.APIKey) == "" {
			errs = append(errs, fmt.Sprintf("provider %q requires api_key", name))
		}
		if p.Type == "compatible" && strings.TrimSpace(p.BaseURL) == "" {
			errs = append(errs, fmt.Sprintf("provider %q requires base_url", name))
		}
	}
	if len(c.Routes) == 0 {
		errs = append(errs, "at least one route is required")
	}
	for name, r := range c.Routes {
		if len(r.Targets) == 0 {
			errs = append(errs, fmt.Sprintf("route %q must have at least one target", name))
			continue
		}
		for i, t := range r.Targets {
			if _, ok := c.Providers[t.Provider]; !ok {
				errs = append(errs, fmt.Sprintf("route %q target %d references unknown provider %q", name, i, t.Provider))
			}
			if strings.TrimSpace(t.Model) == "" {
				errs = append(errs, fmt.Sprintf("route %q target %d requires model", name, i))
			}
		}
		switch r.Strategy {
		case "", "priority", "round_robin", "weighted":
		default:
			errs = append(errs, fmt.Sprintf("route %q has unsupported strategy %q", name, r.Strategy))
		}
	}
	if c.Auth.Enabled && len(c.Auth.APIKeys) == 0 {
		errs = append(errs, "auth.enabled is true but no auth.api_keys configured")
	}
	seenPrices := map[string]struct{}{}
	for i, p := range c.Pricing {
		provider := strings.TrimSpace(p.Provider)
		model := strings.TrimSpace(p.Model)
		if provider == "" {
			errs = append(errs, fmt.Sprintf("pricing[%d].provider is required", i))
		}
		if model == "" {
			errs = append(errs, fmt.Sprintf("pricing[%d].model is required", i))
		}
		if p.InputPer1KMinor < 0 || p.OutputPer1KMinor < 0 {
			errs = append(errs, fmt.Sprintf("pricing[%d] prices must be non-negative", i))
		}
		cur := strings.TrimSpace(p.Currency)
		if cur == "" {
			cur = "USD"
		}
		if len(cur) != 3 {
			errs = append(errs, fmt.Sprintf("pricing[%d].currency must be a 3-letter code", i))
		}
		k := strings.ToLower(provider) + "::" + strings.ToLower(model)
		if provider != "" && model != "" {
			if _, exists := seenPrices[k]; exists {
				errs = append(errs, fmt.Sprintf("pricing[%d] duplicates provider/model %s/%s", i, provider, model))
			}
			seenPrices[k] = struct{}{}
		}
	}
	if c.Budgets.GlobalLimitMinorUnits < 0 {
		errs = append(errs, "budgets.global_limit_minor_units must be non-negative")
	}
	if c.Budgets.ReservePerRequestMinorUnit < 0 {
		errs = append(errs, "budgets.reserve_per_request_minor_units must be non-negative")
	}
	if strings.TrimSpace(c.Budgets.Currency) == "" {
		currency := "USD"
		_ = currency
	} else if len(strings.TrimSpace(c.Budgets.Currency)) != 3 {
		errs = append(errs, "budgets.currency must be a 3-letter code")
	}
	for pid, lim := range c.Budgets.ProjectLimitsMinorUnits {
		if strings.TrimSpace(pid) == "" {
			errs = append(errs, "budgets.project_limits has empty project id")
		}
		if lim < 0 {
			errs = append(errs, fmt.Sprintf("budgets.project_limits[%s] must be non-negative", pid))
		}
	}
	if c.Budgets.Enabled && c.Budgets.GlobalLimitMinorUnits == 0 && len(c.Budgets.ProjectLimitsMinorUnits) == 0 {
		errs = append(errs, "budgets.enabled is true but no budget limits are configured")
	}
	if len(errs) > 0 {
		return errors.New("config validation failed: " + strings.Join(errs, "; "))
	}
	return nil
}

func (c Config) ListenAddr() string {
	return fmt.Sprintf("%s:%d", c.Server.Host, c.Server.Port)
}
