package storage_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ai-gateway/ai-gateway/internal/storage"
	"github.com/ai-gateway/ai-gateway/internal/storage/postgres"
	"github.com/ai-gateway/ai-gateway/internal/storage/sqlite"
	_ "github.com/jackc/pgx/v5/stdlib"
)

type Store interface {
	CreateProject(context.Context, string, string) error
	ListProjects(context.Context) ([]storage.Project, error)
	CreateAPIKey(context.Context, storage.APIKey) error
	LookupAPIKey(context.Context, string) (storage.APIKey, error)
	GetAPIKeyByID(context.Context, string) (storage.APIKey, error)
	RotateAPIKey(context.Context, string, storage.APIKey) (storage.APIKey, error)
	RevokeAPIKey(context.Context, string) error
	ListAPIKeys(context.Context) ([]storage.APIKey, error)
	RecordUsage(context.Context, storage.UsageRecord) error
	UsageSummary(context.Context) (storage.UsageSummary, error)
	UsageSummaryForProject(context.Context, string) (storage.UsageSummary, error)
	ListUsageRecords(context.Context, string, int) ([]storage.UsageRecordRow, error)
	RecordTrace(context.Context, storage.TraceRecord) error
	GetTrace(context.Context, string) (storage.TraceRecord, error)
	UpsertBudgetLimit(context.Context, string, int64) error
	GetBudgetState(context.Context, string) (storage.BudgetState, error)
	ReserveBudget(context.Context, string, string, int64) error
	SettleBudget(context.Context, string, int64) error
	ReleaseBudget(context.Context, string) error
	ReconcileBudgetReservations(context.Context) (int64, error)
	ExpireBudgetReservations(context.Context, time.Duration) (int64, error)
	RecordAuditLog(context.Context, storage.AuditLog) error
	ListAuditLogs(context.Context, int) ([]storage.AuditLog, error)
	CreateProviderCredential(context.Context, storage.ProviderCredential) error
	ListProviderCredentials(context.Context, string) ([]storage.ProviderCredential, error)
	GetProviderCredentialByID(context.Context, string) (storage.ProviderCredential, error)
	GetActiveProviderCredential(context.Context, string, string) (storage.ProviderCredential, error)
	RevokeProviderCredential(context.Context, string) error
	RotateProviderCredential(context.Context, string, string, string) error
}

