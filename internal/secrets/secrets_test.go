package secrets

import "testing"

func TestEncryptDecryptRoundTrip(t *testing.T) {
	key := make([]byte, 32)
	for i := range key { key[i] = byte(i) }
	e, err := New(key)
	if err != nil { t.Fatalf("New: %v", err) }
	ct, err := e.Encrypt("sk-test-secret")
	if err != nil { t.Fatalf("Encrypt: %v", err) }
	if ct == "sk-test-secret" { t.Fatal("ciphertext should not equal plaintext") }
	pt, err := e.Decrypt(ct)
	if err != nil { t.Fatalf("Decrypt: %v", err) }
	if pt != "sk-test-secret" { t.Fatalf("pt=%q", pt) }
}

func TestDecryptWrongKeyFails(t *testing.T) {
	key1 := make([]byte, 32)
	key2 := make([]byte, 32)
	key2[0] = 1
	e1, _ := New(key1)
	e2, _ := New(key2)
	ct, _ := e1.Encrypt("secret")
	if _, err := e2.Decrypt(ct); err == nil { t.Fatal("expected error") }
}

func TestDecodeMasterKey(t *testing.T) {
	_, err := DecodeMasterKey("")
	if err == nil { t.Fatal("expected error") }
	_, err = DecodeMasterKey("not-base64!!")
	if err == nil { t.Fatal("expected error") }
}
