package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvasrepo "mfncanvas/internal/modules/canvas/repository"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepo "mfncanvas/internal/modules/storage/repository"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/testutil/testdb"

	"gorm.io/gorm"
)

func saveTestCanvas(t *testing.T, store *gorm.DB, owner, canvasID, title string, rev int64, nodesJSON string) canvasmodel.CanvasProject {
	t.Helper()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	payload := fmt.Sprintf(`{"id":%q,"title":%q,"nodes":%s,"connections":[],"createdAt":%q,"updatedAt":%q}`,
		canvasID, title, nodesJSON, now, now)
	project := canvasmodel.CanvasProject{
		OwnerKey:    owner,
		ID:          canvasID,
		ProjectData: payload,
		Title:       title,
		Revision:    rev,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	saved, err := canvasrepo.NewStore(store).SaveUserCanvasProject(project)
	if err != nil {
		t.Fatalf("save test canvas: %v", err)
	}
	return saved
}

func TestCanvasHistoryThrottleAndPrune(t *testing.T) {
	store := testdb.OpenTestDB(t)
	ctx := context.Background()
	const owner, canvasID = "owner-history-throttle", "canvas-history-throttle"

	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	project := saveTestCanvas(t, store, owner, canvasID, "版本 1", 1, `[{"id":"n1","type":"text"}]`)

	// 第 1 次自动快照：立即落库。
	if err := store.Transaction(func(tx *gorm.DB) error {
		created, err := recordCanvasSnapshotAtInTx(ctx, tx, project, CanvasSnapshotReasonAuto, false, now)
		if err != nil {
			return err
		}
		if !created {
			t.Fatal("first auto snapshot must be created")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// 2 分钟内再次自动快照：应被 5 分钟节流跳过。
	now = now.Add(2 * time.Minute)
	if err := store.Transaction(func(tx *gorm.DB) error {
		created, err := recordCanvasSnapshotAtInTx(ctx, tx, project, CanvasSnapshotReasonAuto, false, now)
		if err != nil {
			return err
		}
		if created {
			t.Fatal("auto snapshot within 5 minutes must be throttled")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// 仍在 5 分钟窗口内，但 force=true（before_resource_repair）：必须强制留存。
	now = now.Add(10 * time.Second)
	if err := store.Transaction(func(tx *gorm.DB) error {
		created, err := recordCanvasSnapshotAtInTx(ctx, tx, project, CanvasSnapshotReasonBeforeResourceRepair, true, now)
		if err != nil {
			return err
		}
		if !created {
			t.Fatal("forced snapshot must bypass 5m throttle")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// 满 5 分钟后再次自动快照：应放行。
	now = now.Add(5 * time.Minute)
	project.Revision = 2
	if err := store.Transaction(func(tx *gorm.DB) error {
		created, err := recordCanvasSnapshotAtInTx(ctx, tx, project, CanvasSnapshotReasonAuto, false, now)
		if err != nil {
			return err
		}
		if !created {
			t.Fatal("auto snapshot after 5 minutes must be created")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// 再连续写入 23 条（总计 26 条），严格裁剪保留最新 20 条。
	for i := 3; i <= 25; i++ {
		now = now.Add(6 * time.Minute)
		project.Revision = int64(i)
		project.ProjectData = fmt.Sprintf(`{"id":%q,"title":"版本 %d","nodes":[{"id":"n-%d","type":"text"}],"connections":[]}`, canvasID, i, i)
		if err := store.Transaction(func(tx *gorm.DB) error {
			created, err := recordCanvasSnapshotAtInTx(ctx, tx, project, CanvasSnapshotReasonAuto, false, now)
			if err != nil {
				return err
			}
			if !created {
				t.Fatalf("snapshot %d should be created", i)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}

	list, err := ListCanvasHistory(ctx, store, owner, canvasID)
	if err != nil {
		t.Fatalf("ListCanvasHistory: %v", err)
	}
	if len(list.Snapshots) != DefaultCanvasSnapshotMaxKeep {
		t.Fatalf("snapshot count = %d, want %d", len(list.Snapshots), DefaultCanvasSnapshotMaxKeep)
	}
	if list.Snapshots[0].Revision != 25 || list.Snapshots[len(list.Snapshots)-1].Revision != 6 {
		t.Fatalf("pruned range = [%d .. %d], want [25 .. 6]", list.Snapshots[0].Revision, list.Snapshots[len(list.Snapshots)-1].Revision)
	}

	// 校验单条详情可返回完整 payloadJson。
	detail, err := GetCanvasHistorySnapshot(ctx, store, owner, canvasID, list.Snapshots[0].ID)
	if err != nil {
		t.Fatalf("GetCanvasHistorySnapshot: %v", err)
	}
	if !strings.Contains(detail.PayloadJSON, `"版本 25"`) {
		t.Fatalf("detail payloadJson mismatch: %s", detail.PayloadJSON)
	}
}

func TestCanvasHistoryRestoreRevisionConflict(t *testing.T) {
	store := testdb.OpenTestDB(t)
	ctx := context.Background()
	const owner, canvasID = "owner-history-conflict", "canvas-history-conflict"

	project := saveTestCanvas(t, store, owner, canvasID, "初始版", 3, `[{"id":"n1","type":"text"}]`)
	if err := store.Transaction(func(tx *gorm.DB) error {
		_, err := RecordCanvasSnapshotInTx(ctx, tx, project, CanvasSnapshotReasonAuto, true)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	list, err := ListCanvasHistory(ctx, store, owner, canvasID)
	if err != nil || len(list.Snapshots) != 1 {
		t.Fatalf("list history: len=%d err=%v", len(list.Snapshots), err)
	}

	// 传入旧版本号 expectedRevision=2（当前为 3），必须返回 409 冲突且不产生 before_restore 快照。
	_, err = RestoreCanvasHistory(ctx, store, CanvasHistoryRestoreDeps{}, owner, owner, canvasID, list.Snapshots[0].ID, 2)
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("expected *kernel.AppError, got %v", err)
	}
	if appErr.Status != http.StatusConflict || appErr.Reason != kernel.ReasonCanvasRevisionConflict {
		t.Fatalf("got status=%d reason=%q, want 409 %q", appErr.Status, appErr.Reason, kernel.ReasonCanvasRevisionConflict)
	}
	if gotRev, _ := appErr.Details["currentRevision"].(int64); gotRev != 3 {
		t.Fatalf("details.currentRevision = %v, want 3", appErr.Details["currentRevision"])
	}

	afterList, err := ListCanvasHistory(ctx, store, owner, canvasID)
	if err != nil {
		t.Fatal(err)
	}
	if len(afterList.Snapshots) != 1 {
		t.Fatalf("failed restore must not create before_restore snapshot, got %d", len(afterList.Snapshots))
	}
}

func TestCanvasHistoryRestoreRepairsPurgedMediaAndRecordsBeforeRestore(t *testing.T) {
	store := testdb.OpenTestDB(t)
	ctx := context.Background()
	const owner, canvasID = "owner-history-restore", "canvas-history-restore"

	now := time.Now().UTC()

	// 仅 res-alive 存活于 resources 表；res-purged 已被强删。
	if err := storagerepo.NewStore(store).CreateResource(&storagedto.Resource{
		ID: "res-alive", UserID: owner, Kind: "image", Status: storagedto.ResourceStatusReady,
		Provider: "local", ObjectKey: "history/alive.png", MimeType: "image/png", Size: 16,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	oldNodes := `[
		{"id":"n-alive","type":"image","metadata":{"storageKey":"resource:res-alive","content":"/api/resources/res-alive/file","status":"loading","progress":60,"fileUploadProgress":40,"taskId":"old-task-1"}},
		{"id":"n-purged","type":"image","metadata":{"storageKey":"resource:res-purged","content":"/api/resources/res-purged/file","status":"completed"}}
	]`
	oldProject := saveTestCanvas(t, store, owner, canvasID, "历史旧版", 1, oldNodes)
	if err := store.Transaction(func(tx *gorm.DB) error {
		_, err := RecordCanvasSnapshotInTx(ctx, tx, oldProject, CanvasSnapshotReasonAuto, true)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	listBefore, err := ListCanvasHistory(ctx, store, owner, canvasID)
	if err != nil || len(listBefore.Snapshots) != 1 {
		t.Fatalf("list before restore: len=%d err=%v", len(listBefore.Snapshots), err)
	}
	targetSnapshotID := listBefore.Snapshots[0].ID

	// 画布演进到 rev=2（把所有节点都清空了，模拟用户误删）。
	now = now.Add(10 * time.Second)
	curProject := oldProject
	curProject.Revision = 2
	curProject.ProjectData = fmt.Sprintf(`{"id":%q,"title":"误删后版本","nodes":[],"connections":[],"createdAt":%q,"updatedAt":%q}`,
		canvasID, oldProject.CreatedAt, now.Format(time.RFC3339Nano))
	if _, err := canvasrepo.SaveUserCanvasProjectTx(store, curProject, 1); err != nil {
		t.Fatal(err)
	}

	var quotaCalled, changedCalled bool
	res, err := RestoreCanvasHistory(ctx, store, CanvasHistoryRestoreDeps{
		WithQuota: func(_ string, fn func() error) error {
			quotaCalled = true
			return fn()
		},
		OnChanged: func(gotOwner, gotCanvas string) {
			if gotOwner == owner && gotCanvas == canvasID {
				changedCalled = true
			}
		},
	}, owner, owner, canvasID, targetSnapshotID, 2)
	if err != nil {
		t.Fatalf("RestoreCanvasHistory: %v", err)
	}
	if !quotaCalled || !changedCalled {
		t.Fatalf("callbacks: quota=%v changed=%v, want both true", quotaCalled, changedCalled)
	}
	if res.Revision != 3 {
		t.Fatalf("restored revision = %d, want 3", res.Revision)
	}
	if strings.TrimSpace(res.CreatedAt) == "" || strings.TrimSpace(res.UpdatedAt) == "" {
		t.Fatalf("restored result must include CreatedAt/UpdatedAt: %+v", res)
	}
	restoredText := string(res.Project)
	if !strings.Contains(restoredText, "res-alive") {
		t.Fatalf("alive resource should be preserved after restore: %s", restoredText)
	}
	if strings.Contains(restoredText, "res-purged") {
		t.Fatalf("purged resource must be stripped on restore, got: %s", restoredText)
	}
	for _, transient := range []string{"old-task-1", "fileUploadProgress", `"progress"`, `"loading"`, `"completed"`} {
		if strings.Contains(restoredText, transient) {
			t.Fatalf("restored snapshot must clean runtime state %s, got: %s", transient, restoredText)
		}
	}
	if !strings.Contains(restoredText, `"status":"success"`) {
		t.Fatalf("restored alive loading node must normalize to success, got: %s", restoredText)
	}

	// 即使在 10 秒窗口内，回滚前也必须强制留存 before_restore 快照。
	listAfter, err := ListCanvasHistory(ctx, store, owner, canvasID)
	if err != nil {
		t.Fatal(err)
	}
	if len(listAfter.Snapshots) != 2 {
		t.Fatalf("snapshot count after restore = %d, want 2", len(listAfter.Snapshots))
	}
	if listAfter.Snapshots[0].Reason != CanvasSnapshotReasonBeforeRestore || listAfter.Snapshots[0].Revision != 2 {
		t.Fatalf("latest snapshot = %+v, want reason=before_restore rev=2", listAfter.Snapshots[0])
	}
}

func TestCanvasHistoryCascadeDeleteWithCanvas(t *testing.T) {
	store := testdb.OpenTestDB(t)
	ctx := context.Background()
	const owner, canvasA, canvasB = "owner-history-del", "canvas-del-a", "canvas-del-b"

	projA := saveTestCanvas(t, store, owner, canvasA, "画布 A", 1, `[]`)
	projB := saveTestCanvas(t, store, owner, canvasB, "画布 B", 1, `[]`)
	if err := store.Transaction(func(tx *gorm.DB) error {
		if _, err := RecordCanvasSnapshotInTx(ctx, tx, projA, CanvasSnapshotReasonAuto, true); err != nil {
			return err
		}
		_, err := RecordCanvasSnapshotInTx(ctx, tx, projB, CanvasSnapshotReasonAuto, true)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// 硬删画布 A，必须同事务级联清理画布 A 的快照，但保留画布 B 的快照。
	if _, err := DeleteCanvasProjectsClearingLeases(store, owner, []string{canvasA}, nil, nil); err != nil {
		t.Fatalf("DeleteCanvasProjectsClearingLeases: %v", err)
	}

	var countA, countB int64
	if err := store.Model(&canvasmodel.CanvasSnapshot{}).Where("owner_key = ? AND canvas_id = ?", owner, canvasA).Count(&countA).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Model(&canvasmodel.CanvasSnapshot{}).Where("owner_key = ? AND canvas_id = ?", owner, canvasB).Count(&countB).Error; err != nil {
		t.Fatal(err)
	}
	if countA != 0 {
		t.Fatalf("deleted canvas snapshots must be 0, got %d", countA)
	}
	if countB != 1 {
		t.Fatalf("sibling canvas snapshots must remain 1, got %d", countB)
	}
}

func TestCanvasHistoryRestoreBlocksActiveAgentAndInlineMedia(t *testing.T) {
	store := testdb.OpenTestDB(t)
	ctx := context.Background()
	const owner, canvasID = "owner-history-guard", "canvas-history-guard"

	project := saveTestCanvas(t, store, owner, canvasID, "守卫测试", 2, `[{"id":"n1","type":"text","metadata":{"content":"data:image/png;base64,AAAA"}}]`)
	if err := store.Transaction(func(tx *gorm.DB) error {
		_, err := RecordCanvasSnapshotInTx(ctx, tx, project, CanvasSnapshotReasonAuto, true)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	list, err := ListCanvasHistory(ctx, store, owner, canvasID)
	if err != nil || len(list.Snapshots) != 1 {
		t.Fatalf("list history: len=%d err=%v", len(list.Snapshots), err)
	}
	snapID := list.Snapshots[0].ID

	// 1. 活跃 Agent 活动命中时必须返回 409 canvas_agent_busy 且不写 before_restore 快照。
	_, err = RestoreCanvasHistory(ctx, store, CanvasHistoryRestoreDeps{
		AgentBusy: func(_ *gorm.DB, _ string, _ []string) (map[string]CanvasAgentActivityView, error) {
			return map[string]CanvasAgentActivityView{
				canvasID: {RunID: "run-busy-1", Status: "running"},
			}, nil
		},
	}, owner, owner, canvasID, snapID, 2)
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != http.StatusConflict || appErr.Reason != kernel.ReasonCanvasAgentBusy {
		t.Fatalf("active agent must block restore with 409 canvas_agent_busy, got %v", err)
	}
	afterBusyList, err := ListCanvasHistory(ctx, store, owner, canvasID)
	if err != nil || len(afterBusyList.Snapshots) != 1 {
		t.Fatalf("blocked restore must not write before_restore snapshot, got len=%d err=%v", len(afterBusyList.Snapshots), err)
	}

	// 2. 快照含内嵌 data URL 时必须被 ContainsInlineMedia 拦截（返回 400）。
	_, err = RestoreCanvasHistory(ctx, store, CanvasHistoryRestoreDeps{
		ContainsInlineMedia: func(raw json.RawMessage) bool {
			return strings.Contains(string(raw), "data:image/")
		},
	}, owner, owner, canvasID, snapID, 2)
	if !errors.As(err, &appErr) || appErr.Status != http.StatusBadRequest {
		t.Fatalf("inline media in snapshot must return 400, got %v", err)
	}
}

func TestCanvasHistoryStripsTopLevelTransientFieldsAndValidatesIDLengths(t *testing.T) {
	store := testdb.OpenTestDB(t)
	ctx := context.Background()
	const owner, canvasID = "owner-history-transient", "canvas-history-transient"

	now := time.Now().UTC().Format(time.RFC3339Nano)
	payload := fmt.Sprintf(`{"id":%q,"title":"含瞬态字段","pendingAgentRequest":{"id":"req-1"},"autoTitlePending":true,"nodes":[],"connections":[],"createdAt":%q,"updatedAt":%q}`, canvasID, now, now)
	project := canvasmodel.CanvasProject{
		OwnerKey: owner, ID: canvasID, ProjectData: payload, Title: "含瞬态字段", Revision: 1, CreatedAt: now, UpdatedAt: now,
	}
	saved, err := canvasrepo.NewStore(store).SaveUserCanvasProject(project)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Transaction(func(tx *gorm.DB) error {
		_, err := RecordCanvasSnapshotInTx(ctx, tx, saved, CanvasSnapshotReasonAuto, true)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	list, err := ListCanvasHistory(ctx, store, owner, canvasID)
	if err != nil || len(list.Snapshots) != 1 {
		t.Fatalf("list history: len=%d err=%v", len(list.Snapshots), err)
	}
	snapID := list.Snapshots[0].ID

	// 1. 回滚时必须同步剥离顶层瞬态键 pendingAgentRequest 与 autoTitlePending。
	res, err := RestoreCanvasHistory(ctx, store, CanvasHistoryRestoreDeps{}, owner, owner, canvasID, snapID, 1)
	if err != nil {
		t.Fatalf("RestoreCanvasHistory failed: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(res.Project, &doc); err != nil {
		t.Fatal(err)
	}
	for _, transient := range []string{"pendingAgentRequest", "autoTitlePending", "remoteContentHash"} {
		if _, exists := doc[transient]; exists {
			t.Fatalf("restored snapshot must strip top-level transient key %q: %s", transient, string(res.Project))
		}
	}

	// 2. 超过 80 字符的 canvasID / snapshotID 在列表、详情与回滚入口均必须返 400 invalid_argument。
	tooLongID := strings.Repeat("x", 81)
	var appErr *kernel.AppError
	if _, err := ListCanvasHistory(ctx, store, owner, tooLongID); !errors.As(err, &appErr) || appErr.Status != http.StatusBadRequest || appErr.Reason != kernel.ReasonInvalidArgument {
		t.Fatalf("ListCanvasHistory over-length canvasID expected 400 invalid_argument, got %v", err)
	}
	if _, err := GetCanvasHistorySnapshot(ctx, store, owner, tooLongID, snapID); !errors.As(err, &appErr) || appErr.Status != http.StatusBadRequest || appErr.Reason != kernel.ReasonInvalidArgument {
		t.Fatalf("GetCanvasHistorySnapshot over-length canvasID expected 400 invalid_argument, got %v", err)
	}
	if _, err := GetCanvasHistorySnapshot(ctx, store, owner, canvasID, tooLongID); !errors.As(err, &appErr) || appErr.Status != http.StatusBadRequest || appErr.Reason != kernel.ReasonInvalidArgument {
		t.Fatalf("GetCanvasHistorySnapshot over-length snapshotID expected 400 invalid_argument, got %v", err)
	}
	if _, err := RestoreCanvasHistory(ctx, store, CanvasHistoryRestoreDeps{}, owner, owner, tooLongID, snapID, 2); !errors.As(err, &appErr) || appErr.Status != http.StatusBadRequest || appErr.Reason != kernel.ReasonInvalidArgument {
		t.Fatalf("RestoreCanvasHistory over-length canvasID expected 400 invalid_argument, got %v", err)
	}
	if _, err := RestoreCanvasHistory(ctx, store, CanvasHistoryRestoreDeps{}, owner, owner, canvasID, tooLongID, 2); !errors.As(err, &appErr) || appErr.Status != http.StatusBadRequest || appErr.Reason != kernel.ReasonInvalidArgument {
		t.Fatalf("RestoreCanvasHistory over-length snapshotID expected 400 invalid_argument, got %v", err)
	}
}
