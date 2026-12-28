package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvasrepo "mfncanvas/internal/modules/canvas/repository"
	storageMod "mfncanvas/internal/modules/storage"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/kernel"
	sharedassets "mfncanvas/internal/shared/assets"
	"mfncanvas/internal/testutil/testdb"
)

type noopStorageReferenceLookup struct{}

func (noopStorageReferenceLookup) ListReferences(_ *gorm.DB, _ string) ([]storagedto.StorageObjectRef, error) {
	return nil, nil
}

type staticStorageSettingsGateway struct {
	policy storagedto.RuntimePolicy
}

func (g staticStorageSettingsGateway) LoadRuntimePolicy(_ *gorm.DB) (storagedto.RuntimePolicy, error) {
	return g.policy, nil
}

func seedReadyResourceForCanvasTest(t *testing.T, store *gorm.DB, owner, id, objectKey string) {
	t.Helper()
	now := time.Now().UTC()
	if err := storagerepository.NewStore(store).CreateResource(&storagedto.Resource{
		ID:        id,
		UserID:    owner,
		Kind:      "image",
		Status:    storagedto.ResourceStatusReady,
		Provider:  "local",
		ObjectKey: objectKey,
		MimeType:  "image/png",
		Size:      64,
		CreatedAt: now,
		UpdatedAt: now,
	}); err != nil {
		t.Fatalf("seed ready resource %s: %v", id, err)
	}
}

func listCanvasReferenceResourceIDs(t *testing.T, store *gorm.DB, ownerKey, canvasID string) []string {
	t.Helper()
	ownerID := sharedassets.CanvasProjectReferenceOwnerID(ownerKey, canvasID)
	var ids []string
	if err := store.Table("resource_references").
		Where("owner_type = ? AND owner_id = ?", storagedto.ResourceReferenceOwnerCanvasProject, ownerID).
		Order("resource_id ASC").
		Pluck("resource_id", &ids).Error; err != nil {
		t.Fatalf("query resource_references: %v", err)
	}
	return ids
}

