package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Server    ServerConfig              `yaml:"server"`
	Storage   StorageConfig             `yaml:"storage"`
	Auth      AuthConfig                `yaml:"auth"`
	Admin     AdminConfig               `yaml:"admin"`
	Security  SecurityConfig            `yaml:"security"`
	Access    AccessConfig              `yaml:"access"`
	Providers map[string]ProviderConfig `yaml:"providers"`
	Routes    map[string]RouteConfig    `yaml:"routes"`
	Pricing   []PricingConfig           `yaml:"pricing"`
	Budgets   BudgetsConfig             `yaml:"budgets"`
	Telemetry TelemetryConfig           `yaml:"telemetry"`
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
	ReservationTTLSec          int              `yaml:"reservation_ttl_sec"`
	ProjectLimitsMinorUnits    map[string]int64 `yaml:"project_limits"`
}

type AuthConfig struct {
	Enabled bool     `yaml:"enabled"`
	APIKeys []string `yaml:"api_keys"`
}

type AdminConfig struct {
	Token string `yaml:"token"`
}

type SecurityConfig struct {
	MasterKey                      string `yaml:"master_key"`
	MasterKeyVersion               string `yaml:"master_key_version"`
	AllowGlobalProviderCredentials *bool  `yaml:"allow_global_provider_credentials"`
}

type AccessConfig struct {
	AllowedModels []string                       `yaml:"allowed_models"`
	BlockedModels []string                       `yaml:"blocked_models"`
	Projects      map[string]ProjectAccessPolicy `yaml:"projects"`
}

type ProjectAccessPolicy struct {
	AllowedModels    []string `yaml:"allowed_models"`
	BlockedModels    []string `yaml:"blocked_models"`
	AllowedProviders []string `yaml:"allowed_providers"`
	BlockedProviders []string `yaml:"blocked_providers"`
}

type ServerConfig struct {
	Host           string        `yaml:"host"`
	Port           int           `yaml:"port"`
	Mode           string        `yaml:"mode"`
	ReadTimeout    time.Duration `yaml:"read_timeout"`
	WriteTimeout   time.Duration `yaml:"write_timeout"`
	RateLimitRPM   int           `yaml:"rate_limit_rpm"`
	MaxConcurrency int           `yaml:"max_concurrency"`
}

