package application

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	workflowssvc "mfncanvas/internal/modules/workflows/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/testutil/testdb"
)

// TestWave2B2_RunningHubTaskPersistsChannelKeyAndPinsOnPollAndQuery 验证 P1-4：
//   - RunningHub 建单持久化 tasks.channel_key_id = channel.SelectedKeyID；
//   - refreshRunningHubWorkflowTask 与 QueryBillingTask 均经 AcquireChannelRuntime 传入 PinnedKeyID 锁定原 Key。
func TestWave2B2_RunningHubTaskPersistsChannelKeyAndPinsOnPollAndQuery(t *testing.T) {
	db := testdb.OpenTestDB(t)
	ctx := context.Background()

	var pollAuthKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		pollAuthKey, _ = body["apiKey"].(string)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 804, "msg": "running"})
	}))
	defer srv.Close()

	var acquiredPinnedKeys []string
	svc := New(db, Deps{
		SafeProxyHTTPClient: srv.Client,
		AcquireChannelRuntime: func(_ context.Context, _ *gorm.DB, channelID string, opts channelssvc.KeySelectOptions) (channelsdto.ChannelRuntime, bool, error) {
			acquiredPinnedKeys = append(acquiredPinnedKeys, opts.PinnedKeyID)
			return channelsdto.ChannelRuntime{
				ID:                channelID,
				BaseURL:           srv.URL,
				APIKey:            "sk-rh-pinned-secret",
				SelectedKeyID:     opts.PinnedKeyID,
				SelectedKeyMasked: "sk-rh-...cret",
				Enabled:           true,
			}, true, nil
		},
	})

	actor := Actor{ID: "u-rh-1", Username: "rh-user", Role: "user"}
	ch := channelsdto.ChannelRuntime{
		ID:                "ch-rh",
		Name:              "RH 多Key",
		BaseURL:           srv.URL,
		APIKey:            "sk-rh-pinned-secret",
		SelectedKeyID:     "key-rh-42",
		SelectedKeyMasked: "sk-rh-...cret",
	}
	entry := WorkflowEntry{
		Provider: "runninghub", Kind: "workflow", WorkflowID: "wf-1",
		Title: "测试工作流", Capability: "image", Enabled: true,
	}
	prepared, err := svc.PrepareChannelModelWorkflow(db, ctx, actor, ch, ChannelModel{ModelKey: "rh-m", Protocol: "runninghub-workflow-image"}, entry, workflowssvc.WorkflowRunInput{Prompt: "hi"}, "", 0)
	if err != nil {
		t.Fatalf("PrepareChannelModelWorkflow: %v", err)
	}

	// 1. 验证 tasks.channel_key_id 已持久化为 key-rh-42。
	stored, found, err := generationsvc.GetTaskForUser(db, actor.ID, prepared.TaskID)
	if err != nil || !found || stored == nil {
		t.Fatalf("GetTaskForUser err=%v found=%v", err, found)
	}
	if stored.ChannelKeyID != "key-rh-42" {
		t.Fatalf("tasks.channel_key_id = %q, want key-rh-42", stored.ChannelKeyID)
	}

	// 绑定上游任务号，模拟 RunningHub 已受理。
	if err := svc.markRunningHubTask(db, actor.ID, prepared.TaskID, "rh-upstream-100"); err != nil {
		t.Fatalf("markRunningHubTask: %v", err)
	}

	// 2. 前台轮询 refreshRunningHubWorkflowTask 必须传 PinnedKeyID=key-rh-42。
	if _, err := svc.GetWorkflowTask(db, ctx, actor, prepared.TaskID); err != nil {
		t.Fatalf("GetWorkflowTask: %v", err)
	}
	if len(acquiredPinnedKeys) != 1 || acquiredPinnedKeys[0] != "key-rh-42" || pollAuthKey != "sk-rh-pinned-secret" {
		t.Fatalf("refresh poll pinned keys=%v auth=%q", acquiredPinnedKeys, pollAuthKey)
	}

	// 3. 后台核查 QueryBillingTask 必须传 PinnedKeyID=key-rh-42。
	qRes, err := svc.QueryBillingTask(ctx, generationsvc.TaskQueryRequest{
		TaskID: prepared.TaskID, UserID: actor.ID, ExecutionKind: "workflow",
	})
	if err != nil || qRes.Kind != generationsvc.TaskQueryPending {
		t.Fatalf("QueryBillingTask = %+v err=%v", qRes, err)
	}
	if len(acquiredPinnedKeys) != 2 || acquiredPinnedKeys[1] != "key-rh-42" {
		t.Fatalf("query billing pinned keys=%v, want [key-rh-42 key-rh-42]", acquiredPinnedKeys)
	}
}

// TestWave2B2_WorkflowAgentDraftModerationBlocksBeforeUpstream 验证 P1-3：
// DraftCreativeWorkflow 在 ModerateInput 拒绝时立即阻断，绝不选渠道、不建单、不调用上游。
func TestWave2B2_WorkflowAgentDraftModerationBlocksBeforeUpstream(t *testing.T) {
	db := testdb.OpenTestDB(t)
	selectCalled := false
	svc := New(db, Deps{
		UserFromContext: func(context.Context) (Actor, bool) {
			return Actor{ID: "u-draft-mod", Username: "moduser", Role: "user"}, true
		},
		UserCanUseRemoteChannel: func(Actor) bool { return true },
		SelectModelChannel: func(*gorm.DB, string) (channelsdto.ChannelRuntime, error) {
			selectCalled = true
			return channelsdto.ChannelRuntime{}, nil
		},
		ModerateInput: func(_ context.Context, texts []string, imageURLs []string) error {
			if len(texts) != 1 || texts[0] != "违规内容提示词" || len(imageURLs) != 1 {
				t.Fatalf("unexpected moderation payload texts=%v images=%v", texts, imageURLs)
			}
			return kernel.BadRequest("输入内容未通过合规审核")
		},
	})

	_, err := svc.DraftCreativeWorkflow(context.Background(), workflowssvc.WorkflowAgentDraftRequest{
		Prompt:         "违规内容提示词",
		Model:          "gpt-4o",
		IdempotencyKey: "draft-mod-key-1",
		References:     []string{"data:image/png;base64,AAAA"},
	})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonInvalidArgument {
		t.Fatalf("expected moderation rejection error, got %v", err)
	}
	if selectCalled {
		t.Fatal("SelectModelChannel must NOT be called after moderation rejection")
	}
}
