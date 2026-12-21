package secret

import (
	"strings"
	"testing"

	"mfncanvas/internal/platform/config"
)

func TestEncryptForRoundTripTamperAndLegacyRejection(t *testing.T) {
	prev := config.Cfg
	t.Cleanup(func() { config.Cfg = prev })
	config.Cfg.DataEncryptKey = "test-data-encrypt-key"

	cipherText, err := EncryptFor(DomainCanvasShareToken, "sensitive-value")
	if err != nil {
		t.Fatalf("EncryptFor error = %v", err)
	}
	if !strings.HasPrefix(cipherText, CipherPrefix) || CipherPrefix != "enc:v1:" {
		t.Fatalf("ciphertext missing %q prefix: %s", CipherPrefix, cipherText)
	}
	plain, err := DecryptFor(DomainCanvasShareToken, cipherText)
	if err != nil || plain != "sensitive-value" {
		t.Fatalf("DecryptFor = %q, %v", plain, err)
	}
	if _, err := DecryptFor(DomainStorageProviderSecret, cipherText); err == nil {
		t.Fatal("cross-domain decryption must fail")
	}
	raw := []byte(cipherText)
	mid := len(raw) / 2
	if raw[mid] == 'A' {
		raw[mid] = 'B'
	} else {
		raw[mid] = 'A'
	}
	if _, err := DecryptFor(DomainCanvasShareToken, string(raw)); err == nil {
		t.Fatal("expected tampered ciphertext to fail")
	}
	if _, err := DecryptFor(DomainCanvasShareToken, strings.TrimPrefix(cipherText, CipherPrefix)); err == nil {
		t.Fatal("expected unprefixed legacy ciphertext to be rejected")
	}
}

func TestEmptyEncryptionKeyIsRejectedWithoutJWTSecretFallback(t *testing.T) {
	prev := config.Cfg
	t.Cleanup(func() { config.Cfg = prev })
	config.Cfg.DataEncryptKey = ""
	config.Cfg.JWTSecret = "jwt-secret-must-not-be-used"

	if _, err := EncryptFor(DomainStorageProviderSecret, "value"); err == nil {
		t.Fatal("empty DATA_ENCRYPT_KEY must not fall back to JWT_SECRET")
	}
	if _, err := SignKey("public-resource-sign"); err == nil {
		t.Fatal("empty DATA_ENCRYPT_KEY must reject signing key derivation")
	}
}

func TestDomainSeparation(t *testing.T) {
	prev := config.Cfg
	t.Cleanup(func() { config.Cfg = prev })
	config.Cfg.DataEncryptKey = "test-data-encrypt-key"

	keyA, err := SignKey("public-resource-sign")
	if err != nil {
		t.Fatal(err)
	}
	keyB, err := SignKey("fingerprint-hmac")
	if err != nil {
		t.Fatal(err)
	}
	if string(keyA) == string(keyB) {
		t.Fatal("different domains must derive different keys")
	}
	hmacA1, err := HMAC("a", []byte("payload"))
	if err != nil {
		t.Fatal(err)
	}
	hmacA2, err := HMAC("a", []byte("payload"))
	if err != nil {
		t.Fatal(err)
	}
	hmacB, err := HMAC("b", []byte("payload"))
	if err != nil {
		t.Fatal(err)
	}
	if hmacA1 != hmacA2 {
		t.Fatal("HMAC must be deterministic")
	}
	if hmacA1 == hmacB {
		t.Fatal("different domains must not share HMAC output")
	}
}
