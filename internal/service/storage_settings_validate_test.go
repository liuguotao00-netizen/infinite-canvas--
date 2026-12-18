package service

import (
	"strings"
	"testing"

	"mfncanvas/internal/model"
)

func TestValidateServerPublicBaseURL(t *testing.T) {
	if err := validateServerPublicBaseURL(""); err == nil {
		t.Fatal("empty base url should be rejected")
	}
	if err := validateServerPublicBaseURL("https://user:pass@canvas.example.com"); err == nil {
		t.Fatal("userinfo should be rejected")
	}
	if err := validateServerPublicBaseURL("https://canvas.example.com/api"); err == nil {
		t.Fatal("/api suffix should be rejected")
	}
	if err := validateServerPublicBaseURL("http://192.168.1.10:8080"); err != nil {
		t.Fatalf("lan http address should pass: %v", err)
	}
}

func TestValidateEnabledStorageDraft(t *testing.T) {
	base := model.StorageProvider{
		Vendor: model.StorageVendorS3, Type: model.StorageProviderTypeS3, S3Preset: "aws",
		Endpoint: "https://s3.us-east-1.amazonaws.com", Region: "us-east-1", Bucket: "media",
		AccessKeyID: "AKID", SecretAccessKey: "SECRET",
	}
	if err := validateEnabledStorageDraft(base); err != nil {
		t.Fatalf("valid provider rejected: %v", err)
	}
	invalidVendor := base
	invalidVendor.Vendor = "webdav"
	if err := validateEnabledStorageDraft(invalidVendor); err == nil {
		t.Fatal("unknown vendor should be rejected")
	}
	invalidPreset := base
	invalidPreset.S3Preset = "minio"
	if err := validateEnabledStorageDraft(invalidPreset); err == nil {
		t.Fatal("unknown s3 preset should be rejected")
	}
	invalidEndpoint := base
	invalidEndpoint.Endpoint = "https://s3.us-east-1.amazonaws.com/bucket"
	if err := validateEnabledStorageDraft(invalidEndpoint); err == nil {
		t.Fatal("endpoint with path should be rejected")
	}
}

func TestStorageSecretsEncryptionAndMasking(t *testing.T) {
	provider := model.StorageProvider{Type: model.StorageProviderTypeS3, SecretAccessKey: "secret-key", SessionToken: "session-token"}
	encrypted, err := encryptStorageProviderSecrets(provider)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(encrypted.SecretAccessKey, encryptedSecretPrefix) || !strings.HasPrefix(encrypted.SessionToken, encryptedSecretPrefix) {
		t.Fatalf("secrets not encrypted: %#v", encrypted)
	}
	if strings.Contains(encrypted.SecretAccessKey, "secret-key") {
		t.Fatal("plaintext secret leaked")
	}
	decrypted := decryptStorageProviderSecrets(encrypted)
	if decrypted.SecretAccessKey != "secret-key" || decrypted.SessionToken != "session-token" {
		t.Fatalf("decrypt mismatch: %#v", decrypted)
	}
	if _, err := decryptStorageSecret(encryptedSecretPrefix + "broken"); err == nil {
		t.Fatal("broken ciphertext should return error")
	}
	if _, err := decryptStorageSecret("legacy-plaintext"); err == nil {
		t.Fatal("legacy plaintext ciphertext should be rejected")
	}
	masked := hidePrivateAPIKeys(model.Settings{Private: model.PrivateSetting{Storage: model.PrivateStorageSetting{
		Providers: []model.StorageProvider{decrypted},
	}}})
	maskedProvider := masked.Private.Storage.Providers[0]
	if maskedProvider.SecretAccessKey != "" || maskedProvider.SessionToken != "" || !maskedProvider.HasSecretAccessKey || !maskedProvider.HasSessionToken {
		t.Fatalf("masked provider = %#v", maskedProvider)
	}
}

func TestDefaultPathPrefixAndAllowPrivateProxy(t *testing.T) {
	normalized := normalizePrivateStorageSetting(model.PrivateStorageSetting{})
	if normalized.AllowPrivateProxy == nil || !*normalized.AllowPrivateProxy {
		t.Fatal("allowPrivateProxy should default to true")
	}
	provider := normalizeStorageProvider(model.StorageProvider{Type: model.StorageProviderTypeS3})
	if provider.PathPrefix != "mfncanvas" {
		t.Fatalf("path prefix = %q", provider.PathPrefix)
	}
}
