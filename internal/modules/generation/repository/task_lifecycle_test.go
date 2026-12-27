package repository

import (
	"mfncanvas/internal/testutil/testdb"
	"sync"
	"testing"
	"time"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func TestHideTaskIsIdempotentAndExcludedFromVisibleList(t *testing.T) {
	store := NewStore(testdb.OpenTestDB(t))
	task := generationdto.Task{ID: "t-hide", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusRunning, Prompt: "p"}
	if err := store.CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	if err := store.HideTaskForUser("u1", "t-hide"); err != nil {
		t.Fatal(err)
	}
	if err := store.HideTaskForUser("u1", "t-hide"); err != nil {
		t.Fatal(err)
	}
	visible, err := store.ListUserTasksFiltered("u1", nil, nil, nil, "", 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(visible) != 0 {
		t.Fatalf("hidden task still listed: %+v", visible)
	}
	internal, err := store.GetTask("t-hide")
	if err != nil || internal == nil || internal.UserHiddenAt == nil || internal.Status != taskstate.TaskStatusRunning {
		t.Fatalf("internal task=%+v err=%v", internal, err)
	}
	count, err := store.CountUserTasks("u1")
	if err != nil || count != 0 {
		t.Fatalf("count=%d err=%v", count, err)
	}
	bytes, err := store.SumUserTaskBytes("u1")
	if err != nil || bytes != 0 {
		t.Fatalf("hidden bytes=%d err=%v", bytes, err)
	}
}

func TestClaimNextTaskSkipsWorkflowAndDraft(t *testing.T) {
	store := NewStore(testdb.OpenTestDB(t))
	now := time.Now()
	rows := []generationdto.Task{
		{ID: "std", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusQueued, ExecutionKind: generationdto.ExecutionKindStandard, Provider: "openai", CreatedAt: now},
		{ID: "wf", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusQueued, ExecutionKind: generationdto.ExecutionKindWorkflow, Provider: "runninghub", CreatedAt: now.Add(-time.Minute)},
		{ID: "draft", UserID: "u1", Type: "canvas_text", Status: taskstate.TaskStatusQueued, ExecutionKind: generationdto.ExecutionKindAgentDraft, Provider: "openai", CreatedAt: now.Add(-2 * time.Minute)},
	}
	for i := range rows {
		if err := store.CreateTask(&rows[i]); err != nil {
			t.Fatal(err)
		}
	}
	claimed, err := store.ClaimNextTask("worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if claimed == nil || claimed.ID != "std" {
		t.Fatalf("claimed=%+v", claimed)
	}
}

func TestIdempotencyUniqueAndReplayLookup(t *testing.T) {
	store := NewStore(testdb.OpenTestDB(t))
	first := generationdto.Task{ID: "t1", UserID: "u1", IdempotencyKey: "same", RequestHash: "h1", Type: "canvas_image", Status: taskstate.TaskStatusQueued}
	if err := store.CreateTask(&first); err != nil {
		t.Fatal(err)
	}
	dup := generationdto.Task{ID: "t2", UserID: "u1", IdempotencyKey: "same", RequestHash: "h1", Type: "canvas_image", Status: taskstate.TaskStatusQueued}
	if err := store.CreateTask(&dup); err == nil {
		t.Fatal("expected unique conflict")
	}
	got, found, err := store.GetTaskByIdempotency("u1", "same")
	if err != nil || !found || got.ID != "t1" {
		t.Fatalf("lookup=%+v found=%v err=%v", got, found, err)
	}
}

func TestConcurrentHideAndCount(t *testing.T) {
	store := NewStore(testdb.OpenTestDB(t))
	task := generationdto.Task{ID: "t-conc", UserID: "u1", Type: "video", Status: taskstate.TaskStatusRunning}
	if err := store.CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = store.HideTaskForUser("u1", "t-conc")
		}()
	}
	wg.Wait()
	count, err := store.CountUserTasks("u1")
	if err != nil || count != 0 {
		t.Fatalf("count=%d err=%v", count, err)
	}
}

func TestAgentDraftExpiryWindow(t *testing.T) {
	store := NewStore(testdb.OpenTestDB(t))
	completed := time.Now().Add(-23 * time.Hour)
	expires := completed.Add(generationdto.AgentDraftRetention)
	task := generationdto.Task{
		ID: "draft-1", UserID: "u1", Type: "canvas_text", Status: taskstate.TaskStatusSucceeded,
		ExecutionKind: generationdto.ExecutionKindAgentDraft, CompletedAt: &completed, ContentExpiresAt: &expires,
		ResultJSON: `{"draft":{"name":"x"}}`,
	}
	if err := store.CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	rows, err := store.ListAgentDrafts("u1", time.Now(), 0, 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows=%d err=%v", len(rows), err)
	}
	expiredAt := time.Now().Add(-time.Minute)
	if err := store.DB().Exec("UPDATE tasks SET content_expires_at = ? WHERE id = ?", expiredAt, "draft-1").Error; err != nil {
		t.Fatal(err)
	}
	rows, err = store.ListAgentDrafts("u1", time.Now(), 0, 10)
	if err != nil || len(rows) != 0 {
		t.Fatalf("expired still listed: %d err=%v", len(rows), err)
	}
}

