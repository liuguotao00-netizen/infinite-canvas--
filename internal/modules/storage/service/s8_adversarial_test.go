package service

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mfncanvas/internal/testutil/testdb"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	"mfncanvas/internal/platform/config"
)

func TestExtensionForContentTypeAuthoritativeTable(t *testing.T) {
	cases := []struct {
		mime string
		want string
	}{
		{"video/mp4", ".mp4"},
		{"video/mp4; codecs=avc1", ".mp4"},
		{"video/webm", ".webm"},
		{"video/quicktime", ".mov"},
		{"video/x-matroska", ".mkv"},
		{"audio/mpeg", ".mp3"},
		{"audio/wav", ".wav"},
		{"audio/flac", ".flac"},
		{"audio/ogg", ".ogg"},
		{"audio/aac", ".aac"},
		{"audio/mp4", ".m4a"},
		{"audio/aiff", ".aiff"},
		{"audio/amr", ".amr"},
		{"audio/ac3", ".ac3"},
		{"audio/x-caf", ".caf"},
		{"image/jpeg", ".jpg"},
		{"image/png", ".png"},
		{"image/webp", ".webp"},
		{"image/gif", ".gif"},
		{"application/octet-stream", ".bin"},
	}
	for _, tc := range cases {
		if got := ExtensionForContentType(tc.mime); got != tc.want {
			t.Fatalf("ExtensionForContentType(%q) = %q, want %q", tc.mime, got, tc.want)
		}
	}
}

func TestCapacityExceededAlertsWithoutBlockingUploadOrGeneration(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)

	var (
		mu      sync.Mutex
		objects = map[string][]byte{}
	)
	mockS3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.URL.Path, "/")
		switch r.Method {
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			mu.Lock()
			objects[key] = body
			mu.Unlock()
			w.Header().Set("ETag", `"etag-ok"`)
			w.WriteHeader(http.StatusOK)
		case http.MethodHead:
			mu.Lock()
			data, ok := objects[key]
			mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(data)))
			w.Header().Set("ETag", `"etag-ok"`)
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer mockS3.Close()

	allowPrivate := true
	setting := storagedto.PrivateStorageSetting{
		Mode:               "server_s3",
		AllowPrivateProxy:  &allowPrivate,
		CapacityLimitBytes: 100,
		Providers: []storagedto.StorageProvider{{
			ID:               "prov-over",
			Name:             "OverLimitS3",
			Vendor:           storagedto.StorageVendorS3,
			Type:             storagedto.StorageProviderTypeS3,
			Endpoint:         mockS3.URL,
			Region:           "us-east-1",
			Bucket:           "bucket-a",
			AccessKeyID:      "AK-TEST",
			SecretAccessKey:  "SK-TEST",
			PathStyle:        true,
			PathPrefix:       "mfncanvas",
			Enabled:          true,
			CapacityBytes:    999,
			CapacityExceeded: true,
		}},
	}
	users := &fakeStorageUsers{actor: Actor{ID: "u-cap-alert", Role: "user"}}
	svc := NewService(store, ServiceDeps{
		Settings: &fakeSettingsGateway{},
		Users:    users,
	})
	if err := svc.saveStorageSettings(setting); err != nil {
		t.Fatalf("saveStorageSettings: %v", err)
	}

	// 1. 轻量只读告警指标为 true（且无需解密凭据）。
	exceeded, err := svc.HasStorageCapacityExceeded(context.Background())
	if err != nil || !exceeded {
		t.Fatalf("HasStorageCapacityExceeded = (%v, %v), want (true, nil)", exceeded, err)
	}

	// 2. 容量超限态下普通上传 100% 成功写入云端。
	pngHeader := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, bytes.Repeat([]byte{0x01}, 32)...)
	uploaded, err := svc.UploadStorageObjectFromReader(
		context.Background(),
		"cap-test.png",
		"image/png",
		int64(len(pngHeader)),
		bytes.NewReader(pngHeader),
		UploadMediaMeta{Width: 64, Height: 64},
	)
	if err != nil {
		t.Fatalf("upload under capacityExceeded must succeed, got err: %v", err)
	}
	if uploaded.ID == "" {
		t.Fatal("uploaded resource ID should be non-empty")
	}

	// 3. 容量超限态下生成结果入库 100% 成功。
	generated, err := svc.StoreGeneratedResourceContext(
		context.Background(),
		"u-cap-alert",
		"image/png",
		pngHeader,
		64, 64, 0,
	)
	if err != nil {
		t.Fatalf("StoreGeneratedResourceContext under capacityExceeded must succeed, got err: %v", err)
	}
	if generated.ID == "" {
		t.Fatal("generated resource should be persisted")
	}
}

