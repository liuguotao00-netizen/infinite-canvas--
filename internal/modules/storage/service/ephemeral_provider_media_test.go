package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/testutil/testdb"
)

func TestEphemeralMediaSignatureAndPathValidation(t *testing.T) {
	origKey := config.Cfg.DataEncryptKey
	config.Cfg.DataEncryptKey = "test-ephemeral-media-secret-key-1234567890"
	defer func() { config.Cfg.DataEncryptKey = origKey }()

	sum := sha256.Sum256([]byte("sample-image-bytes"))
	sha := hex.EncodeToString(sum[:])
	dateStr := time.Now().UTC().Format("2006-01-02")
	fileName := sha + ".webp"
	futureExp := strconv.FormatInt(time.Now().UTC().Add(10*time.Minute).Unix(), 10)
	sig := SignPublicEphemeralMedia(dateStr, fileName, futureExp)
	if sig == "" {
		t.Fatal("expected non-empty signature")
	}

	if err := VerifyPublicEphemeralMediaSignature(dateStr, fileName, futureExp, sig); err != nil {
		t.Fatalf("valid signature should pass, got %v", err)
	}
	if err := VerifyPublicEphemeralMediaSignature(dateStr, fileName, futureExp, sig+"x"); err == nil {
		t.Fatal("tampered signature must be rejected")
	}

	pastExp := strconv.FormatInt(time.Now().UTC().Add(-time.Minute).Unix(), 10)
	pastSig := SignPublicEphemeralMedia(dateStr, fileName, pastExp)
	if err := VerifyPublicEphemeralMediaSignature(dateStr, fileName, pastExp, pastSig); err == nil {
		t.Fatal("expired signature must be rejected")
	}

	invalidCases := []struct {
		name     string
		date     string
		fileName string
	}{
		{"invalid calendar date", "2026-02-30", fileName},
		{"path traversal date", "../2026-05-01", fileName},
		{"path traversal file", dateStr, "../" + fileName},
		{"unsupported ext", dateStr, sha + ".svg"},
		{"uppercase sha", dateStr, strings.ToUpper(sha) + ".png"},
		{"short sha", dateStr, sha[:32] + ".jpg"},
	}
	for _, tc := range invalidCases {
		if err := VerifyPublicEphemeralMediaSignature(tc.date, tc.fileName, futureExp, sig); err == nil {
			t.Fatalf("case %s should be rejected", tc.name)
		}
	}
}

