package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
)

type Encryptor struct {
	gcm     cipher.AEAD
	version string
}

func New(masterKey []byte) (*Encryptor, error) {
	return NewVersioned("v1", masterKey)
}

func NewVersioned(version string, masterKey []byte) (*Encryptor, error) {
	if strings.TrimSpace(version) == "" {
		return nil, errors.New("key version is required")
	}
	if len(masterKey) != 32 {
		return nil, fmt.Errorf("master key must be 32 bytes")
	}
	block, err := aes.NewCipher(masterKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Encryptor{gcm: gcm, version: version}, nil
}

func DecodeMasterKey(raw string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("master key is empty")
	}
	b, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		b, err = base64.RawStdEncoding.DecodeString(raw)
		if err != nil {
			return nil, fmt.Errorf("master key must be base64-encoded 32 bytes: %w", err)
		}
	}
	if len(b) != 32 {
		return nil, fmt.Errorf("master key must decode to 32 bytes, got %d", len(b))
	}
	return b, nil
}

func (e *Encryptor) Version() string { return e.version }

// Encrypt encrypts plaintext and binds it to aad (additional authenticated data).
// The returned value is versioned: "<version>:<base64(nonce||ciphertext)>".
func (e *Encryptor) Encrypt(plaintext string, aad []byte) (string, error) {
	nonce := make([]byte, e.gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ct := e.gcm.Seal(nonce, nonce, []byte(plaintext), aad)
	return e.version + ":" + base64.StdEncoding.EncodeToString(ct), nil
}

func (e *Encryptor) Decrypt(encoded string, aad []byte) (string, error) {
	ver, payload, ok := strings.Cut(strings.TrimSpace(encoded), ":")
	if !ok {
		// Backward compat for unversioned payloads (version assumed v1)
		ver = e.version
		payload = strings.TrimSpace(encoded)
	}
	if ver != e.version {
		return "", fmt.Errorf("unsupported key version %q", ver)
	}
	raw, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return "", fmt.Errorf("decode ciphertext: %w", err)
	}
	ns := e.gcm.NonceSize()
	if len(raw) < ns {
		return "", errors.New("ciphertext too short")
	}
	nonce, ct := raw[:ns], raw[ns:]
	pt, err := e.gcm.Open(nil, nonce, ct, aad)
	if err != nil {
		return "", errors.New("decrypt failed")
	}
	return string(pt), nil
}

type Keyring struct {
	active *Encryptor
	older  map[string]*Encryptor
}

func NewKeyring(active *Encryptor, older ...*Encryptor) (*Keyring, error) {
	if active == nil {
		return nil, errors.New("active encryptor is required")
	}
	kr := &Keyring{active: active, older: map[string]*Encryptor{}}
	for _, e := range older {
		if e == nil {
			continue
		}
		if e.version == active.version {
			return nil, fmt.Errorf("duplicate key version %q", e.version)
		}
		kr.older[e.version] = e
	}
	return kr, nil
}

func (k *Keyring) Encrypt(plaintext string, aad []byte) (string, error) {
	return k.active.Encrypt(plaintext, aad)
}

func (k *Keyring) Decrypt(encoded string, aad []byte) (string, error) {
	ver, _, ok := strings.Cut(strings.TrimSpace(encoded), ":")
	if !ok {
		ver = k.active.version
	}
	if ver == k.active.version {
		return k.active.Decrypt(encoded, aad)
	}
	e, ok := k.older[ver]
	if !ok {
		return "", fmt.Errorf("unsupported key version %q", ver)
	}
	return e.Decrypt(encoded, aad)
}

func (k *Keyring) ActiveVersion() string { return k.active.version }
