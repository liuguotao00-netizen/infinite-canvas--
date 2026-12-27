package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	canvasapp "mfncanvas/internal/modules/canvas/application"
	"mfncanvas/internal/modules/canvas/document"
	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	settingssvc "mfncanvas/internal/modules/settings/service"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	usersapp "mfncanvas/internal/modules/users/application"
	usersdto "mfncanvas/internal/modules/users/dto"
	usersmodel "mfncanvas/internal/modules/users/model"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/kernel"

	"gorm.io/gorm"
)

func createGuardTestResource(t *testing.T, store *gorm.DB, userID, resourceID string) {
	t.Helper()
	now := time.Now().UTC()
	if err := storagerepository.NewStore(store).CreateResource(&storagedto.Resource{
		ID: resourceID, UserID: userID, Kind: "image", Status: storagedto.ResourceStatusReady,
		Provider: "local", ObjectKey: "guard/" + resourceID, MimeType: "image/png", Size: 16,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
}

func guardTestAssetRaw(id, title, status, storageKey string) json.RawMessage {
	raw, _ := json.Marshal(map[string]any{
		"id": id, "kind": "image", "title": title, "status": status,
		"data": map[string]any{"storageKey": storageKey, "url": "/api/resources/" + strings.TrimPrefix(storageKey, "resource:") + "/file", "width": 100, "height": 100, "bytes": 16, "mimeType": "image/png"},
		"tags": []string{"守卫"},
	})
	return raw
}

func TestAssetReverseGuardBlocksReplaceArchiveDeleteWhenCanvasReferencesAsset(t *testing.T) {
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)
	projects := testProjectsForEnv(env)
	userID := "user-asset-guard"
	actor := usersdto.AuthUser{ID: userID, Username: userID, Role: usersdto.UserRoleUser}
	createGuardTestResource(t, store, userID, "res-guard-1")
	createGuardTestResource(t, store, userID, "res-guard-2")
	created, err := env.users.UpsertCurrentAssetJSON(actor, "asset-guard-1", guardTestAssetRaw("asset-guard-1", "素材", "confirmed", "resource:res-guard-1"))
	if err != nil {
		t.Fatalf("create asset: %v", err)
	}
	ctx := canvasTestContext(userID)
	if _, err := projects.ApplyCanvasOperations(ctx, "canvas-asset-guard", canvassvc.CanvasOperationsRequest{
		MutationID: "guard-create-canvas",
		Operations: []document.Operation{{Type: "create_canvas", ID: "canvas-asset-guard", Patch: map[string]json.RawMessage{"title": json.RawMessage(`"素材守卫"`)}}},
	}); err != nil {
		t.Fatal(err)
	}
	node, _ := json.Marshal(map[string]any{
		"id": "node-asset", "type": "image", "title": "图片",
		"metadata": map[string]any{
			"assetId": "asset-guard-1", "storageKey": "resource:res-guard-1",
			"content": "/api/resources/res-guard-1/file", "mimeType": "image/png",
		},
	})
	if _, err := projects.ApplyCanvasOperations(ctx, "canvas-asset-guard", canvassvc.CanvasOperationsRequest{
		MutationID: "guard-create-node", BaseRevision: 1,
		Operations: []document.Operation{{Type: "create_node", Node: node}},
	}); err != nil {
		t.Fatalf("create media node referencing asset: %v", err)
	}
	// 纯标题/标签变更允许。
	if updated, err := env.users.UpsertCurrentAssetJSON(actor, created.ID, guardTestAssetRaw(created.ID, "改名素材", "confirmed", "resource:res-guard-1")); err != nil || updated.Title != "改名素材" {
		t.Fatalf("plain title change should pass: %+v err=%v", updated, err)
	}
	// 替换主资源：返回稳定 asset_in_use 409 并回滚。
	if _, err := env.users.UpsertCurrentAssetJSON(actor, created.ID, guardTestAssetRaw(created.ID, "改名素材", "confirmed", "resource:res-guard-2")); err == nil {
		t.Fatal("replace referenced asset must be rejected")
	} else {
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonAssetInUse || appErr.Status != 409 {
			t.Fatalf("replace err = %v", err)
		}
		if len(appErr.Details) == 0 {
			t.Fatalf("asset_in_use details missing: %#v", appErr.Details)
		}
	}
	// 归档被引用的素材：拒绝。
	if _, err := env.users.UpsertCurrentAssetJSON(actor, created.ID, guardTestAssetRaw(created.ID, "改名素材", "archived", "resource:res-guard-1")); err == nil {
		t.Fatal("archive referenced asset must be rejected")
	} else if appErr, ok := err.(*kernel.AppError); !ok || appErr.Reason != kernel.ReasonAssetInUse {
		t.Fatalf("archive err = %v", err)
	}
	// 删除与批量删除：整批回滚。
	free, err := env.users.UpsertCurrentAssetJSON(actor, "asset-guard-free", guardTestAssetRaw("asset-guard-free", "自由素材", "confirmed", "resource:res-free"))
	if err != nil {
		t.Fatal(err)
	}
	if err := env.users.DeleteCurrentAssets(actor, []string{created.ID, free.ID}, false); err == nil {
		t.Fatal("batch delete referencing asset must be rejected")
	} else if appErr, ok := err.(*kernel.AppError); !ok || appErr.Reason != kernel.ReasonAssetInUse {
		t.Fatalf("batch delete err = %v", err)
	}
	rows, err := userssvc.CurrentAssetsByIDs(store, actor, []string{created.ID, free.ID})
	if err != nil || len(rows) != 2 {
		t.Fatalf("batch delete must roll back all assets: count=%d err=%v", len(rows), err)
	}
	// 解除画布引用后允许删除。
	if _, err := projects.ApplyCanvasOperations(ctx, "canvas-asset-guard", canvassvc.CanvasOperationsRequest{
		MutationID: "guard-remove-node", BaseRevision: 2,
		Operations: []document.Operation{{Type: "remove_node", ID: "node-asset", Expected: node}},
	}); err != nil {
		t.Fatalf("remove media node: %v", err)
	}
	if err := env.users.DeleteCurrentAssets(actor, []string{created.ID, free.ID}, false); err != nil {
		t.Fatalf("delete after reference removed: %v", err)
	}
}

func TestAssetReverseGuardSeparatesHistoryAndPreviewReferences(t *testing.T) {
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)
	userID := "user-asset-history"
	actor := usersdto.AuthUser{ID: userID, Username: userID, Role: usersdto.UserRoleUser}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := env.users.UpsertCurrentAssetJSON(actor, "asset-history", guardTestAssetRaw("asset-history", "历史素材", "confirmed", "resource:res-history")); err != nil {
		t.Fatal(err)
	}
	project := canvasmodel.CanvasProject{
		OwnerKey: userID, ID: "canvas-history", Revision: 1, CreatedAt: now, UpdatedAt: now,
		ProjectData: `{"id":"canvas-history","title":"历史引用","nodes":[{"id":"n1","type":"image","title":"图","metadata":{"content":"/api/resources/res-current/file","storageKey":"resource:res-current",
			"mediaVersions":[{"id":"v1","media":{"assetId":"asset-history","storageKey":"resource:res-history"}}]}}],
			"connections":[],"chatSessions":[{"id":"s1","messages":[{"id":"m1","images":[{"assetId":"asset-history","storageKey":"resource:res-history"}]}]}]}`,
	}
	if err := store.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	// 替换主资源：历史/预览引用分开检查，不阻塞替换。
	if _, err := env.users.UpsertCurrentAssetJSON(actor, "asset-history", guardTestAssetRaw("asset-history", "历史素材", "confirmed", "resource:res-history-new")); err != nil {
		t.Fatalf("history/preview-only reference must not block replacement: %v", err)
	}
	// 归档与删除同时校验历史/预览引用。
	if _, err := env.users.UpsertCurrentAssetJSON(actor, "asset-history", guardTestAssetRaw("asset-history", "历史素材", "archived", "resource:res-history-new")); err == nil {
		t.Fatal("archive asset referenced by history/preview must be rejected")
	} else if appErr, ok := err.(*kernel.AppError); !ok || appErr.Reason != kernel.ReasonAssetInUse {
		t.Fatalf("archive err = %v", err)
	}
	if err := env.users.DeleteCurrentAssets(actor, []string{"asset-history"}, false); err == nil {
		t.Fatal("delete asset referenced by history/preview must be rejected")
	}
}

