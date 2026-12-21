package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	"mfncanvas/internal/modules/workflows"
	workflowsmodel "mfncanvas/internal/modules/workflows/model"
	workflowsrepository "mfncanvas/internal/modules/workflows/repository"
	workflowssvc "mfncanvas/internal/modules/workflows/service"
	"mfncanvas/internal/platform/database"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func seedComfyWorkflowFixture(t *testing.T) (*gorm.DB, Service) {
	t.Helper()
	store := database.OpenTestDB(t)
	now := time.Now()
	if err := workflowsrepository.NewStore(store).SaveComfyBridge(workflowsmodel.ComfyBridge{
		ID: "bridge-runtime-1", OwnerScope: "system", OwnerID: "system", Name: "Bridge",
		Enabled: true, LastSeenAt: &now, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	svc := New(store, Deps{Poller: workflows.NewPoller()})
	return store, svc
}

func TestWorkflowPreparePersistsPlanAndSubmitUsesPlanBridgeID(t *testing.T) {
	store, svc := seedComfyWorkflowFixture(t)
	channel := channelsdto.ChannelRuntime{ID: "ch-comfy", Name: "Comfy渠道", APIFormat: "comfyui", BaseURL: "http://127.0.0.1:8188", BridgeID: "bridge-runtime-1", Enabled: true}
	row := ChannelModel{ModelKey: "wf-comfy-1", Protocol: "comfyui-workflow-image", ProtocolRelease: "1"}
	entry := WorkflowEntry{Provider: "comfyui", Kind: "workflow", WorkflowID: "wf-comfy-1", Title: "Comfy 工作流", Capability: "image", Enabled: true, WorkflowJSON: map[string]any{}}
	input := workflowssvc.WorkflowRunInput{ExpectedCapability: "image", Prompt: "cat", ClientTaskID: "client-comfy-1", Source: "canvas", IdempotencyKey: "comfy-1", RequestHash: "hash-comfy-1"}
	actor := Actor{ID: "u1", Username: "user1"}

	prepared, err := svc.PrepareChannelModelWorkflow(store, context.Background(), actor, channel, row, entry, input, "order-comfy", 0)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	record, err := generationsvc.GetWorkflowTaskRecordByID(store, prepared.TaskID)
	if err != nil || record == nil {
		t.Fatalf("record=%+v err=%v", record, err)
	}
	plan, err := decodeWorkflowPlan(record.WorkflowPlanJSON)
	if err != nil {
		t.Fatalf("plan decode: %v", err)
	}
	if plan.BridgeID != "bridge-runtime-1" || plan.ModelKey != "wf-comfy-1" || plan.ModelName != "wf-comfy-1" || plan.ChannelID != "ch-comfy" {
		t.Fatalf("plan=%+v", plan)
	}
	// 提交阶段传入被篡改的渠道/输入，Submit 必须只使用持久化计划（BridgeID/model/参数不重算）。
	tamperedChannel := channel
	tamperedChannel.BridgeID = "bridge-wrong"
	tamperedChannel.ID = "ch-wrong"
	tamperedEntry := entry
	tamperedEntry.WorkflowID = "wf-wrong"
	result, err := svc.SubmitPreparedChannelModelWorkflow(store, context.Background(), actor, tamperedChannel, row, tamperedEntry, workflowssvc.WorkflowRunInput{ExpectedCapability: "image", ClientTaskID: "other"}, prepared.TaskID, "order-comfy", 0)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if result.Status != "queued" {
		t.Fatalf("result=%+v", result)
	}
	request, found, err := workflowsrepository.NewStore(store).GetComfyBridgeRequestByTaskID(prepared.TaskID)
	if err != nil || !found {
		t.Fatalf("bridge request found=%v err=%v", found, err)
	}
	if request.BridgeID != "bridge-runtime-1" {
		t.Fatalf("submit used wrong bridge: %+v", request)
	}
	if request.PayloadJSON == "" || !containsText(request.PayloadJSON, `"workflowId":"wf-comfy-1"`) {
		t.Fatalf("payload did not use persisted plan entry: %s", request.PayloadJSON)
	}
}

func TestWorkflowSubmitWithoutPlanFailsAndFinalizes(t *testing.T) {
	store, svc := seedComfyWorkflowFixture(t)
	var captured []WorkflowBillingOutcome
	svc.deps.FinalizeTaskOutcomeInTx = func(_ *gorm.DB, orderID string, outcome WorkflowBillingOutcome) error {
		outcomeCopy := outcome
		captured = append(captured, outcomeCopy)
		return nil
	}
	// 直接创建一个缺少计划的历史损坏任务，Submit 应失败任务并走失败计费终点（未提交上游 -> Review=false）。
	record := generationsvc.WorkflowTaskRecord{
		ID: "wf-image-broken", UserID: "u1", Type: "canvas_image", Status: "queued",
		Provider: taskstate.WorkflowProviderComfyUI, Model: "wf-comfy-1", BillingOrderID: "order-broken",
		InputJSON: `{"_exec":{"channelId":"ch-comfy"}}`, RouteRun: 1, CreatedAt: time.Now(),
	}
	if err := generationsvc.CreateWorkflowTaskRecord(store, record); err != nil {
		t.Fatal(err)
	}
	_, submitErr := svc.SubmitPreparedChannelModelWorkflow(store, context.Background(), Actor{ID: "u1"}, channelsdto.ChannelRuntime{ID: "ch-comfy"}, ChannelModel{}, WorkflowEntry{}, workflowssvc.WorkflowRunInput{}, "wf-image-broken", "order-broken", 0)
	if submitErr == nil {
		t.Fatal("missing plan should fail submit")
	}
	stored, _ := generationrepository.NewStore(store).GetTask("wf-image-broken")
	if stored.Status != taskstate.TaskStatusFailed || stored.Error == "" {
		t.Fatalf("task=%+v", stored)
	}
	if len(captured) != 1 || captured[0].Status != "failed" || captured[0].Review {
		t.Fatalf("finalize outcomes=%+v", captured)
	}
}

func TestWorkflowRecoveryDoesNotStarveBehindManyBridgeRequests(t *testing.T) {
	store, svc := seedComfyWorkflowFixture(t)
	old := time.Now().Add(-10 * time.Minute).UTC()
	// 先创建 105 条带 Bridge 请求的预建任务，再创建 2 条无 Bridge 的待补偿任务；旧实现固定取前 100 条会饥饿。
	for i := 0; i < 105; i++ {
		taskID := "wf-image-bridge-" + string(rune('a'+i%26)) + "-" + time.Duration(i).String()
		task := generationdto.Task{
			ID: taskID, UserID: "u1", Type: "canvas_image", Provider: taskstate.WorkflowProviderComfyUI,
			Status: taskstate.TaskStatusQueued, CreatedAt: old.Add(time.Duration(i) * time.Second), UpdatedAt: old,
		}
		if err := generationrepository.NewStore(store).CreateTask(&task); err != nil {
			t.Fatal(err)
		}
		if err := store.Create(&workflowsmodel.ComfyBridgeRequest{
			ID: "req-" + taskID, BridgeID: "bridge-runtime-1", OwnerScope: "system", OwnerID: "system",
			TaskID: taskID, Kind: "image", Status: "pending", PayloadJSON: `{}`,
			ExpiresAt: time.Now().Add(time.Hour), CreatedAt: old, UpdatedAt: old,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	withoutBridge := []string{"wf-image-orphan-1", "wf-image-orphan-2"}
	for i, id := range withoutBridge {
		task := generationdto.Task{
			ID: id, UserID: "u1", Type: "canvas_image", Provider: taskstate.WorkflowProviderRunningHub,
			Status: taskstate.TaskStatusQueued, BillingOrderID: "order-" + id,
			CreatedAt: old.Add(time.Duration(200+i) * time.Second), UpdatedAt: old,
		}
		if err := generationrepository.NewStore(store).CreateTask(&task); err != nil {
			t.Fatal(err)
		}
	}
	recovered := 0
	svc.deps.FinalizeTaskOutcomeInTx = func(_ *gorm.DB, _ string, _ WorkflowBillingOutcome) error {
		recovered++
		return nil
	}
	count, err := svc.RecoverStalePreparedWorkflowTasks(context.Background(), time.Now().Add(-5*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 || recovered != 2 {
		t.Fatalf("recovered=%d finalize=%d want 2", count, recovered)
	}
	for _, id := range withoutBridge {
		task, _ := generationrepository.NewStore(store).GetTask(id)
		if task.Status != taskstate.TaskStatusFailed {
			t.Fatalf("orphan task %s status=%s", id, task.Status)
		}
	}
	// 带 Bridge 的任务保持 queued 交 Bridge 过期机制处理。
	first, _ := generationrepository.NewStore(store).GetTask("wf-image-bridge-a-0s")
	if first == nil || first.Status != taskstate.TaskStatusQueued {
		t.Fatalf("bridge task must stay queued: %+v", first)
	}
}

func TestWorkflowTaskRunningCASAndFieldPatch(t *testing.T) {
	store := database.OpenTestDB(t)
	task := generationdto.Task{
		ID: "wf-cas-1", UserID: "u1", Type: "canvas_image", Provider: taskstate.WorkflowProviderRunningHub,
		Status: taskstate.TaskStatusQueued, Stage: "queued", Prompt: "原始提示词", InputJSON: `{"custom":true}`,
		RouteRun: 1, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := generationrepository.NewStore(store).CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	if err := generationsvc.MarkWorkflowTaskRunning(store, task.ID, "u1", "upstream-1"); err != nil {
		t.Fatalf("mark running: %v", err)
	}
	if err := generationsvc.MarkWorkflowTaskRunning(store, task.ID, "u1", "upstream-1"); err != nil {
		t.Fatalf("idempotent mark running: %v", err)
	}
	if err := generationsvc.MarkWorkflowTaskRunning(store, task.ID, "u1", "upstream-2"); !errors.Is(err, generationrepository.ErrTaskStateConflict) {
		t.Fatalf("different upstream id should conflict, got %v", err)
	}
	// 字段 patch 只更新指定列，不覆盖未投影的 InputJSON/Prompt 等字段。
	if err := generationsvc.UpdateWorkflowTaskFields(store, task.ID, "u1", string(taskstate.TaskStatusRunning), map[string]any{"stage": "回查中", "progress": 40}); err != nil {
		t.Fatalf("patch: %v", err)
	}
	if err := generationsvc.UpdateWorkflowTaskFields(store, task.ID, "u1", string(taskstate.TaskStatusQueued), map[string]any{"stage": "错误状态"}); !errors.Is(err, generationrepository.ErrTaskStateConflict) {
		t.Fatalf("expected status conflict, got %v", err)
	}
	if err := generationsvc.UpdateWorkflowTaskFields(store, task.ID, "u1", "", map[string]any{"prompt": "非法字段"}); err == nil {
		t.Fatal("non-whitelisted field must be rejected")
	}
	stored, _ := generationrepository.NewStore(store).GetTask(task.ID)
	if stored.Prompt != "原始提示词" || stored.InputJSON != `{"custom":true}` || stored.Stage != "回查中" || stored.ProviderRequestID != "upstream-1" || stored.Status != taskstate.TaskStatusRunning {
		t.Fatalf("stored=%+v", stored)
	}
}

func containsText(value, needle string) bool {
	for i := 0; i+len(needle) <= len(value); i++ {
		if value[i:i+len(needle)] == needle {
			return true
		}
	}
	return false
}
