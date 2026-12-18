package service

import (
	"testing"

	"mfncanvas/internal/model"
)

func TestValidateEnabledStorageProviderTypes(t *testing.T) {
	if err := validateEnabledStorageProviderTypes([]model.StorageProvider{
		{Type: model.StorageProviderTypeS3, Enabled: true},
	}); err != nil {
		t.Fatalf("single S3 provider should be allowed: %v", err)
	}
	if err := validateEnabledStorageProviderTypes([]model.StorageProvider{
		{Type: model.StorageProviderTypeS3, Enabled: true},
		{Type: model.StorageProviderTypeS3, Enabled: true},
	}); err == nil {
		t.Fatal("two enabled object stores should be rejected")
	}
	if err := validateEnabledStorageProviderTypes([]model.StorageProvider{
		{Type: "webdav", Enabled: true},
	}); err == nil {
		t.Fatal("WebDAV should be rejected")
	}
	if err := validateEnabledStorageProviderTypes([]model.StorageProvider{{Type: "unknown"}}); err == nil {
		t.Fatal("unknown provider type should be rejected")
	}
}

func TestStorageProviderConfigured(t *testing.T) {
	if !storageProviderConfigured(model.StorageProvider{
		Type: model.StorageProviderTypeS3, Endpoint: "https://s3.example.com", Bucket: "media", AccessKeyID: "key", SecretAccessKey: "secret",
	}) {
		t.Fatal("complete S3 provider should be configured")
	}
	s3 := normalizeStorageProvider(model.StorageProvider{
		Type: model.StorageProviderTypeS3, Endpoint: "https://s3.example.com",
	})
	if s3.PathPrefix != "mfncanvas" {
		t.Fatalf("S3 default path prefix = %q, want mfncanvas", s3.PathPrefix)
	}
	if storageProviderConfigured(model.StorageProvider{
		Type: model.StorageProviderTypeS3, Endpoint: "https://s3.example.com",
	}) {
		t.Fatal("S3 provider without credentials should be incomplete")
	}
}
