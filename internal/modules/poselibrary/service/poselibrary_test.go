package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"mfncanvas/internal/modules/poselibrary/dto"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/userprincipal"
	"mfncanvas/internal/testutil/testdb"
)

var testPoseAdminActor = userprincipal.Actor{ID: "admin-pose-test", Role: "admin"}

// memoryObjectStore 是测试用内存对象存储桩，避免姿势库测试触碰本地磁盘。
type memoryObjectStore struct {
	mu    sync.Mutex
	items map[string]struct {
		data []byte
		mime string
	}
}

func newMemoryObjectStore() *memoryObjectStore {
	return &memoryObjectStore{
		items: make(map[string]struct {
			data []byte
			mime string
		}),
	}
}

func (m *memoryObjectStore) PutSystemObject(_ context.Context, objectKey, contentType string, data []byte) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	copied := make([]byte, len(data))
	copy(copied, data)
	m.items[objectKey] = struct {
		data []byte
		mime string
	}{data: copied, mime: contentType}
	return objectKey, nil
}

func (m *memoryObjectStore) ReadSystemObject(_ context.Context, objectKey string, maxBytes int64) ([]byte, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, ok := m.items[objectKey]
	if !ok {
		return nil, "", kernel.NotFound("姿势图片文件缺失，请在后台重新同步")
	}
	if maxBytes > 0 && int64(len(entry.data)) > maxBytes {
		return nil, "", kernel.BadRequest("对象内容超过读取大小上限")
	}
	copied := make([]byte, len(entry.data))
	copy(copied, entry.data)
	return copied, entry.mime, nil
}

func (m *memoryObjectStore) DeleteSystemObject(_ context.Context, objectKey string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.items, objectKey)
	return nil
}

func (m *memoryObjectStore) has(key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.items[key]
	return ok
}

// memoryUserResourceStore 模拟按用户隔离的个人资源仓库，验证 copy 后的资源隔离与姿势库解耦。
type memoryUserResourceStore struct {
	mu      sync.Mutex
	seq     int
	byUser  map[string]map[string][]byte
	records map[string]struct {
		owner string
		view  dto.CopiedResourceView
		data  []byte
	}
}

func newMemoryUserResourceStore() *memoryUserResourceStore {
	return &memoryUserResourceStore{
		byUser: make(map[string]map[string][]byte),
		records: make(map[string]struct {
			owner string
			view  dto.CopiedResourceView
			data  []byte
		}),
	}
}

