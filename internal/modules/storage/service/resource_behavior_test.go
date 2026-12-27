package service

import (
	"context"
	"encoding/json"
	"io"
	"mfncanvas/internal/testutil/testdb"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/shared/assets"
)

func TestOpenResourceFilePlaybackFallsBackAndSkipsResourceSize(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	app := localStorageService(t, store, &fakeStorageUsers{actor: Actor{ID: "u", Role: "user"}})
	key := "users/u/video/clip.mp4"
	if err := PutLocalObject(key, []byte("original-bytes")); err != nil {
		t.Fatal(err)
	}
	resource := storagedto.Resource{
		ID: "res-1", Provider: "local", Status: storagedto.ResourceStatusReady,
		ObjectKey: key, MimeType: "video/mp4", Size: int64(len("original-bytes")),
		PlaybackStatus: storagedto.PlaybackStatusProcessing,
	}
	invalidRange, err := app.OpenResourceFileContext(context.Background(), resource, "original", "bytes=999-1000")
	if err != nil {
		t.Fatal(err)
	}
	if invalidRange.StatusCode != 416 || invalidRange.ContentRange != "bytes */14" {
		t.Fatalf("invalid range status=%d range=%q", invalidRange.StatusCode, invalidRange.ContentRange)
	}
	stream, err := app.OpenResourceFileContext(context.Background(), resource, "playback", "")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(stream.Body)
	_ = stream.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "original-bytes" {
		t.Fatalf("fallback body = %q", body)
	}
	if resource.Size != int64(len("original-bytes")) {
		t.Fatalf("resource size changed to %d", resource.Size)
	}
	playback := []byte("h264-playback-bytes")
	path, err := PlaybackFilePath(resource.ID + ".mp4")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, playback, 0o644); err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(path, LocalStorageDataDir()+string(filepath.Separator)) {
		t.Fatalf("playback path %s is inside resource dir %s", path, LocalStorageDataDir())
	}
	resource.PlaybackStatus = storagedto.PlaybackStatusReady
	resource.PlaybackObjectKey = resource.ID + ".mp4"
	stream, err = app.OpenResourceFileContext(context.Background(), resource, "playback", "")
	if err != nil {
		t.Fatal(err)
	}
	body, err = io.ReadAll(stream.Body)
	_ = stream.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != string(playback) {
		t.Fatalf("playback body = %q", body)
	}
	if stream.MimeType != "video/mp4" || stream.ContentLength != int64(len(playback)) {
		t.Fatalf("stream mime=%q length=%d", stream.MimeType, stream.ContentLength)
	}
	if resource.Size == int64(len(playback)) {
		t.Fatal("playback length must not replace resource size")
	}
}

func TestUploadRejectsExecutableContent(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	app := localStorageService(t, store, &fakeStorageUsers{actor: Actor{ID: "u", Role: "user"}})
	if _, err := app.UploadUserResourceContext(context.Background(), "u", "x.html", "text/html", []byte("<html><script>alert(1)</script></html>"), "", 0, 0, 0); err == nil {
		t.Fatal("HTML upload must be rejected")
	}
	if _, err := app.UploadUserResourceContext(context.Background(), "u", "x.svg", "image/svg+xml", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), "", 0, 0, 0); err == nil {
		t.Fatal("SVG upload must be rejected")
	}
	local := storagedto.Resource{ID: "local-html", Status: storagedto.ResourceStatusReady, Provider: "local", ObjectKey: "users/u/files/x.html", MimeType: "text/html"}
	access, err := app.ResolveResourceFileAccessWithName(local, false, true, "original", "")
	if err != nil {
		t.Fatal(err)
	}
	if access.FallbackReason != "attachment_required" {
		t.Fatalf("local html access fallback = %q, want attachment_required", access.FallbackReason)
	}
}

func TestSignedResourceAccessURL(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	app := localStorageService(t, store, &fakeStorageUsers{actor: Actor{ID: "u", Role: "user"}})
	resource := &storagedto.Resource{ID: "res-1"}
	expires := time.Now().UTC().Add(time.Hour)
	signed, err := app.signedResourceAccessURL(resource, assets.VariantOriginal, expires, false)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(signed)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Path != "/api/public/resources/res-1/file" {
		t.Fatalf("path = %s", parsed.Path)
	}
	query := parsed.Query()
	if query.Get("variant") != "original" || query.Get("signature") == "" || query.Get("expires") == "" {
		t.Fatalf("query = %#v", query)
	}
	if err := VerifyPublicResourceSignature("res-1", "original", query.Get("expires"), query.Get("signature")); err != nil {
		t.Fatalf("signature should verify: %v", err)
	}
}

func TestResolveResourceFileAccessWithNameForLocalDownload(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	app := localStorageService(t, store, &fakeStorageUsers{actor: Actor{ID: "u", Role: "user"}})
	resource := storagedto.Resource{ID: "local-download-res", Status: storagedto.ResourceStatusReady, Provider: "local", ObjectKey: "users/u/image/original.png", MimeType: "image/png"}
	access, err := app.ResolveResourceFileAccessWithName(resource, true, true, "original", "自定义 报告.pdf")
	if err != nil {
		t.Fatalf("resolve local download: %v", err)
	}
	if access.DownloadName != "自定义 报告.pdf" {
		t.Fatalf("download name = %q", access.DownloadName)
	}
	parsed, err := url.Parse(access.URL)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	query := parsed.Query()
	if query.Get("download") != "1" || query.Get("downloadName") != "自定义 报告.pdf" {
		t.Fatalf("download url = %s", access.URL)
	}
	if NormalizedDownloadName("../evil\r\n.txt", "fallback.png") != "evil__.txt" {
		t.Fatalf("sanitized name = %q", NormalizedDownloadName("../evil\r\n.txt", "fallback.png"))
	}
}

