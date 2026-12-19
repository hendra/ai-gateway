package secrets

import "testing"

func TestEncryptDecryptRoundTrip(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}
	e, err := New(key)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	aad := []byte("project:p1|provider:openai|cred:c1")
	ct, err := e.Encrypt("sk-test-secret", aad)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if ct == "sk-test-secret" {
		t.Fatal("ciphertext should not equal plaintext")
	}
	pt, err := e.Decrypt(ct, aad)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if pt != "sk-test-secret" {
		t.Fatalf("pt=%q", pt)
	}
}

func TestDecryptWrongKeyFails(t *testing.T) {
	key1 := make([]byte, 32)
	key2 := make([]byte, 32)
	key2[0] = 1
	e1, _ := New(key1)
	e2, _ := New(key2)
	ct, _ := e1.Encrypt("secret", []byte("aad"))
	if _, err := e2.Decrypt(ct, []byte("aad")); err == nil {
		t.Fatal("expected error")
	}
}

func TestDecryptWrongAADFails(t *testing.T) {
	key := make([]byte, 32)
	e, _ := New(key)
	ct, _ := e.Encrypt("secret", []byte("aad1"))
	if _, err := e.Decrypt(ct, []byte("aad2")); err == nil {
		t.Fatal("expected error")
	}
}

func TestKeyringDecryptsOldVersion(t *testing.T) {
	k1 := make([]byte, 32)
	k2 := make([]byte, 32)
	k2[0] = 9
	old, _ := NewVersioned("v1", k1)
	active, _ := NewVersioned("v2", k2)
	kr, err := NewKeyring(active, old)
	if err != nil {
		t.Fatalf("NewKeyring: %v", err)
	}
	ct, err := old.Encrypt("secret", []byte("aad"))
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	pt, err := kr.Decrypt(ct, []byte("aad"))
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if pt != "secret" {
		t.Fatalf("pt=%q", pt)
	}
}

func TestDecodeMasterKey(t *testing.T) {
	_, err := DecodeMasterKey("")
	if err == nil {
		t.Fatal("expected error")
	}
	_, err = DecodeMasterKey("not-base64!!")
	if err == nil {
		t.Fatal("expected error")
	}
}