func TestSTSSwitchBackToPermanentAKSK(t *testing.T) {
	withTempDataDir(t)
	store := testdb.OpenTestDB(t)
	prevPublic := config.Cfg.PublicBaseURL
	config.Cfg.PublicBaseURL = "https://canvas.example.com"
	t.Cleanup(func() { config.Cfg.PublicBaseURL = prevPublic })

	allowPrivate := true
	svc := NewService(store, ServiceDeps{Settings: &fakeSettingsGateway{}})
	initial := storagedto.PrivateStorageSetting{
		Mode:              "server_s3",
		AllowPrivateProxy: &allowPrivate,
		Providers: []storagedto.StorageProvider{{
			ID:              "prov-sts",
			Name:            "STSProvider",
			Vendor:          storagedto.StorageVendorAliyun,
			Type:            storagedto.StorageProviderTypeS3,
			Endpoint:        "https://1.1.1.1",
			Region:          "oss-cn-hangzhou",
			Bucket:          "bucket-sts",
			AccessKeyID:     "STS.OLD-AK",
			SecretAccessKey: "OLD-SK",
			SessionToken:    "OLD-STS-TOKEN",
			Enabled:         true,
		}},
	}
	if err := svc.saveStorageSettings(initial); err != nil {
		t.Fatalf("seed STS settings: %v", err)
	}

	// 场景 1：显式传 ClearSessionToken=true（保留 AK/SK 留空沿用），测试草稿与保存均清空 SessionToken。
	draftClear := storagedto.StorageProvider{
		ID:                "prov-sts",
		Name:              "STSProvider",
		Vendor:            storagedto.StorageVendorAliyun,
		Type:              storagedto.StorageProviderTypeS3,
		Endpoint:          "https://1.1.1.1",
		Region:            "oss-cn-hangzhou",
		Bucket:            "bucket-sts",
		AccessKeyID:       "STS.OLD-AK",
		ClearSessionToken: true,
		Enabled:           true,
	}
	resolved, _, _, err := resolveAdminStorageProviderDraft(initial, 0, &draftClear)
	if err != nil {
		t.Fatalf("resolveAdminStorageProviderDraft: %v", err)
	}
	if resolved.SecretAccessKey != "OLD-SK" {
		t.Fatalf("expected SecretAccessKey inherited, got %q", resolved.SecretAccessKey)
	}
	if resolved.SessionToken != "" {
		t.Fatalf("ClearSessionToken=true must clear SessionToken in draft, got %q", resolved.SessionToken)
	}

	// 场景 2：更换永久 AK/SK 且不传 SessionToken（ClearSessionToken=false），自动清空旧 SessionToken 并成功保存。
	permProvider := storagedto.StorageProvider{
		ID:              "prov-sts",
		Name:            "STSProvider",
		Vendor:          storagedto.StorageVendorAliyun,
		Type:            storagedto.StorageProviderTypeS3,
		Endpoint:        "https://1.1.1.1",
		Region:          "oss-cn-hangzhou",
		Bucket:          "bucket-sts",
		AccessKeyID:     "LTAI-PERMANENT-AK",
		SecretAccessKey: "PERMANENT-SK",
		Enabled:         true,
	}
	permProvider.TestTicket = IssueStorageTestTicket(permProvider, "platform", time.Now().UTC())
	view, err := svc.SaveAdminStorageSettings("admin-1", storagedto.PrivateStorageSetting{
		Mode:              "server_s3",
		AllowPrivateProxy: &allowPrivate,
		Providers:         []storagedto.StorageProvider{permProvider},
	})
	if err != nil {
		t.Fatalf("SaveAdminStorageSettings switching to permanent AK/SK failed: %v", err)
	}
	if len(view.Providers) != 1 || view.Providers[0].HasSessionToken {
		t.Fatalf("expected HasSessionToken=false after switching to permanent AK/SK, got %+v", view.Providers)
	}
	reloaded, err := svc.loadStorageSettings()
	if err != nil {
		t.Fatalf("loadStorageSettings: %v", err)
	}
	if reloaded.Providers[0].SessionToken != "" || reloaded.Providers[0].AccessKeyID != "LTAI-PERMANENT-AK" {
		t.Fatalf("expected empty SessionToken and new permanent AK, got ak=%q token=%q",
			reloaded.Providers[0].AccessKeyID, reloaded.Providers[0].SessionToken)
	}
}

