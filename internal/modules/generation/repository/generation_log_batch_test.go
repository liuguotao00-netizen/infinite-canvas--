package repository

import (
	"context"
	"errors"
	"fmt"
	"mfncanvas/internal/testutil/testdb"
	"testing"

	generationmodel "mfncanvas/internal/modules/generation/model"
)

func TestUpsertGenerationLogsBatchBehaviorAndGuards(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)

	// 1. 批量新增视频日志：含同批重复 task_id，应归并更新且一次写入准确 storage_bytes。
	initial := []generationmodel.VideoGenerationLog{
		{ID: "v-1", TaskID: "t-1", VideoID: "vid-1", Status: "queued", PayloadJSON: `{"step":1}`, CreatedAt: "2026-01-01T00:00:01Z", UpdatedAt: "2026-01-01T00:00:01Z"},
		{ID: "v-dup", TaskID: "t-1", VideoID: "vid-1", Status: "succeeded", PayloadJSON: `{"step":2,"done":true}`, CreatedAt: "2026-01-01T00:00:01Z", UpdatedAt: "2026-01-01T00:00:02Z"},
		{ID: "v-2", TaskID: "t-2", VideoID: "vid-2", Status: "succeeded", PayloadJSON: `{"ok":1}`, CreatedAt: "2026-01-01T00:00:03Z", UpdatedAt: "2026-01-01T00:00:03Z"},
	}
	if err := store.UpsertVideoGenerationLogs("u1", initial); err != nil {
		t.Fatalf("UpsertVideoGenerationLogs initial failed: %v", err)
	}
	rows, err := store.ListVideoGenerationLogs("u1", 20)
	if err != nil {
		t.Fatalf("ListVideoGenerationLogs failed: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected 2 merged video logs, got %d: %+v", len(rows), rows)
	}
	byID := map[string]generationmodel.VideoGenerationLog{}
	for _, r := range rows {
		byID[r.ID] = r
	}
	if got := byID["v-1"]; got.Status != "succeeded" || got.StorageBytes != int64(len(got.PayloadJSON)) {
		t.Fatalf("merged v-1 mismatch: %+v", got)
	}

	// 2. 软删 v-2 后，再次通过 id / task_id / video_id 任一键重试写入必须全部跳过，不复活软删记录。
	if err := store.SoftDeleteVideoGenerationLog("u1", "v-2", "2026-01-02T00:00:00Z"); err != nil {
		t.Fatalf("SoftDeleteVideoGenerationLog failed: %v", err)
	}
	if err := store.UpsertVideoGenerationLogs("u1", []generationmodel.VideoGenerationLog{
		{ID: "v-2-new", TaskID: "t-2", VideoID: "vid-other", Status: "succeeded", PayloadJSON: `{"revive":true}`},
		{ID: "v-3", TaskID: "t-3", VideoID: "vid-3", Status: "succeeded", PayloadJSON: `{"fresh":1}`},
	}); err != nil {
		t.Fatalf("UpsertVideoGenerationLogs after soft delete failed: %v", err)
	}
	rows, err = store.ListVideoGenerationLogs("u1", 20)
	if err != nil {
		t.Fatalf("ListVideoGenerationLogs after soft delete failed: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected v-1 and v-3 only (v-2 stays deleted), got %d: %+v", len(rows), rows)
	}

	// 3. 跨用户同主键 ID 写入不得覆盖原用户数据。
	if err := store.UpsertVideoGenerationLogs("u2", []generationmodel.VideoGenerationLog{
		{ID: "v-1", TaskID: "t-evil", VideoID: "vid-evil", Status: "failed", PayloadJSON: `{"evil":true}`},
	}); err != nil {
		t.Fatalf("cross-user upsert returned unexpected error: %v", err)
	}
	var check generationmodel.VideoGenerationLog
	if err := db.Where("id = ?", "v-1").First(&check).Error; err != nil {
		t.Fatalf("reload v-1 failed: %v", err)
	}
	if check.UserID != "u1" || check.Status != "succeeded" {
		t.Fatalf("cross-user upsert corrupted u1 record: %+v", check)
	}

	// 4. 图片生成日志批量 upsert 对称验证。
	if err := store.UpsertImageGenerationLogs("u1", []generationmodel.ImageGenerationLog{
		{ID: "img-1", TaskID: "it-1", ImageID: "im-1", Status: "queued", PayloadJSON: `{"n":1}`},
		{ID: "img-1b", TaskID: "it-1", ImageID: "im-1", Status: "succeeded", PayloadJSON: `{"n":2,"ok":true}`},
	}); err != nil {
		t.Fatalf("UpsertImageGenerationLogs failed: %v", err)
	}
	imgRows, err := store.ListImageGenerationLogs("u1", 20)
	if err != nil {
		t.Fatalf("ListImageGenerationLogs failed: %v", err)
	}
	if len(imgRows) != 1 || imgRows[0].ID != "img-1" || imgRows[0].Status != "succeeded" || imgRows[0].StorageBytes != int64(len(imgRows[0].PayloadJSON)) {
		t.Fatalf("unexpected image logs: %+v", imgRows)
	}
}

