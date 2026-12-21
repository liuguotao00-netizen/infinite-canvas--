package application

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	workflowsmodel "mfncanvas/internal/modules/workflows/model"
	"mfncanvas/internal/platform/database"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func TestQueryBillingTaskDraftUnsupportedAndComfyReadonly(t *testing.T) {
	store := database.OpenTestDB(t)
	draft := generationdto.Task{
		ID: "draft-query", UserID: "u1", Type: "canvas_text", Status: taskstate.TaskStatusRunning,
		ExecutionKind: generationdto.ExecutionKindAgentDraft,
	}
	if err := generationrepository.NewStore(store).CreateTask(&draft); err != nil {
		t.Fatal(err)
	}
	svc := New(store, Deps{})
	got, err := svc.QueryBillingTask(context.Background(), generationsvc.TaskQueryRequest{
		TaskID: draft.ID, UserID: "u1", ExecutionKind: generationdto.ExecutionKindAgentDraft,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != generationsvc.TaskQueryUnsupported {
		t.Fatalf("draft=%+v", got)
	}

	task := generationdto.Task{
		ID: "wf-comfy-query", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusRunning,
		ExecutionKind: generationdto.ExecutionKindWorkflow, Provider: taskstate.WorkflowProviderComfyUI,
	}
	if err := generationrepository.NewStore(store).CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	request := workflowsmodel.ComfyBridgeRequest{
		ID: "req-comfy-query", BridgeID: "bridge-1", OwnerScope: "user", OwnerID: "u1", TaskID: task.ID,
		Kind: "workflow", Status: "pending", PayloadJSON: `{}`, ExpiresAt: now.Add(time.Hour), CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Create(&request).Error; err != nil {
		t.Fatal(err)
	}
	before, _ := generationrepository.NewStore(store).GetTask(task.ID)
	pending, err := svc.QueryBillingTask(context.Background(), generationsvc.TaskQueryRequest{
		TaskID: task.ID, UserID: "u1", ExecutionKind: generationdto.ExecutionKindWorkflow,
	})
	if err != nil {
		t.Fatal(err)
	}
	if pending.Kind != generationsvc.TaskQueryPending {
		t.Fatalf("comfy pending=%+v", pending)
	}

	if err := store.Model(&workflowsmodel.ComfyBridgeRequest{}).Where("id = ?", request.ID).Updates(map[string]any{
		"status": "succeeded", "result_json": `{"media":[{"url":"https://cdn.example/out.png"}]}`,
	}).Error; err != nil {
		t.Fatal(err)
	}
	done, err := svc.QueryBillingTask(context.Background(), generationsvc.TaskQueryRequest{
		TaskID: task.ID, UserID: "u1", ExecutionKind: generationdto.ExecutionKindWorkflow,
	})
	if err != nil {
		t.Fatal(err)
	}
	if done.Kind != generationsvc.TaskQueryTerminal || done.Status != string(taskstate.TaskStatusSucceeded) || !done.Evidence.UpstreamSucceeded {
		t.Fatalf("comfy succeeded=%+v", done)
	}
	after, _ := generationrepository.NewStore(store).GetTask(task.ID)
	if after.Status != before.Status || after.UpdatedAt != before.UpdatedAt || after.ResultJSON != before.ResultJSON {
		t.Fatalf("comfy query mutated task before=%+v after=%+v", before, after)
	}
	var stored workflowsmodel.ComfyBridgeRequest
	if err := store.First(&stored, "id = ?", request.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Status != "succeeded" {
		t.Fatalf("bridge mutated=%+v", stored)
	}
}

func TestQueryBillingTaskRunningHubPendingAndUnauthorized(t *testing.T) {
	store := database.OpenTestDB(t)
	planJSON, err := encodeWorkflowPlan(WorkflowPlan{
		Provider: "runninghub", ModelKey: "wf", ModelName: "wf", ChannelID: "ch-rh", Kind: "workflow", Capability: "image",
	})
	if err != nil {
		t.Fatal(err)
	}
	task := generationdto.Task{
		ID: "wf-rh-query", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusRunning,
		ExecutionKind: generationdto.ExecutionKindWorkflow, Provider: taskstate.WorkflowProviderRunningHub,
		ProviderRequestID: "rh-up-1", WorkflowPlanJSON: planJSON,
	}
	if err := generationrepository.NewStore(store).CreateTask(&task); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":804,"msg":"running"}`))
	}))
	defer server.Close()
	svc := New(store, Deps{
		LoadSystemChannels: func(*gorm.DB) ([]channelsdto.ChannelRuntime, error) {
			return []channelsdto.ChannelRuntime{{ID: "ch-rh", BaseURL: server.URL, APIKey: "k"}}, nil
		},
		SafeProxyHTTPClient: func() *http.Client { return server.Client() },
	})
	before, _ := generationrepository.NewStore(store).GetTask(task.ID)
	got, err := svc.QueryBillingTask(context.Background(), generationsvc.TaskQueryRequest{
		TaskID: task.ID, UserID: "u1", ExecutionKind: generationdto.ExecutionKindWorkflow, ProviderRequestID: "rh-up-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != generationsvc.TaskQueryPending {
		t.Fatalf("runninghub pending=%+v", got)
	}
	after, _ := generationrepository.NewStore(store).GetTask(task.ID)
	if after.UpdatedAt != before.UpdatedAt || after.Status != before.Status {
		t.Fatalf("runninghub query mutated task")
	}

	unauth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"no"}`))
	}))
	defer unauth.Close()
	svc = New(store, Deps{
		LoadSystemChannels: func(*gorm.DB) ([]channelsdto.ChannelRuntime, error) {
			return []channelsdto.ChannelRuntime{{ID: "ch-rh", BaseURL: unauth.URL, APIKey: "k"}}, nil
		},
		SafeProxyHTTPClient: func() *http.Client { return unauth.Client() },
	})
	denied, err := svc.QueryBillingTask(context.Background(), generationsvc.TaskQueryRequest{
		TaskID: task.ID, UserID: "u1", ExecutionKind: generationdto.ExecutionKindWorkflow, ProviderRequestID: "rh-up-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if denied.Kind != generationsvc.TaskQueryUnauthorized {
		t.Fatalf("runninghub unauthorized=%+v", denied)
	}

	missingID := generationdto.Task{
		ID: "wf-rh-noid", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusRunning,
		ExecutionKind: generationdto.ExecutionKindWorkflow, ProviderRequestID: "wf-rh-noid", WorkflowPlanJSON: planJSON,
	}
	if err := generationrepository.NewStore(store).CreateTask(&missingID); err != nil {
		t.Fatal(err)
	}
	noid, err := svc.QueryBillingTask(context.Background(), generationsvc.TaskQueryRequest{TaskID: missingID.ID, UserID: "u1"})
	if err != nil {
		t.Fatal(err)
	}
	if noid.Kind != generationsvc.TaskQueryPending {
		t.Fatalf("forged id=%+v", noid)
	}
}