func TestStorageProviderForResourceRequiresSnapshot(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	app := localStorageService(t, store, &fakeStorageUsers{actor: Actor{ID: "u", Role: "user"}})
	_, err := app.providerForResource(storagedto.Resource{
		Provider: "s3", StorageSettingID: "missing-location",
		Endpoint: "https://s3.us-east-1.amazonaws.com", Bucket: "media",
	})
	if err == nil {
		t.Fatal("missing storage setting snapshot should fail")
	}
}

func TestProviderResourceURLUsesLocationSnapshot(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	prevKey := config.Cfg.DataEncryptKey
	config.Cfg.DataEncryptKey = "provider-url-test-key"
	t.Cleanup(func() { config.Cfg.DataEncryptKey = prevKey })
	provider := storagedto.StorageProvider{
		ID: "p1", Type: "s3", Vendor: "s3", S3Preset: "aws",
		Endpoint: "https://s3.us-east-1.amazonaws.com", Region: "us-east-1", Bucket: "media",
		AccessKeyID: "AKID", SecretAccessKey: "SECRET", PathPrefix: "mfncanvas", Enabled: true,
	}
	settings := storagedto.PrivateStorageSetting{Providers: []storagedto.StorageProvider{provider}}
	if err := SyncPlatformStorageLocationsTx(store, settings); err != nil {
		t.Fatalf("sync locations: %v", err)
	}
	var location struct {
		ID string
	}
	if err := store.Table("storage_locations").Select("id").Where("scope = ? AND owner_id = ?", "platform", "").Scan(&location).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	resource := storagedto.Resource{
		ID: "media-obj-1", UserID: "user-1", Kind: "image", Status: storagedto.ResourceStatusReady,
		Provider: "s3", ObjectKey: "path/media-obj-1.png", MimeType: "image/png", Size: 8,
		StorageSettingID: location.ID, CreatedAt: now, UpdatedAt: now,
	}
	if err := storagerepository.NewStore(store).CreateResource(&resource); err != nil {
		t.Fatal(err)
	}
	app := localStorageService(t, store, &fakeStorageUsers{actor: Actor{ID: "user-1", Role: "user"}})
	signed, err := app.ProviderResourceURL(resource, time.Time{})
	if err != nil {
		t.Fatalf("provider url: %v", err)
	}
	if !strings.Contains(signed, "media.s3.us-east-1.amazonaws.com/path/media-obj-1.png?") || !strings.Contains(signed, "X-Amz-Signature=") {
		t.Fatalf("url = %q", signed)
	}
}

func TestCloudUploadSyncsStorageLocationWithoutNilTxPanic(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	app := localStorageService(t, store, &fakeStorageUsers{actor: Actor{ID: "u-cloud", Role: "user"}})
	provider := storagedto.StorageProvider{
		ID:              "provider-cloud",
		Name:            "阿里云 OSS",
		Vendor:          storagedto.StorageVendorAliyun,
		Type:            storagedto.StorageProviderTypeS3,
		Endpoint:        "https://oss-cn-hangzhou.aliyuncs.com",
		Region:          "oss-cn-hangzhou",
		Bucket:          "demo-bucket",
		BucketInHost:    true,
		AccessKeyID:     "ak-demo",
		SecretAccessKey: "sk-demo",
		PathPrefix:      "mfncanvas",
		Enabled:         true,
	}

	// 1. 显式传入 nil tx 时必须返回明确错误，禁止 nil pointer panic。
	if _, err := app.upsertPlatformStorageLocationTx(nil, provider); err == nil {
		t.Fatalf("expected error for nil tx")
	}

	// 2. 配置启用云存储（经正常凭据加密入库）后，storeResourceBytesContext 必须以非空连接同步 storage_locations 且不 panic
	// （即使外网上传失败也会通过 offloadEnabled=true 正常兜底并登记补传任务）。
	encryptedProvider, err := EncryptStorageProviderSecrets(provider)
	if err != nil {
		t.Fatalf("encrypt provider secrets: %v", err)
	}
	offloadEnabled := true
	setting := NormalizePrivateStorageSetting(storagedto.PrivateStorageSetting{
		Mode:           "server_s3",
		OffloadEnabled: &offloadEnabled,
		Providers:      []storagedto.StorageProvider{encryptedProvider},
	})
	encoded, err := json.Marshal(setting)
	if err != nil {
		t.Fatalf("marshal storage setting: %v", err)
	}
	if err := storagerepository.NewStore(store).SaveStorageSettingTx(store, storagemodel.StorageSetting{
		ID:        storagerepository.StorageSettingID,
		ValueJSON: string(encoded),
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
	}); err != nil {
		t.Fatalf("save storage setting: %v", err)
	}

	resource, err := app.storeResourceBytesContext(context.Background(), "u-cloud", "image", "demo.png", "image/png", []byte("png-bytes"), 10, 10, 0, nil)
	if err != nil {
		t.Fatalf("storeResourceBytesContext failed: %v", err)
	}
	if resource == nil || resource.Status != storagedto.ResourceStatusReady {
		t.Fatalf("expected ready resource, got %+v", resource)
	}
	digest := storageLocationDigest(provider)
	loc, err := storagerepository.NewStore(store).StorageLocationByDigestTx(store, "platform", "", storageLocationVendor(provider), digest)
	if err != nil || loc == nil || loc.ID == "" {
		t.Fatalf("expected platform storage_location persisted without nil tx panic: loc=%+v err=%v", loc, err)
	}
}