func runContract(t *testing.T, s Store) {
	t.Helper()
	ctx := context.Background()

	if err := s.CreateProject(ctx, "p1", "Project 1"); err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	if err := s.CreateProject(ctx, "p2", "Project 2"); err != nil {
		t.Fatalf("CreateProject p2: %v", err)
	}
	projects, err := s.ListProjects(ctx)
	if err != nil || len(projects) < 2 {
		t.Fatalf("ListProjects: %v %#v", err, projects)
	}

	if err := s.CreateAPIKey(ctx, storage.APIKey{ID: "k1", ProjectID: "p1", Name: "main", Prefix: "pref1", KeyHash: "hash1", ExpiresAt: "2099-01-01 00:00:00"}); err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}
	got, err := s.LookupAPIKey(ctx, "hash1")
	if err != nil || got.ProjectID != "p1" || got.RevokedAt != "" {
		t.Fatalf("LookupAPIKey: %v %#v", err, got)
	}
	if got.ExpiresAt == "" {
		t.Fatalf("expected expires_at persisted: %#v", got)
	}

	rot, err := s.RotateAPIKey(ctx, "k1", storage.APIKey{ID: "k2", Prefix: "pref2", KeyHash: "hash2"})
	if err != nil || rot.ProjectID != "p1" || rot.Name != "main" {
		t.Fatalf("RotateAPIKey: %v %#v", err, rot)
	}
	old, err := s.GetAPIKeyByID(ctx, "k1")
	if err != nil || old.RevokedAt == "" {
		t.Fatalf("old key should be revoked: %v %#v", err, old)
	}
	if _, err := s.LookupAPIKey(ctx, "hash2"); err != nil {
		t.Fatalf("LookupAPIKey rotated: %v", err)
	}
	if _, err := s.RotateAPIKey(ctx, "k1", storage.APIKey{ID: "k3", Prefix: "p3", KeyHash: "hash3"}); err == nil {
		t.Fatal("expected rotate revoked key to fail")
	}
	if err := s.RevokeAPIKey(ctx, "k2"); err != nil {
		t.Fatalf("RevokeAPIKey: %v", err)
	}

	if err := s.RecordUsage(ctx, storage.UsageRecord{RequestID: "r1", ProjectID: "p1", Provider: "mock", Model: "m", PromptTokens: 1, CompletionTokens: 2, TotalTokens: 3, CostMinorUnits: 7, CostKnown: true, Currency: "USD", Outcome: "success"}); err != nil {
		t.Fatalf("RecordUsage: %v", err)
	}
	if err := s.RecordUsage(ctx, storage.UsageRecord{RequestID: "r2", ProjectID: "p2", Provider: "mock", Model: "m", PromptTokens: 2, CompletionTokens: 2, TotalTokens: 4, CostMinorUnits: 0, CostKnown: false, Currency: "USD", Outcome: "success"}); err != nil {
		t.Fatalf("RecordUsage r2: %v", err)
	}
	sum, err := s.UsageSummary(ctx)
	if err != nil || sum.Requests < 2 {
		t.Fatalf("UsageSummary: %v %#v", err, sum)
	}
	if sum.CostMinorUnits != 7 {
		t.Fatalf("expected only known cost summed, got %#v", sum)
	}
	sumP1, err := s.UsageSummaryForProject(ctx, "p1")
	if err != nil {
		t.Fatalf("UsageSummaryForProject p1: %v", err)
	}
	if sumP1.Requests != 1 || sumP1.TotalTokens != 3 || sumP1.CostMinorUnits != 7 {
		t.Fatalf("unexpected p1 summary (isolation): %#v", sumP1)
	}
	sumP2, err := s.UsageSummaryForProject(ctx, "p2")
	if err != nil {
		t.Fatalf("UsageSummaryForProject p2: %v", err)
	}
	if sumP2.Requests != 1 || sumP2.TotalTokens != 4 || sumP2.CostMinorUnits != 0 {
		t.Fatalf("unexpected p2 summary (isolation): %#v", sumP2)
	}
	rows, err := s.ListUsageRecords(ctx, "p1", 100)
	if err != nil {
		t.Fatalf("ListUsageRecords: %v", err)
	}
	for _, r := range rows {
		if r.ProjectID != "p1" {
			t.Fatalf("project filter leak: %#v", r)
		}
	}
	if len(rows) != 1 || rows[0].RequestID != "r1" {
		t.Fatalf("expected only p1 record, got %#v", rows)
	}

	if err := s.RecordTrace(ctx, storage.TraceRecord{RequestID: "t1", ProjectID: "p1", Route: "default", RequestedModel: "m", Provider: "mock", Model: "m", Outcome: "success", AttemptsJSON: "[]"}); err != nil {
		t.Fatalf("RecordTrace: %v", err)
	}
	tr, err := s.GetTrace(ctx, "t1")
	if err != nil || tr.ProjectID != "p1" {
		t.Fatalf("GetTrace: %v %#v", err, tr)
	}

	if err := s.RecordAuditLog(ctx, storage.AuditLog{ID: "a1", ActorType: "admin", Action: "test", TargetType: "x", TargetID: "y", ProjectID: "p1", Metadata: "{}"}); err != nil {
		t.Fatalf("RecordAuditLog: %v", err)
	}
	logs, err := s.ListAuditLogs(ctx, 10)
	if err != nil || len(logs) < 1 {
		t.Fatalf("ListAuditLogs: %v %#v", err, logs)
	}

	if err := s.UpsertBudgetLimit(ctx, "project:p1", 100); err != nil {
		t.Fatalf("UpsertBudgetLimit: %v", err)
	}
	if err := s.ReserveBudget(ctx, "res1", "project:p1", 40); err != nil {
		t.Fatalf("ReserveBudget: %v", err)
	}
	if err := s.ReserveBudget(ctx, "res1", "project:p1", 40); err != nil {
		t.Fatalf("ReserveBudget idempotent: %v", err)
	}
	if err := s.SettleBudget(ctx, "res1", 30); err != nil {
		t.Fatalf("SettleBudget: %v", err)
	}
	if err := s.SettleBudget(ctx, "res1", 30); err != nil {
		t.Fatalf("SettleBudget idempotent: %v", err)
	}
	st, err := s.GetBudgetState(ctx, "project:p1")
	if err != nil {
		t.Fatalf("GetBudgetState: %v", err)
	}
	if st.SpentMinorUnits != 30 || st.ReservedMinorUnits != 0 {
		t.Fatalf("unexpected budget state: %#v", st)
	}

	// release path
	if err := s.ReserveBudget(ctx, "res2", "project:p1", 10); err != nil {
		t.Fatalf("ReserveBudget res2: %v", err)
	}
	if err := s.ReleaseBudget(ctx, "res2"); err != nil {
		t.Fatalf("ReleaseBudget: %v", err)
	}
	st2, _ := s.GetBudgetState(ctx, "project:p1")
	if st2.ReservedMinorUnits != 0 {
		t.Fatalf("expected no reserved after release: %#v", st2)
	}

	// unconfigured scope: no limit row means unlimited (must not error).
	if err := s.ReserveBudget(ctx, "res_unlimited", "project:no-limit", 999); err != nil {
		t.Fatalf("ReserveBudget unconfigured scope should be allowed: %v", err)
	}
	if err := s.SettleBudget(ctx, "res_unlimited", 999); err != nil {
		t.Fatalf("SettleBudget unconfigured scope: %v", err)
	}
	stNoLimit, err := s.GetBudgetState(ctx, "project:no-limit")
	if err != nil {
		t.Fatalf("GetBudgetState unconfigured scope: %v", err)
	}
	if stNoLimit.SpentMinorUnits != 999 || stNoLimit.ReservedMinorUnits != 0 {
		t.Fatalf("unexpected unconfigured-scope budget state: %#v", stNoLimit)
	}

	// provider credentials (encrypted values stored as given; encryption happens above store)
	if err := s.CreateProviderCredential(ctx, storage.ProviderCredential{ID: "cred1", ProjectID: "p1", Provider: "openai", Name: "main", EncryptedValue: "enc:v1:cipher", KeyVersion: "v1"}); err != nil {
		t.Fatalf("CreateProviderCredential: %v", err)
	}
	creds, err := s.ListProviderCredentials(ctx, "p1")
	if err != nil || len(creds) != 1 {
		t.Fatalf("ListProviderCredentials: %v %#v", err, creds)
	}
	if creds[0].EncryptedValue != "enc:v1:cipher" {
		t.Fatalf("encrypted value mismatch: %#v", creds[0])
	}
	active, err := s.GetActiveProviderCredential(ctx, "p1", "openai")
	if err != nil || active.ID != "cred1" {
		t.Fatalf("GetActiveProviderCredential: %v %#v", err, active)
	}
	// Cross-tenant isolation: project p2 must not see or resolve p1 credentials.
	credsP2, err := s.ListProviderCredentials(ctx, "p2")
	if err != nil {
		t.Fatalf("ListProviderCredentials p2: %v", err)
	}
	for _, c := range credsP2 {
		if c.ProjectID == "p1" {
			t.Fatalf("credential isolation leak: p2 listed p1 credential: %#v", c)
		}
	}
	if _, err := s.GetActiveProviderCredential(ctx, "p2", "openai"); err == nil {
		t.Fatal("expected no active credential for other project")
	}
	if err := s.RotateProviderCredential(ctx, "cred1", "enc:v2:cipher2", "v2"); err != nil {
		t.Fatalf("RotateProviderCredential: %v", err)
	}
	rotated, err := s.GetProviderCredentialByID(ctx, "cred1")
	if err != nil || rotated.KeyVersion != "v2" || rotated.EncryptedValue != "enc:v2:cipher2" {
		t.Fatalf("rotated cred: %v %#v", err, rotated)
	}
	if err := s.RevokeProviderCredential(ctx, "cred1"); err != nil {
		t.Fatalf("RevokeProviderCredential: %v", err)
	}
	if _, err := s.GetActiveProviderCredential(ctx, "p1", "openai"); err == nil {
		t.Fatal("expected no active credential after revoke")
	}
}

