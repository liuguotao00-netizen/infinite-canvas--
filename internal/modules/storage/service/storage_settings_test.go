package service

import (
	"context"
	"io"
	"mfncanvas/internal/testutil/testdb"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	storagedto "mfncanvas/internal/modules/storage/dto"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/outbound"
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
	if settings.OffloadEnabled == nil || !*settings.OffloadEnabled || settings.CapacityLimitBytes != 0 || settings.LocalOffloadBudgetBytes <= 0 {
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
	store := testdb.OpenTestDB(t)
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
	if view.Mode != "server_s3" || len(view.Providers) != 1 || !view.Providers[0].HasSecretAccessKey || view.Providers[0].SecretAccessKey != "" || view.Providers[0].TestTicket != "" {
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

func TestSaveStorageSettingsTicketOnConnectionChangeAndSecretIsolation(t *testing.T) {
	withTestEncryptionKey(t)
	prevAllow := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = prevAllow })

	store := testdb.OpenTestDB(t)
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	svc := NewService(store, ServiceDeps{Settings: &fakeSettingsGateway{}, OutboundPool: pool})
	now := time.Now().UTC()

	provider := storagedto.StorageProvider{
		ID: "prov-stable-1", Name: "主存储", Vendor: storagedto.StorageVendorS3, Type: storagedto.StorageProviderTypeS3,
		S3Preset: "custom", Endpoint: "http://127.0.0.1:9000", Region: "us-east-1", Bucket: "media",
		AccessKeyID: "AKID", SecretAccessKey: "SECRET", SessionToken: "STS-TOKEN", PathStyle: true,
		PathPrefix: "mfncanvas", Enabled: true,
	}
	// 1. 新启用云存储无票据必须拒绝。
	if _, err := svc.SaveAdminStorageSettings("admin-1", storagedto.PrivateStorageSetting{
		ServerPublicBaseURL: "https://cdn.example", Providers: []storagedto.StorageProvider{provider},
	}); err == nil {
		t.Fatal("newly enabled cloud provider without test ticket must be rejected")
	}

	// 2. 带有效票据保存成功。
	provider.TestTicket = IssueStorageTestTicket(provider, StorageTestTicketHost, now)
	if _, err := svc.SaveAdminStorageSettings("admin-1", storagedto.PrivateStorageSetting{
		ServerPublicBaseURL: "https://cdn.example", Providers: []storagedto.StorageProvider{provider},
	}); err != nil {
		t.Fatalf("initial save failed: %v", err)
	}

	// 3. 仅修改 Cron / 容量阈值 / 预算（连接关键字段未变，且留空密钥、不传 TestTicket）：必须直接放行保存并完整保留密钥与 SessionToken。
	unchangedConn := provider
	unchangedConn.SecretAccessKey = ""
	unchangedConn.SessionToken = ""
	unchangedConn.TestTicket = ""
	unchangedConn.Name = "主存储-改名"
	view, err := svc.SaveAdminStorageSettings("admin-1", storagedto.PrivateStorageSetting{
		ServerPublicBaseURL:     "https://cdn.example",
		LocalOffloadBudgetBytes: 20 << 30,
		CapacityLimitBytes:      1024,
		CapacityCheck:           storagedto.StorageCapacityCheckSetting{Enabled: boolPtr(true), Cron: "0 */2 * * *"},
		Providers:               []storagedto.StorageProvider{unchangedConn},
	})
	if err != nil {
		t.Fatalf("non-connection settings update must not require new test ticket: %v", err)
	}
	if !view.Providers[0].HasSecretAccessKey || !view.Providers[0].HasSessionToken || view.CapacityLimitBytes != 1024 {
		t.Fatalf("unexpected view after non-connection save: %#v", view)
	}
	loaded, err := svc.loadStorageSettings()
	if err != nil || loaded.Providers[0].SecretAccessKey != "SECRET" || loaded.Providers[0].SessionToken != "STS-TOKEN" {
		t.Fatalf("secrets lost on non-connection save: %#v err=%v", loaded.Providers, err)
	}

	// 4. 修改连接关键字段（Bucket）但不提供新票据必须拒绝。
	changedBucket := unchangedConn
	changedBucket.Bucket = "media-v2"
	if _, err := svc.SaveAdminStorageSettings("admin-1", storagedto.PrivateStorageSetting{
		ServerPublicBaseURL: "https://cdn.example", Providers: []storagedto.StorageProvider{changedBucket},
	}); err == nil {
		t.Fatal("bucket change without test ticket must be rejected")
	}

	// 5. 防密钥外泄（HIGH-13 / MED-13）：修改 Endpoint 并留空密钥时，保存与测试都严禁继承旧 SecretAccessKey/SessionToken。
	evilEndpoint := unchangedConn
	evilEndpoint.Endpoint = "http://127.0.0.1:9999"
	evilEndpoint.SecretAccessKey = ""
	evilEndpoint.SessionToken = ""
	if _, err := svc.TestAdminStorageProviderContext(context.Background(), 0, &evilEndpoint); err == nil {
		t.Fatal("endpoint change with empty secret must not inherit old secret during test")
	}
	if _, err := svc.SaveAdminStorageSettings("admin-1", storagedto.PrivateStorageSetting{
		ServerPublicBaseURL: "https://cdn.example", Providers: []storagedto.StorageProvider{evilEndpoint},
	}); err == nil {
		t.Fatal("endpoint change with empty secret must not inherit old secret during save")
	}

	// 6. 严禁按数组下标 saved[index] 兜底回填旧密钥：空 ID 或不同 ID 绝不继承 saved[0] 密钥。
	noIDDraft := unchangedConn
	noIDDraft.ID = ""
	if _, err := svc.TestAdminStorageProviderContext(context.Background(), 0, &noIDDraft); err == nil {
		t.Fatal("provider without ID must not inherit saved[0] secret by index fallback")
	}
	if _, err := svc.SaveAdminStorageSettings("admin-1", storagedto.PrivateStorageSetting{
		ServerPublicBaseURL: "https://cdn.example", Providers: []storagedto.StorageProvider{noIDDraft},
	}); err == nil {
		t.Fatal("save without matching stable ID must not inherit saved[0] secret")
	}
}

func TestMeasureStorageProviderReadOnlyDraftAndPartialUpdateNoAutoDisable(t *testing.T) {
	withTestEncryptionKey(t)
	prevAllow := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = prevAllow })

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		switch {
		case strings.HasPrefix(r.URL.Path, "/draft-bucket"):
			_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><ListBucketResult><IsTruncated>false</IsTruncated><Contents><Key>a</Key><Size>999</Size></Contents></ListBucketResult>`)
		default:
			_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><ListBucketResult><IsTruncated>false</IsTruncated><Contents><Key>a</Key><Size>500</Size></Contents></ListBucketResult>`)
		}
	}))
	defer server.Close()

	store := testdb.OpenTestDB(t)
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	svc := NewService(store, ServiceDeps{Settings: &fakeSettingsGateway{}, OutboundPool: pool})
	now := time.Now().UTC()

	savedProvider := storagedto.StorageProvider{
		ID: "prov-measure-1", Name: "已保存主存储", Vendor: storagedto.StorageVendorS3, Type: storagedto.StorageProviderTypeS3,
		S3Preset: "custom", Endpoint: server.URL, Region: "us-east-1", Bucket: "saved-bucket",
		AccessKeyID: "AKID", SecretAccessKey: "SECRET", SessionToken: "STS-KEEP", PathStyle: true,
		PathPrefix: "mfncanvas", Enabled: true,
	}
	savedProvider.TestTicket = IssueStorageTestTicket(savedProvider, StorageTestTicketHost, now)
	if _, err := svc.SaveAdminStorageSettings("admin-1", storagedto.PrivateStorageSetting{
		ServerPublicBaseURL: "https://cdn.example",
		CapacityLimitBytes:  100, // 显式配置正数告警阈值：500 >= 100 触发告警，但绝不禁用。
		Providers:           []storagedto.StorageProvider{savedProvider},
	}); err != nil {
		t.Fatalf("seed storage settings: %v", err)
	}

	// 1. 传入未保存草稿测算：只读返回结果，绝不写库。
	draftProvider := savedProvider
	draftProvider.Bucket = "draft-bucket"
	draftRes, err := svc.MeasureAdminStorageProviderContext(context.Background(), 0, &draftProvider)
	if err != nil {
		t.Fatalf("measure draft failed: %v", err)
	}
	if draftRes.Bytes != 999 || !draftRes.OverLimit {
		t.Fatalf("draft measure = %+v, want bytes=999 overLimit=true", draftRes)
	}
	afterDraft, err := svc.loadStorageSettings()
	if err != nil {
		t.Fatal(err)
	}
	if afterDraft.Providers[0].Bucket != "saved-bucket" || afterDraft.Providers[0].CapacityBytes != 0 || afterDraft.Providers[0].CapacityCheckedAt != "" {
		t.Fatalf("draft measure must not persist to DB: %#v", afterDraft.Providers[0])
	}

	// 2. 测算已保存 provider（留空 Secret/SessionToken）：局部更新三观测字段、保留 SessionToken、绝不自动禁用！
	measureReq := savedProvider
	measureReq.SecretAccessKey = ""
	measureReq.SessionToken = ""
	savedRes, err := svc.MeasureAdminStorageProviderContext(context.Background(), 0, &measureReq)
	if err != nil {
		t.Fatalf("measure saved failed: %v", err)
	}
	if savedRes.Bytes != 500 || savedRes.LimitBytes != 100 || !savedRes.OverLimit {
		t.Fatalf("saved measure = %+v", savedRes)
	}
	afterSaved, err := svc.loadStorageSettings()
	if err != nil {
		t.Fatal(err)
	}
	got := afterSaved.Providers[0]
	if got.CapacityBytes != 500 || got.CapacityCheckedAt == "" || !got.CapacityExceeded {
		t.Fatalf("observation fields not updated: %#v", got)
	}
	if !got.Enabled {
		t.Fatal("over-limit capacity measurement must NOT auto-disable provider")
	}
	if got.SecretAccessKey != "SECRET" || got.SessionToken != "STS-KEEP" {
		t.Fatalf("measure must preserve secrets and session token: %#v", got)
	}

	// 3. 后台全量巡检同样只局部更新观测字段且不禁用。
	svc.MeasureAllEnabledStorageProvidersContext(context.Background())
	afterAll, err := svc.loadStorageSettings()
	if err != nil {
		t.Fatal(err)
	}
	if !afterAll.Providers[0].Enabled || afterAll.Providers[0].SessionToken != "STS-KEEP" || !afterAll.Providers[0].CapacityExceeded {
		t.Fatalf("after MeasureAllEnabledStorageProvidersContext: %#v", afterAll.Providers[0])
	}

	// 4. 容量上限设为 0（不限）保存并重新测算：不再标记超限。
	resetLimit := savedProvider
	resetLimit.SecretAccessKey = ""
	resetLimit.SessionToken = ""
	resetLimit.TestTicket = ""
	if _, err := svc.SaveAdminStorageSettings("admin-1", storagedto.PrivateStorageSetting{
		ServerPublicBaseURL: "https://cdn.example",
		CapacityLimitBytes:  0,
		Providers:           []storagedto.StorageProvider{resetLimit},
	}); err != nil {
		t.Fatalf("save unlimited capacity limit: %v", err)
	}
	unlimitedRes, err := svc.MeasureAdminStorageProviderContext(context.Background(), 0, nil)
	if err != nil {
		t.Fatalf("measure unlimited failed: %v", err)
	}
	if unlimitedRes.LimitBytes != 0 || unlimitedRes.OverLimit {
		t.Fatalf("unlimited measure = %+v, want limit=0 overLimit=false", unlimitedRes)
	}
}