func (u *memoryUserResourceStore) CreateUserImageResource(_ context.Context, userID, _ string, mimeType string, data []byte, width, height int) (dto.CopiedResourceView, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.seq++
	id := fmt.Sprintf("res-user-%s-%d", userID, u.seq)
	copied := make([]byte, len(data))
	copy(copied, data)
	view := dto.CopiedResourceView{
		ID:         id,
		StorageKey: "resource:" + id,
		URL:        "/api/resources/" + id + "/file",
		Width:      width,
		Height:     height,
		Size:       int64(len(copied)),
		MimeType:   mimeType,
	}
	if u.byUser[userID] == nil {
		u.byUser[userID] = make(map[string][]byte)
	}
	u.byUser[userID][id] = copied
	u.records[id] = struct {
		owner string
		view  dto.CopiedResourceView
		data  []byte
	}{owner: userID, view: view, data: copied}
	return view, nil
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func makeTestPNG(t *testing.T, w, h int, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func makeTestJPEG(t *testing.T, w, h int, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	return buf.Bytes()
}

func mockValidatePublicURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Hostname() == "" {
		return nil, kernel.BadRequest("外部服务地址无效")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, kernel.BadRequest("外部服务地址只支持 http/https")
	}
	if parsed.User != nil {
		return nil, kernel.BadRequest("外部服务地址不允许包含认证信息")
	}
	return parsed, nil
}

func TestImportPreviewAndIdempotentImportTwoFormats(t *testing.T) {
	db := testdb.OpenTestDB(t)
	ctx := context.Background()
	svc := New(db, Deps{
		Objects:       newMemoryObjectStore(),
		UserResources: newMemoryUserResourceStore(),
		ValidateURL:   mockValidatePublicURL,
	})

	// 1. ai-pose-gallery-zh 数组格式预览与按体系勾选导入
	upstreamJSON := `[
		{"id":"full_single_P001_front","体系":"全身单人","姿势编号":"P001","分类":"站姿","姿势名称":"自然站立","角度":"front","缩略图":"thumbs/p001_f.jpg","原图":"images/p001_f.jpg"},
		{"id":"full_single_P001_side","体系":"全身单人","姿势编号":"P001","分类":"站姿","姿势名称":"自然站立","角度":"侧面","缩略图":"thumbs/p001_s.jpg","原图":"images/p001_s.jpg"},
		{"id":"couple_C001_front","体系":"双人互动","姿势编号":"C001","分类":"背靠背","姿势名称":"背靠背站姿","角度":"正面","缩略图":"thumbs/c001_f.jpg","原图":"images/c001_f.jpg"}
	]`
	preview, err := svc.PreviewImport(ctx, dto.ImportPreviewRequest{
		Data:    upstreamJSON,
		BaseURL: "https://poses.example.com/assets",
	})
	if err != nil {
		t.Fatalf("PreviewImport upstream failed: %v", err)
	}
	if preview.Format != dto.SourceAIPoseGalleryZH || preview.Total != 3 || len(preview.Systems) != 2 {
		t.Fatalf("unexpected upstream preview: %+v", preview)
	}

	// 只勾选「全身单人」导入
	imp1, err := svc.Import(ctx, testPoseAdminActor, dto.ImportRequest{
		Data:    upstreamJSON,
		BaseURL: "https://poses.example.com/assets",
		Systems: []string{"全身单人"},
	})
	if err != nil {
		t.Fatalf("Import upstream failed: %v", err)
	}
	if imp1.Created != 2 || imp1.Updated != 0 {
		t.Fatalf("expected created=2 updated=0, got %+v", imp1)
	}

	// 再次幂等导入同一体系：全部计入 updated，不产生重复行
	imp2, err := svc.Import(ctx, testPoseAdminActor, dto.ImportRequest{
		Data:    upstreamJSON,
		BaseURL: "https://poses.example.com/assets",
		Systems: []string{"全身单人"},
	})
	if err != nil {
		t.Fatalf("idempotent Import failed: %v", err)
	}
	if imp2.Created != 0 || imp2.Updated != 2 {
		t.Fatalf("expected created=0 updated=2, got %+v", imp2)
	}

	// 2. 通用对象格式解析与导入
	genericJSON := `{
		"format": "yingce-pose-library",
		"version": 1,
		"source": {
			"key": "studio-pack",
			"name": "棚拍姿势包",
			"attribution": "内部摄影团队",
			"homepage": "https://studio.example.com",
			"baseUrl": "https://studio.example.com/poses/"
		},
		"items": [
			{"key":"s_01_f","group":"s_01","code":"S01","system":"时尚棚拍","category":"坐姿","name":"高脚凳侧坐","angle":"diag","thumb":"t/s01.jpg","image":"i/s01.jpg","keywords":["时尚","高脚凳"]}
		]
	}`
	genPreview, err := svc.PreviewImport(ctx, dto.ImportPreviewRequest{Data: genericJSON})
	if err != nil {
		t.Fatalf("PreviewImport generic failed: %v", err)
	}
	if genPreview.Format != dto.PackFormatYingce || genPreview.Source.Key != "studio-pack" || len(genPreview.Systems) != 1 {
		t.Fatalf("unexpected generic preview: %+v", genPreview)
	}
	genImp, err := svc.Import(ctx, testPoseAdminActor, dto.ImportRequest{
		Data:    genericJSON,
		Systems: []string{"时尚棚拍"},
	})
	if err != nil {
		t.Fatalf("Import generic failed: %v", err)
	}
	if genImp.Created != 1 || genImp.Source.Key != "studio-pack" {
		t.Fatalf("unexpected generic import: %+v", genImp)
	}
}

func TestAdultContentAndSSRFBlocking(t *testing.T) {
	db := testdb.OpenTestDB(t)
	ctx := context.Background()
	// 使用默认真实 outbound.ValidateOutboundURL 验证 SSRF 拦截
	svc := New(db, Deps{
		Objects:       newMemoryObjectStore(),
		UserResources: newMemoryUserResourceStore(),
	})

	// SSRF baseUrl 拦截：回环、云元数据内网 IP、非 http(s) 协议
	validJSON := `[{"id":"p1_front","体系":"全身单人","姿势编号":"P1","分类":"站姿","姿势名称":"站立","角度":"正面","缩略图":"t.jpg","原图":"i.jpg"}]`
	for _, badBase := range []string{
		"http://127.0.0.1:8080/poses",
		"http://169.254.169.254/latest/meta-data",
		"http://localhost/poses",
		"file:///etc/passwd",
		"https://user:pass@example.com/poses",
	} {
		if _, err := svc.PreviewImport(ctx, dto.ImportPreviewRequest{Data: validJSON, BaseURL: badBase}); err == nil {
			t.Fatalf("expected SSRF/invalid baseUrl %q to be rejected", badBase)
		}
	}

	// 条目内相对路径穿越与直接内网 URL 拦截
	traversalJSON := `[
		{"id":"p_trav","体系":"全身单人","姿势编号":"P1","分类":"站姿","姿势名称":"路径穿越","角度":"正面","缩略图":"t.jpg","原图":"../secret.jpg"},
		{"id":"p_ssrf","体系":"全身单人","姿势编号":"P2","分类":"站姿","姿势名称":"内网直连","角度":"正面","缩略图":"","原图":"http://127.0.0.1/internal.jpg"}
	]`
	previewSvc := New(db, Deps{Objects: newMemoryObjectStore(), UserResources: newMemoryUserResourceStore()})
	res, err := previewSvc.PreviewImport(ctx, dto.ImportPreviewRequest{
		Data:    traversalJSON,
		BaseURL: "https://8.8.8.8/poses",
	})
	if err != nil {
		t.Fatalf("PreviewImport unexpected error: %v", err)
	}
	if len(res.Systems) != 0 || len(res.Invalid) != 2 {
		t.Fatalf("expected both traversal & ssrf items rejected as invalid, got systems=%+v invalid=%+v", res.Systems, res.Invalid)
	}

	// 成人向体系与条目在预览、导入、自建上传均被拦截
	adultJSON := `[
		{"id":"nsfw_1_front","体系":"R18 成人姿势","姿势编号":"X1","分类":"情色","姿势名称":"成人动作","角度":"正面","缩略图":"t.jpg","原图":"i.jpg"},
		{"id":"safe_1_front","体系":"全身单人","姿势编号":"S1","分类":"站姿","姿势名称":"自然站立","角度":"正面","缩略图":"t.jpg","原图":"i.jpg"}
	]`
	mockSvc := New(db, Deps{
		Objects:       newMemoryObjectStore(),
		UserResources: newMemoryUserResourceStore(),
		ValidateURL:   mockValidatePublicURL,
	})
	adultPreview, err := mockSvc.PreviewImport(ctx, dto.ImportPreviewRequest{
		Data:    adultJSON,
		BaseURL: "https://poses.example.com/",
	})
	if err != nil {
		t.Fatalf("PreviewImport adult pack failed: %v", err)
	}
	if len(adultPreview.Systems) != 1 || adultPreview.Systems[0].Name != "全身单人" || len(adultPreview.Invalid) != 1 {
		t.Fatalf("expected adult entry filtered out, got systems=%+v invalid=%+v", adultPreview.Systems, adultPreview.Invalid)
	}
	if _, err := mockSvc.Import(ctx, testPoseAdminActor, dto.ImportRequest{
		Data:    adultJSON,
		BaseURL: "https://poses.example.com/",
		Systems: []string{"R18 成人姿势"},
	}); err == nil {
		t.Fatalf("expected importing adult system to be rejected")
	}

	pngBytes := makeTestPNG(t, 120, 180, color.RGBA{R: 100, G: 120, B: 200, A: 255})
	if _, err := mockSvc.CreateCustomItem(ctx, testPoseAdminActor, dto.CreateItemRequest{
		Name:   "NSFW 姿态",
		System: "自建",
		Data:   pngBytes,
	}); err == nil {
		t.Fatalf("expected adult custom upload to be rejected")
	}
}

func TestCustomUploadAndThumbnailGeneration(t *testing.T) {
	db := testdb.OpenTestDB(t)
	ctx := context.Background()
	objStore := newMemoryObjectStore()
	svc := New(db, Deps{
		Objects:       objStore,
		UserResources: newMemoryUserResourceStore(),
		ValidateURL:   mockValidatePublicURL,
	})

	// 上传一张 1000x600 的透明 PNG，验证缩略图被等比缩至 480x288 且转为 JPEG
	bigPNG := makeTestPNG(t, 1000, 600, color.RGBA{R: 220, G: 80, B: 60, A: 200})
	item, err := svc.CreateCustomItem(ctx, testPoseAdminActor, dto.CreateItemRequest{
		Name:     "奔跑瞬间",
		System:   "运动动态",
		Category: "跑步",
		Angle:    "diag",
		Code:     "RUN01",
		Keywords: "活力 跑步",
		Data:     bigPNG,
	})
	if err != nil {
		t.Fatalf("CreateCustomItem failed: %v", err)
	}
	if item.SourceKey != dto.SourceCustom || item.Status != dto.StatusReady || item.Angle != "斜侧" {
		t.Fatalf("unexpected custom item: %+v", item)
	}
	if item.Width != 1000 || item.Height != 600 || item.MimeType != "image/png" {
		t.Fatalf("unexpected image dimensions/mime: %+v", item)
	}

	thumbFile, err := svc.ReadItemFile(ctx, false, item.ID, dto.FileVariantThumb)
	if err != nil {
		t.Fatalf("ReadItemFile thumb failed: %v", err)
	}
	if thumbFile.MimeType != "image/jpeg" {
		t.Fatalf("expected thumbnail mime image/jpeg, got %s", thumbFile.MimeType)
	}
	thumbCfg, _, err := image.DecodeConfig(bytes.NewReader(thumbFile.Data))
	if err != nil {
		t.Fatalf("decode thumb config: %v", err)
	}
	if thumbCfg.Width != 480 || thumbCfg.Height != 288 {
		t.Fatalf("expected 480x288 thumbnail, got %dx%d", thumbCfg.Width, thumbCfg.Height)
	}

	// 非法图片内容应被拒收
	if _, err := svc.CreateCustomItem(ctx, testPoseAdminActor, dto.CreateItemRequest{
		Name:   "伪装脚本",
		System: "测试",
		Data:   []byte("<html>not an image</html>"),
	}); err == nil {
		t.Fatalf("expected non-image upload to fail")
	}
}

func TestSyncBatchAndRetryFailed(t *testing.T) {
	db := testdb.OpenTestDB(t)
	ctx := context.Background()
	objStore := newMemoryObjectStore()
	validJPG := makeTestJPEG(t, 800, 1200, color.RGBA{R: 50, G: 160, B: 90, A: 255})

	var mu sync.Mutex
	failSecond := true
	mockClient := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			mu.Lock()
			shouldFail := failSecond && strings.HasSuffix(req.URL.Path, "/p2.jpg")
			mu.Unlock()
			if shouldFail {
				return &http.Response{
					StatusCode: http.StatusInternalServerError,
					Status:     "500 Internal Server Error",
					Body:       io.NopCloser(strings.NewReader("upstream error")),
					Header:     make(http.Header),
				}, nil
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Status:     "200 OK",
				Body:       io.NopCloser(bytes.NewReader(validJPG)),
				Header:     http.Header{"Content-Type": []string{"image/jpeg"}},
			}, nil
		}),
	}

	svc := New(db, Deps{
		Objects:       objStore,
		UserResources: newMemoryUserResourceStore(),
		HTTPClient:    mockClient,
		ValidateURL:   mockValidatePublicURL,
	})

	packJSON := `[
		{"id":"sync_P1_front","体系":"同步测试","姿势编号":"P1","分类":"站姿","姿势名称":"姿势一","角度":"正面","缩略图":"","原图":"p1.jpg"},
		{"id":"sync_P2_front","体系":"同步测试","姿势编号":"P2","分类":"站姿","姿势名称":"姿势二","角度":"正面","缩略图":"","原图":"p2.jpg"}
	]`
	if _, err := svc.Import(ctx, testPoseAdminActor, dto.ImportRequest{
		Data:    packJSON,
		BaseURL: "https://poses.example.com/img/",
		Systems: []string{"同步测试"},
	}); err != nil {
		t.Fatalf("Import failed: %v", err)
	}

	// 第一批同步：1 成功 1 失败
	sync1, err := svc.SyncImages(ctx, testPoseAdminActor, dto.SyncRequest{Limit: 12})
	if err != nil {
		t.Fatalf("SyncImages first batch failed: %v", err)
	}
	if sync1.Processed != 2 || sync1.Succeeded != 1 || sync1.Failed != 1 || len(sync1.Failures) != 1 {
		t.Fatalf("unexpected sync1 result: %+v", sync1)
	}
	if sync1.Stats.Ready != 1 || sync1.Stats.Failed != 1 || sync1.Stats.Pending != 0 {
		t.Fatalf("unexpected stats after sync1: %+v", sync1.Stats)
	}

	// 修复上游后带 RetryFailed=true 重试：失败条目重新排队并同步成功
	mu.Lock()
	failSecond = false
	mu.Unlock()
	sync2, err := svc.SyncImages(ctx, testPoseAdminActor, dto.SyncRequest{Limit: 12, RetryFailed: true})
	if err != nil {
		t.Fatalf("SyncImages retry failed: %v", err)
	}
	if sync2.Processed != 1 || sync2.Succeeded != 1 || sync2.Failed != 0 || sync2.Stats.Ready != 2 || sync2.Stats.Failed != 0 {
		t.Fatalf("unexpected sync2 result: %+v", sync2)
	}
}

