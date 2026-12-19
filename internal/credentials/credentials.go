package credentials

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/ai-gateway/ai-gateway/internal/secrets"
	"github.com/ai-gateway/ai-gateway/internal/storage"
)

type Store interface {
	CreateProviderCredential(context.Context, storage.ProviderCredential) error
	ListProviderCredentials(context.Context, string) ([]storage.ProviderCredential, error)
	GetProviderCredentialByID(context.Context, string) (storage.ProviderCredential, error)
	GetActiveProviderCredential(context.Context, string, string) (storage.ProviderCredential, error)
	RevokeProviderCredential(context.Context, string) error
	RotateProviderCredential(context.Context, string, string, string) error
}

type Manager struct {
	store   Store
	keyring *secrets.Keyring
}

type Info struct {
	ID         string `json:"id"`
	ProjectID  string `json:"project_id"`
	Provider   string `json:"provider"`
	Name       string `json:"name"`
	KeyVersion string `json:"key_version"`
	CreatedAt  string `json:"created_at"`
	UpdatedAt  string `json:"updated_at"`
	RevokedAt  string `json:"revoked_at,omitempty"`
}

func NewManager(store Store, keyring *secrets.Keyring) *Manager {
	return &Manager{store: store, keyring: keyring}
}

func aad(projectID, provider, credID string) []byte {
	return []byte("project=" + projectID + "|provider=" + strings.ToLower(strings.TrimSpace(provider)) + "|cred=" + credID)
}

func newID() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "cred_" + hex.EncodeToString(b), nil
}

func (m *Manager) Create(ctx context.Context, projectID, provider, name, secret string) (Info, error) {
	if m == nil || m.store == nil || m.keyring == nil {
		return Info{}, fmt.Errorf("credential manager not configured")
	}
	projectID = strings.TrimSpace(projectID)
	provider = strings.TrimSpace(provider)
	name = strings.TrimSpace(name)
	if projectID == "" || provider == "" || name == "" || strings.TrimSpace(secret) == "" {
		return Info{}, fmt.Errorf("project_id, provider, name, and secret are required")
	}
	id, err := newID()
	if err != nil {
		return Info{}, err
	}
	enc, err := m.keyring.Encrypt(secret, aad(projectID, provider, id))
	if err != nil {
		return Info{}, err
	}
	rec := storage.ProviderCredential{ID: id, ProjectID: projectID, Provider: provider, Name: name, EncryptedValue: enc, KeyVersion: m.keyring.ActiveVersion()}
	if err := m.store.CreateProviderCredential(ctx, rec); err != nil {
		return Info{}, err
	}
	return Info{ID: id, ProjectID: projectID, Provider: provider, Name: name, KeyVersion: rec.KeyVersion, CreatedAt: time.Now().UTC().Format("2006-01-02 15:04:05"), UpdatedAt: time.Now().UTC().Format("2006-01-02 15:04:05")}, nil
}

func (m *Manager) List(ctx context.Context, projectID string) ([]Info, error) {
	if m == nil || m.store == nil {
		return nil, fmt.Errorf("credential manager not configured")
	}
	items, err := m.store.ListProviderCredentials(ctx, strings.TrimSpace(projectID))
	if err != nil {
		return nil, err
	}
	out := make([]Info, 0, len(items))
	for _, c := range items {
		out = append(out, Info{ID: c.ID, ProjectID: c.ProjectID, Provider: c.Provider, Name: c.Name, KeyVersion: c.KeyVersion, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt, RevokedAt: c.RevokedAt})
	}
	return out, nil
}

func (m *Manager) Rotate(ctx context.Context, id, secret string) (Info, error) {
	if m == nil || m.store == nil || m.keyring == nil {
		return Info{}, fmt.Errorf("credential manager not configured")
	}
	if strings.TrimSpace(secret) == "" {
		return Info{}, fmt.Errorf("secret is required")
	}
	c, err := m.store.GetProviderCredentialByID(ctx, id)
	if err != nil {
		return Info{}, err
	}
	enc, err := m.keyring.Encrypt(secret, aad(c.ProjectID, c.Provider, c.ID))
	if err != nil {
		return Info{}, err
	}
	if err := m.store.RotateProviderCredential(ctx, c.ID, enc, m.keyring.ActiveVersion()); err != nil {
		return Info{}, err
	}
	c.KeyVersion = m.keyring.ActiveVersion()
	c.UpdatedAt = time.Now().UTC().Format("2006-01-02 15:04:05")
	return Info{ID: c.ID, ProjectID: c.ProjectID, Provider: c.Provider, Name: c.Name, KeyVersion: c.KeyVersion, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt, RevokedAt: c.RevokedAt}, nil
}

func (m *Manager) Revoke(ctx context.Context, id string) error {
	if m == nil || m.store == nil {
		return fmt.Errorf("credential manager not configured")
	}
	return m.store.RevokeProviderCredential(ctx, id)
}

func (m *Manager) Resolve(ctx context.Context, projectID, provider string) (string, error) {
	if m == nil || m.store == nil || m.keyring == nil {
		return "", fmt.Errorf("credential manager not configured")
	}
	c, err := m.store.GetActiveProviderCredential(ctx, strings.TrimSpace(projectID), strings.TrimSpace(provider))
	if err != nil {
		return "", err
	}
	return m.keyring.Decrypt(c.EncryptedValue, aad(c.ProjectID, c.Provider, c.ID))
}