type StorageConfig struct {
	Driver        string `yaml:"driver"`
	DSN           string `yaml:"dsn"`
	RedisAddr     string `yaml:"redis_addr"`
	RedisPassword string `yaml:"redis_password"`
	RedisDB       int    `yaml:"redis_db"`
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

type TelemetryConfig struct {
	OTEL OTELConfig `yaml:"otel"`
}

type OTELConfig struct {
	Enabled     bool   `yaml:"enabled"`
	Endpoint    string `yaml:"endpoint"`
	Insecure    bool   `yaml:"insecure"`
	ServiceName string `yaml:"service_name"`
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
	cfg.Telemetry.OTEL.Endpoint = strings.TrimSpace(cfg.Telemetry.OTEL.Endpoint)
	cfg.Telemetry.OTEL.ServiceName = strings.TrimSpace(cfg.Telemetry.OTEL.ServiceName)
	if cfg.Telemetry.OTEL.ServiceName == "" {
		if v := strings.TrimSpace(os.Getenv("OTEL_SERVICE_NAME")); v != "" {
			cfg.Telemetry.OTEL.ServiceName = v
		} else {
			cfg.Telemetry.OTEL.ServiceName = "ai-gateway"
		}
	}
	if cfg.Telemetry.OTEL.Enabled && cfg.Telemetry.OTEL.Endpoint == "" {
		if v := strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")); v != "" {
			cfg.Telemetry.OTEL.Endpoint = v
		} else {
			cfg.Telemetry.OTEL.Endpoint = "localhost:4318"
		}
	}
	cfg.Access.AllowedModels = normalizeStringList(cfg.Access.AllowedModels)
	cfg.Access.BlockedModels = normalizeStringList(cfg.Access.BlockedModels)
	if cfg.Access.Projects != nil {
		norm := make(map[string]ProjectAccessPolicy, len(cfg.Access.Projects))
		for k, v := range cfg.Access.Projects {
			k = strings.TrimSpace(k)
			if k == "" {
				continue
			}
			v.AllowedModels = normalizeStringList(v.AllowedModels)
			v.BlockedModels = normalizeStringList(v.BlockedModels)
			v.AllowedProviders = normalizeStringList(v.AllowedProviders)
			v.BlockedProviders = normalizeStringList(v.BlockedProviders)
			norm[k] = v
		}
		cfg.Access.Projects = norm
	}
	cfg.Security.MasterKey = strings.TrimSpace(cfg.Security.MasterKey)
	cfg.Security.MasterKeyVersion = strings.TrimSpace(cfg.Security.MasterKeyVersion)
	if cfg.Security.MasterKeyVersion == "" {
		cfg.Security.MasterKeyVersion = "v1"
	}

	if cfg.Security.AllowGlobalProviderCredentials == nil {
		v := true
		cfg.Security.AllowGlobalProviderCredentials = &v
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
	if cfg.Budgets.ReservationTTLSec == 0 {
		cfg.Budgets.ReservationTTLSec = 600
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
	if c.Server.RateLimitRPM < 0 {
		errs = append(errs, "server.rate_limit_rpm must be non-negative")
	}
	if c.Server.MaxConcurrency < 0 {
		errs = append(errs, "server.max_concurrency must be non-negative")
	}
	if c.Storage.RedisDB < 0 {
		errs = append(errs, "storage.redis_db must be non-negative")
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
		if strings.TrimSpace(p.BaseURL) != "" {
			if err := validateProviderBaseURL(p.Type, p.BaseURL); err != nil {
				errs = append(errs, fmt.Sprintf("provider %q base_url: %v", name, err))
			}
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
	if c.Budgets.ReservationTTLSec < 0 {
		errs = append(errs, "budgets.reservation_ttl_sec must be non-negative")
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
	if c.Telemetry.OTEL.Enabled {
		ep := strings.TrimSpace(c.Telemetry.OTEL.Endpoint)
		if ep == "" {
			errs = append(errs, "telemetry.otel.endpoint is required when telemetry.otel.enabled is true")
		} else if strings.Contains(ep, "://") {
			u, err := url.Parse(ep)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || strings.TrimSpace(u.Host) == "" {
				errs = append(errs, "telemetry.otel.endpoint must be host:port or http(s) URL")
			}
		} else if _, _, err := net.SplitHostPort(ep); err != nil {
			// allow host without port? otlptracehttp expects endpoint; be strict.
			errs = append(errs, "telemetry.otel.endpoint must be host:port or http(s) URL")
		}
	}
	if len(errs) > 0 {
		return errors.New("config validation failed: " + strings.Join(errs, "; "))
	}
	return nil
}

func (c Config) ListenAddr() string {
	return fmt.Sprintf("%s:%d", c.Server.Host, c.Server.Port)
}

func normalizeStringList(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	seen := map[string]struct{}{}
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		k := strings.ToLower(v)
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, v)
	}
	return out
}

func (c Config) ModelAllowed(model string) bool {
	return c.ModelAllowedForProject("", model)
}

func (c Config) ModelAllowedForProject(projectID, model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	if m == "" {
		return false
	}
	for _, b := range c.Access.BlockedModels {
		if strings.ToLower(b) == m {
			return false
		}
	}
	if p, ok := c.Access.Projects[strings.TrimSpace(projectID)]; ok && strings.TrimSpace(projectID) != "" {
		for _, b := range p.BlockedModels {
			if strings.ToLower(b) == m {
				return false
			}
		}
		if len(p.AllowedModels) > 0 {
			allowed := false
			for _, a := range p.AllowedModels {
				if strings.ToLower(a) == m {
					allowed = true
					break
				}
			}
			if !allowed {
				return false
			}
		}
	}
	if len(c.Access.AllowedModels) == 0 {
		return true
	}
	for _, a := range c.Access.AllowedModels {
		if strings.ToLower(a) == m {
			return true
		}
	}
	return false
}

func (c Config) ProviderAllowedForProject(projectID, provider string) bool {
	prov := strings.TrimSpace(provider)
	if prov == "" {
		return false
	}
	if strings.TrimSpace(projectID) == "" {
		return true
	}
	p, ok := c.Access.Projects[strings.TrimSpace(projectID)]
	if !ok {
		return true
	}
	for _, b := range p.BlockedProviders {
		if b == prov {
			return false
		}
	}
	if len(p.AllowedProviders) == 0 {
		return true
	}
	for _, a := range p.AllowedProviders {
		if a == prov {
			return true
		}
	}
	return false
}

func validateProviderBaseURL(providerType, raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("scheme must be http or https")
	}
	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("host is required")
	}
	lowerHost := strings.ToLower(host)
	if lowerHost == "metadata.google.internal" || strings.HasSuffix(lowerHost, ".internal") && providerType != "ollama" {
		// block common metadata/internal names for non-local providers
		return fmt.Errorf("host is not allowed")
	}
	ip := net.ParseIP(host)
	if ip != nil {
		if isBlockedIP(ip) {
			// allow loopback only for ollama/compatible local development
			if isLoopback(ip) && (providerType == "ollama" || providerType == "compatible" || providerType == "openai") {
				// loopback is allowed for local dev providers
			} else {
				return fmt.Errorf("IP address is not allowed")
			}
		}
	}
	if scheme == "http" {
		if isLoopbackHost(host) && (providerType == "ollama" || providerType == "compatible" || providerType == "mock" || providerType == "openai") {
			return nil
		}
		// allow plain http only for explicit local loopback
		return fmt.Errorf("http is allowed only for localhost/loopback endpoints")
	}
	return nil
}

func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "localhost" || h == "::1" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func isLoopback(ip net.IP) bool {
	return ip != nil && ip.IsLoopback()
}

func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsLinkLocalMulticast() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	// RFC1918 / private / metadata ranges
	privateCIDRs := []string{
		"10.0.0.0/8",
		"172.16.0.0/12",
		"192.168.0.0/16",
		"169.254.0.0/16",
		"100.64.0.0/10",
		"fc00::/7",
		"fe80::/10",
	}
	for _, cidr := range privateCIDRs {
		_, n, err := net.ParseCIDR(cidr)
		if err == nil && n.Contains(ip) {
			return true
		}
	}
	return false
}