func TestPurgeTaskContentKeepsIdempotencyReceipt(t *testing.T) {
	store := NewStore(testdb.OpenTestDB(t))
	task := generationdto.Task{
		ID: "t-purge", UserID: "u1", IdempotencyKey: "purge-key", RequestHash: "purge-hash",
		Type: "canvas_image", Status: taskstate.TaskStatusSucceeded, Prompt: "secret prompt", ResultJSON: `{"ok":true}`,
	}
	if err := store.CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	if err := store.HideTaskForUser("u1", "t-purge"); err != nil {
		t.Fatal(err)
	}
	if err := store.PurgeTaskContent("t-purge", time.Now()); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetTask("t-purge")
	if err != nil || got == nil {
		t.Fatalf("receipt missing: %v", err)
	}
	if got.IdempotencyKey != "purge-key" || got.RequestHash != "purge-hash" || got.Prompt != "" || got.ResultJSON != "" || got.ContentPurgedAt == nil {
		t.Fatalf("purged=%+v", got)
	}
}

func TestPendingCleanupAndVisibleHistoryReferences(t *testing.T) {
	store := NewStore(testdb.OpenTestDB(t))
	now := time.Now()
	task := generationdto.Task{
		ID: "t-pending", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusSucceeded,
		ExecutionDiagnosticJSON: `{"taskContentCleanup":{"resourceIds":["res-h"],"pending":["res-h"]}}`,
	}
	if err := store.CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	if err := store.PurgeTaskContent("t-pending", now); err != nil {
		t.Fatal(err)
	}
	pending, err := store.ListPendingTaskResourceCleanup(10)
	if err != nil || len(pending) != 1 || pending[0].ID != "t-pending" {
		t.Fatalf("pending=%+v err=%v", pending, err)
	}
	visible := generationdto.Task{ID: "t-visible", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusSucceeded}
	if err := store.CreateTask(&visible); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertImageGenerationLogs("u1", []generationmodel.ImageGenerationLog{{
		ID: "hist-keep", TaskID: visible.ID, ImageID: "img-1", Status: "succeeded",
		PayloadJSON: `{"storageKey":"resource:res-h"}`, CreatedAt: now.UTC().Format(time.RFC3339), UpdatedAt: now.UTC().Format(time.RFC3339),
	}}); err != nil {
		t.Fatal(err)
	}
	held, err := store.VisibleHistoryReferencesResource("res-h")
	if err != nil || !held {
		t.Fatalf("history held=%v err=%v", held, err)
	}
	held, err = store.VisibleHistoryReferencesResource("res-missing")
	if err != nil || held {
		t.Fatalf("missing history held=%v err=%v", held, err)
	}
	// 视频作品历史同样写入结构化 resource_references 并受 SELECT 1 LIMIT 1 真短路查询保护。
	if err := store.UpsertVideoGenerationLogs("u1", []generationmodel.VideoGenerationLog{{
		ID: "vid-keep", TaskID: visible.ID, VideoID: "res-v", Status: "succeeded",
		PayloadJSON: `{"storageKey":"resource:res-v-payload"}`, CreatedAt: now.UTC().Format(time.RFC3339), UpdatedAt: now.UTC().Format(time.RFC3339),
	}}); err != nil {
		t.Fatal(err)
	}
	if held, err := store.VisibleHistoryReferencesResource("res-v"); err != nil || !held {
		t.Fatalf("video direct id history held=%v err=%v", held, err)
	}
	if held, err := store.VisibleHistoryReferencesResource("res-v-payload"); err != nil || !held {
		t.Fatalf("video payload history held=%v err=%v", held, err)
	}
	// 软删历史后同步清理 resource_references，不再阻断回收。
	if err := store.SoftDeleteImageGenerationLog("u1", "hist-keep", now.UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	if held, err := store.VisibleHistoryReferencesResource("res-h"); err != nil || held {
		t.Fatalf("soft-deleted image history must release reference: held=%v err=%v", held, err)
	}
	// 隐藏关联任务后，作品历史对用户不可见，不再阻断回收。
	if err := store.HideTaskForUser("u1", visible.ID); err != nil {
		t.Fatal(err)
	}
	if held, err := store.VisibleHistoryReferencesResource("res-v-payload"); err != nil || held {
		t.Fatalf("hidden task video history must not hold reference: held=%v err=%v", held, err)
	}
}

func TestVisibleHistoryReferencesResourceReturnsQueryError(t *testing.T) {
	db := testdb.OpenTestDB(t)
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := NewStore(db).VisibleHistoryReferencesResource("res-h"); err == nil {
		t.Fatal("expected query error")
	}
}
