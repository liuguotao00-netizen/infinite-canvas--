package service

import (
	"strings"
	"testing"
	"time"

	storagedto "mfncanvas/internal/modules/storage/dto"
	"mfncanvas/internal/platform/database"
)

func TestStorageNormalizationAndValidationInStorageModule(t *testing.T) {
	if err := ValidateEnabledStorageProviderTypes([]storagedto.StorageProvider{{Type: storagedto.StorageProviderTypeS3, Enabled: true}}); err != nil {
		t.Fatalf("single S3 provider: %v", err)
	}
	if err := ValidateEnabledStorageProviderTypes([]storagedto.StorageProvider{{Type: "webdav", Enabled: true}}); err == nil {
		t.Fatal("webdav must be rejected")
	}
	if err := ValidateEnabledStorageProviderTypes([]storagedto.StorageProvider{
		{Type: storagedto.StorageProviderTypeS3, Enabled: true}, {Type: storagedto.StorageProviderTypeS3, Enabled: true},
	}); err == nil {
		t.Fatal("two enabled providers must be rejected")
	}
	if !StorageProviderConfigured(storagedto.StorageProvider{Type: "s3", Endpoint: "https://s3.example", Bucket: "media", AccessKeyID: "k", SecretAccessKey: "s"}) {
		t.Fatal("complete provider must be configured")
	}
	if StorageProviderConfigured(storagedto.StorageProvider{Type: "s3", Endpoint: "https://s3.example"}) {
		t.Fatal("provider without credentials must be incomplete")
	}
	s3 := NormalizeStorageProvider(storagedto.StorageProvider{Type: "s3", Endpoint: "https://s3.example"})
	if s3.PathPrefix != "mfncanvas" || s3.Region != "auto" {
		t.Fatalf("normalized provider = %#v", s3)
	}
	settings := NormalizePrivateStorageSetting(storagedto.PrivateStorageSetting{})
	if settings.AllowPrivateProxy == nil || *settings.AllowPrivateProxy {
		t.Fatal("allowPrivateProxy must default false")
	}
	if settings.OffloadEnabled == nil || !*settings.OffloadEnabled || settings.CapacityLimitBytes <= 0 || settings.LocalOffloadBudgetBytes <= 0 {
		t.Fatalf("storage defaults = %#v", settings)
	}
	if settings.Mode != "server_local" || settings.CapacityCheck.Cron == "" || settings.CapacityCheck.Enabled == nil {
		t.Fatalf("storage defaults = %#v", settings)
	}
}

func TestStorageValidationURLAndTicketRules(t *testing.T) {
	withTestEncryptionKey(t)
	if err := ValidateServerPublicBaseURL(""); err == nil {
		t.Fatal("empty base url must be rejected")
	}
	if err := ValidateServerPublicBaseURL("https://user:pass@site.example"); err == nil {
		t.Fatal("userinfo must be rejected")
	}
	if err := ValidateServerPublicBaseURL("https://site.example/api"); err == nil {
		t.Fatal("/api suffix must be rejected")
	}
	provider := storagedto.StorageProvider{
		Vendor: storagedto.StorageVendorS3, Type: storagedto.StorageProviderTypeS3, S3Preset: "aws",
		Endpoint: "https://s3.us-east-1.amazonaws.com", Region: "us-east-1", Bucket: "media",
		AccessKeyID: "AKID", SecretAccessKey: "SECRET",
	}
	if err := ValidateEnabledStorageDraft(provider); err != nil {
		t.Fatalf("valid provider rejected: %v", err)
	}
	invalidVendor := provider
	invalidVendor.Vendor = "webdav"
	if err := ValidateEnabledStorageDraft(invalidVendor); err == nil {
		t.Fatal("unknown vendor must fail")
	}
	invalidEndpoint := provider
	invalidEndpoint.Endpoint = "https://s3.us-east-1.amazonaws.com/bucket"
	if err := ValidateEnabledStorageDraft(invalidEndpoint); err == nil {
		t.Fatal("endpoint with path must fail")
	}
	now := time.Now().UTC()
	ticket := IssueStorageTestTicket(provider, "site.example", now)
	if !ValidateStorageTestTicket(provider, ticket, now.Add(time.Minute), "site.example") {
		t.Fatal("fresh ticket with matching host must be valid")
	}
	if ValidateStorageTestTicket(provider, ticket, now.Add(time.Minute), "other.example") {
		t.Fatal("ticket must bind host")
	}
	if ValidateStorageTestTicket(provider, ticket, now.Add(StorageTestTicketTTL+time.Minute), "site.example") {
		t.Fatal("expired ticket must be rejected")
	}
	changed := provider
	changed.SecretAccessKey = "OTHER"
	if ValidateStorageTestTicket(changed, ticket, now) {
		t.Fatal("ticket must bind provider digest")
	}
	if ValidateStorageTestTicket(provider, ticket+"x", now) {
		t.Fatal("tampered ticket must be rejected")
	}
	provider.TestTicket = ticket
	if !StorageProviderTestMatches(provider, now, "site.example") {
		t.Fatal("provider ticket must match normalized provider and host")
	}
}

