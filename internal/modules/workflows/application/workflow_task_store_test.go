package application

import (
	"bytes"
	"context"
	"encoding/base64"
	"mfncanvas/internal/testutil/testdb"
	"os"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	storagesvc "mfncanvas/internal/modules/storage/service"
	workflowssvc "mfncanvas/internal/modules/workflows/service"
	"mfncanvas/internal/platform/config"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func TestComfyWorkflowPayloadMediaAndFieldValues(t *testing.T) {
	entry := WorkflowEntry{Capability: "image", Fields: []settingsdto.WorkflowFieldMapping{{NodeID: "1", FieldName: "steps", Source: "count", FieldValue: 20}, {NodeID: "2", FieldName: "image", Source: "referenceImage"}, {NodeID: "3", FieldName: "mask", Source: "mask"}}}
	input := workflowssvc.WorkflowRunInput{FieldValues: map[string]any{"field:1:steps": 12}, ReferenceImages: []string{"https://example.com/ref.png"}, Mask: "data:image/png;base64,AQ=="}
	overrides, err := ResolveWorkflowFields(entry, input)
	if err != nil {
		t.Fatal(err)
	}
	payload := comfyWorkflowPayload(entry, input, overrides)
	fields := payload["workflowFields"].([]settingsdto.WorkflowFieldMapping)
	queuedOverrides := payload["workflowOverrides"].([]workflowssvc.WorkflowOverride)
	if fields[0].Source != "count" || fields[0].FieldValue != 20 || fields[1].Source != "referenceImage" || queuedOverrides[0].Value != 12 {
		t.Fatalf("Bridge 字段值或素材来源被错误改写：%#v", fields)
	}
	images := payload["referenceImages"].([]map[string]any)
	mask := payload["mask"].(map[string]any)
	if images[0]["url"] != "https://example.com/ref.png" || images[0]["dataUrl"] != nil || mask["id"] != "mask" || mask["dataUrl"] != "data:image/png;base64,AQ==" {
		t.Fatalf("Bridge 参考素材协议不匹配：images=%#v mask=%#v", images, mask)
	}
}

func TestWorkflowResultURLsReadsMediaOnly(t *testing.T) {
	urls, err := workflowResultURLs(`{"media":[{"mediaType":"image","dataUrl":"http://127.0.0.1:8189/outputs/0123456789abcdef"}]}`)
	if err != nil || len(urls) != 1 || urls[0] != "http://127.0.0.1:8189/outputs/0123456789abcdef" {
		t.Fatalf("Bridge 结果解析错误，urls=%#v err=%v", urls, err)
	}
	if urls, err := workflowResultURLs(`{"images":[{"url":"http://127.0.0.1:8189/outputs/legacy"}],"video":{"url":""}}`); err == nil || len(urls) != 0 {
		t.Fatalf("旧 Bridge images 结果不应再被接受，urls=%#v err=%v", urls, err)
	}
	if urls, err := workflowResultURLs(`{"url":"http://127.0.0.1:8189/outputs/root","urls":["http://127.0.0.1:8189/outputs/root"]}`); err == nil || len(urls) != 0 {
		t.Fatalf("根级 url/urls 不应再被接受，urls=%#v err=%v", urls, err)
	}
}

// W3-08：验证 workflows 全部 3 条终态事务均严格遵守全局锁序：
// 先调用 LockTaskSettlementAccountInTx 锁算力账户，再写/锁 tasks 表，最后调用 FinalizeTaskOutcomeInTx 收敛账单。
func TestWorkflowTerminalLockOrderMatchesGlobalOrder(t *testing.T) {
	assertOrder := func(t *testing.T, name string, events []string) {
		t.Helper()
		lockIdx, taskIdx, finalizeIdx := -1, -1, -1
		for i, ev := range events {
			switch ev {
			case "lock_account":
				if lockIdx == -1 {
					lockIdx = i
				}
			case "tasks_write":
				if taskIdx == -1 {
					taskIdx = i
				}
			case "finalize_outcome":
				if finalizeIdx == -1 {
					finalizeIdx = i
				}
			}
		}
		if lockIdx == -1 || taskIdx == -1 || finalizeIdx == -1 || !(lockIdx < taskIdx && taskIdx < finalizeIdx) {
			t.Fatalf("%s violated lock order (want lock_account < tasks_write < finalize_outcome), got %v", name, events)
		}
	}

	t.Run("finishWorkflowTaskWithReview", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		var events []string
		svc := New(store, Deps{
			LockTaskSettlementAccountInTx: func(_ *gorm.DB, orderID string) error {
				if orderID == "order-wf-1" {
					events = append(events, "lock_account")
				}
				return nil
			},
			FinalizeTaskOutcomeInTx: func(_ *gorm.DB, orderID string, _ WorkflowBillingOutcome) error {
				if orderID == "order-wf-1" {
					events = append(events, "finalize_outcome")
				}
				return nil
			},
		})
		if err := generationsvc.CreateWorkflowTaskRecord(store, generationsvc.WorkflowTaskRecord{
			ID: "wf-lock-1", UserID: "u1", IdempotencyKey: "k-wf-1", RequestHash: "h-wf-1",
			ExecutionKind: "workflow", ProviderSubmitKey: "sub-wf-1", Type: "canvas_image",
			Status: "queued", Provider: "runninghub", Model: "m1", BillingOrderID: "order-wf-1",
			CreatedAt: time.Now(),
		}); err != nil {
			t.Fatal(err)
		}
		const cb = "test_wf_finish_lock_order"
		if err := store.Callback().Update().Before("gorm:update").Register(cb, func(tx *gorm.DB) {
			if tx.Statement != nil && strings.Contains(tx.Statement.Table, "tasks") {
				events = append(events, "tasks_write")
			}
		}); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = store.Callback().Update().Remove(cb) }()

		if err := svc.finishWorkflowTaskWithReview(context.Background(), store, "wf-lock-1", "failed", nil, "upstream rejected", failureRejected); err != nil {
			t.Fatalf("finishWorkflowTaskWithReview: %v", err)
		}
		assertOrder(t, "finishWorkflowTaskWithReview", events)
	})

	t.Run("RecoverStalePreparedWorkflowTasks", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		var events []string
		svc := New(store, Deps{
			LockTaskSettlementAccountInTx: func(_ *gorm.DB, orderID string) error {
				if orderID == "order-wf-rec" {
					events = append(events, "lock_account")
				}
				return nil
			},
			FinalizeTaskOutcomeInTx: func(_ *gorm.DB, orderID string, _ WorkflowBillingOutcome) error {
				if orderID == "order-wf-rec" {
					events = append(events, "finalize_outcome")
				}
				return nil
			},
		})
		old := time.Now().Add(-10 * time.Minute)
		if err := generationsvc.CreateWorkflowTaskRecord(store, generationsvc.WorkflowTaskRecord{
			ID: "wf-lock-rec", UserID: "u1", IdempotencyKey: "k-wf-rec", RequestHash: "h-wf-rec",
			ExecutionKind: "workflow", ProviderSubmitKey: "sub-wf-rec", Type: "canvas_image",
			Status: "queued", Provider: "runninghub", Model: "m1", BillingOrderID: "order-wf-rec",
			CreatedAt: old,
		}); err != nil {
			t.Fatal(err)
		}
		const cb = "test_wf_recover_lock_order"
		if err := store.Callback().Update().Before("gorm:update").Register(cb, func(tx *gorm.DB) {
			if tx.Statement != nil && strings.Contains(tx.Statement.Table, "tasks") {
				events = append(events, "tasks_write")
			}
		}); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = store.Callback().Update().Remove(cb) }()

		recovered, err := svc.RecoverStalePreparedWorkflowTasks(context.Background(), time.Now().Add(-5*time.Minute))
		if err != nil || recovered != 1 {
			t.Fatalf("RecoverStalePreparedWorkflowTasks recovered=%d err=%v", recovered, err)
		}
		assertOrder(t, "RecoverStalePreparedWorkflowTasks", events)
	})

	t.Run("finishAgentDraft", func(t *testing.T) {
		store := testdb.OpenTestDB(t)
		var events []string
		svc := New(store, Deps{
			LockTaskSettlementAccountInTx: func(_ *gorm.DB, orderID string) error {
				if orderID == "order-draft-1" {
					events = append(events, "lock_account")
				}
				return nil
			},
			FinalizeTaskOutcomeInTx: func(_ *gorm.DB, orderID string, _ WorkflowBillingOutcome) error {
				if orderID == "order-draft-1" {
					events = append(events, "finalize_outcome")
				}
				return nil
			},
		})
		task := &generationdto.Task{
			ID: "draft-lock-1", UserID: "u1", IdempotencyKey: "k-draft-1", RequestHash: "h-draft-1",
			ExecutionKind: generationdto.ExecutionKindAgentDraft, ProviderSubmitKey: "sub-draft-1",
			ProviderDispatchState: generationdto.ProviderDispatchPending, Source: "workflow",
			Type: "canvas_text", Status: taskstate.TaskStatusQueued, Model: "gpt-test",
			BillingOrderID: "order-draft-1", RouteRun: 1,
		}
		if err := generationsvc.CreateTaskRecord(store, task); err != nil {
			t.Fatal(err)
		}
		claimed, err := generationsvc.ClaimAgentDraftExecution(store, task.ID, agentDraftLeaseOwner(task.ID), time.Minute)
		if err != nil || !claimed {
			t.Fatalf("claim draft: claimed=%v err=%v", claimed, err)
		}
		const cb = "test_wf_draft_lock_order"
		if err := store.Callback().Update().Before("gorm:update").Register(cb, func(tx *gorm.DB) {
			if tx.Statement != nil && strings.Contains(tx.Statement.Table, "tasks") {
				events = append(events, "tasks_write")
			}
		}); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = store.Callback().Update().Remove(cb) }()

		order := &BillingOrder{ID: "order-draft-1", BillingMode: "fixed_request", Capability: "text", Quantity: 1}
		if err := svc.finishAgentDraft(store, task, order, "failed", "", "draft rejected", false, taskstate.DispatchPending, nil); err != nil {
			t.Fatalf("finishAgentDraft: %v", err)
		}
		assertOrder(t, "finishAgentDraft", events)
	})
}