func TestCleanupDeletedGenerationLogsInBatches(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	cutoff := "2026-04-10T00:00:00Z"
	oldDeleted := "2026-04-01T00:00:00Z"
	recentDeleted := "2026-04-12T00:00:00Z"

	const totalOld = 1050
	videoRows := make([]generationmodel.VideoGenerationLog, 0, totalOld+2)
	imageRows := make([]generationmodel.ImageGenerationLog, 0, totalOld+2)
	for i := 0; i < totalOld; i++ {
		videoRows = append(videoRows, generationmodel.VideoGenerationLog{
			ID: fmt.Sprintf("v-del-%04d", i), UserID: "u1", DeletedAt: oldDeleted, CreatedAt: oldDeleted, UpdatedAt: oldDeleted,
		})
		imageRows = append(imageRows, generationmodel.ImageGenerationLog{
			ID: fmt.Sprintf("i-del-%04d", i), UserID: "u1", DeletedAt: oldDeleted, CreatedAt: oldDeleted, UpdatedAt: oldDeleted,
		})
	}
	videoRows = append(videoRows,
		generationmodel.VideoGenerationLog{ID: "v-keep-recent-del", UserID: "u1", DeletedAt: recentDeleted, CreatedAt: oldDeleted, UpdatedAt: recentDeleted},
		generationmodel.VideoGenerationLog{ID: "v-keep-live", UserID: "u1", DeletedAt: "", CreatedAt: oldDeleted, UpdatedAt: oldDeleted},
	)
	imageRows = append(imageRows,
		generationmodel.ImageGenerationLog{ID: "i-keep-recent-del", UserID: "u1", DeletedAt: recentDeleted, CreatedAt: oldDeleted, UpdatedAt: recentDeleted},
		generationmodel.ImageGenerationLog{ID: "i-keep-live", UserID: "u1", DeletedAt: "", CreatedAt: oldDeleted, UpdatedAt: oldDeleted},
	)
	if err := db.CreateInBatches(&videoRows, 200).Error; err != nil {
		t.Fatalf("seed video_generation_logs failed: %v", err)
	}
	if err := db.CreateInBatches(&imageRows, 200).Error; err != nil {
		t.Fatalf("seed image_generation_logs failed: %v", err)
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := store.WithContext(canceledCtx).CleanupDeletedVideoGenerationLogs(cutoff); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled video cleanup err = %v, want context.Canceled", err)
	}
	if err := store.WithContext(canceledCtx).CleanupDeletedImageGenerationLogs(cutoff); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled image cleanup err = %v, want context.Canceled", err)
	}

	if err := store.WithContext(context.Background()).CleanupDeletedVideoGenerationLogs(cutoff); err != nil {
		t.Fatalf("CleanupDeletedVideoGenerationLogs failed: %v", err)
	}
	if err := store.WithContext(context.Background()).CleanupDeletedImageGenerationLogs(cutoff); err != nil {
		t.Fatalf("CleanupDeletedImageGenerationLogs failed: %v", err)
	}

	var remainVideo, remainImage int64
	if err := db.Model(&generationmodel.VideoGenerationLog{}).Count(&remainVideo).Error; err != nil || remainVideo != 2 {
		t.Fatalf("remaining video logs = %d err=%v, want 2", remainVideo, err)
	}
	if err := db.Model(&generationmodel.ImageGenerationLog{}).Count(&remainImage).Error; err != nil || remainImage != 2 {
		t.Fatalf("remaining image logs = %d err=%v, want 2", remainImage, err)
	}
}