func runConcurrentReservations(t *testing.T, s Store) {
	t.Helper()
	ctx := context.Background()
	if err := s.CreateProject(ctx, "pc", "PC"); err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	if err := s.UpsertBudgetLimit(ctx, "project:pc", 100); err != nil {
		t.Fatalf("UpsertBudgetLimit: %v", err)
	}
	var wg sync.WaitGroup
	ok := 0
	var mu sync.Mutex
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := "cres_" + time.Now().Format("150405.000000000") + "_" + string(rune('a'+i))
			err := s.ReserveBudget(ctx, id, "project:pc", 10)
			if err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	st, err := s.GetBudgetState(ctx, "project:pc")
	if err != nil {
		t.Fatalf("GetBudgetState: %v", err)
	}
	if st.ReservedMinorUnits > 100 {
		t.Fatalf("over-reserved: %#v ok=%d", st, ok)
	}
	if ok > 10 {
		t.Fatalf("too many reservations succeeded: %d state=%#v", ok, st)
	}
}

func TestSQLiteContract(t *testing.T) {
	dsn := t.TempDir() + "/contract.db"
	s, err := sqlite.Open(dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer s.Close()
	runContract(t, s)
}

func TestSQLiteConcurrentReservations(t *testing.T) {
	dsn := t.TempDir() + "/contract2.db"
	s, err := sqlite.Open(dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer s.Close()
	runConcurrentReservations(t, s)
}

func openPostgresTestStore(t *testing.T) *postgres.Store {
	t.Helper()
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_DSN not set")
	}
	// Derive an admin DSN by swapping the database name to "postgres", and a unique test DB.
	// Supports DSNs like .../aigw?sslmode=disable or .../aigw_test?sslmode=disable.
	base := dsn
	q := ""
	if i := strings.Index(base, "?"); i >= 0 {
		q = base[i:]
		base = base[:i]
	}
	slash := strings.LastIndex(base, "/")
	if slash < 0 {
		t.Fatalf("TEST_POSTGRES_DSN must include database name: %s", dsn)
	}
	adminDSN := base[:slash+1] + "postgres" + q
	dbName := "aigw_test_" + strings.ReplaceAll(fmt.Sprintf("%d", time.Now().UnixNano()), "-", "")
	testDSN := base[:slash+1] + dbName + q

	admin, err := sql.Open("pgx", adminDSN)
	if err != nil {
		t.Fatalf("open admin: %v", err)
	}
	defer admin.Close()
	if _, err := admin.ExecContext(context.Background(), `CREATE DATABASE `+dbName); err != nil {
		t.Fatalf("create db: %v", err)
	}
	s, err := postgres.Open(testDSN)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() {
		_ = s.Close()
		admin2, err := sql.Open("pgx", adminDSN)
		if err == nil {
			_, _ = admin2.ExecContext(context.Background(), `DROP DATABASE IF EXISTS `+dbName+` WITH (FORCE)`)
			_ = admin2.Close()
		}
	})
	return s
}

func TestPostgresContract(t *testing.T) {
	s := openPostgresTestStore(t)
	runContract(t, s)
}

func TestPostgresConcurrentReservations(t *testing.T) {
	s := openPostgresTestStore(t)
	runConcurrentReservations(t, s)
}
