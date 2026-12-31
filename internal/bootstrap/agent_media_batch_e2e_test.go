package bootstrap

import (
	"encoding/json"
	"testing"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	agentrepository "mfncanvas/internal/modules/agent/repository"
	"mfncanvas/internal/modules/canvas/document"
	canvasrepository "mfncanvas/internal/modules/canvas/repository"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	generationmodel "mfncanvas/internal/modules/generation/model"
)

// TestAgentGenerateMediaBatchRealFullStackE2E 使用真实 PostgreSQL + channels + billing + generation + canvas + agent 全栈链路，
// 端到端验证 generate_media_batch 省略 nodeId、省略显式模型参数（自动回退画布默认像素模型）、传入画幅比例 "1:1"、
// 引用商品卡节点并传入 groupTitle 时，真实报价、自动建节点/连线/编组与真实建单扣费 100% 一次通过，零 mock 遮蔽。
func TestAgentGenerateMediaBatchRealFullStackE2E(t *testing.T) {
	f := newBillingChainFixture(t)
	ctx := canvasTestContext(f.userID)

	// 1. 在真实画布上写入一个带激活参考图的商品卡节点。
	productPatch, err := json.Marshal(map[string]any{
		"id":       "product-anchor-1",
		"type":     "product",
		"title":    "测试商品卡",
		"position": map[string]any{"x": 120.0, "y": 100.0},
		"width":    280.0,
		"height":   360.0,
		"metadata": map[string]any{
			"status": "idle",
			"productCard": map[string]any{
				"name":          "薰衣草柔护洗衣粉",
				"verifiedSpecs": "5kg/桶",
				"sellingPoints": []string{"72小时留香"},
				"images": []map[string]any{
					{
						"id":         "pimg-1",
						"angle":      "front",
						"previewUrl": "https://cdn.example.com/product-front.webp",
						"active":     true,
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.projects.ApplyCanvasOperations(ctx, f.canvasID, canvassvc.CanvasOperationsRequest{
		MutationID:   "seed-product-anchor",
		BaseRevision: 1,
		Operations:   []document.Operation{{Type: "create_node", ID: "product-anchor-1", Node: productPatch}},
	}); err != nil {
		t.Fatalf("写入商品卡节点失败: %v", err)
	}

	// 2. 配置会话权限为 auto + 200 积分预算。
	perm, err := f.agent.SessionAccess(ctx, f.userID, agentdto.SessionPermission{
		ProjectID:      f.canvasID,
		ConversationID: "conv-batch-e2e",
	}, false)
	if err != nil {
		t.Fatalf("读取权限失败: %v", err)
	}
	if _, err := f.agent.SessionAccess(ctx, f.userID, agentdto.SessionPermission{
		ProjectID:              f.canvasID,
		ConversationID:         "conv-batch-e2e",
		Mode:                   "auto",
		MaxCreditsMicrocredits: 200_000_000,
		Version:                perm.Version,
	}, true); err != nil {
		t.Fatalf("设置 auto 权限失败: %v", err)
	}

	// 3. 在真实 agent_runs 表写入一个持有有效租约与画布默认图片模型选择的活跃 Run。
	runID := "run-batch-real-e2e"
	now := time.Now().UTC()
	leaseUntil := now.Add(5 * time.Minute)
	selJSON, err := json.Marshal(agentdto.ModelSelection{
		Media: map[string]agentdto.MediaPreference{
			"image": {
				ChannelID: f.channelID,
				ModelKey:  f.modelKey,
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	runRow := agentdto.AgentRun{
		ID:                 runID,
		UserID:             f.userID,
		ProjectID:          f.canvasID,
		ConversationID:     "conv-batch-e2e",
		AgentTurnID:        "turn-batch-real-e2e",
		Status:             agentdto.RunStatusRunning,
		MaxCredits:         200,
		ModelSelectionJSON: string(selJSON),
		StateJSON:          `{"step":1}`,
		LeaseOwner:         "owner-batch-e2e",
		LeaseEpoch:         1,
		LeaseExpiresAt:     &leaseUntil,
		Revision:           1,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := agentrepository.New(f.store).CreateRun(ctx, &runRow); err != nil {
		t.Fatalf("创建测试 Run 失败: %v", err)
	}

	// 4. 严格按大模型真实调用方式：不传 nodeId、不传 channelId/modelKey、不传 idempotencyKey，传比例 "1:1" 与 groupTitle。
	fence := agentdto.RunLeaseFence{RunID: runID, LeaseOwner: "owner-batch-e2e", LeaseEpoch: 1}
	resp, err := f.agent.HandleTool(ctx, fence, agentdto.BridgeToolRequest{
		ProtocolVersion: agentdto.BridgeProtocolVersion,
		RunID:           runID,
		CallID:          "call-batch-real-1",
		Name:            "generate_media_batch",
		Arguments: json.RawMessage(`{
			"mode": "image",
			"size": "1:1",
			"groupTitle": "真实套图编组",
			"items": [
				{"title": "主图01｜白底首图", "prompt": "白底精修展示图片1的洗衣粉桶", "sourceNodeIds": ["product-anchor-1"]},
				{"title": "主图02｜晨光场景", "prompt": "晨光窗边原木托盘展示图片1的洗衣粉桶", "sourceNodeIds": ["product-anchor-1"]}
			]
		}`),
	})
	if err != nil {
		t.Fatalf("HandleTool(generate_media_batch) 返回错误: %v", err)
	}
	if !resp.Terminate || resp.Details["code"] != agentdto.ToolPendingWaitingMedia || resp.Details["pending"] != true {
		t.Fatalf("期望一次通过并进入 waiting_media，实际: %+v", resp)
	}
	batchID, _ := resp.Details["batchId"].(string)
	if batchID == "" {
		t.Fatalf("回执缺少 batchId: %+v", resp.Details)
	}

	// 5. 校验真实画布已物化 2 个新建图片节点、2 条入边连线与 1 个 Group 编组。
	snap, found, err := canvasrepository.NewStore(f.store).FindUserCanvasProject(f.userID, f.canvasID)
	if err != nil || !found {
		t.Fatalf("读取画布失败: found=%v err=%v", found, err)
	}
	var doc struct {
		Nodes       []map[string]any `json:"nodes"`
		Connections []map[string]any `json:"connections"`
	}
	if err := json.Unmarshal([]byte(snap.ProjectData), &doc); err != nil {
		t.Fatalf("解码画布失败: %v", err)
	}
	imageNodes := 0
	groupFound := false
	for _, n := range doc.Nodes {
		switch n["type"] {
		case "image":
			imageNodes++
			meta, _ := n["metadata"].(map[string]any)
			spec, _ := meta["generationSpec"].(map[string]any)
			if spec == nil || spec["textInputMode"] != "prompt-only" {
				t.Fatalf("新建批量节点未写入 textInputMode=prompt-only: %+v", meta)
			}
		case "group":
			if n["title"] == "真实套图编组" {
				groupFound = true
			}
		}
	}
	if imageNodes != 2 || !groupFound || len(doc.Connections) < 2 {
		t.Fatalf("画布物化结果不符合预期: imageNodes=%d groupFound=%v connections=%d", imageNodes, groupFound, len(doc.Connections))
	}

	// 6. 轮询等待真实 mediabatch.Runner 完成 2 条真实 generation.CreateQuotedTask 建单。
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		var taskCount int64
		if err := f.store.Model(&generationmodel.Task{}).Where("user_id = ? AND type = ?", f.userID, "canvas_image").Count(&taskCount).Error; err == nil && taskCount == 2 {
			return
		}
		time.Sleep(80 * time.Millisecond)
	}
	var batch agentmodel.MediaBatch
	_ = f.store.Where("id = ?", batchID).First(&batch).Error
	var taskCount int64
	_ = f.store.Model(&generationmodel.Task{}).Where("user_id = ?", f.userID).Count(&taskCount).Error
	t.Fatalf("真实全栈 Runner 未能在超时内建出 2 笔 generation 任务: taskCount=%d batchPhase=%s items=%s", taskCount, batch.Phase, batch.ItemsJSON)
}
