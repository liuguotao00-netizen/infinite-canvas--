package bootstrap

import (
	"encoding/json"
	"strings"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentrepository "mfncanvas/internal/modules/agent/repository"
	generationapp "mfncanvas/internal/modules/generation/application"
	generationmodel "mfncanvas/internal/modules/generation/model"
	generationsvc "mfncanvas/internal/modules/generation/service"
)

// TestManualGenerationSupersedesAgentNodeApproval 验证真实 bootstrap 装配下：
// 用户在 Agent 待审批期间手动提交同节点生成，准入事务关闭 Agent 待审批为 superseded_by_node，
// Agent 不重复建单扣费，用户任务正常入账，Codex 恢复载荷携带真实让位事实。
func TestManualGenerationSupersedesAgentNodeApproval(t *testing.T) {
	f := newBillingChainFixture(t)
	ctx := canvasTestContext(f.userID)
	mediaCard, err := f.agent.StagePlatformCall(ctx, f.userID, agentdto.PlatformCall{
		ProjectID: f.canvasID, ConversationID: "conv-billing", Execution: "exec-takeover", CallID: "call-takeover",
		Name: "generate_image", Args: map[string]any{"prompt": "Agent 草稿", "sourceNodeIds": []any{}},
		Selection: agentdto.ModelSelection{ChannelID: f.channelID, ModelKey: f.modelKey},
		Budget:    100,
	})
	if err != nil || mediaCard.Intent.Stage != "media" || mediaCard.Approval.State != "pending" {
		t.Fatalf("agent media pending approval missing: %+v err=%v", mediaCard, err)
	}
	var cmd struct {
		Request struct {
			NodeID string `json:"NodeID"`
		} `json:"request"`
	}
	if err := json.Unmarshal([]byte(mediaCard.Intent.Command), &cmd); err != nil || strings.TrimSpace(cmd.Request.NodeID) == "" {
		t.Fatalf("frozen node id missing: %s err=%v", mediaCard.Intent.Command, err)
	}
	nodeID := cmd.Request.NodeID
	waiting, found, err := agentrepository.New(f.store).GetWaitingCallByApproval(ctx, mediaCard.Approval.ID)
	if err != nil || !found || waiting.Runtime != "external" || waiting.Status != agentdto.WaitingCallStatusWaiting {
		t.Fatalf("agent codex waiting missing: %+v found=%v err=%v", waiting, found, err)
	}

	actor := generationapp.Actor{ID: f.userID, Role: "user"}
	input := map[string]any{
		"mode": "image", "operation": "image", "prompt": "用户手动提交",
		"config":          map[string]any{"channelId": f.channelID, "model": f.modelKey, "count": "1"},
		"referenceImages": []any{}, "referenceVideos": []any{}, "referenceAudios": []any{},
	}
	created, err := f.env.generation.CreateTask(ctx, actor, generationsvc.CreateTaskRequest{
		Type: "canvas_image", Operation: "image", Prompt: "用户手动提交", Input: input,
		Source: "canvas", SourceID: f.canvasID, NodeID: nodeID, ClientTaskID: "manual-client-task-1", IdempotencyKey: "manual-node-takeover-key",
	})
	if err != nil || created == nil || created.Task.ID == "" {
		t.Fatalf("manual generation failed: %+v err=%v", created, err)
	}
	manualTaskID := created.Task.ID

	updated, err := agentrepository.New(f.store).ActionCards(ctx, f.userID, f.canvasID, "conv-billing", mediaCard.Approval.ID)
	if err != nil || len(updated) != 1 || updated[0].Approval.State != "superseded_by_node" || updated[0].Attempt.State != "closed" {
		t.Fatalf("agent approval not superseded: %+v err=%v", updated, err)
	}
	claimed, err := f.agent.ResumeWorkWaiting(ctx, f.userID, agentdto.WorkResumeRequest{
		Project: f.canvasID, Conversation: "conv-billing", WaitingCallID: waiting.ID, Action: "claim",
	})
	if err != nil || claimed.Waiting == nil || claimed.Waiting.Resume == nil || claimed.Waiting.Resume.Approval == nil {
		t.Fatalf("codex claim after takeover failed: %+v err=%v", claimed, err)
	}
	approval := claimed.Waiting.Resume.Approval
	if approval.Decision != agentdto.ToolDeferredSupersededByNode || approval.Executed || approval.UserTaskID != manualTaskID || approval.NodeID != nodeID {
		t.Fatalf("codex resume payload missing takeover facts: %+v", approval)
	}
	// 只产生用户手动任务和对应账单，Agent 未重复建单或扣费。
	var tasks []generationmodel.Task
	if err := f.store.Where("user_id = ?", f.userID).Find(&tasks).Error; err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 1 || tasks[0].ID != manualTaskID {
		t.Fatalf("unexpected tasks after takeover: %+v", tasks)
	}
}