func TestCatalogFacetsVisibilityBulkAndUserCopyIsolation(t *testing.T) {
	db := testdb.OpenTestDB(t)
	ctx := context.Background()
	objStore := newMemoryObjectStore()
	userRes := newMemoryUserResourceStore()
	svc := New(db, Deps{
		Objects:       objStore,
		UserResources: userRes,
		ValidateURL:   mockValidatePublicURL,
	})

	imgA := makeTestJPEG(t, 600, 900, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	imgB := makeTestJPEG(t, 600, 900, color.RGBA{R: 40, G: 50, B: 60, A: 255})

	// 创建同组双视角 + 另一分类 + 另一体系
	p1Front, err := svc.CreateCustomItem(ctx, testPoseAdminActor, dto.CreateItemRequest{
		Name: "单人站姿", System: "全身单人", Category: "站姿", Angle: "正面", Code: "G1", Data: imgA,
	})
	if err != nil {
		t.Fatal(err)
	}
	p1Back, err := svc.CreateCustomItem(ctx, testPoseAdminActor, dto.CreateItemRequest{
		Name: "单人站姿", System: "全身单人", Category: "站姿", Angle: "背面", Code: "G1", Data: imgB,
	})
	if err != nil {
		t.Fatal(err)
	}
	p2Sit, err := svc.CreateCustomItem(ctx, testPoseAdminActor, dto.CreateItemRequest{
		Name: "单人坐姿", System: "全身单人", Category: "坐姿", Angle: "侧面", Code: "G2", Data: imgA,
	})
	if err != nil {
		t.Fatal(err)
	}
	p3Couple, err := svc.CreateCustomItem(ctx, testPoseAdminActor, dto.CreateItemRequest{
		Name: "双人合影", System: "双人互动", Category: "站姿", Angle: "俯视", Code: "G3", Data: imgB,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 验证三层 Facets 逐级收窄
	cat1, err := svc.Catalog(ctx, dto.CatalogQuery{System: "全身单人", Category: "站姿"})
	if err != nil {
		t.Fatalf("Catalog failed: %v", err)
	}
	if cat1.Total != 1 || len(cat1.Poses) != 1 || len(cat1.Poses[0].Items) != 2 {
		t.Fatalf("expected 1 pose with 2 angles, got %+v", cat1)
	}
	if cat1.Poses[0].Items[0].Angle != "正面" || cat1.Poses[0].Items[1].Angle != "背面" {
		t.Fatalf("expected angles sorted 正面 then 背面, got %+v", cat1.Poses[0].Items)
	}
	// systems 看全局（2 个体系），categories 看所选 system（站姿+坐姿=2），angles 看所选 system+category（正面+背面=2）
	if len(cat1.Facets.Systems) != 2 || len(cat1.Facets.Categories) != 2 || len(cat1.Facets.Angles) != 2 {
		t.Fatalf("unexpected narrowed facets: %+v", cat1.Facets)
	}

	// 停用 p2Sit：普通用户目录不可见且读图返回 404，管理员可预览
	disabled := false
	if _, err := svc.UpdateItem(ctx, testPoseAdminActor, p2Sit.ID, dto.UpdateItemRequest{Enabled: &disabled}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ReadItemFile(ctx, false, p2Sit.ID, dto.FileVariantImage); err == nil {
		t.Fatalf("expected non-admin read of disabled item to fail")
	} else {
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != http.StatusNotFound {
			t.Fatalf("expected 404 for non-admin disabled item, got %v", err)
		}
	}
	if _, err := svc.ReadItemFile(ctx, true, p2Sit.ID, dto.FileVariantImage); err != nil {
		t.Fatalf("expected admin preview of disabled item to succeed, got %v", err)
	}

	// 复制为个人资源：1..6 限制、跨用户隔离、删除姿势库原条目不影响用户已复制资源
	if _, err := svc.CopyToUserResources(ctx, "user-a", false, dto.CopyRequest{ItemIDs: []string{}}); err == nil {
		t.Fatalf("expected empty copy request to fail")
	}
	if _, err := svc.CopyToUserResources(ctx, "user-a", false, dto.CopyRequest{ItemIDs: []string{"a", "b", "c", "d", "e", "f", "g"}}); err == nil {
		t.Fatalf("expected >6 copy request to fail")
	}
	copyA, err := svc.CopyToUserResources(ctx, "user-a", false, dto.CopyRequest{ItemIDs: []string{p1Front.ID, p1Back.ID, p1Front.ID}})
	if err != nil {
		t.Fatalf("CopyToUserResources user-a failed: %v", err)
	}
	if len(copyA.Items) != 2 {
		t.Fatalf("expected 2 deduplicated copied items, got %+v", copyA.Items)
	}
	copyB, err := svc.CopyToUserResources(ctx, "user-b", false, dto.CopyRequest{ItemIDs: []string{p1Front.ID}})
	if err != nil {
		t.Fatalf("CopyToUserResources user-b failed: %v", err)
	}
	if copyA.Items[0].Resource.ID == copyB.Items[0].Resource.ID {
		t.Fatalf("expected distinct user resource IDs across users")
	}

	// 记录姿势库对象键，测试按体系批量操作 disable / enable / delete
	bulkDis, err := svc.Bulk(ctx, testPoseAdminActor, dto.BulkRequest{Action: "disable", SourceKey: dto.SourceCustom, System: "双人互动"})
	if err != nil || bulkDis.Affected != 1 {
		t.Fatalf("bulk disable failed: res=%+v err=%v", bulkDis, err)
	}
	bulkEn, err := svc.Bulk(ctx, testPoseAdminActor, dto.BulkRequest{Action: "enable", SourceKey: dto.SourceCustom, System: "双人互动"})
	if err != nil || bulkEn.Affected != 1 {
		t.Fatalf("bulk enable failed: res=%+v err=%v", bulkEn, err)
	}

	// 删除 p1Front 与整个「双人互动」体系：姿势库对象被清理，但 user-a/user-b 已复制的个人资源依然完好
	p1Rec, err := svc.repo.GetItem(ctx, p1Front.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DeleteItem(ctx, testPoseAdminActor, p1Front.ID); err != nil {
		t.Fatalf("DeleteItem failed: %v", err)
	}
	if objStore.has(p1Rec.ImageStorageKey) || objStore.has(p1Rec.ThumbStorageKey) {
		t.Fatalf("expected pose library objects removed on delete")
	}
	if len(userRes.byUser["user-a"][copyA.Items[0].Resource.ID]) == 0 || len(userRes.byUser["user-b"][copyB.Items[0].Resource.ID]) == 0 {
		t.Fatalf("expected copied user resources to remain intact after pose item deletion")
	}

	bulkDel, err := svc.Bulk(ctx, testPoseAdminActor, dto.BulkRequest{Action: "delete", SourceKey: dto.SourceCustom, System: "双人互动"})
	if err != nil || bulkDel.Affected != 1 {
		t.Fatalf("bulk delete failed: res=%+v err=%v", bulkDel, err)
	}
	if _, err := svc.ReadItemFile(ctx, true, p3Couple.ID, dto.FileVariantImage); err == nil {
		t.Fatalf("expected deleted item to return 404")
	}

	// 验证管理端分页与统计
	adminPage, err := svc.AdminList(ctx, dto.AdminQuery{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("AdminList failed: %v", err)
	}
	if adminPage.Total != 2 || adminPage.Stats.Total != 2 || adminPage.Stats.Ready != 2 || adminPage.Stats.Enabled != 1 {
		t.Fatalf("unexpected admin stats: total=%d stats=%+v", adminPage.Total, adminPage.Stats)
	}

	// 验证非管理员调用姿势库管理写方法一律被拒绝。
	nonAdmin := userprincipal.Actor{ID: "u-normal", Role: "user"}
	if _, err := svc.CreateCustomItem(ctx, nonAdmin, dto.CreateItemRequest{Name: "p", System: "s"}); err == nil {
		t.Fatal("CreateCustomItem must reject non-admin actor")
	}
	if _, err := svc.UpdateItem(ctx, nonAdmin, p3Couple.ID, dto.UpdateItemRequest{}); err == nil {
		t.Fatal("UpdateItem must reject non-admin actor")
	}
	if _, err := svc.DeleteItem(ctx, nonAdmin, p3Couple.ID); err == nil {
		t.Fatal("DeleteItem must reject non-admin actor")
	}
	if _, err := svc.Bulk(ctx, nonAdmin, dto.BulkRequest{Action: "enable", System: "单人"}); err == nil {
		t.Fatal("Bulk must reject non-admin actor")
	}
	if _, err := svc.Import(ctx, nonAdmin, dto.ImportRequest{Data: "[]"}); err == nil {
		t.Fatal("Import must reject non-admin actor")
	}
	if _, err := svc.SyncImages(ctx, nonAdmin, dto.SyncRequest{}); err == nil {
		t.Fatal("SyncImages must reject non-admin actor")
	}
}