// A-M06 对抗测试：工作流产物保存走流式临时文件落库，突破 32MB 内存硬限（匹配 Comfy 128MB），且零临时文件残留。
func TestFinishWorkflowTaskStreamsResultOver32MB(t *testing.T) {
	prevDataDir := config.Cfg.DataDir
	config.Cfg.DataDir = t.TempDir()
	t.Cleanup(func() { config.Cfg.DataDir = prevDataDir })
	streamDir := storagesvc.MediaStreamTempDir()

	store := testdb.OpenTestDB(t)
	task := &generationdto.Task{
		ID: "wf-large-video", UserID: "u1", Type: "canvas_video", Provider: taskstate.WorkflowProviderComfyUI,
		Status: taskstate.TaskStatusRunning, ProviderRequestID: "comfy-prompt-1",
		ProviderDispatchState: taskstate.DispatchAccepted, BillingOrderID: "order-wf-large",
	}
	if err := generationrepository.NewStore(store).CreateTask(task); err != nil {
		t.Fatal(err)
	}

	payloadSize := int(generationsvc.MaxProtocolResponseBytes) + 4096 // > 32MB
	raw := bytes.Repeat([]byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm', 0x01, 0x02, 0x03, 0x04}, payloadSize/16)
	dataURL := "data:video/mp4;base64," + base64.StdEncoding.EncodeToString(raw)

	var streamedSize int64
	var streamedMIME string
	svc := New(store, Deps{
		StoreTaskResultMediaFile: func(_ context.Context, _ *gorm.DB, record generationsvc.WorkflowTaskRecord, mime, filePath string, size int64, _ generationsvc.ResultMediaMeta) (generationsvc.StoredResultRef, error) {
			info, err := os.Stat(filePath)
			if err != nil || info.Size() != size {
				t.Fatalf("invalid temp file %s size=%d err=%v", filePath, size, err)
			}
			streamedSize = size
			streamedMIME = mime
			return generationsvc.StoredResultRef{
				Url: "/api/resources/res-wf-large/file", StorageKey: "resource:res-wf-large",
				Bytes: size, MimeType: mime,
			}, nil
		},
		StoreTaskResultMedia: func(context.Context, *gorm.DB, generationsvc.WorkflowTaskRecord, string, []byte, generationsvc.ResultMediaMeta) (generationsvc.StoredResultRef, error) {
			t.Fatal("must use streaming StoreTaskResultMediaFile instead of []byte StoreTaskResultMedia")
			return generationsvc.StoredResultRef{}, nil
		},
	})
	if err := svc.finishWorkflowTask(context.Background(), store, task.ID, "completed", []string{dataURL}, ""); err != nil {
		t.Fatalf("finishWorkflowTask over 32MB failed: %v", err)
	}
	if streamedSize != int64(len(raw)) || streamedMIME != "video/mp4" {
		t.Fatalf("streamedSize=%d (want %d) mime=%q", streamedSize, len(raw), streamedMIME)
	}
	stored, _ := generationrepository.NewStore(store).GetTask(task.ID)
	if stored == nil || stored.Status != taskstate.TaskStatusSucceeded || !strings.Contains(stored.ResultJSON, "/api/resources/res-wf-large/file") {
		t.Fatalf("stored task = %+v", stored)
	}
	entries, err := os.ReadDir(streamDir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("read stream dir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected clean stream dir, found %d leftover files", len(entries))
	}
}