func TestCleanupExpiredEphemeralProviderMediaLocal(t *testing.T) {
	tmpDir := t.TempDir()
	origDataDir := config.Cfg.DataDir
	config.Cfg.DataDir = tmpDir
	defer func() { config.Cfg.DataDir = origDataDir }()

	now := time.Date(2026, 6, 10, 8, 0, 0, 0, time.UTC)
	root, err := LocalObjectPath(ephemeralProviderMediaPrefix)
	if err != nil {
		t.Fatalf("LocalObjectPath: %v", err)
	}
	oldDir := filepath.Join(root, "2026-06-08")
	yesterdayDir := filepath.Join(root, "2026-06-09")
	todayDir := filepath.Join(root, "2026-06-10")
	for _, dir := range []string{oldDir, yesterdayDir, todayDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	sum := sha256.Sum256([]byte("payload"))
	sha := hex.EncodeToString(sum[:])
	oldFile := filepath.Join(oldDir, sha+".png")
	yesterdayExpired := filepath.Join(yesterdayDir, sha+".jpg")
	yesterdayFresh := filepath.Join(yesterdayDir, sha+".webp")
	todayFresh := filepath.Join(todayDir, sha+".png")

	for _, f := range []string{oldFile, yesterdayExpired, yesterdayFresh, todayFresh} {
		if err := os.WriteFile(f, []byte("ok"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	oldMod := now.Add(-30 * time.Hour)
	freshMod := now.Add(-2 * time.Hour)
	_ = os.Chtimes(yesterdayExpired, oldMod, oldMod)
	_ = os.Chtimes(yesterdayFresh, freshMod, freshMod)
	_ = os.Chtimes(todayFresh, freshMod, freshMod)

	removed, err := cleanupExpiredEphemeralProviderMediaLocal(context.Background(), now)
	if err != nil {
		t.Fatalf("cleanupExpiredEphemeralProviderMediaLocal: %v", err)
	}
	if removed < 2 {
		t.Fatalf("expected at least 2 removed entries (old dir + expired file), got %d", removed)
	}
	if _, err := os.Stat(oldDir); !os.IsNotExist(err) {
		t.Fatalf("old date directory should be removed, stat err=%v", err)
	}
	if _, err := os.Stat(yesterdayExpired); !os.IsNotExist(err) {
		t.Fatalf("expired file in yesterday dir should be removed, stat err=%v", err)
	}
	if _, err := os.Stat(yesterdayFresh); err != nil {
		t.Fatalf("fresh file in yesterday dir should be retained, err=%v", err)
	}
	if _, err := os.Stat(todayFresh); err != nil {
		t.Fatalf("today file should be retained, err=%v", err)
	}
}

func TestEphemeralMediaURLSigningAndJobID(t *testing.T) {
	origKey := config.Cfg.DataEncryptKey
	origPublicBase := config.Cfg.PublicBaseURL
	config.Cfg.DataEncryptKey = "test-ephemeral-media-secret-key-abcdef123456"
	config.Cfg.PublicBaseURL = "https://canvas.example.com/sub"
	defer func() {
		config.Cfg.DataEncryptKey = origKey
		config.Cfg.PublicBaseURL = origPublicBase
	}()

	sum := sha256.Sum256([]byte("test-data"))
	sha := hex.EncodeToString(sum[:])
	svc := Service{}
	rawURL, err := svc.signedEphemeralMediaURL("2026-06-10", sha+".png", time.Now().UTC().Add(30*time.Minute))
	if err != nil {
		t.Fatalf("signedEphemeralMediaURL: %v", err)
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	if parsed.Path != "/sub/api/public/ephemeral-media/2026-06-10/"+sha+".png" {
		t.Fatalf("unexpected signed path: %s", parsed.Path)
	}
	q := parsed.Query()
	if err := VerifyPublicEphemeralMediaSignature("2026-06-10", sha+".png", q.Get("expires"), q.Get("signature")); err != nil {
		t.Fatalf("signed URL failed verification: %v", err)
	}

	jobID := ephemeralDeletionJobID("2026-06-10", sha, ".webp")
	if len(jobID) > 64 {
		t.Fatalf("deletion job id exceeds 64 chars: len=%d id=%s", len(jobID), jobID)
	}
	if _, _, err := ephemeralMediaMimeInfo("image/svg+xml"); err == nil {
		t.Fatal("svg mime must be rejected")
	}
	if _, err := svc.PublishEphemeralProviderMedia(context.Background(), "not-a-sha", "image/png", []byte("x"), 0); err == nil {
		t.Fatal("invalid sha must be rejected")
	}
	if _, err := svc.OpenPublicEphemeralMedia(context.Background(), "2026-06-10", sha+".png", "", ""); err == nil {
		t.Fatal("missing signature must be rejected")
	}
	// 验证 SystemObjectStream 字段结构
	_ = SystemObjectStream{Body: io.NopCloser(strings.NewReader("ok")), MimeType: "image/png", Size: 2}
}

func TestFindBlockingUserAssetReferencesAndOrphanGuard(t *testing.T) {
	if _, err := FindBlockingUserAssetReferences(nil, "u1", []string{"res-1"}); err == nil {
		t.Fatal("FindBlockingUserAssetReferences must reject nil tx")
	}
	if err := DeleteResourceReferencesByUserAndOwnerTypesTx(context.Background(), nil, "u1", []string{"character_card"}); err == nil {
		t.Fatal("DeleteResourceReferencesByUserAndOwnerTypesTx must reject nil tx")
	}
	svc := Service{}
	if _, err := svc.ReleaseOrphanReadyResources(context.Background(), 10, nil); err != nil {
		t.Fatalf("ReleaseOrphanReadyResources with nil store should return nil, got %v", err)
	}
}

func TestEphemeralMediaDeletionJobUpsertExtendsPendingDeadline(t *testing.T) {
	db := testdb.OpenTestDB(t)
	repo := storagerepository.NewStore(db)
	t1 := time.Date(2026, 6, 10, 1, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 6, 10, 23, 0, 0, 0, time.UTC)
	jobID := ephemeralDeletionJobID("2026-06-10", strings.Repeat("b", 64), ".png")

	first := &storagemodel.ResourceDeletionJob{
		ID:               jobID,
		Provider:         "s3",
		Endpoint:         "https://old.example",
		Bucket:           "bucket-old",
		StorageSettingID: "loc-old",
		ObjectKey:        "ephemeral/provider-media/2026-06-10/" + strings.Repeat("b", 64) + ".png",
		Status:           storagedto.ResourceDeletionStatusPending,
		NextAttemptAt:    t1.Add(ephemeralProviderMediaRetention),
		CreatedAt:        t1,
		UpdatedAt:        t1,
	}
	if err := repo.CreateResourceDeletionJobIdempotent(first); err != nil {
		t.Fatalf("first upsert: %v", err)
	}

	// 二次复用同哈希衍生图时，pending 状态的 next_attempt_at 必须顺延至 GREATEST(...) 并同步最新存储位置。
	second := &storagemodel.ResourceDeletionJob{
		ID:               jobID,
		Provider:         "s3",
		Endpoint:         "https://new.example",
		Bucket:           "bucket-new",
		StorageSettingID: "loc-new",
		ObjectKey:        first.ObjectKey,
		Status:           storagedto.ResourceDeletionStatusPending,
		NextAttemptAt:    t2.Add(ephemeralProviderMediaRetention),
		CreatedAt:        t2,
		UpdatedAt:        t2,
	}
	if err := repo.CreateResourceDeletionJobIdempotent(second); err != nil {
		t.Fatalf("second upsert: %v", err)
	}
	var got storagemodel.ResourceDeletionJob
	if err := db.First(&got, "id = ?", jobID).Error; err != nil {
		t.Fatalf("load job: %v", err)
	}
	if !got.NextAttemptAt.UTC().Equal(t2.Add(ephemeralProviderMediaRetention)) {
		t.Fatalf("NextAttemptAt = %v, want extended %v", got.NextAttemptAt.UTC(), t2.Add(ephemeralProviderMediaRetention))
	}
	if got.Bucket != "bucket-new" || got.StorageSettingID != "loc-new" {
		t.Fatalf("storage location snapshot not updated: bucket=%q settingID=%q", got.Bucket, got.StorageSettingID)
	}

	// 若再次写入较早时间，GREATEST 保证不会把保留期往回缩短。
	earlier := *first
	if err := repo.CreateResourceDeletionJobIdempotent(&earlier); err != nil {
		t.Fatalf("earlier upsert: %v", err)
	}
	if err := db.First(&got, "id = ?", jobID).Error; err != nil {
		t.Fatalf("reload job: %v", err)
	}
	if !got.NextAttemptAt.UTC().Equal(t2.Add(ephemeralProviderMediaRetention)) {
		t.Fatalf("NextAttemptAt must not shrink: got %v want %v", got.NextAttemptAt.UTC(), t2.Add(ephemeralProviderMediaRetention))
	}
}
