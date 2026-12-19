package credentials

import (
	"context"
	"errors"
	"testing"

	"github.com/ai-gateway/ai-gateway/internal/secrets"
	"github.com/ai-gateway/ai-gateway/internal/storage"
)

type fakeStore struct {
	byID   map[string]storage.ProviderCredential
	active map[string]storage.ProviderCredential
}

func newFakeStore() *fakeStore {
	return &fakeStore{byID: map[string]storage.ProviderCredential{}, active: map[string]storage.ProviderCredential{}}
}
func (s *fakeStore) CreateProviderCredential(_ context.Context, c storage.ProviderCredential) error {
	s.byID[c.ID] = c
	s.active[c.ProjectID+"|"+c.Provider] = c
	return nil
}
func (s *fakeStore) ListProviderCredentials(_ context.Context, projectID string) ([]storage.ProviderCredential, error) {
	out := []storage.ProviderCredential{}
	for _, c := range s.byID {
		if c.ProjectID == projectID {
			out = append(out, c)
		}
	}
	return out, nil
}
func (s *fakeStore) GetProviderCredentialByID(_ context.Context, id string) (storage.ProviderCredential, error) {
	c, ok := s.byID[id]
	if !ok {
		return storage.ProviderCredential{}, errors.New("not found")
	}
	return c, nil
}
func (s *fakeStore) GetActiveProviderCredential(_ context.Context, projectID, provider string) (storage.ProviderCredential, error) {
	c, ok := s.active[projectID+"|"+provider]
	if !ok || c.RevokedAt != "" {
		return storage.ProviderCredential{}, errors.New("not found")
	}
	return c, nil
}
func (s *fakeStore) RevokeProviderCredential(_ context.Context, id string) error {
	c, ok := s.byID[id]
	if !ok {
		return errors.New("not found")
	}
	c.RevokedAt = "2026-01-01 00:00:00"
	s.byID[id] = c
	delete(s.active, c.ProjectID+"|"+c.Provider)
	return nil
}
func (s *fakeStore) RotateProviderCredential(_ context.Context, id, encryptedValue, keyVersion string) error {
	c, ok := s.byID[id]
	if !ok {
		return errors.New("not found")
	}
	c.EncryptedValue = encryptedValue
	c.KeyVersion = keyVersion
	s.byID[id] = c
	s.active[c.ProjectID+"|"+c.Provider] = c
	return nil
}

func TestManagerLifecycleAndNoPlaintext(t *testing.T) {
	key, err := secrets.DecodeMasterKey("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=") // 32 bytes base64
	if err != nil {
		// fallback: make raw 32-byte key
		key = []byte("0123456789abcdef0123456789abcdef")
	}
	active, err := secrets.NewVersioned("v1", key)
	if err != nil {
		t.Fatalf("NewVersioned: %v", err)
	}
	kr, err := secrets.NewKeyring(active)
	if err != nil {
		t.Fatalf("NewKeyring: %v", err)
	}
	store := newFakeStore()
	m := NewManager(store, kr)
	ctx := context.Background()

	info, err := m.Create(ctx, "p1", "openai", "main", "sk-secret-123")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if info.ID == "" || info.KeyVersion != "v1" {
		t.Fatalf("unexpected info: %#v", info)
	}
	stored := store.byID[info.ID]
	if stored.EncryptedValue == "sk-secret-123" || stored.EncryptedValue == "" {
		t.Fatalf("plaintext stored or empty: %#v", stored)
	}

	secret, err := m.Resolve(ctx, "p1", "openai")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if secret != "sk-secret-123" {
		t.Fatalf("wrong secret: %q", secret)
	}

	key2 := []byte("abcdef0123456789abcdef0123456789")
	active2, err := secrets.NewVersioned("v2", key2)
	if err != nil {
		t.Fatalf("NewVersioned v2: %v", err)
	}
	kr2, err := secrets.NewKeyring(active2, active)
	if err != nil {
		t.Fatalf("NewKeyring v2: %v", err)
	}
	m.keyring = kr2
	rot, err := m.Rotate(ctx, info.ID, "sk-rotated-456")
	if err != nil {
		t.Fatalf("Rotate: %v", err)
	}
	if rot.KeyVersion != "v2" {
		t.Fatalf("expected v2, got %#v", rot)
	}
	secret2, err := m.Resolve(ctx, "p1", "openai")
	if err != nil {
		t.Fatalf("Resolve rotated: %v", err)
	}
	if secret2 != "sk-rotated-456" {
		t.Fatalf("wrong rotated secret: %q", secret2)
	}

	list, err := m.List(ctx, "p1")
	if err != nil || len(list) != 1 {
		t.Fatalf("List: %v %#v", err, list)
	}
	if list[0].Name != "main" || list[0].ProjectID != "p1" {
		t.Fatalf("unexpected list item: %#v", list[0])
	}

	if err := m.Revoke(ctx, info.ID); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if _, err := m.Resolve(ctx, "p1", "openai"); err == nil {
		t.Fatal("expected resolve to fail after revoke")
	}
}

func TestManagerCrossProjectResolveDenied(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	active, _ := secrets.NewVersioned("v1", key)
	kr, _ := secrets.NewKeyring(active)
	store := newFakeStore()
	m := NewManager(store, kr)
	ctx := context.Background()
	if _, err := m.Create(ctx, "p1", "openai", "main", "sk-secret-123"); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := m.Resolve(ctx, "p2", "openai"); err == nil {
		t.Fatal("expected cross-project resolve to fail")
	}
}
