package storage

type UsageRecord struct {
	RequestID        string
	ProjectID        string
	Provider         string
	Model            string
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
	CostMinorUnits   int64
	CostKnown        bool
	Currency         string
	Outcome          string
	Simulated        bool
}

type TraceRecord struct {
	RequestID      string
	ProjectID      string
	Route          string
	RequestedModel string
	Provider       string
	Model          string
	Outcome        string
	AttemptsJSON   string
}

type UsageSummary struct {
	Requests         int64 `json:"requests"`
	PromptTokens     int64 `json:"prompt_tokens"`
	CompletionTokens int64 `json:"completion_tokens"`
	TotalTokens      int64 `json:"total_tokens"`
	CostMinorUnits   int64 `json:"estimated_cost_minor_units"`
	PricedRequests   int64 `json:"priced_requests"`
	UnpricedRequests int64 `json:"unpriced_requests"`
}

type UsageRecordRow struct {
	RequestID        string `json:"request_id"`
	ProjectID        string `json:"project_id"`
	Provider         string `json:"provider"`
	Model            string `json:"model"`
	PromptTokens     int64  `json:"prompt_tokens"`
	CompletionTokens int64  `json:"completion_tokens"`
	TotalTokens      int64  `json:"total_tokens"`
	CostMinorUnits   int64  `json:"estimated_cost_minor_units"`
	CostKnown        bool   `json:"cost_known"`
	Currency         string `json:"currency"`
	Outcome          string `json:"outcome"`
	Simulated        bool   `json:"simulated"`
	CreatedAt        string `json:"created_at"`
}

type APIKey struct {
	ID        string
	ProjectID string
	Name      string
	Prefix    string
	KeyHash   string
	CreatedAt string
	RevokedAt string
	ExpiresAt string
}

type Project struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
}

type AuditLog struct {
	ID         string `json:"id"`
	ActorType  string `json:"actor_type"`
	ActorID    string `json:"actor_id"`
	Action     string `json:"action"`
	TargetType string `json:"target_type"`
	TargetID   string `json:"target_id"`
	ProjectID  string `json:"project_id"`
	Metadata   string `json:"metadata_json"`
	CreatedAt  string `json:"created_at"`
}

type BudgetState struct {
	Scope              string `json:"scope"`
	LimitMinorUnits    int64  `json:"limit_minor_units"`
	SpentMinorUnits    int64  `json:"spent_minor_units"`
	ReservedMinorUnits int64  `json:"reserved_minor_units"`
}

type ProviderCredential struct {
	ID             string `json:"id"`
	ProjectID      string `json:"project_id"`
	Provider       string `json:"provider"`
	Name           string `json:"name"`
	EncryptedValue string `json:"-"`
	KeyVersion     string `json:"key_version"`
	CreatedAt      string `json:"created_at"`
	UpdatedAt      string `json:"updated_at"`
	RevokedAt      string `json:"revoked_at,omitempty"`
}