func TestStorageSettingsEncryptionAndAdminViewMasking(t *testing.T) {
	withTestEncryptionKey(t)
	provider := storagedto.StorageProvider{Type: storagedto.StorageProviderTypeS3, SecretAccessKey: "secret-key", SessionToken: "session-token"}
	encrypted, err := EncryptStorageProviderSecrets(provider)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(encrypted.SecretAccessKey, EncryptedSecretPrefix) || !strings.HasPrefix(encrypted.SessionToken, EncryptedSecretPrefix) {
		t.Fatalf("secrets not encrypted: %#v", encrypted)
	}
	if strings.Contains(encrypted.SecretAccessKey, "secret-key") {
		t.Fatal("plaintext secret leaked")
	}
	decrypted := DecryptStorageProviderSecrets(encrypted)
	if decrypted.SecretAccessKey != "secret-key" || decrypted.SessionToken != "session-token" {
		t.Fatalf("decrypt mismatch: %#v", decrypted)
	}
	if _, err := DecryptStorageSecret(EncryptedSecretPrefix + "broken"); err == nil {
		t.Fatal("broken ciphertext should return error")
	}
	if _, err := DecryptStorageSecret("legacy-plaintext"); err == nil {
		t.Fatal("legacy plaintext ciphertext should be rejected")
	}
	masked := adminStorageProviderViewFromModel(decrypted)
	if masked.SecretAccessKey != "" || masked.SessionToken != "" || masked.TestTicket != "" || !masked.HasSecretAccessKey || !masked.HasSessionToken {
		t.Fatalf("masked provider = %#v", masked)
	}
	broken := adminStorageProviderViewFromModel(storagedto.StorageProvider{
		SecretAccessKey: "secret-key", SessionToken: "session-token", SecretError: "decrypt failed",
	})
	if broken.SecretAccessKey != "" || broken.SessionToken != "" || broken.HasSecretAccessKey || broken.HasSessionToken {
		t.Fatalf("provider with secret error must hide flags: %#v", broken)
	}
}

func TestSaveAdminStorageSettingsRoundTripAndPreserveSecret(t *testing.T) {
	store := database.OpenTestDB(t)
	svc := NewService(store, ServiceDeps{})
	now := time.Now().UTC()
	provider := storagedto.StorageProvider{
		ID: "p1", Name: "s3", Vendor: storagedto.StorageVendorS3, Type: storagedto.StorageProviderTypeS3,
		S3Preset: "aws", Endpoint: "https://s3.us-east-1.amazonaws.com", Region: "us-east-1", Bucket: "media",
		AccessKeyID: "AKID", SecretAccessKey: "SECRET", PathPrefix: "mfncanvas", Enabled: true,
	}
	provider.TestTicket = IssueStorageTestTicket(provider, "platform", now)
	view, err := svc.SaveAdminStorageSettings("admin-1", storagedto.PrivateStorageSetting{
		ServerPublicBaseURL: "https://cdn.example", Providers: []storagedto.StorageProvider{provider},
	})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if view.Mode != "server_sqlite_s3" || len(view.Providers) != 1 || !view.Providers[0].HasSecretAccessKey || view.Providers[0].SecretAccessKey != "" || view.Providers[0].TestTicket != "" {
		t.Fatalf("view = %#v", view)
	}
	loaded, err := svc.loadStorageSettings()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Providers[0].SecretAccessKey != "SECRET" {
		t.Fatalf("roundtrip secret = %#v", loaded.Providers[0])
	}
	// 留空密钥沿用旧值：用旧密钥签发的票据必须通过。
	reuse := provider
	reuse.SecretAccessKey = ""
	reuse.TestTicket = IssueStorageTestTicket(provider, "platform", now)
	if _, err := svc.SaveAdminStorageSettings("admin-1", storagedto.PrivateStorageSetting{
		ServerPublicBaseURL: "https://cdn.example", Providers: []storagedto.StorageProvider{reuse},
	}); err != nil {
		t.Fatalf("reuse secret save: %v", err)
	}
	loaded, _ = svc.loadStorageSettings()
	if loaded.Providers[0].SecretAccessKey != "SECRET" {
		t.Fatalf("secret not preserved: %#v", loaded.Providers[0])
	}
	var auditCount int64
	if err := store.Table("admin_audit_events").Where("action = ?", "settings.storage.update").Count(&auditCount).Error; err != nil || auditCount != 2 {
		t.Fatalf("audit count=%d err=%v", auditCount, err)
	}
}