func TestSyncStatusAgentProjectionAndDeletionBusyWithAgentRun(t *testing.T) {
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)
	projects := testProjectsForEnv(env)
	userID := "user-agent-contract"
	const canvasID = "canvas-agent-contract"
	ctx := canvasTestContext(userID)
	if _, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "agent-contract-create",
		Operations: []document.Operation{{Type: "create_canvas", ID: canvasID, Patch: map[string]json.RawMessage{"title": json.RawMessage(`"Agent 画布"`)}}},
	}); err != nil {
		t.Fatal(err)
	}
	status, err := projects.CanvasSyncStatus(ctx, canvasID)
	if err != nil || status.Agent != nil {
		t.Fatalf("idle agent status=%+v err=%v", status.Agent, err)
	}
	now := time.Now().UTC()
	run := agentmodel.AgentRun{
		ID: "run-active-1", UserID: userID, ProjectID: canvasID, ConversationID: "conv-1",
		Status: agentdto.RunStatusRunning, IdempotencyKey: "idem-run-1", RequestHash: "hash-1",
		Revision: 1, StateJSON: `{"prompt":"secret-body"}`, CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Create(&run).Error; err != nil {
		t.Fatal(err)
	}
	status, err = projects.CanvasSyncStatus(ctx, canvasID)
	if err != nil || status.Agent == nil || status.Agent.RunID != run.ID || status.Agent.Status != agentdto.RunStatusRunning || status.Agent.CleanupPending {
		t.Fatalf("running agent status=%+v err=%v", status.Agent, err)
	}
	statusJSON, _ := json.Marshal(status)
	if strings.Contains(string(statusJSON), "secret-body") || strings.Contains(string(statusJSON), "stateJson") {
		t.Fatalf("sync-status must not expose conversation body: %s", statusJSON)
	}
	// 活跃 Run 命中高影响删除：返回 canvas_agent_busy 与活动摘要且不软删画布。
	if err := projects.DeleteCurrentUserCanvasProject(ctx, canvasID); err == nil {
		t.Fatal("delete canvas with active agent run must be rejected")
	} else {
		appErr, ok := err.(*kernel.AppError)
		if !ok || appErr.Reason != kernel.ReasonCanvasAgentBusy || appErr.Status != 409 {
			t.Fatalf("busy delete err = %v", err)
		}
		details := appErr.Details
		if details["canvasId"] != canvasID {
			t.Fatalf("busy details = %#v", details)
		}
	}
	if _, found, err := storeProjectForTest(store, userID, canvasID); err != nil || !found {
		t.Fatalf("busy delete must keep canvas: found=%v err=%v", found, err)
	}
	// 普通编辑不被 Agent 活动阻塞。
	if _, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "agent-contract-title", BaseRevision: 1,
		Operations: []document.Operation{{Type: "set_field", Field: "title", Value: json.RawMessage(`"编辑中"`), BeforeValue: json.RawMessage(`"Agent 画布"`)}},
	}); err != nil {
		t.Fatalf("normal edit must not be blocked by agent activity: %v", err)
	}
	// 终态 Run 无收尾残留：空闲，可删除。
	if err := store.Model(&agentmodel.AgentRun{}).Where("id = ?", run.ID).Updates(map[string]any{
		"status": agentdto.RunStatusCompleted, "completed_at": now, "updated_at": now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	status, err = projects.CanvasSyncStatus(ctx, canvasID)
	if err != nil || status.Agent != nil {
		t.Fatalf("terminal cleaned agent should be idle: %+v err=%v", status.Agent, err)
	}
	// 终态 Run 仍有运行中工具调用：投影 cleanupPending=true 并阻塞删除。
	call := agentmodel.AgentToolCall{
		ID: "tc-run-1", RunID: run.ID, CallID: "call-1", ToolName: "update_canvas", Status: "running", CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Create(&call).Error; err != nil {
		t.Fatal(err)
	}
	status, err = projects.CanvasSyncStatus(ctx, canvasID)
	if err != nil || status.Agent == nil || !status.Agent.CleanupPending || status.Agent.Status != agentdto.RunStatusCompleted {
		t.Fatalf("cleanup pending agent status=%+v err=%v", status.Agent, err)
	}
	if err := projects.DeleteCurrentUserCanvasProject(ctx, canvasID); err == nil {
		t.Fatal("delete canvas with cleanup-pending agent run must be rejected")
	} else if appErr, ok := err.(*kernel.AppError); !ok || appErr.Reason != kernel.ReasonCanvasAgentBusy {
		t.Fatalf("cleanup busy delete err = %v", err)
	}
	// 清理完成后可删除；其他账号的 Run 不阻塞本账号。
	if err := store.Delete(&call).Error; err != nil {
		t.Fatal(err)
	}
	otherRun := agentmodel.AgentRun{
		ID: "run-other-user", UserID: "user-agent-other", ProjectID: canvasID, ConversationID: "conv-other",
		Status: agentdto.RunStatusRunning, IdempotencyKey: "idem-other", RequestHash: "hash-other",
		Revision: 1, CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Create(&otherRun).Error; err != nil {
		t.Fatal(err)
	}
	if err := projects.DeleteCurrentUserCanvasProject(ctx, canvasID); err != nil {
		t.Fatalf("delete after agent cleanup (other user run ignored): %v", err)
	}
	// 活动查询故障与空闲分离。
	failing := projects
	failing.AgentActivity = func(context.Context, string, string) (canvassvc.CanvasAgentActivityView, bool, error) {
		return canvassvc.CanvasAgentActivityView{}, false, errors.New("activity backend down")
	}
	if _, err := failing.CanvasSyncStatus(ctx, canvasID); err == nil || !strings.Contains(err.Error(), "activity backend down") {
		t.Fatalf("activity failure = %v", err)
	}
}

func TestCleanupExpiredArchivedAssetsUsesCanvasReferenceGuard(t *testing.T) {
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)
	projects := testProjectsForEnv(env)
	userID := "user-asset-cleanup"
	actor := usersdto.AuthUser{ID: userID, Username: userID, Role: usersdto.UserRoleUser}
	ctx := canvasTestContext(userID)
	createGuardTestResource(t, store, userID, "res-cleanup-used")
	if _, err := env.users.UpsertCurrentAssetJSON(actor, "asset-cleanup-used", guardTestAssetRaw("asset-cleanup-used", "使用中", "confirmed", "resource:res-cleanup-used")); err != nil {
		t.Fatal(err)
	}
	if _, err := env.users.UpsertCurrentAssetJSON(actor, "asset-cleanup-free", guardTestAssetRaw("asset-cleanup-free", "未引用", "confirmed", "resource:res-cleanup-free")); err != nil {
		t.Fatal(err)
	}
	if _, err := projects.ApplyCanvasOperations(ctx, "canvas-cleanup", canvassvc.CanvasOperationsRequest{
		MutationID: "cleanup-create-canvas",
		Operations: []document.Operation{{Type: "create_canvas", ID: "canvas-cleanup", Patch: map[string]json.RawMessage{"title": json.RawMessage(`"回收引用"`)}}},
	}); err != nil {
		t.Fatal(err)
	}
	node, _ := json.Marshal(map[string]any{
		"id": "node-cleanup", "type": "image", "title": "引用图",
		"metadata": map[string]any{
			"assetId": "asset-cleanup-used", "storageKey": "resource:res-cleanup-used", "content": "/api/resources/res-cleanup-used/file",
		},
	})
	if _, err := projects.ApplyCanvasOperations(ctx, "canvas-cleanup", canvassvc.CanvasOperationsRequest{
		MutationID: "cleanup-create-node", BaseRevision: 1,
		Operations: []document.Operation{{Type: "create_node", Node: node}},
	}); err != nil {
		t.Fatalf("create referencing node: %v", err)
	}
	// 模拟历史归档且超过回收保留期的素材：被引用者必须保留，未被引用者正常清理。
	if err := store.Model(&usersmodel.Asset{}).
		Where("user_id = ? AND id IN ?", userID, []string{"asset-cleanup-used", "asset-cleanup-free"}).
		Updates(map[string]any{"status": usersdto.AssetStatusArchived, "updated_at": "2001-01-01T00:00:00Z"}).Error; err != nil {
		t.Fatal(err)
	}
	cleanupService := usersapp.New(store, usersapp.Deps{
		RuntimePolicy: func(*gorm.DB) (settingssvc.RuntimeResourcePolicy, error) {
			return settingssvc.RuntimeResourcePolicy{RecycleBinRetentionDays: 1}, nil
		},
		AssetMutationLock: canvasapp.LockCanvasOwnerTx,
		AssetUseGuard: func(tx *gorm.DB, userID string, checks []usersapp.AssetUseCheck) ([]usersapp.AssetUseConflict, error) {
			converted := make([]canvasapp.CanvasAssetUsageCheck, 0, len(checks))
			for _, check := range checks {
				converted = append(converted, canvasapp.CanvasAssetUsageCheck{AssetID: check.AssetID, ResourceIDs: check.ResourceIDs, CheckHistory: check.CheckHistory})
			}
			conflicts, err := canvasapp.CheckCanvasAssetUsageTx(tx, userID, converted)
			if err != nil {
				return nil, err
			}
			out := make([]usersapp.AssetUseConflict, 0, len(conflicts))
			for _, conflict := range conflicts {
				out = append(out, usersapp.AssetUseConflict{AssetID: conflict.AssetID, CanvasIDs: conflict.CanvasIDs, NodeIDs: conflict.NodeIDs, Scopes: conflict.Scopes})
			}
			return out, nil
		},
	})
	if err := cleanupService.CleanupExpiredArchivedAssets(store); err != nil {
		t.Fatalf("cleanup expired archived assets: %v", err)
	}
	rows, err := userssvc.CurrentAssetsByIDs(store, actor, []string{"asset-cleanup-used", "asset-cleanup-free"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || !strings.Contains(string(rows[0]), "asset-cleanup-used") {
		t.Fatalf("referenced archived asset must be retained and unreferenced cleaned: %s", rows)
	}
}

func TestCleanupExpiredArchivedAssetsKeepsAssetsWhenCanvasMalformed(t *testing.T) {
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)
	badUser := "user-asset-corrupt"
	goodUser := "user-asset-corrupt-other"
	badActor := usersdto.AuthUser{ID: badUser, Username: badUser, Role: usersdto.UserRoleUser}
	goodActor := usersdto.AuthUser{ID: goodUser, Username: goodUser, Role: usersdto.UserRoleUser}
	createGuardTestResource(t, store, badUser, "res-corrupt-asset")
	if _, err := env.users.UpsertCurrentAssetJSON(badActor, "asset-corrupt", guardTestAssetRaw("asset-corrupt", "损坏画布账号", "confirmed", "resource:res-corrupt-asset")); err != nil {
		t.Fatal(err)
	}
	if _, err := env.users.UpsertCurrentAssetJSON(goodActor, "asset-other-free", guardTestAssetRaw("asset-other-free", "其他账号", "confirmed", "resource:res-other-free")); err != nil {
		t.Fatal(err)
	}
	if err := store.Model(&usersmodel.Asset{}).
		Where("user_id = ? AND id IN ?", badUser, []string{"asset-corrupt"}).
		Updates(map[string]any{"status": usersdto.AssetStatusArchived, "updated_at": "2001-01-01T00:00:00Z"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Model(&usersmodel.Asset{}).
		Where("user_id = ? AND id IN ?", goodUser, []string{"asset-other-free"}).
		Updates(map[string]any{"status": usersdto.AssetStatusArchived, "updated_at": "2001-01-01T00:00:00Z"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Create(&canvasmodel.CanvasProject{
		OwnerKey: badUser, ID: "canvas-corrupt", Revision: 1, ProjectData: "{not-json",
	}).Error; err != nil {
		t.Fatal(err)
	}
	cleanupService := usersapp.New(store, usersapp.Deps{
		RuntimePolicy: func(*gorm.DB) (settingssvc.RuntimeResourcePolicy, error) {
			return settingssvc.RuntimeResourcePolicy{RecycleBinRetentionDays: 1}, nil
		},
		AssetMutationLock: canvasapp.LockCanvasOwnerTx,
		AssetUseGuard: func(tx *gorm.DB, userID string, checks []usersapp.AssetUseCheck) ([]usersapp.AssetUseConflict, error) {
			converted := make([]canvasapp.CanvasAssetUsageCheck, 0, len(checks))
			for _, check := range checks {
				converted = append(converted, canvasapp.CanvasAssetUsageCheck{AssetID: check.AssetID, ResourceIDs: check.ResourceIDs, CheckHistory: check.CheckHistory})
			}
			conflicts, err := canvasapp.CheckCanvasAssetUsageTx(tx, userID, converted)
			if err != nil {
				return nil, err
			}
			out := make([]usersapp.AssetUseConflict, 0, len(conflicts))
			for _, conflict := range conflicts {
				out = append(out, usersapp.AssetUseConflict{AssetID: conflict.AssetID, CanvasIDs: conflict.CanvasIDs, NodeIDs: conflict.NodeIDs, Scopes: conflict.Scopes})
			}
			return out, nil
		},
	})
	// 损坏画布文档必须 fail-closed：不能视为“无引用”，该账号素材保留且错误返回。
	if err := cleanupService.CleanupExpiredArchivedAssets(store); err == nil {
		t.Fatal("malformed canvas document must surface a cleanup error instead of treating it as unreferenced")
	}
	badRows, err := userssvc.CurrentAssetsByIDs(store, badActor, []string{"asset-corrupt"})
	if err != nil || len(badRows) != 1 {
		t.Fatalf("malformed canvas owner's archived asset must be retained: %s err=%v", badRows, err)
	}
	goodRows, err := userssvc.CurrentAssetsByIDs(store, goodActor, []string{"asset-other-free"})
	if err != nil || len(goodRows) != 0 {
		t.Fatalf("other user's unreferenced archived asset should still be cleaned: %s err=%v", goodRows, err)
	}
}

func storeProjectForTest(store *gorm.DB, ownerKey, canvasID string) (canvasmodel.CanvasProject, bool, error) {
	var project canvasmodel.CanvasProject
	err := store.Where("owner_key = ? AND id = ?", ownerKey, canvasID).First(&project).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return canvasmodel.CanvasProject{}, false, nil
	}
	return project, err == nil, err
}

// TestAssetDeletionAndCanvasReferenceSerialize 验证素材删除与画布新增引用在数据库锁上串行：
// 不允许画布成功引用已删除素材，也不允许已引用素材被删除；两者竞争时最多一方成功。
func TestAssetDeletionAndCanvasReferenceSerialize(t *testing.T) {
	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)
	projects := testProjectsForEnv(env)
	userID := "user-asset-race"
	actor := usersdto.AuthUser{ID: userID, Username: userID, Role: usersdto.UserRoleUser}
	ctx := canvasTestContext(userID)
	const canvasID = "canvas-asset-race"
	if _, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: "race-create-canvas",
		Operations: []document.Operation{{Type: "create_canvas", ID: canvasID, Patch: map[string]json.RawMessage{"title": json.RawMessage(`"并发守卫"`)}}},
	}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		suffix := string(rune('a' + i))
		resourceID := "res-race-" + suffix
		assetID := "asset-race-" + suffix
		nodeID := "node-race-" + suffix
		createGuardTestResource(t, store, userID, resourceID)
		if _, err := env.users.UpsertCurrentAssetJSON(actor, assetID, guardTestAssetRaw(assetID, "并发素材", "confirmed", "resource:"+resourceID)); err != nil {
			t.Fatal(err)
		}
		_, metadata, err := projects.CurrentUserCanvasProject(ctx, canvasID)
		if err != nil {
			t.Fatal(err)
		}
		node, _ := json.Marshal(map[string]any{
			"id": nodeID, "type": "image", "title": "并发图片",
			"metadata": map[string]any{"assetId": assetID, "storageKey": "resource:" + resourceID, "content": "/api/resources/" + resourceID + "/file"},
		})
		deleteErr := make(chan error, 1)
		saveErr := make(chan error, 1)
		go func() {
			deleteErr <- env.users.DeleteCurrentAssets(actor, []string{assetID}, false)
		}()
		go func() {
			_, err := projects.ApplyCanvasOperations(ctx, canvasID, canvassvc.CanvasOperationsRequest{
				MutationID: "race-node-" + suffix, BaseRevision: metadata.Revision,
				Operations: []document.Operation{{Type: "create_node", Node: node}},
			})
			saveErr <- err
		}()
		delErr, saveResult := <-deleteErr, <-saveErr
		if delErr == nil && saveResult == nil {
			t.Fatalf("iteration %d: asset deletion and canvas reference both succeeded", i)
		}
		if saveResult == nil {
			// 画布成功引用时素材必须仍然存在且可被反向守卫查到（删除必须被 asset_in_use 阻止）。
			if delErr == nil {
				t.Fatal("referenced asset was deleted")
			}
			var appErr *kernel.AppError
			if !errors.As(delErr, &appErr) || appErr.Reason != kernel.ReasonAssetInUse {
				t.Fatalf("iteration %d: delete error = %v", i, delErr)
			}
		}
	}
}
