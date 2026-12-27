package application

import (
	"context"
	"encoding/json"
	"mfncanvas/internal/testutil/testdb"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	workflowssvc "mfncanvas/internal/modules/workflows/service"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/outbound"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// HIGH-21：验证工作流提交失败时：
// 1. 不清空原 task_id（即使 result.ID 为空）；
// 2. 非 JSON 上游错误响应（如 502 HTML）作为普通字符串完整落入 responseBody 不被 json.Marshal 失败丢弃；
// 3. 完整填充 APICallProtocol（插件 ID/名称/提供方）与 UpstreamURL。
func TestSubmitWorkflowFailurePreservesTaskIDNonJSONResponseAndProtocol(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("<html><body>502 Bad Gateway</body></html>"))
	}))
	defer server.Close()

	store := testdb.OpenTestDB(t)
	var logged []LogEntry
	svc := New(store, Deps{
		SafeProxyHTTPClient: func() *http.Client { return server.Client() },
		LogAPICall: func(_ *gorm.DB, _ context.Context, entry LogEntry) error {
			logged = append(logged, entry)
			return nil
		},
	})
	channel := channelsdto.ChannelRuntime{ID: "ch-rh-log", Name: "RH", BaseURL: server.URL, APIKey: "secret-key", APIFormat: "runninghub", Enabled: true}
	row := ChannelModel{ModelKey: "wf-model", Protocol: "runninghub-workflow-image", ProtocolRelease: "1.0.0"}
	entry := WorkflowEntry{
		Provider: "runninghub", Kind: "workflow", WorkflowID: "wf-1", Title: "WF", Capability: "image", Enabled: true,
		WorkflowJSON: map[string]any{"1": map[string]any{"class_type": "Test", "inputs": map[string]any{}}},
	}
	input := workflowssvc.WorkflowRunInput{
		ExpectedCapability: "image", Prompt: "cat", IdempotencyKey: "rh-log-nonjson-1", RequestHash: "hash-rh-log-nonjson-1",
	}
	actor := Actor{ID: "u-log-1", Username: "alice"}

	prepared, err := svc.PrepareChannelModelWorkflow(store, context.Background(), actor, channel, row, entry, input, "order-log-1", 0)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if _, err := svc.SubmitPreparedChannelModelWorkflow(store, context.Background(), actor, channel, row, entry, input, prepared.TaskID, "order-log-1", 0); err == nil {
		t.Fatal("expected submit error on 502 HTML")
	}
	if len(logged) == 0 {
		t.Fatal("expected LogAPICall to be invoked")
	}
	submitLog := logged[len(logged)-1]
	if submitLog.TaskID != prepared.TaskID {
		t.Fatalf("submitLog.TaskID = %q, want %q (must not be cleared on error)", submitLog.TaskID, prepared.TaskID)
	}
	if !strings.Contains(submitLog.UpstreamURL, "/task/openapi/create") {
		t.Fatalf("submitLog.UpstreamURL = %q, want .../task/openapi/create", submitLog.UpstreamURL)
	}
	if submitLog.ProtocolPluginID != "runninghub-workflow-provider" ||
		submitLog.ProtocolPluginName != "RunningHub 工作流" ||
		submitLog.ProtocolPluginVersion != "1.0.0" ||
		submitLog.ProtocolProviderID != "runninghub-workflow-image" {
		t.Fatalf("submitLog protocol fields incomplete: %+v", submitLog)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(submitLog.ResponseBody), &payload); err != nil {
		t.Fatalf("submitLog.ResponseBody must be valid JSON, got %q err=%v", submitLog.ResponseBody, err)
	}
	rawBody, _ := payload["responseBody"].(string)
	if !strings.Contains(rawBody, "502 Bad Gateway") {
		t.Fatalf("non-JSON response body lost: payload=%+v", payload)
	}
}

// HIGH-21：验证工作流 Agent 草稿请求日志携带 UpstreamURL 与 APICallProtocol。
func TestAgentDraftLogsUpstreamURLAndProtocol(t *testing.T) {
	prev := config.Cfg.AllowedPrivateUpstreamHosts
	config.Cfg.AllowedPrivateUpstreamHosts = "127.0.0.1,localhost"
	t.Cleanup(func() { config.Cfg.AllowedPrivateUpstreamHosts = prev })

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"chatcmpl-1","choices":[{"message":{"content":"{\"title\":\"Demo\",\"variables\":[]}"}}]}`))
	}))
	defer server.Close()

	store := testdb.OpenTestDB(t)
	pool := outbound.NewPool()
	defer pool.Close()

	var captured LogEntry
	var metaCaptured ProviderLogMeta
	svc := New(store, Deps{
		Pool: pool,
		BuildModelChannelURL: func(channel channelsdto.ChannelRuntime, path string) string {
			return strings.TrimRight(channel.BaseURL, "/") + path
		},
		WithProviderAnalytics: func(ctx context.Context, meta ProviderLogMeta) context.Context {
			metaCaptured = meta
			return ctx
		},
		LogUpstreamCall: func(_ context.Context, entry LogEntry) {
			captured = entry
		},
	})
	taskID := "draft-proto-1"
	task := &generationdto.Task{
		ID: taskID, UserID: "u1", IdempotencyKey: taskID, RequestHash: taskID,
		ExecutionKind: generationdto.ExecutionKindAgentDraft, ProviderSubmitKey: "sub-" + taskID,
		ProviderDispatchState: generationdto.ProviderDispatchPending,
		Type:                  "canvas_text", Status: taskstate.TaskStatusQueued, Prompt: "生成工作流",
		Model: "gpt-4o", LeaseOwner: agentDraftLeaseOwner(taskID),
		ProtocolBindingJSON: `{"pluginId":"openai-chat-completions","version":"1.2.0","providerId":"openai-chat-completions"}`,
	}
	if err := generationrepository.NewStore(store).CreateTask(task); err != nil {
		t.Fatal(err)
	}
	channel := channelsdto.ChannelRuntime{ID: "ch-text", Name: "text", BaseURL: server.URL, APIKey: "k", APIFormat: "openai", Timeout: 30}
	if _, err := svc.executeAgentDraft(context.Background(), Actor{ID: "u1", Username: "u1"}, channel, "gpt-4o", "生成工作流", nil, task, nil, false); err != nil {
		t.Fatalf("executeAgentDraft: %v", err)
	}
	if captured.UpstreamURL != server.URL+"/chat/completions" {
		t.Fatalf("captured.UpstreamURL = %q, want %q", captured.UpstreamURL, server.URL+"/chat/completions")
	}
	if captured.ProtocolPluginID != "openai-chat-completions" || captured.ProtocolPluginVersion != "1.2.0" || captured.ProtocolProviderID != "openai-chat-completions" {
		t.Fatalf("captured protocol = %+v", captured)
	}
	if metaCaptured.ProtocolPluginID != "openai-chat-completions" || metaCaptured.ProtocolProviderID != "openai-chat-completions" {
		t.Fatalf("metaCaptured protocol = %+v", metaCaptured)
	}
}
