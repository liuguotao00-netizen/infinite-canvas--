package application

import (
	"encoding/json"
	"errors"
	"mfncanvas/internal/modules/canvas/document"
	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	"mfncanvas/internal/platform/kernel"
	sharedassets "mfncanvas/internal/shared/assets"
	"mfncanvas/internal/testutil/testdb"
	"reflect"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestCheckCanvasAssetUsageTxSeparatesPrimaryHistoryAndPreviewReferences(t *testing.T) {
	store := testdb.OpenTestDB(t)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	projectData := `{
		"id":"c1","title":"引用测试",
		"nodes":[
			{"id":"n-primary","type":"image","title":"主图","metadata":{"assetId":"asset-primary","storageKey":"resource:res-primary","content":"/api/resources/res-primary/file"}},
			{"id":"n-history","type":"image","title":"历史","metadata":{"assetId":"asset-current","storageKey":"resource:res-current","content":"/api/resources/res-current/file",
				"mediaVersions":[{"id":"v1","media":{"assetId":"asset-history","storageKey":"resource:res-history"}}]}},
			{"id":"n-text","type":"text","title":"文本","metadata":{"assetId":"asset-text","content":"文字"}}
		],
		"connections":[],
		"chatSessions":[{"id":"s1","messages":[{"id":"m1","images":[{"assetId":"asset-preview","storageKey":"resource:res-preview"}]}]}]
	}`
	if err := store.Create(&canvasmodel.CanvasProject{
		OwnerKey: "owner-ref", ID: "c1", Revision: 1, CreatedAt: now, UpdatedAt: now, ProjectData: projectData,
	}).Error; err != nil {
		t.Fatal(err)
	}
	// 其他账号画布的引用不参与本账号校验。
	if err := store.Create(&canvasmodel.CanvasProject{
		OwnerKey: "owner-other", ID: "c-other", Revision: 1, CreatedAt: now, UpdatedAt: now,
		ProjectData: `{"id":"c-other","nodes":[{"id":"n-x","type":"image","metadata":{"assetId":"asset-primary"}}]}`,
	}).Error; err != nil {
		t.Fatal(err)
	}
	checks := []CanvasAssetUsageCheck{
		{AssetID: "asset-primary", ResourceIDs: []string{"res-primary"}, CheckHistory: false},
		{AssetID: "asset-history", ResourceIDs: []string{"res-history"}, CheckHistory: false},
		{AssetID: "asset-preview", ResourceIDs: []string{"res-preview"}, CheckHistory: false},
		{AssetID: "asset-text", ResourceIDs: nil, CheckHistory: false},
	}
	var conflicts []CanvasAssetUsageConflict
	err := store.Transaction(func(tx *gorm.DB) error {
		if err := LockCanvasOwnerTx(tx, "owner-ref"); err != nil {
			return err
		}
		found, checkErr := CheckCanvasAssetUsageTx(tx, "owner-ref", checks)
		if checkErr != nil {
			return checkErr
		}
		conflicts = found
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// 替换主资源（CheckHistory=false）只阻止主媒体引用；历史/预览分开不阻塞替换。
	if len(conflicts) != 2 {
		t.Fatalf("replacement conflicts = %+v", conflicts)
	}
	byAsset := map[string]CanvasAssetUsageConflict{}
	for _, conflict := range conflicts {
		byAsset[conflict.AssetID] = conflict
	}
	if c, ok := byAsset["asset-primary"]; !ok || len(c.CanvasIDs) != 1 || c.CanvasIDs[0] != "c1" || c.Scopes[0] != "primary" {
		t.Fatalf("primary conflict = %+v", byAsset)
	}
	if c, ok := byAsset["asset-text"]; !ok || c.NodeIDs[0] != "n-text" {
		t.Fatalf("text node primary asset conflict = %+v", byAsset)
	}
	if _, ok := byAsset["asset-history"]; ok {
		t.Fatalf("history reference must not block replacement: %+v", byAsset["asset-history"])
	}
	if _, ok := byAsset["asset-preview"]; ok {
		t.Fatalf("preview reference must not block replacement: %+v", byAsset["asset-preview"])
	}
	// 归档/删除/回收（CheckHistory=true）：主媒体、历史与预览引用都要分开报告并阻止。
	historyChecks := []CanvasAssetUsageCheck{
		{AssetID: "asset-history", ResourceIDs: []string{"res-history"}, CheckHistory: true},
		{AssetID: "asset-preview", ResourceIDs: []string{"res-preview"}, CheckHistory: true},
		{AssetID: "asset-current", ResourceIDs: []string{"res-current"}, CheckHistory: true},
	}
	err = store.Transaction(func(tx *gorm.DB) error {
		if err := LockCanvasOwnerTx(tx, "owner-ref"); err != nil {
			return err
		}
		found, checkErr := CheckCanvasAssetUsageTx(tx, "owner-ref", historyChecks)
		if checkErr != nil {
			return checkErr
		}
		conflicts = found
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts) != 3 {
		t.Fatalf("history/delete conflicts = %+v", conflicts)
	}
	historyScopes := map[string][]string{}
	for _, conflict := range conflicts {
		historyScopes[conflict.AssetID] = conflict.Scopes
	}
	if len(historyScopes["asset-history"]) != 1 || historyScopes["asset-history"][0] != "history" {
		t.Fatalf("history scopes = %+v", historyScopes)
	}
	if len(historyScopes["asset-preview"]) != 1 || historyScopes["asset-preview"][0] != "preview" {
		t.Fatalf("preview scopes = %+v", historyScopes)
	}
	if len(historyScopes["asset-current"]) != 1 || historyScopes["asset-current"][0] != "primary" {
		t.Fatalf("current scopes = %+v", historyScopes)
	}
}

// TestCheckCanvasAssetUsageTxPrefilterStillFindsEscapedReferences 验证快速路径不会漏掉 Unicode/转义写法，
// 且未命中快速路径的损坏文档仍按 fail-closed 返回解析错误。
func TestCheckCanvasAssetUsageTxPrefilterStillFindsEscapedReferences(t *testing.T) {
	store := testdb.OpenTestDB(t)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if err := store.Create(&canvasmodel.CanvasProject{
		OwnerKey: "owner-escape", ID: "c-unicode", Revision: 1, CreatedAt: now, UpdatedAt: now,
		ProjectData: `{"id":"c-unicode","nodes":[{"id":"n1","type":"image","metadata":{"assetId":"\u0061sset-escape","storageKey":"resource:res-other"}}]}`,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Create(&canvasmodel.CanvasProject{
		OwnerKey: "owner-escape", ID: "c-slash", Revision: 1, CreatedAt: now, UpdatedAt: now,
		ProjectData: `{"id":"c-slash","nodes":[{"id":"n1","type":"image","metadata":{"content":"\/api\/resources\/res-escape\/file"}}]}`,
	}).Error; err != nil {
		t.Fatal(err)
	}
	checks := []CanvasAssetUsageCheck{{AssetID: "asset-escape", ResourceIDs: []string{"res-escape"}, CheckHistory: true}}
	var conflicts []CanvasAssetUsageConflict
	err := store.Transaction(func(tx *gorm.DB) error {
		if err := LockCanvasOwnerTx(tx, "owner-escape"); err != nil {
			return err
		}
		found, checkErr := CheckCanvasAssetUsageTx(tx, "owner-escape", checks)
		if checkErr != nil {
			return checkErr
		}
		conflicts = found
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts) != 1 || len(conflicts[0].CanvasIDs) != 2 {
		t.Fatalf("escaped references must be detected: %+v", conflicts)
	}
	// 不含任何目标令牌的损坏文档也不能被快速路径当作无引用跳过。
	if err := store.Create(&canvasmodel.CanvasProject{
		OwnerKey: "owner-escape", ID: "c-broken", Revision: 1, CreatedAt: now, UpdatedAt: now,
		ProjectData: `{"nodes":[{"id":"broken"`,
	}).Error; err != nil {
		t.Fatal(err)
	}
	err = store.Transaction(func(tx *gorm.DB) error {
		if err := LockCanvasOwnerTx(tx, "owner-escape"); err != nil {
			return err
		}
		_, checkErr := CheckCanvasAssetUsageTx(tx, "owner-escape", checks)
		return checkErr
	})
	if err == nil {
		t.Fatal("malformed document without target tokens must still fail closed")
	}
}

func TestCheckCanvasAssetUsageTxPropagatesQueryAndParseErrors(t *testing.T) {
	store := testdb.OpenTestDB(t)
	if _, err := CheckCanvasAssetUsageTx(store, "owner-err", []CanvasAssetUsageCheck{{AssetID: "a1"}}); err != nil {
		t.Fatal(err)
	}
	if err := store.Create(&canvasmodel.CanvasProject{
		OwnerKey: "owner-err", ID: "c1", Revision: 1, ProjectData: "{not-json",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := CheckCanvasAssetUsageTx(store, "owner-err", []CanvasAssetUsageCheck{{AssetID: "a1"}}); err == nil {
		t.Fatal("malformed canvas data must fail closed instead of silently allowing asset mutation")
	}
	if err := store.Migrator().DropTable(&canvasmodel.CanvasProject{}); err != nil {
		t.Fatal(err)
	}
	if _, err := CheckCanvasAssetUsageTx(store, "owner-err", []CanvasAssetUsageCheck{{AssetID: "a1"}}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "canvas_projects") {
		t.Fatalf("query error must propagate, err=%v", err)
	}
}

// TestCheckCanvasAssetUsageTxScansMediaVersionsTableAndCandidates 验证素材反向守卫同时扫描
// 文档 mediaVersions[].candidates 与持久化表 canvas_media_versions（含主图/候选/快照），
// 避免归档/删除/回收误放行被版本表或候选引用的原件，且损坏版本 JSON 按 fail-closed 报错。
func TestCheckCanvasAssetUsageTxScansMediaVersionsTableAndCandidates(t *testing.T) {
	store := testdb.OpenTestDB(t)
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339Nano)
	// 文档内 mediaVersions 条目故意不包含 media 字段，仅包含 candidates，验证不会被 continue 跳过。
	docData := `{
		"id":"c-live","title":"版本候选守卫",
		"nodes":[{
			"id":"n1","type":"image","title":"图",
			"metadata":{
				"assetId":"asset-main","storageKey":"resource:res-main",
				"mediaVersions":[{"id":"v-doc","candidates":[{"outputIndex":0,"media":{"assetId":"asset-doc-cand","storageKey":"resource:res-doc-cand"}}]}]
			}
		}],
		"connections":[]
	}`
	if err := store.Create(&canvasmodel.CanvasProject{
		OwnerKey: "owner-ver-guard", ID: "c-live", Revision: 1, CreatedAt: nowStr, UpdatedAt: nowStr, ProjectData: docData,
	}).Error; err != nil {
		t.Fatal(err)
	}
	// canvas_media_versions 表中的历史版本：包含主图、候选与输入快照引用（文档投影里不包含它们）。
	versions := []canvasmodel.CanvasMediaVersion{
		{
			ID: "ver-table-1", OwnerKey: "owner-ver-guard", CanvasID: "c-live", NodeID: "n1", VersionNumber: 1,
			Source: "generate", DedupKey: "d1", MediaFingerprint: "f1",
			MediaJSON:         `{"assetId":"asset-table-main","storageKey":"resource:res-table-main"}`,
			CandidatesJSON:    `[{"outputIndex":0,"media":{"assetId":"asset-table-cand","storageKey":"resource:res-table-cand"}}]`,
			InputSnapshotJSON: `{"ref":"resource:res-table-snap"}`,
			CreatedAt:         now,
		},
		{
			// 软删除画布的历史版本不阻塞存活画布的素材引用检查。
			ID: "ver-table-del", OwnerKey: "owner-ver-guard", CanvasID: "c-soft-del", NodeID: "n1", VersionNumber: 1,
			Source: "generate", DedupKey: "d2", MediaFingerprint: "f2",
			MediaJSON: `{"assetId":"asset-deleted-canvas","storageKey":"resource:res-deleted-canvas"}`,
			CreatedAt: now,
		},
	}
	for i := range versions {
		if err := store.Create(&versions[i]).Error; err != nil {
			t.Fatal(err)
		}
	}

	checks := []CanvasAssetUsageCheck{
		{AssetID: "asset-doc-cand", ResourceIDs: []string{"res-doc-cand"}, CheckHistory: true},
		{AssetID: "asset-table-main", ResourceIDs: []string{"res-table-main"}, CheckHistory: true},
		{AssetID: "asset-table-cand", ResourceIDs: []string{"res-table-cand"}, CheckHistory: true},
		{AssetID: "asset-snap-only", ResourceIDs: []string{"res-table-snap"}, CheckHistory: true},
		{AssetID: "asset-deleted-canvas", ResourceIDs: []string{"res-deleted-canvas"}, CheckHistory: true},
	}
	var conflicts []CanvasAssetUsageConflict
	if err := store.Transaction(func(tx *gorm.DB) error {
		if err := LockCanvasOwnerTx(tx, "owner-ver-guard"); err != nil {
			return err
		}
		var err error
		conflicts, err = CheckCanvasAssetUsageTx(tx, "owner-ver-guard", checks)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	byAsset := map[string]CanvasAssetUsageConflict{}
	for _, item := range conflicts {
		byAsset[item.AssetID] = item
	}
	for _, want := range []string{"asset-doc-cand", "asset-table-main", "asset-table-cand", "asset-snap-only"} {
		item, ok := byAsset[want]
		if !ok || len(item.CanvasIDs) != 1 || item.CanvasIDs[0] != "c-live" || len(item.Scopes) != 1 || item.Scopes[0] != "history" {
			t.Fatalf("missing expected history conflict for %s: got %+v", want, byAsset)
		}
	}
	if _, ok := byAsset["asset-deleted-canvas"]; ok {
		t.Fatalf("soft-deleted canvas version should not block live asset guard: %+v", byAsset["asset-deleted-canvas"])
	}

	// 仅替换主资源（CheckHistory=false）不应被历史版本表误阻塞。
	replaceChecks := []CanvasAssetUsageCheck{
		{AssetID: "asset-table-main", ResourceIDs: []string{"res-table-main"}, CheckHistory: false},
		{AssetID: "asset-table-cand", ResourceIDs: []string{"res-table-cand"}, CheckHistory: false},
	}
	if err := store.Transaction(func(tx *gorm.DB) error {
		found, err := CheckCanvasAssetUsageTx(tx, "owner-ver-guard", replaceChecks)
		if err != nil {
			return err
		}
		if len(found) != 0 {
			t.Fatalf("CheckHistory=false must not block on history table, got %+v", found)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// 版本表 JSON 损坏必须 fail-closed 返回错误。
	if err := store.Create(&canvasmodel.CanvasMediaVersion{
		ID: "ver-table-broken", OwnerKey: "owner-ver-guard", CanvasID: "c-live", NodeID: "n1", VersionNumber: 2,
		Source: "generate", DedupKey: "d-broken", MediaFingerprint: "f-broken",
		MediaJSON: `{broken`, CreatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Transaction(func(tx *gorm.DB) error {
		_, err := CheckCanvasAssetUsageTx(tx, "owner-ver-guard", []CanvasAssetUsageCheck{
			{AssetID: "asset-unrelated", CheckHistory: true},
		})
		return err
	}); err == nil {
		t.Fatal("malformed canvas_media_versions JSON must fail closed")
	}
}

// TestCanvasQuotaIncludesMediaVersionBytes 验证画布保存准入、QuotaBytes 与 CanvasStorageUsage
// 均统一计入 canvas_media_versions 字节数，防止通过画布或素材绕过结构化容量上限。
func TestCanvasQuotaIncludesMediaVersionBytes(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	ctx := canvasSyncTestContext("owner-quota-ver")
	const canvasID = "canvas-quota-ver"
	createSyncTestCanvas(t, projects, ctx, canvasID)
	seedCanvasNodeForVersion(t, projects, ctx, canvasID, "n1", 1)

	bigPrompt := strings.Repeat("a", 512)
	if _, err := projects.CreateCanvasMediaVersion(ctx, canvasID, canvassvc.CanvasMediaVersionCreateRequest{
		ID: "ver-quota-big", NodeID: "n1", Source: canvassvc.CanvasMediaVersionSourceGenerate,
		Media:      json.RawMessage(`{"content":"https://cdn.example/big.png"}`),
		Generation: json.RawMessage(`{"prompt":"` + bigPrompt + `"}`),
		DedupKey:   "ver-quota-big",
	}); err != nil {
		t.Fatalf("create version: %v", err)
	}

	// QuotaBytes 与 CanvasStorageUsage 必须包含版本表字节数（> 512）。
	quotaBytes, err := QuotaBytes(store, "owner-quota-ver")
	if err != nil || quotaBytes < 512 {
		t.Fatalf("QuotaBytes=%d err=%v, expected to include version bytes (>=512)", quotaBytes, err)
	}
	usageBytes, count, err := canvassvc.CanvasStorageUsage(store, "owner-quota-ver")
	if err != nil || count != 1 || usageBytes != quotaBytes {
		t.Fatalf("CanvasStorageUsage=(%d,%d) err=%v, want bytes=%d count=1", usageBytes, count, err, quotaBytes)
	}

	// 将容量上限设为仅能容纳画布正文但不足以同时容纳版本表 + 新写入，画布保存必须返回结构化容量不足。
	projects.Limits = func(*gorm.DB) (int64, int64, error) { return 100, quotaBytes + 10, nil }
	_, err = projects.RenameCanvasProject(ctx, canvasID, strings.Repeat("b", 64))
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonStructuredDataExceeded {
		t.Fatalf("canvas save must include version bytes in quota check, got err=%v", err)
	}
}

// TestSaveCanvasPreservesResourceReferencesForBareKeysAndMultiURLMarkdown 验证根治 1：
// 节点内含 resourceId / resourceKey 裸 ID、以及文本节点多段 Markdown 内嵌多个 /api/resources/<id>/file 与 resource:<id> 时，
// 经 ApplyCanvasOperations 保存后 resource_references 100% 完整留存，杜绝窄版提取器抹除在用对象存储引用。
func TestSaveCanvasPreservesResourceReferencesForBareKeysAndMultiURLMarkdown(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	const owner = "owner-refs-full"
	const canvasID = "canvas-refs-full"
	ctx := canvasSyncTestContext(owner)
	now := time.Now().UTC()

	for _, id := range []string{"res-bare-id", "res-bare-key", "res-md-1", "res-md-2", "res-md-3"} {
		if err := storagerepository.NewStore(store).CreateResource(&storagedto.Resource{
			ID: id, UserID: owner, Kind: "image", Status: storagedto.ResourceStatusReady,
			Provider: "local", ObjectKey: "refs/" + id + ".png", MimeType: "image/png", Size: 32,
			CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatalf("seed ready resource %s: %v", id, err)
		}
	}

	createSyncTestCanvas(t, projects, ctx, canvasID)
	textNode, err := json.Marshal(map[string]any{
		"id": "n-md", "type": "text", "title": "多引用文档",
		"position": map[string]any{"x": 10, "y": 20},
		"metadata": map[string]any{
			"content":     "第一段 ![图1](/api/resources/res-md-1/file)，第二段 ![图2](/api/resources/res-md-2/file?w=100) 与 resource:res-md-3。",
			"resourceId":  "res-bare-id",
			"resourceKey": "res-bare-key",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "save-multi-refs", BaseRevision: 1,
		Operations: []document.Operation{{Type: "create_node", Node: textNode}},
	}); err != nil {
		t.Fatalf("ApplyCanvasOperations failed: %v", err)
	}

	ownerID := sharedassets.CanvasProjectReferenceOwnerID(owner, canvasID)
	var savedRefs []string
	if err := store.Table("resource_references").
		Where("owner_type = ? AND owner_id = ?", storagedto.ResourceReferenceOwnerCanvasProject, ownerID).
		Order("resource_id ASC").
		Pluck("resource_id", &savedRefs).Error; err != nil {
		t.Fatalf("query resource_references: %v", err)
	}
	wantRefs := []string{"res-bare-id", "res-bare-key", "res-md-1", "res-md-2", "res-md-3"}
	if !reflect.DeepEqual(savedRefs, wantRefs) {
		t.Fatalf("resource_references = %v, want %v", savedRefs, wantRefs)
	}
}

// TestCanvasApplicationRestoreHistoryAgentBusyAndDuplicateQuota 验证根治 4 应用层闭环：
// 1) CanvasProjects.RestoreCanvasHistory 自动接入 AgentBusy 冲突守卫（命中返 409 canvas_agent_busy）；
// 2) DuplicateCanvasProject 统一走 application/quota.go 唯一 admitSaveTx，单事务仅调用一次 RequireWritable 且遵守配额上限。
func TestCanvasApplicationRestoreHistoryAgentBusyAndDuplicateQuota(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	const owner = "owner-app-guard"
	const canvasID = "canvas-app-guard"
	ctx := canvasSyncTestContext(owner)

	writableCalls := 0
	projects.RequireWritable = func(_ *gorm.DB, _ string) error {
		writableCalls++
		return nil
	}
	createSyncTestCanvas(t, projects, ctx, canvasID)

	// 写入一条历史快照供回滚测试。
	if _, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "m-hist-1", BaseRevision: 1,
		Operations: []document.Operation{{
			Type: "set_field", Field: "title", Value: json.RawMessage(`"第二版"`), BeforeValue: json.RawMessage(`"同步测试"`),
		}},
	}); err != nil {
		t.Fatal(err)
	}
	hist, err := projects.ListCanvasHistory(ctx, canvasID)
	if err != nil || len(hist.Snapshots) == 0 {
		t.Fatalf("list history: %+v err=%v", hist, err)
	}

	// 活跃 Agent 存在时，CanvasProjects.RestoreCanvasHistory 必须返回 409 canvas_agent_busy。
	projects.AgentBusy = func(_ *gorm.DB, _ string, _ []string) (map[string]canvassvc.CanvasAgentActivityView, error) {
		return map[string]canvassvc.CanvasAgentActivityView{
			canvasID: {RunID: "run-hist-busy", Status: "running"},
		}, nil
	}
	var appErr *kernel.AppError
	if _, err := projects.RestoreCanvasHistory(ctx, canvasID, hist.Snapshots[0].ID, hist.CurrentRevision); !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonCanvasAgentBusy {
		t.Fatalf("RestoreCanvasHistory with busy agent must return canvas_agent_busy, got %v", err)
	}

	// 同账号复制：RequireWritable 同事务只调用 1 次，且画布数量达到上限时由唯一 admitSaveTx 拒绝。
	writableCalls = 0
	projects.Limits = func(_ *gorm.DB) (int64, int64, error) { return 2, 1 << 20, nil }
	if _, err := projects.DuplicateCanvasProject(ctx, canvasID, ""); err != nil {
		t.Fatalf("first duplicate failed: %v", err)
	}
	if writableCalls != 1 {
		t.Fatalf("DuplicateCanvasProject must call RequireWritable exactly once per tx, got %d", writableCalls)
	}
	if _, err := projects.DuplicateCanvasProject(ctx, canvasID, ""); !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonCanvasCountExceeded {
		t.Fatalf("second duplicate exceeding count limit must return canvas_count_exceeded, got %v", err)
	}
}

// TestSaveCanvasAllowsCharacterProductAndMediaConversionWithoutAssetBindingAndRegistersRefs 验证 T2.5：
//  1. 新建角色卡（造型图 + 音色样本）、商品卡（多角度图）与 media-conversion 产出图未写入 user_assets 时，
//     只要底层资源归属当前用户且为 ready，保存画布不报 409 canvas_media_assets_pending，且全部同步写入 resource_references 防 24h GC 误删；
//  2. 普通 image 节点未绑定 assetId 时仍严格报 409 canvas_media_assets_pending；
//  3. 角色卡/商品卡引用跨用户资源时仍严格报 canvas_resources_missing 拒绝。
func TestSaveCanvasAllowsCharacterProductAndMediaConversionWithoutAssetBindingAndRegistersRefs(t *testing.T) {
	store := testdb.OpenTestDB(t)
	projects := newCanvasSyncTestProjects(store)
	// 显式返回空 user_assets 集合，模拟角色卡/商品卡/预处理资源未入库 user_assets 的真实场景。
	projects.ActiveAssets = func(_ *gorm.DB, _ string, _ []string) (map[string]string, error) {
		return map[string]string{}, nil
	}
	const owner = "owner-anchor-no-409"
	const canvasID = "canvas-anchor-no-409"
	ctx := canvasSyncTestContext(owner)
	now := time.Now().UTC()

	for _, res := range []struct {
		id, userID, kind, mime string
	}{
		{"res-char-outfit", owner, "image", "image/png"},
		{"res-char-voice", owner, "audio", "audio/mpeg"},
		{"res-prod-front", owner, "image", "image/png"},
		{"res-mc-edge", owner, "image", "image/png"},
		{"res-plain-img", owner, "image", "image/png"},
		{"res-other-user", "other-owner", "image", "image/png"},
	} {
		if err := storagerepository.NewStore(store).CreateResource(&storagedto.Resource{
			ID: res.id, UserID: res.userID, Kind: res.kind, Status: storagedto.ResourceStatusReady,
			Provider: "local", ObjectKey: "anchor/" + res.id, MimeType: res.mime, Size: 64,
			CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatalf("seed resource %s: %v", res.id, err)
		}
	}

	createSyncTestCanvas(t, projects, ctx, canvasID)

	charNode, _ := json.Marshal(map[string]any{
		"id": "n-char", "type": "character", "title": "林晓",
		"position": map[string]any{"x": 10, "y": 10},
		"metadata": map[string]any{
			"characterCard": map[string]any{
				"name":                   "林晓",
				"selectedOutfitId":       "outfit-1",
				"voiceSampleResourceKey": "resource:res-char-voice",
				"voiceSampleUrl":         "/api/resources/res-char-voice/file",
				"outfits": []any{
					map[string]any{
						"id":         "outfit-1",
						"label":      "日常装",
						"storageKey": "resource:res-char-outfit",
						"previewUrl": "/api/resources/res-char-outfit/file",
					},
				},
			},
		},
	})
	prodNode, _ := json.Marshal(map[string]any{
		"id": "n-prod", "type": "product", "title": "保温杯",
		"position": map[string]any{"x": 200, "y": 10},
		"metadata": map[string]any{
			"productCard": map[string]any{
				"name":           "保温杯",
				"activeImageIds": []any{"img-1"},
				"images": []any{
					map[string]any{
						"id":         "img-1",
						"angle":      "front",
						"storageKey": "resource:res-prod-front",
						"previewUrl": "/api/resources/res-prod-front/file",
					},
				},
			},
		},
	})
	mcNode, _ := json.Marshal(map[string]any{
		"id": "n-mc", "type": "media-conversion", "title": "线稿转换",
		"position": map[string]any{"x": 400, "y": 10},
		"metadata": map[string]any{
			"status":     "success",
			"storageKey": "resource:res-mc-edge",
			"content":    "/api/resources/res-mc-edge/file",
			"mediaConversion": map[string]any{
				"operation": "edge-canny",
				"status":    "completed",
			},
		},
	})

	if _, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "m-anchor-save", BaseRevision: 1,
		Operations: []document.Operation{
			{Type: "create_node", Node: charNode},
			{Type: "create_node", Node: prodNode},
			{Type: "create_node", Node: mcNode},
		},
	}); err != nil {
		t.Fatalf("expected character/product/media-conversion save succeed without 409, got: %v", err)
	}

	// 验证全部 4 个资源均已登记进 resource_references 防 24h GC 误删。
	ownerID := sharedassets.CanvasProjectReferenceOwnerID(owner, canvasID)
	var savedRefs []string
	if err := store.Table("resource_references").
		Where("owner_type = ? AND owner_id = ?", storagedto.ResourceReferenceOwnerCanvasProject, ownerID).
		Order("resource_id ASC").
		Pluck("resource_id", &savedRefs).Error; err != nil {
		t.Fatalf("query resource_references: %v", err)
	}
	wantRefs := []string{"res-char-outfit", "res-char-voice", "res-mc-edge", "res-prod-front"}
	if !reflect.DeepEqual(savedRefs, wantRefs) {
		t.Fatalf("resource_references = %v, want %v", savedRefs, wantRefs)
	}

	// 普通 image 节点缺 assetId 仍必须严格报 409 canvas_media_assets_pending。
	plainImgNode, _ := json.Marshal(map[string]any{
		"id": "n-plain-img", "type": "image", "title": "未绑素材图片",
		"position": map[string]any{"x": 600, "y": 10},
		"metadata": map[string]any{
			"storageKey": "resource:res-plain-img",
			"content":    "/api/resources/res-plain-img/file",
		},
	})
	var appErr *kernel.AppError
	if _, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "m-plain-img-pending", BaseRevision: 2,
		Operations: []document.Operation{{Type: "create_node", Node: plainImgNode}},
	}); !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonCanvasMediaAssetsPending {
		t.Fatalf("plain image without assetId must return canvas_media_assets_pending, got %v", err)
	}

	// 商品卡引用他人资源必须严格报 canvas_resources_missing。
	crossUserProdNode, _ := json.Marshal(map[string]any{
		"id": "n-prod-cross", "type": "product", "title": "越权商品",
		"position": map[string]any{"x": 700, "y": 10},
		"metadata": map[string]any{
			"productCard": map[string]any{
				"name":           "越权商品",
				"activeImageIds": []any{"img-x"},
				"images": []any{
					map[string]any{
						"id":         "img-x",
						"angle":      "front",
						"storageKey": "resource:res-other-user",
					},
				},
			},
		},
	})
	if _, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "m-cross-user-prod", BaseRevision: 2,
		Operations: []document.Operation{{Type: "create_node", Node: crossUserProdNode}},
	}); !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonCanvasResourcesMissing {
		t.Fatalf("product card with other user's resource must return canvas_resources_missing, got %v", err)
	}
}