func TestDuplicateCanvasProjectStripsRuntimeSharesReferencesTitleAndQuota(t *testing.T) {
	store := testdb.OpenTestDB(t)
	const owner = "owner-dup-1"
	const sourceID = "canvas-dup-src"
	seedReadyResourceForCanvasTest(t, store, owner, "res-dup-ready-1", "dup/ready1.png")

	now := time.Now().UTC().Format(time.RFC3339Nano)
	sourceData := `{
		"id":"` + sourceID + `",
		"title":"源画布项目",
		"connectionStyle":"step",
		"shareToken":"secret-share-token",
		"shareEnabled":true,
		"remoteContentHash":"hash-old",
		"pendingAgentRequest":{"id":"pending-req-1"},
		"autoTitlePending":true,
		"chatSessions":[{"id":"chat-1","text":"private"}],
		"activeChatId":"chat-1",
		"nodes":[
			{
				"id":"n-img",
				"type":"image",
				"title":"在途图",
				"metadata":{
					"storageKey":"resource:res-dup-ready-1",
					"content":"/api/resources/res-dup-ready-1/file",
					"assetId":"asset-stale-deleted",
					"mediaVersions":[{"id":"ver-stale-1","media":{"storageKey":"resource:res-dup-ready-1"}}],
					"mediaVersionArchive":[{"id":"ver-arch-1"}],
					"currentMediaVersionId":"ver-stale-1",
					"groupId":"grp-1",
					"collapsed":true,
					"accentColor":"teal",
					"expandedHeight":480,
					"fileUploadProgress":60,
					"progress":48,
					"startedAt":1700000000000,
					"status":"loading",
					"taskId":"task-running-1",
					"taskStatus":"running",
					"taskError":"some-error",
					"clientTaskId":"client-task-1",
					"deliveryReceipt":{"id":"rcpt-1"},
					"agentGenerationContinuation":{"step":2}
				}
			},
			{
				"id":"n-empty-running",
				"type":"image",
				"title":"空节点生成中",
				"metadata":{
					"status":"stopping",
					"progress":75,
					"startedAt":1700000001000,
					"taskId":"task-running-2",
					"taskStatus":"queued",
					"error":"timeout"
				}
			},
			{
				"id":"n-purged",
				"type":"image",
				"title":"已删断链",
				"metadata":{
					"storageKey":"resource:res-dup-purged",
					"content":"/api/resources/res-dup-purged/file",
					"status":"completed"
				}
			}
		],
		"connections":[{"id":"c1","fromNodeId":"n-img","toNodeId":"n-empty-running"}]
	}`
	if _, err := canvasrepo.NewStore(store).SaveUserCanvasProject(canvasmodel.CanvasProject{
		OwnerKey:    owner,
		ID:          sourceID,
		ProjectData: sourceData,
		Revision:    3,
		CreatedAt:   now,
		UpdatedAt:   now,
	}); err != nil {
		t.Fatal(err)
	}

	quotaLocked := false
	admitCalls := 0
	changedID := ""
	deps := CanvasDuplicateDeps{
		WithQuota: func(userID string, fn func() error) error {
			if userID != owner {
				t.Fatalf("unexpected quota userID=%q", userID)
			}
			quotaLocked = true
			return fn()
		},
		AdmitSaveTx: func(_ *gorm.DB, userID, _ string, _ int64, isNew bool) error {
			if userID != owner || !isNew {
				t.Fatalf("unexpected AdmitSaveTx args: userID=%q isNew=%v", userID, isNew)
			}
			admitCalls++
			return nil
		},
		ActiveAssets: func(_ *gorm.DB, _ string, _ []string) (map[string]string, error) {
			// asset-stale-deleted 已不存在，副本必须自动清除该失效 assetId 而保留 ready resource。
			return map[string]string{}, nil
		},
		ContainsInlineMedia: func(raw json.RawMessage) bool {
			return strings.Contains(string(raw), "data:image/")
		},
		OnChanged: func(gotOwner, canvasID string) {
			if gotOwner == owner {
				changedID = canvasID
			}
		},
	}

	summary, err := DuplicateCanvasProject(context.Background(), store, deps, owner, owner, sourceID, "")
	if err != nil {
		t.Fatalf("DuplicateCanvasProject failed: %v", err)
	}
	if !quotaLocked || admitCalls != 1 {
		t.Fatalf("expected WithQuota & single AdmitSaveTx call, got quotaLocked=%v admitCalls=%d", quotaLocked, admitCalls)
	}
	if summary.ID == "" || summary.ID == sourceID {
		t.Fatalf("expected new canvas id, got %q", summary.ID)
	}
	if summary.Title != "源画布项目（副本）" {
		t.Fatalf("unexpected default title: %q", summary.Title)
	}
	if summary.Revision != 1 || changedID != summary.ID {
		t.Fatalf("unexpected revision=%d changedID=%q", summary.Revision, changedID)
	}

	duplicated, found, err := canvasrepo.NewStore(store).FindUserCanvasProject(owner, summary.ID)
	if err != nil || !found {
		t.Fatalf("duplicated project not found: found=%v err=%v", found, err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(duplicated.ProjectData), &doc); err != nil {
		t.Fatal(err)
	}
	for _, forbiddenTop := range []string{"shareToken", "shareEnabled", "remoteContentHash", "activeChatId", "pendingAgentRequest", "autoTitlePending"} {
		if _, exists := doc[forbiddenTop]; exists {
			t.Fatalf("top-level transient key %q should be stripped", forbiddenTop)
		}
	}
	if sessions, ok := doc["chatSessions"].([]any); !ok || len(sessions) != 0 {
		t.Fatalf("chatSessions should be empty slice, got %#v", doc["chatSessions"])
	}
	if doc["connectionStyle"] != "step" {
		t.Fatalf("duplicated canvas should retain connectionStyle=step, got %#v", doc["connectionStyle"])
	}

	nodes, _ := doc["nodes"].([]any)
	if len(nodes) != 3 {
		t.Fatalf("expected 3 nodes, got %d", len(nodes))
	}
	imgMeta := nodes[0].(map[string]any)["metadata"].(map[string]any)
	for _, transient := range []string{"taskId", "taskStatus", "taskError", "clientTaskId", "deliveryReceipt", "agentGenerationContinuation", "fileUploadProgress", "progress", "startedAt", "mediaVersions", "mediaVersionArchive", "currentMediaVersionId", "assetId"} {
		if _, exists := imgMeta[transient]; exists {
			t.Fatalf("runtime/stale key %q should be stripped from node metadata", transient)
		}
	}
	if imgMeta["groupId"] != "grp-1" || imgMeta["collapsed"] != true || imgMeta["accentColor"] != "teal" || imgMeta["expandedHeight"] != float64(480) {
		t.Fatalf("duplicated node should retain group metadata, got %#v", imgMeta)
	}
	if imgMeta["status"] != "success" {
		t.Fatalf("materialized node status = %v, want success", imgMeta["status"])
	}
	if imgMeta["storageKey"] != "resource:res-dup-ready-1" {
		t.Fatalf("ready media storageKey should be preserved, got %v", imgMeta["storageKey"])
	}

	emptyMeta := nodes[1].(map[string]any)["metadata"].(map[string]any)
	if emptyMeta["status"] != "idle" {
		t.Fatalf("empty stopping node status = %v, want idle", emptyMeta["status"])
	}
	for _, transient := range []string{"error", "progress", "startedAt"} {
		if _, exists := emptyMeta[transient]; exists {
			t.Fatalf("%s field should be stripped: %#v", transient, emptyMeta)
		}
	}

	// 同账号共享 ready 媒体引用（零对象拷贝），已强删断链不进入新副本引用。
	refs := listCanvasReferenceResourceIDs(t, store, owner, summary.ID)
	if len(refs) != 1 || refs[0] != "res-dup-ready-1" {
		t.Fatalf("expected shared ready resource reference [res-dup-ready-1], got %v", refs)
	}

	// 标题超长自动截断至 200 rune 以内。
	longTitle := strings.Repeat("画", 230)
	longSummary, err := DuplicateCanvasProject(context.Background(), store, deps, owner, owner, sourceID, longTitle)
	if err != nil {
		t.Fatalf("duplicate with long custom title: %v", err)
	}
	if utf8.RuneCountInString(longSummary.Title) != canvasDuplicateTitleMaxRunes {
		t.Fatalf("expected truncated title runes=%d, got %d", canvasDuplicateTitleMaxRunes, utf8.RuneCountInString(longSummary.Title))
	}

	// 超长源标题拼接默认后缀同样合规截断。
	longSrcID := "canvas-long-title"
	longSrcData := `{"id":"` + longSrcID + `","title":"` + strings.Repeat("长", 210) + `","nodes":[],"connections":[]}`
	if _, err := canvasrepo.NewStore(store).SaveUserCanvasProject(canvasmodel.CanvasProject{
		OwnerKey: owner, ID: longSrcID, ProjectData: longSrcData, Revision: 1, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	longDefaultSummary, err := DuplicateCanvasProject(context.Background(), store, deps, owner, owner, longSrcID, "")
	if err != nil {
		t.Fatalf("duplicate with long source title: %v", err)
	}
	if utf8.RuneCountInString(longDefaultSummary.Title) > canvasDuplicateTitleMaxRunes || !strings.HasSuffix(longDefaultSummary.Title, canvasDuplicateTitleSuffix) {
		t.Fatalf("unexpected truncated default title: runes=%d title=%q", utf8.RuneCountInString(longDefaultSummary.Title), longDefaultSummary.Title)
	}

	// 配额超限（数量上限）拒绝。
	countExceededDeps := CanvasDuplicateDeps{
		AdmitSaveTx: func(_ *gorm.DB, _, _ string, _ int64, _ bool) error {
			return kernel.NewBusinessError(kernel.ReasonCanvasCountExceeded, "画布项目数量已达上限")
		},
	}
	_, err = DuplicateCanvasProject(context.Background(), store, countExceededDeps, owner, owner, sourceID, "")
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonCanvasCountExceeded {
		t.Fatalf("expected canvas_count_exceeded, got %v", err)
	}

	// 配额超限（结构化字节上限）拒绝。
	bytesExceededDeps := CanvasDuplicateDeps{
		AdmitSaveTx: func(_ *gorm.DB, _, _ string, _ int64, _ bool) error {
			return kernel.NewBusinessError(kernel.ReasonStructuredDataExceeded, "结构化数据容量不足")
		},
	}
	_, err = DuplicateCanvasProject(context.Background(), store, bytesExceededDeps, owner, owner, sourceID, "")
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonStructuredDataExceeded {
		t.Fatalf("expected structured_data_exceeded, got %v", err)
	}

	// 内嵌 data URL 媒体必须被 ContainsInlineMedia 拦截。
	inlineSrcID := "canvas-inline-media"
	inlineSrcData := `{"id":"` + inlineSrcID + `","title":"含内嵌图","nodes":[{"id":"n1","type":"text","metadata":{"content":"data:image/png;base64,AAAA"}}],"connections":[]}`
	if _, err := canvasrepo.NewStore(store).SaveUserCanvasProject(canvasmodel.CanvasProject{
		OwnerKey: owner, ID: inlineSrcID, ProjectData: inlineSrcData, Revision: 1, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := DuplicateCanvasProject(context.Background(), store, deps, owner, owner, inlineSrcID, ""); !errors.As(err, &appErr) || appErr.Status != 400 {
		t.Fatalf("expected 400 for inline media duplication, got %v", err)
	}
}

func TestCloneSharedCanvasProjectIsolationRewriteAndRollback(t *testing.T) {
	store := testdb.OpenTestDB(t)
	const sourceOwner = "owner-share-src"
	const targetOwner = "owner-share-dst"
	const sourceID = "canvas-share-clone-src"

	seedReadyResourceForCanvasTest(t, store, sourceOwner, "res-src-1", "src/1.png")
	seedReadyResourceForCanvasTest(t, store, sourceOwner, "res-src-2", "src/2.png")
	seedReadyResourceForCanvasTest(t, store, sourceOwner, "res-src-3", "src/3.png")

	now := time.Now().UTC().Format(time.RFC3339Nano)
	sourceData := `{
		"id":"` + sourceID + `",
		"title":"公开模板画布",
		"connectionStyle":"straight",
		"agentConfig":{"model":"secret-agent-model","systemPrompt":"private-sys"},
		"pendingAgentRequest":{"id":"pending-secret-1"},
		"sidePanel":{"open":true,"secret":"private-side"},
		"agentPanel":{"open":true,"secret":"private-panel"},
		"autoTitlePending":true,
		"chatSessions":[{"id":"s1","secret":"private-chat"}],
		"activeChatId":"s1",
		"nodes":[
			{
				"id":"n1",
				"type":"image",
				"title":"主图1",
				"metadata":{
					"storageKey":"resource:res-src-1",
					"content":"/api/resources/res-src-1/file",
					"assetId":"src-asset-1",
					"apiKey":"secret-api-key",
					"internalSecretField":"must-not-leak-node-field",
					"groupId":"grp-share-1",
					"collapsed":true,
					"accentColor":"teal",
					"expandedHeight":520,
					"fileUploadProgress":45,
					"status":"generating",
					"taskId":"src-task-1",
					"taskStatus":"running",
					"clientTaskId":"src-client-task-1",
					"deliveryReceipt":{"receipt":"private"},
					"mediaVersions":[{"id":"v1","media":{"storageKey":"resource:res-src-hidden"}}]
				}
			},
			{
				"id":"n2",
				"type":"video",
				"title":"视频2",
				"metadata":{
					"resourceKey":"res-src-2",
					"assetId":"src-asset-2",
					"status":"completed"
				}
			},
			{
				"id":"n3",
				"type":"text",
				"title":"多图Markdown文档",
				"metadata":{
					"content":"参考1：![图一](/api/resources/res-src-1/file)，参考2：![图二](/api/resources/res-src-3/file?v=1)与[原件](resource:res-src-2)！",
					"richText":{
						"type":"doc",
						"content":[
							{"type":"image","attrs":{"resourceKey":"res-src-3","src":"/api/resources/res-src-3/file"}}
						]
					}
				}
			}
		],
		"connections":[{"id":"e1","fromNodeId":"n1","toNodeId":"n2"}]
	}`
	if _, err := canvasrepo.NewStore(store).SaveUserCanvasProject(canvasmodel.CanvasProject{
		OwnerKey: sourceOwner, ID: sourceID, ProjectData: sourceData, Revision: 1, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	shareStatus, err := CreateCanvasShare(store, sourceOwner, sourceID, CanvasShareRequest{ExpiresDays: 7})
	if err != nil || shareStatus.Token == "" {
		t.Fatalf("create share: status=%+v err=%v", shareStatus, err)
	}

	// 1. 正常跨账号深克隆：以 PublicCanvasProject 白名单为起点，生成全新独立 resourceId、完整重写 resourceKey 与多 URL Markdown、零私密字段泄露。
	clonedCount := 0
	idMap := map[string]string{
		"res-src-1": "res-cloned-1",
		"res-src-2": "res-cloned-2",
		"res-src-3": "res-cloned-3",
	}
	deps := CanvasShareCloneDeps{
		CanvasDuplicateDeps: CanvasDuplicateDeps{
			AdmitSaveTx: func(_ *gorm.DB, _, _ string, _ int64, _ bool) error { return nil },
			ContainsInlineMedia: func(raw json.RawMessage) bool {
				return strings.Contains(string(raw), "data:image/")
			},
		},
		CloneResource: func(_ context.Context, srcOwner, dstUser, srcResID string) (string, error) {
			if srcOwner != sourceOwner || dstUser != targetOwner {
				t.Fatalf("unexpected clone owners: src=%q dst=%q", srcOwner, dstUser)
			}
			clonedCount++
			newID := idMap[srcResID]
			seedReadyResourceForCanvasTest(t, store, dstUser, newID, "dst/"+newID+".png")
			return newID, nil
		},
	}

	summary, err := CloneSharedCanvasProject(context.Background(), store, deps, targetOwner, targetOwner, shareStatus.Token)
	if err != nil {
		t.Fatalf("CloneSharedCanvasProject failed: %v", err)
	}
	if clonedCount != 3 {
		t.Fatalf("expected 3 resources cloned, got %d", clonedCount)
	}
	if summary.ID == "" || summary.ID == sourceID || summary.Title != "公开模板画布" || summary.Revision != 1 {
		t.Fatalf("unexpected clone summary: %+v", summary)
	}

	clonedProject, found, err := canvasrepo.NewStore(store).FindUserCanvasProject(targetOwner, summary.ID)
	if err != nil || !found {
		t.Fatalf("cloned project missing: found=%v err=%v", found, err)
	}
	serialized := clonedProject.ProjectData
	for _, forbidden := range []string{
		"res-src-1", "res-src-2", "res-src-3", "res-src-hidden",
		"src-asset-1", "src-asset-2", "secret-api-key",
		"src-task-1", "src-client-task-1", "deliveryReceipt", "private-chat", "mediaVersions", "fileUploadProgress",
		"agentConfig", "secret-agent-model", "pendingAgentRequest", "pending-secret-1",
		"sidePanel", "private-side", "agentPanel", "private-panel", "autoTitlePending",
		"internalSecretField", "must-not-leak-node-field", "/api/public/canvas-shares/",
	} {
		if strings.Contains(serialized, forbidden) {
			t.Fatalf("cloned project leaked %q: %s", forbidden, serialized)
		}
	}
	var clonedDoc map[string]any
	if err := json.Unmarshal([]byte(serialized), &clonedDoc); err != nil {
		t.Fatal(err)
	}
	if clonedDoc["connectionStyle"] != "straight" {
		t.Fatalf("cloned project should retain connectionStyle=straight, got %#v", clonedDoc["connectionStyle"])
	}
	clonedNode1Meta := clonedDoc["nodes"].([]any)[0].(map[string]any)["metadata"].(map[string]any)
	if clonedNode1Meta["status"] != "success" {
		t.Fatalf("cloned materialized node status = %v, want success", clonedNode1Meta["status"])
	}
	clonedNode2Meta := clonedDoc["nodes"].([]any)[1].(map[string]any)["metadata"].(map[string]any)
	if clonedNode2Meta["status"] != "success" || clonedNode2Meta["storageKey"] != "resource:res-cloned-2" || clonedNode2Meta["content"] != "/api/resources/res-cloned-2/file" {
		t.Fatalf("cloned resourceKey-only video node bindings mismatch: %#v", clonedNode2Meta)
	}
	clonedNode3Meta := clonedDoc["nodes"].([]any)[2].(map[string]any)["metadata"].(map[string]any)
	wantMarkdown := "参考1：![图一](/api/resources/res-cloned-1/file)，参考2：![图二](/api/resources/res-cloned-3/file?v=1)与[原件](resource:res-cloned-2)！"
	if clonedNode3Meta["content"] != wantMarkdown {
		t.Fatalf("cloned multi-URL markdown mismatch:\n got: %q\nwant: %q", clonedNode3Meta["content"], wantMarkdown)
	}
	richContent := clonedNode3Meta["richText"].(map[string]any)["content"].([]any)[0].(map[string]any)["attrs"].(map[string]any)
	if richContent["resourceKey"] != "res-cloned-3" || richContent["src"] != "/api/resources/res-cloned-3/file" {
		t.Fatalf("cloned richText resourceKey/src mismatch: %#v", richContent)
	}
	if clonedNode1Meta["groupId"] != "grp-share-1" || clonedNode1Meta["collapsed"] != true || clonedNode1Meta["accentColor"] != "teal" || clonedNode1Meta["expandedHeight"] != float64(520) {
		t.Fatalf("cloned node should retain group metadata, got %#v", clonedNode1Meta)
	}
	for _, expected := range []string{
		"resource:res-cloned-1",
		"/api/resources/res-cloned-1/file",
		"resource:res-cloned-2",
		"/api/resources/res-cloned-2/file",
		"/api/resources/res-cloned-3/file",
	} {
		if !strings.Contains(serialized, expected) {
			t.Fatalf("cloned project missing rewritten ref %q: %s", expected, serialized)
		}
	}

	// 目标画布 resource_references 只包含目标账号 3 个新 resourceId。
	targetRefs := listCanvasReferenceResourceIDs(t, store, targetOwner, summary.ID)
	if len(targetRefs) != 3 || targetRefs[0] != "res-cloned-1" || targetRefs[1] != "res-cloned-2" || targetRefs[2] != "res-cloned-3" {
		t.Fatalf("unexpected target resource_references: %v", targetRefs)
	}

	// 2. 拷贝中途失败：第 1 个资源已创建，第 2 个失败，必须立即清理第 1 个孤儿资源且不写入新画布。
	var cleanedIDs []string
	partialFailDeps := CanvasShareCloneDeps{
		CanvasDuplicateDeps: CanvasDuplicateDeps{
			AdmitSaveTx: func(_ *gorm.DB, _, _ string, _ int64, _ bool) error { return nil },
		},
		CloneResource: func(_ context.Context, _, dstUser, srcResID string) (string, error) {
			if srcResID == "res-src-1" {
				newID := "res-orphan-1"
				seedReadyResourceForCanvasTest(t, store, dstUser, newID, "dst/orphan-1.png")
				return newID, nil
			}
			return "", errors.New("upstream object copy failed")
		},
		CleanupClonedResources: func(_ context.Context, dstUser string, resourceIDs []string) error {
			if dstUser != targetOwner {
				t.Fatalf("unexpected cleanup user %q", dstUser)
			}
			cleanedIDs = append([]string(nil), resourceIDs...)
			return nil
		},
	}
	beforeCount, err := canvasrepo.NewStore(store).CountCanvasProjects(targetOwner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CloneSharedCanvasProject(context.Background(), store, partialFailDeps, targetOwner, targetOwner, shareStatus.Token); err == nil {
		t.Fatal("expected partial copy failure to return error")
	}
	if len(cleanedIDs) != 1 || cleanedIDs[0] != "res-orphan-1" {
		t.Fatalf("expected orphan [res-orphan-1] to be cleaned up, got %v", cleanedIDs)
	}
	afterCount, err := canvasrepo.NewStore(store).CountCanvasProjects(targetOwner)
	if err != nil {
		t.Fatal(err)
	}
	if afterCount != beforeCount {
		t.Fatalf("failed clone must not persist canvas project: before=%d after=%d", beforeCount, afterCount)
	}

	// 3. 落库阶段失败时通过真实 StorageService.ReleaseUnreferencedResourcesTx 软删并入 resource_deletion_jobs（零孤儿）。
	storageSvc := storagesvc.NewService(store, storagesvc.ServiceDeps{
		References: noopStorageReferenceLookup{},
	})
	calls := 0
	commitFailDeps := CanvasShareCloneDeps{
		CanvasDuplicateDeps: CanvasDuplicateDeps{
			AdmitSaveTx: func(_ *gorm.DB, _, _ string, _ int64, _ bool) error {
				calls++
				if calls == 1 {
					// 预检放行，模拟并发下在事务内复核时命中配额上限。
					return nil
				}
				return kernel.NewBusinessError(kernel.ReasonCanvasCountExceeded, "画布项目数量已达上限")
			},
		},
		CloneResource: func(_ context.Context, _, dstUser, srcResID string) (string, error) {
			newID := "res-txfail-" + srcResID
			seedReadyResourceForCanvasTest(t, store, dstUser, newID, "dst/txfail-"+srcResID+".png")
			return newID, nil
		},
		StorageService: &storageSvc,
	}
	_, err = CloneSharedCanvasProject(context.Background(), store, commitFailDeps, targetOwner, targetOwner, shareStatus.Token)
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonCanvasCountExceeded {
		t.Fatalf("expected canvas_count_exceeded on commit recheck, got %v", err)
	}
	var deletionJobCount int64
	if err := store.Table("resource_deletion_jobs").
		Where("resource_id IN ?", []string{"res-txfail-res-src-1", "res-txfail-res-src-2", "res-txfail-res-src-3"}).
		Count(&deletionJobCount).Error; err != nil {
		t.Fatal(err)
	}
	if deletionJobCount != 3 {
		t.Fatalf("expected 3 resource_deletion_jobs enqueued for rolled-back resources, got %d", deletionJobCount)
	}

	// 4. 命中 ContainsInlineMedia 时拒绝落库并清理已复制的孤儿资源。
	var inlineCleaned []string
	inlineFailDeps := deps
	inlineFailDeps.ContainsInlineMedia = func(_ json.RawMessage) bool { return true }
	inlineFailDeps.CloneResource = func(_ context.Context, _, dstUser, srcResID string) (string, error) {
		newID := "res-inline-fail-" + srcResID
		seedReadyResourceForCanvasTest(t, store, dstUser, newID, "dst/"+newID+".png")
		return newID, nil
	}
	inlineFailDeps.CleanupClonedResources = func(_ context.Context, _ string, resourceIDs []string) error {
		inlineCleaned = append([]string(nil), resourceIDs...)
		return nil
	}
	if _, err := CloneSharedCanvasProject(context.Background(), store, inlineFailDeps, targetOwner, targetOwner, shareStatus.Token); !errors.As(err, &appErr) || appErr.Status != 400 {
		t.Fatalf("expected 400 for inline media in shared clone, got %v", err)
	}
	if len(inlineCleaned) != 3 {
		t.Fatalf("expected 3 cloned resources cleaned up on inline media rejection, got %v", inlineCleaned)
	}

	// 5. 过期分享与撤销分享均返回 404 拒绝。
	shareRow, err := canvasrepo.NewStore(store).CanvasShareForProject(sourceOwner, sourceID)
	if err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Minute)
	shareRow.ExpiresAt = &past
	if err := canvasrepo.NewStore(store).SaveCanvasShare(shareRow); err != nil {
		t.Fatal(err)
	}
	if _, err := CloneSharedCanvasProject(context.Background(), store, deps, targetOwner, targetOwner, shareStatus.Token); !errors.As(err, &appErr) || appErr.Status != 404 {
		t.Fatalf("expired share must return 404, got %v", err)
	}

	recreated, err := CreateCanvasShare(store, sourceOwner, sourceID, CanvasShareRequest{Rotate: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := DeleteCanvasShare(store, sourceOwner, sourceID); err != nil {
		t.Fatal(err)
	}
	if _, err := CloneSharedCanvasProject(context.Background(), store, deps, targetOwner, targetOwner, recreated.Token); !errors.As(err, &appErr) || appErr.Status != 404 {
		t.Fatalf("revoked share must return 404, got %v", err)
	}
}

func TestCloneSharedCanvasProjectEnforcesFileLimitDailyQuotaAndCacheInvalidation(t *testing.T) {
	store := testdb.OpenTestDB(t)
	t.Setenv("DATA_DIR", t.TempDir())

	const sourceOwner = "owner-share-quota-src"
	const targetOwner = "owner-share-quota-dst"
	const sourceID = "canvas-share-quota-src"

	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339Nano)
	// 1) 写入真实本地 PNG 文件并建 ready 资源（超过 1MB 单文件上限时触发拦截，正常 1MB 内用于日配额校验）。
	pngHeader := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R',
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53, 0xde}
	smallPayload := append(append([]byte(nil), pngHeader...), bytes.Repeat([]byte{'a'}, 1024)...)
	smallKey := storagesvc.LocalResourceObjectKey(sourceOwner, "image", "small.png", "image/png", now)
	if err := storagesvc.PutLocalObject(smallKey, smallPayload); err != nil {
		t.Fatalf("put local small object: %v", err)
	}
	if err := storagerepository.NewStore(store).CreateResource(&storagedto.Resource{
		ID: "res-quota-small", UserID: sourceOwner, Kind: "image", Status: storagedto.ResourceStatusReady,
		Provider: "local", ObjectKey: smallKey, MimeType: "image/png", Size: int64(len(smallPayload)),
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	// 构造超出单文件大小上限（GeneratedFileMB = 2MB，此处 3MB）且底层对象文件根本不存在的资源元数据，
	// 验证前置只读预检直接零下载拦截返回 upload_file_too_large。
	if err := storagerepository.NewStore(store).CreateResource(&storagedto.Resource{
		ID: "res-quota-huge", UserID: sourceOwner, Kind: "image", Status: storagedto.ResourceStatusReady,
		Provider: "local", ObjectKey: "missing/never-downloaded.png", MimeType: "image/png", Size: 3 << 20,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	// 构造两个单文件合法（600KB <= 2MB），但总拷贝体积（1.2MB > DailyUploadMB 1MB）且底层文件不存在的资源，
	// 验证总拷贝体积前置预检零下载拒绝，且绝不扣减日配额。
	for _, id := range []string{"res-quota-sum-1", "res-quota-sum-2"} {
		if err := storagerepository.NewStore(store).CreateResource(&storagedto.Resource{
			ID: id, UserID: sourceOwner, Kind: "image", Status: storagedto.ResourceStatusReady,
			Provider: "local", ObjectKey: "missing/" + id + ".png", MimeType: "image/png", Size: 600 << 10,
			CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
	}

	makeShare := func(canvasID string, nodesJSON string) string {
		t.Helper()
		raw := `{"id":"` + canvasID + `","title":"配额测试","nodes":` + nodesJSON + `,"connections":[]}`
		if _, err := canvasrepo.NewStore(store).SaveUserCanvasProject(canvasmodel.CanvasProject{
			OwnerKey: sourceOwner, ID: canvasID, ProjectData: raw, Revision: 1, CreatedAt: nowStr, UpdatedAt: nowStr,
		}); err != nil {
			t.Fatal(err)
		}
		st, err := CreateCanvasShare(store, sourceOwner, canvasID, CanvasShareRequest{ExpiresDays: 1})
		if err != nil {
			t.Fatal(err)
		}
		return st.Token
	}

	hugeToken := makeShare(sourceID+"-huge", `[{"id":"n1","type":"image","metadata":{"storageKey":"resource:res-quota-huge"}}]`)
	smallToken := makeShare(sourceID+"-small", `[{"id":"n1","type":"image","metadata":{"storageKey":"resource:res-quota-small"}}]`)
	sumToken := makeShare(sourceID+"-sum", `[
		{"id":"n1","type":"image","metadata":{"storageKey":"resource:res-quota-sum-1"}},
		{"id":"n2","type":"image","metadata":{"storageKey":"resource:res-quota-sum-2"}}
	]`)

	policy := storagesvc.DefaultRuntimePolicy()
	policy.Resource.ResourceUploadMB = 1
	policy.Resource.GeneratedFileMB = 2
	policy.Resource.DailyUploadMB = 1
	policy.Resource.StoredFileGB = 1

	rt := storageMod.NewRuntime()
	// 故意不注入 Users（模拟裸 context.Background() 无隐式用户上下文），验证仍按显式 targetUserID 强制配额校验绝不放行。
	storageSvc := storagesvc.NewService(store, storagesvc.ServiceDeps{
		Settings:   staticStorageSettingsGateway{policy: policy},
		References: noopStorageReferenceLookup{},
		Runtime:    rt,
	})

	// 1. 超过 GeneratedFileMB（2MB）单文件上限的资源必须零下载直接拒绝返回 upload_file_too_large。
	_, err := CloneSharedCanvasProject(context.Background(), store, CanvasShareCloneDeps{
		StorageService: &storageSvc,
	}, targetOwner, targetOwner, hugeToken)
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonUploadFileTooLarge {
		t.Fatalf("expected upload_file_too_large, got %v", err)
	}

	// 2. 多资源总拷贝体积（1.2MB > DailyUploadMB 1MB）在零下载前被一次性只读预检拒绝，且日上传用量保持 0。
	_, err = CloneSharedCanvasProject(context.Background(), store, CanvasShareCloneDeps{
		StorageService: &storageSvc,
	}, targetOwner, targetOwner, sumToken)
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonDailyUploadExceeded {
		t.Fatalf("expected daily_upload_exceeded on total precheck, got %v", err)
	}
	today := time.Now().UTC().Format("2006-01-02")
	if used, err := storagerepository.NewStore(store).GetDailyUploadBytes(targetOwner, today); err != nil || used != 0 {
		t.Fatalf("precheck rejection must not charge daily upload bytes: used=%d err=%v", used, err)
	}

	// 3. 落库阶段失败触发回滚与孤儿资源清理时：绝不白扣目标账号每日上传配额，且失效配额缓存。
	commitCalls := 0
	_, err = CloneSharedCanvasProject(context.Background(), store, CanvasShareCloneDeps{
		CanvasDuplicateDeps: CanvasDuplicateDeps{
			AdmitSaveTx: func(_ *gorm.DB, _, _ string, _ int64, _ bool) error {
				commitCalls++
				if commitCalls == 1 {
					return nil
				}
				return kernel.NewBusinessError(kernel.ReasonCanvasCountExceeded, "画布项目数量已达上限")
			},
		},
		StorageService: &storageSvc,
	}, targetOwner, targetOwner, smallToken)
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonCanvasCountExceeded {
		t.Fatalf("expected canvas_count_exceeded on commit rollback, got %v", err)
	}
	if used, err := storagerepository.NewStore(store).GetDailyUploadBytes(targetOwner, today); err != nil || used != 0 {
		t.Fatalf("rolled-back clone must not leave charged daily upload bytes: used=%d err=%v", used, err)
	}

	// 4. 正常克隆成功后精确记账目标账号每日上传配额。
	if _, err := CloneSharedCanvasProject(context.Background(), store, CanvasShareCloneDeps{
		StorageService: &storageSvc,
	}, targetOwner, targetOwner, smallToken); err != nil {
		t.Fatalf("successful clone with bare ctx failed: %v", err)
	}
	if used, err := storagerepository.NewStore(store).GetDailyUploadBytes(targetOwner, today); err != nil || used != int64(len(smallPayload)) {
		t.Fatalf("daily upload bytes after clone = %d (err=%v), want %d", used, err, len(smallPayload))
	}

	// 5. 预占满当日剩余额度后，再克隆小资源必须命中 daily_upload_exceeded。
	remaining := (1 << 20) - int64(len(smallPayload))
	if err := storagerepository.NewStore(store).ReserveDailyUploadWithinQuota(targetOwner, today, remaining, 1<<20, 1<<30); err != nil {
		t.Fatalf("seed daily upload usage: %v", err)
	}
	_, err = CloneSharedCanvasProject(context.Background(), store, CanvasShareCloneDeps{
		StorageService: &storageSvc,
	}, targetOwner, targetOwner, smallToken)
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonDailyUploadExceeded {
		t.Fatalf("expected daily_upload_exceeded, got %v", err)
	}

	// 6. 清理孤儿资源后必须同步失效目标账号的存储配额缓存。
	seedReadyResourceForCanvasTest(t, store, targetOwner, "res-orphan-cache", "dst/orphan-cache.png")
	rt.Store(targetOwner, storageMod.AccountFileStorageUsage{UsedBytes: 9999}, 0)
	if _, _, hit := rt.Lookup(targetOwner); !hit {
		t.Fatal("expected seeded storage usage cache entry")
	}
	if err := cleanupSharedClonedResources(context.Background(), store, CanvasShareCloneDeps{
		StorageService: &storageSvc,
	}, targetOwner, targetOwner, []string{"res-orphan-cache"}); err != nil {
		t.Fatalf("cleanupSharedClonedResources failed: %v", err)
	}
	if _, _, hit := rt.Lookup(targetOwner); hit {
		t.Fatal("cleanupSharedClonedResources must invalidate target account storage usage cache")
	}
}

func TestCloneSharedCanvasProjectToleratesPurgedNodeStripsNestedAssetIDAndKeepsVideoPreview(t *testing.T) {
	store := testdb.OpenTestDB(t)
	t.Setenv("DATA_DIR", t.TempDir())

	const sourceOwner = "owner-share-broken-src"
	const targetOwner = "owner-share-broken-dst"
	const sourceID = "canvas-share-broken-src"

	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339Nano)
	pngHeader := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R',
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53, 0xde}
	imgBytes := append(append([]byte(nil), pngHeader...), bytes.Repeat([]byte{'b'}, 256)...)
	imgKey := storagesvc.LocalResourceObjectKey(sourceOwner, "image", "healthy.png", "image/png", now)
	posterKey := storagesvc.LocalResourceObjectKey(sourceOwner, "image", "poster.png", "image/png", now)
	if err := storagesvc.PutLocalObject(imgKey, imgBytes); err != nil {
		t.Fatal(err)
	}
	if err := storagesvc.PutLocalObject(posterKey, imgBytes); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		id, key string
	}{
		{"res-broken-healthy", imgKey},
		{"res-broken-poster", posterKey},
	} {
		if err := storagerepository.NewStore(store).CreateResource(&storagedto.Resource{
			ID: item.id, UserID: sourceOwner, Kind: "image", Status: storagedto.ResourceStatusReady,
			Provider: "local", ObjectKey: item.key, MimeType: "image/png", Size: int64(len(imgBytes)),
			CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	// 故意不创建 res-broken-purged（模拟源账号单节点素材已被强删）。

	sourceData := `{
		"id":"` + sourceID + `",
		"title":"含断链与视频封面画布",
		"nodes":[
			{
				"id":"n-ok",
				"type":"image",
				"title":"健康图片",
				"metadata":{
					"storageKey":"resource:res-broken-healthy",
					"content":"/api/resources/res-broken-healthy/file",
					"assetId":"src-top-asset-1",
					"status":"success"
				}
			},
			{
				"id":"n-purged",
				"type":"image",
				"title":"已强删图片",
				"metadata":{
					"storageKey":"resource:res-broken-purged",
					"content":"/api/resources/res-broken-purged/file",
					"previewContent":"/api/resources/res-broken-purged/file",
					"status":"success"
				}
			},
			{
				"id":"n-video",
				"type":"video",
				"title":"带封面视频",
				"metadata":{
					"storageKey":"resource:res-broken-healthy",
					"content":"/api/resources/res-broken-healthy/file",
					"previewContent":"/api/resources/res-broken-poster/file",
					"videoPreview":{
						"storageKey":"resource:res-broken-poster",
						"content":"/api/resources/res-broken-poster/file",
						"assetId":"src-nested-vp-asset",
						"width":640
					},
					"status":"success"
				}
			},
			{
				"id":"n-text",
				"type":"text",
				"title":"图文说明",
				"metadata":{
					"content":"健康图：![ok](/api/resources/res-broken-healthy/file)，断链图：![bad](/api/resources/res-broken-purged/file?v=1)！",
					"richText":{
						"type":"doc",
						"content":[
							{"type":"image","attrs":{"assetId":"src-nested-rich-asset","resourceKey":"res-broken-healthy","src":"/api/resources/res-broken-healthy/file"}}
						]
					}
				}
			}
		],
		"connections":[]
	}`
	if _, err := canvasrepo.NewStore(store).SaveUserCanvasProject(canvasmodel.CanvasProject{
		OwnerKey: sourceOwner, ID: sourceID, ProjectData: sourceData, Revision: 1, CreatedAt: nowStr, UpdatedAt: nowStr,
	}); err != nil {
		t.Fatal(err)
	}
	shareStatus, err := CreateCanvasShare(store, sourceOwner, sourceID, CanvasShareRequest{ExpiresDays: 1})
	if err != nil {
		t.Fatal(err)
	}

	policy := storagesvc.DefaultRuntimePolicy()
	storageSvc := storagesvc.NewService(store, storagesvc.ServiceDeps{
		Settings:   staticStorageSettingsGateway{policy: policy},
		References: noopStorageReferenceLookup{},
	})

	summary, err := CloneSharedCanvasProject(context.Background(), store, CanvasShareCloneDeps{
		StorageService: &storageSvc,
	}, targetOwner, targetOwner, shareStatus.Token)
	if err != nil {
		t.Fatalf("CloneSharedCanvasProject with single purged node must succeed, got %v", err)
	}
	cloned, found, err := canvasrepo.NewStore(store).FindUserCanvasProject(targetOwner, summary.ID)
	if err != nil || !found {
		t.Fatalf("cloned project not found: found=%v err=%v", found, err)
	}
	raw := cloned.ProjectData
	for _, leaked := range []string{
		"res-broken-healthy", "res-broken-poster", "res-broken-purged",
		"src-top-asset-1", "src-nested-vp-asset", "src-nested-rich-asset", `"assetId"`,
		"/api/public/canvas-shares/",
	} {
		if strings.Contains(raw, leaked) {
			t.Fatalf("cloned canvas leaked %q: %s", leaked, raw)
		}
	}

	var doc map[string]any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatal(err)
	}
	nodes := doc["nodes"].([]any)
	purgedMeta := nodes[1].(map[string]any)["metadata"].(map[string]any)
	if purgedMeta["status"] != "idle" {
		t.Fatalf("purged node must degrade to idle, got %#v", purgedMeta)
	}
	if _, hasContent := purgedMeta["content"]; hasContent {
		t.Fatalf("purged node must strip content, got %#v", purgedMeta)
	}
	if _, hasStorage := purgedMeta["storageKey"]; hasStorage {
		t.Fatalf("purged node must strip storageKey, got %#v", purgedMeta)
	}

	videoMeta := nodes[2].(map[string]any)["metadata"].(map[string]any)
	vp, ok := videoMeta["videoPreview"].(map[string]any)
	if !ok || !strings.HasPrefix(canvasStringValue(vp["content"]), "/api/resources/") {
		t.Fatalf("cloned video node lost videoPreview cover: %#v", videoMeta)
	}
	if !strings.HasPrefix(canvasStringValue(videoMeta["previewContent"]), "/api/resources/") {
		t.Fatalf("cloned video node lost previewContent: %#v", videoMeta)
	}

	textMeta := nodes[3].(map[string]any)["metadata"].(map[string]any)
	textContent := canvasStringValue(textMeta["content"])
	if !strings.Contains(textContent, "健康图：![ok](/api/resources/") || !strings.Contains(textContent, "断链图：![bad]()！") {
		t.Fatalf("cloned text node did not accurately strip purged URL while keeping healthy URL: %q", textContent)
	}

	refs := listCanvasReferenceResourceIDs(t, store, targetOwner, summary.ID)
	if len(refs) != 2 {
		t.Fatalf("expected exactly 2 healthy cloned resource references (image + video poster), got %v", refs)
	}
}