func TestForceDeleteRetainsResourceWith60CanvasAnd1WorkflowRefs(t *testing.T) {
	store := testdb.OpenTestDB(t)
	repo := storagerepository.NewStore(store)
	now := time.Now().UTC()
	const owner = "u-60-canvas"
	const resID = "res-60-canvas-wf"

	if err := repo.CreateResource(&storagedto.Resource{
		ID: resID, UserID: owner, Kind: "image", Status: storagedto.ResourceStatusReady,
		Provider: "local", ObjectKey: "hot/res.png", MimeType: "image/png", Size: 128,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("CreateResource: %v", err)
	}

	// 写入 60 条本人画布引用 + 1 条本人工作流引用（超过原 perResourceLimit=50 截断阈值）。
	err := store.Transaction(func(tx *gorm.DB) error {
		txRepo := storagerepository.NewStore(tx)
		for i := 0; i < 60; i++ {
			if err := txRepo.ReplaceResourceReferencesTx(
				context.Background(), tx,
				storagedto.ResourceReferenceOwnerCanvasProject,
				fmt.Sprintf("%s:canvas-%02d", owner, i),
				owner,
				[]string{resID},
				now,
			); err != nil {
				return err
			}
		}
		return txRepo.ReplaceResourceReferencesTx(
			context.Background(), tx,
			storagedto.ResourceReferenceOwnerWorkflow,
			"wf-important-1",
			owner,
			[]string{resID},
			now,
		)
	})
	if err != nil {
		t.Fatalf("seed 60 canvas + 1 workflow refs: %v", err)
	}

	// 强删素材（跳过本人画布/历史任务引用）：因仍存在工作流引用，底层资源必须被保留！
	var result ResourceReleaseResult
	err = store.Transaction(func(tx *gorm.DB) error {
		var relErr error
		result, relErr = ReleaseAssetResourcesTx(tx, owner, []string{resID}, AssetResourceReleaseOptions{
			PurgeCanvasRefs:        true,
			AllowCompletedTaskRefs: true,
		})
		return relErr
	})
	if err != nil {
		t.Fatalf("ReleaseAssetResourcesTx: %v", err)
	}
	if len(result.Deleted) != 0 || len(result.Retained) != 1 || result.Retained[0] != resID {
		t.Fatalf("resource with 60 canvas + 1 workflow refs must be RETAINED, got deleted=%v retained=%v",
			result.Deleted, result.Retained)
	}
	got, err := repo.GetResource(resID)
	if err != nil || got.Status != storagedto.ResourceStatusReady {
		t.Fatalf("resource must remain ready in DB: got=%+v err=%v", got, err)
	}
}

type blockedSQLReferenceLookup struct{}

func (blockedSQLReferenceLookup) ListReferences(tx *gorm.DB, resourceID string) ([]storagedto.StorageObjectRef, error) {
	byID, err := ListStructuredStorageReferencesBatch(tx, []string{resourceID})
	if err != nil {
		return nil, err
	}
	return byID[resourceID], nil
}

func (blockedSQLReferenceLookup) BlockedResourceIDs(tx *gorm.DB, resourceIDs []string) (map[string]bool, error) {
	return BlockedResourceIDsTx(context.Background(), tx, resourceIDs, storagedto.StorageBlockingReferenceOwnerTypes(), "", nil)
}

func TestOfficialAssetResourceProtectedFromCanvasHardDeleteAndObjectDelete(t *testing.T) {
	store := testdb.OpenTestDB(t)
	repo := storagerepository.NewStore(store)
	now := time.Now().UTC()
	const owner = "u-official-guard"
	const resID = "res-official-protected"

	if err := repo.CreateResource(&storagedto.Resource{
		ID: resID, UserID: owner, Kind: "image", Status: storagedto.ResourceStatusReady,
		Provider: "local", ObjectKey: "official/res.png", MimeType: "image/png", Size: 256,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("CreateResource: %v", err)
	}
	if err := store.Transaction(func(tx *gorm.DB) error {
		return storagerepository.NewStore(tx).ReplaceResourceReferencesTx(
			context.Background(), tx,
			storagedto.ResourceReferenceOwnerOfficialAsset,
			"official-asset-1",
			"",
			[]string{resID},
			now,
		)
	}); err != nil {
		t.Fatalf("seed official_asset ref: %v", err)
	}

	svc := NewService(store, ServiceDeps{
		Settings:   &fakeSettingsGateway{},
		Users:      &fakeStorageUsers{actor: Actor{ID: owner, Role: "user"}},
		References: blockedSQLReferenceLookup{},
	})

	// 1. 画布硬删回收路径（ReleaseUnreferencedResourcesTx）必须保留官方素材关联资源。
	var rel ResourceReleaseResult
	if err := store.Transaction(func(tx *gorm.DB) error {
		var err error
		rel, err = svc.ReleaseUnreferencedResourcesTx(tx, owner, []string{resID})
		return err
	}); err != nil {
		t.Fatalf("ReleaseUnreferencedResourcesTx: %v", err)
	}
	if len(rel.Deleted) != 0 || len(rel.Retained) != 1 || rel.Retained[0] != resID {
		t.Fatalf("official asset resource must be retained on canvas hard delete, got %+v", rel)
	}

	// 2. 存储对象删除路径（DeleteStorageObject）必须拒绝删除官方素材关联资源。
	if err := svc.DeleteStorageObject(context.Background(), resID); err == nil {
		t.Fatal("DeleteStorageObject must reject resource referenced by official_asset")
	}
	got, err := repo.GetResource(resID)
	if err != nil || got.Status != storagedto.ResourceStatusReady {
		t.Fatalf("official asset resource must stay ready: got=%+v err=%v", got, err)
	}
}
