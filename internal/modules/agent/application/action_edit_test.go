package application

import (
	"context"
	"encoding/json"
	"mfncanvas/internal/modules/agent/application/payment"
	"sync"
	"testing"

	"mfncanvas/internal/modules/agent/application/tools"
	agentdto "mfncanvas/internal/modules/agent/dto"
)

func TestMediaArgsFromFrozenStrictlyFollowsToolSchemaAndDropsEmptyPlaceholders(t *testing.T) {
	project := agentdto.CanvasProjectSnapshot{
		ID: "p1",
		Connections: []map[string]any{
			{"id": "c-img", "fromNodeId": "src-img-1", "toNodeId": "node-target"},
		},
	}
	// 构造与真实 PreflightMediaCandidates 完全一致的冻结 options（包含 size/quality/vquality 空串与 count: 1）。
	realisticFrozenOptions := map[string]any{
		"model":        "demo-model",
		"channelId":    "ch-1",
		"selection":    map[string]any{"kind": "channel", "channelId": "ch-1", "modelKey": "demo-model"},
		"size":         "",
		"quality":      "",
		"vquality":     "",
		"count":        float64(1),
		"seconds":      float64(6),
		"videoSeconds": float64(6),
		"voice":        "alloy",
		"instructions": "轻柔讲述",
	}

	cases := []struct {
		toolName   string
		frozenArgs map[string]any
		forbidden  []string
		wantKeys   []string
	}{
		{
			toolName:   "generate_image",
			frozenArgs: map[string]any{"prompt": "画一只猫", "sourceNodeIds": []any{}, "quality": "", "vquality": ""},
			forbidden:  []string{"size", "quality", "vquality", "seconds", "generateAudio", "voice", "instructions", "videoOperation"},
			wantKeys:   []string{"nodeId", "prompt", "sourceNodeIds", "count"},
		},
		{
			toolName:   "edit_image",
			frozenArgs: map[string]any{"prompt": "改为夜景", "sourceNodeIds": []any{"src-img-1"}, "imageResolution": "2K"},
			forbidden:  []string{"size", "quality", "vquality", "imageResolution", "seconds", "voice"},
			wantKeys:   []string{"nodeId", "prompt", "sourceNodeIds", "count"},
		},
		{
			toolName:   "generate_video",
			frozenArgs: map[string]any{"prompt": "云海延时", "sourceNodeIds": []any{}, "count": 1, "vquality": ""},
			forbidden:  []string{"size", "count", "quality", "vquality", "voice", "instructions", "videoOperation"},
			wantKeys:   []string{"nodeId", "prompt", "sourceNodeIds", "seconds"},
		},
		{
			toolName:   "generate_audio",
			frozenArgs: map[string]any{"prompt": "欢迎光临", "sourceNodeIds": []any{}, "size": "", "count": 1},
			forbidden:  []string{"size", "count", "quality", "vquality", "seconds", "generateAudio", "videoOperation"},
			wantKeys:   []string{"nodeId", "prompt", "sourceNodeIds", "voice", "instructions"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.toolName, func(t *testing.T) {
			cmd := payment.Command{
				Args: tc.frozenArgs,
				Request: agentdto.MediaTaskRequest{
					NodeID:    "node-target",
					Prompt:    stringValue(tc.frozenArgs["prompt"]),
					Selection: agentdto.ModelSelection{ChannelID: "ch-1", ModelKey: "demo-model"},
					Options:   realisticFrozenOptions,
				},
			}
			args := payment.MediaArgsFromFrozen(tc.toolName, cmd, project)
			for _, key := range tc.forbidden {
				if _, exists := args[key]; exists {
					t.Fatalf("%s 不应包含字段 %q，实际 args=%+v", tc.toolName, key, args)
				}
			}
			for _, key := range tc.wantKeys {
				if _, exists := args[key]; !exists {
					t.Fatalf("%s 缺少期望字段 %q，实际 args=%+v", tc.toolName, key, args)
				}
			}
			if err := tools.ValidateArguments(tc.toolName, args); err != nil {
				t.Fatalf("%s 恢复后的 args 未通过 ValidateArguments: %v (args=%+v)", tc.toolName, err, args)
			}
		})
	}
}

func TestReviseActionAllFourMediaToolsWithRealisticPreflight(t *testing.T) {
	ctx := context.Background()

	type reviseCase struct {
		name            string
		toolName        string
		nodeType        string
		nodeID          string
		stageArgs       map[string]any
		reviseArgs      map[string]any
		reviseSelection *agentdto.ModelSelection
		checkPreflight  func(t *testing.T, input map[string]any)
		checkRevised    func(t *testing.T, cmd payment.Command)
	}

	cases := []reviseCase{
		{
			name:     "generate_image",
			toolName: "generate_image",
			nodeType: "image",
			nodeID:   "node-gen-img",
			stageArgs: map[string]any{
				"nodeId": "node-gen-img", "prompt": "原始生图提示词", "sourceNodeIds": []any{},
			},
			// 混入前端常见非 Schema 字段（quality/imageResolution/vquality/model）验证不会触发 400 unknown_property。
			reviseArgs: map[string]any{
				"prompt": "修订生图提示词", "size": "16:9", "count": 2,
				"quality": "high", "imageResolution": "2K", "vquality": "", "model": "legacy-model",
			},
			reviseSelection: &agentdto.ModelSelection{ChannelID: "ch-2", ModelKey: "img-v2"},
			checkPreflight: func(t *testing.T, input map[string]any) {
				if input["size"] != "16:9" || input["quality"] != "high" || input["channelId"] != "ch-2" || input["modelKey"] != "img-v2" {
					t.Fatalf("generate_image 重报价预检入参异常: %+v", input)
				}
			},
			checkRevised: func(t *testing.T, cmd payment.Command) {
				if cmd.Request.Prompt != "修订生图提示词" || cmd.Request.Options["size"] != "16:9" || cmd.Request.Options["quality"] != "high" {
					t.Fatalf("generate_image 冻结请求未更新: %+v", cmd.Request)
				}
				if err := tools.ValidateArguments("generate_image", cmd.Args); err != nil {
					t.Fatalf("generate_image 新冻结 args 违反 Schema: %v", err)
				}
			},
		},
		{
			name:     "edit_image",
			toolName: "edit_image",
			nodeType: "image",
			nodeID:   "node-edit-img",
			stageArgs: map[string]any{
				"nodeId": "node-edit-img", "prompt": "把背景换成雪山", "sourceNodeIds": []any{"src-img-1"},
			},
			reviseArgs: map[string]any{
				"prompt": "把背景换成日落海岸", "size": "4:3", "count": 3,
				"quality": "ultra", "vquality": "1080p",
			},
			reviseSelection: &agentdto.ModelSelection{LogicalModelID: "lm-edit-pro"},
			checkPreflight: func(t *testing.T, input map[string]any) {
				if input["action"] != "edit" || input["logicalModelId"] != "lm-edit-pro" || input["quality"] != "ultra" {
					t.Fatalf("edit_image 重报价预检入参异常: %+v", input)
				}
			},
			checkRevised: func(t *testing.T, cmd payment.Command) {
				if cmd.Request.Prompt != "把背景换成日落海岸" || cmd.Request.Selection.LogicalModelID != "lm-edit-pro" || cmd.Request.Options["quality"] != "ultra" {
					t.Fatalf("edit_image 冻结请求未更新: %+v", cmd.Request)
				}
				if err := tools.ValidateArguments("edit_image", cmd.Args); err != nil {
					t.Fatalf("edit_image 新冻结 args 违反 Schema: %v", err)
				}
			},
		},
		{
			name:     "generate_video",
			toolName: "generate_video",
			nodeType: "video",
			nodeID:   "node-gen-video",
			stageArgs: map[string]any{
				"nodeId": "node-gen-video", "prompt": "航拍森林清晨", "sourceNodeIds": []any{}, "seconds": 5,
			},
			// 真实前端会附带 vquality，且可能携带不在 video Schema 里的 count/quality/imageResolution/model。
			reviseArgs: map[string]any{
				"prompt": "航拍海岸日出", "size": "16:9", "seconds": 10, "generateAudio": true,
				"vquality": "1080p", "count": 1, "quality": "high", "imageResolution": "4K", "model": "video-x",
			},
			reviseSelection: &agentdto.ModelSelection{LogicalModelID: "lm-video-pro"},
			checkPreflight: func(t *testing.T, input map[string]any) {
				if input["vquality"] != "1080p" || input["size"] != "16:9" || input["generateAudio"] != true || input["logicalModelId"] != "lm-video-pro" {
					t.Fatalf("generate_video 重报价预检入参异常: %+v", input)
				}
				if _, hasCount := input["count"]; hasCount {
					t.Fatalf("generate_video 预检不应携带无关 count: %+v", input)
				}
			},
			checkRevised: func(t *testing.T, cmd payment.Command) {
				if cmd.Request.Prompt != "航拍海岸日出" || cmd.Request.VideoSeconds != 10 || cmd.Request.Options["vquality"] != "1080p" || cmd.Request.Options["generateAudio"] != true {
					t.Fatalf("generate_video 冻结请求未更新: %+v", cmd.Request)
				}
				if err := tools.ValidateArguments("generate_video", cmd.Args); err != nil {
					t.Fatalf("generate_video 新冻结 args 违反 Schema: %v", err)
				}
			},
		},
		{
			name:     "generate_audio",
			toolName: "generate_audio",
			nodeType: "audio",
			nodeID:   "node-gen-audio",
			stageArgs: map[string]any{
				"nodeId": "node-gen-audio", "prompt": "原始旁白", "sourceNodeIds": []any{}, "voice": "alloy",
			},
			// 音频工具 Schema 不允许 size/count/quality/vquality/audioFormat/audioSpeed，其中 audioFormat/audioSpeed 经偏好透传。
			reviseArgs: map[string]any{
				"prompt": "修订旁白台词", "voice": "nova", "instructions": "沉稳舒缓",
				"audioFormat": "mp3", "audioSpeed": "1.15", "size": "16:9", "count": 2, "quality": "", "vquality": "",
			},
			reviseSelection: &agentdto.ModelSelection{ChannelID: "ch-tts", ModelKey: "tts-hd"},
			checkPreflight: func(t *testing.T, input map[string]any) {
				if input["voice"] != "nova" || input["instructions"] != "沉稳舒缓" || input["audioFormat"] != "mp3" || input["audioSpeed"] != "1.15" {
					t.Fatalf("generate_audio 重报价预检入参异常: %+v", input)
				}
				if _, hasSize := input["size"]; hasSize {
					t.Fatalf("generate_audio 预检不应携带无关 size: %+v", input)
				}
				if _, hasCount := input["count"]; hasCount {
					t.Fatalf("generate_audio 预检不应携带无关 count: %+v", input)
				}
			},
			checkRevised: func(t *testing.T, cmd payment.Command) {
				if cmd.Request.Prompt != "修订旁白台词" || cmd.Request.Options["voice"] != "nova" || cmd.Request.Options["audioFormat"] != "mp3" || cmd.Request.Options["audioSpeed"] != "1.15" {
					t.Fatalf("generate_audio 冻结请求未更新: %+v", cmd.Request)
				}
				if err := tools.ValidateArguments("generate_audio", cmd.Args); err != nil {
					t.Fatalf("generate_audio 新冻结 args 违反 Schema: %v", err)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ports, _, catalog, canvas, media, _ := newTestPorts()
			var mu sync.Mutex
			var preflightInputs []map[string]any
			catalog.preflight = func(input map[string]any) (map[string]any, error) {
				mu.Lock()
				preflightInputs = append(preflightInputs, cloneObjectMap(input))
				mu.Unlock()
				return realisticPreflightMediaResult(input), nil
			}
			_, svc := newTestService(t, ports)

			canvas.mu.Lock()
			canvas.project.Nodes = append(canvas.project.Nodes,
				map[string]any{
					"id": "src-img-1", "type": "image", "title": "源图",
					"position": map[string]any{"x": 0, "y": 0}, "width": 320.0, "height": 240.0,
					"metadata": map[string]any{"content": "/api/resources/r-src/file", "storageKey": "sk-src", "status": "success"},
				},
				map[string]any{
					"id": tc.nodeID, "type": tc.nodeType, "title": "目标节点",
					"position": map[string]any{"x": 420, "y": 0}, "width": 420.0, "height": 236.0,
					"metadata": map[string]any{"content": "", "status": "idle"},
				},
			)
			canvas.mu.Unlock()

			card, err := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
				ProjectID: "p1", ConversationID: "c1", Execution: "exec-" + tc.name, CallID: "call-" + tc.name,
				Name: tc.toolName, Args: tc.stageArgs,
			})
			if err != nil || card.Intent.Stage != "media" || card.Approval.State != "pending" {
				t.Fatalf("首次提案失败(%s): card=%+v err=%v", tc.name, card, err)
			}

			// 确认首次冻结已剥离预检返回的空串占位（size/quality/vquality）并保留真实有效参数（如 count: 1）。
			var initialCmd payment.Command
			if err := json.Unmarshal([]byte(card.Intent.Command), &initialCmd); err != nil {
				t.Fatalf("解码首次冻结命令失败: %v", err)
			}
			if stringValue(initialCmd.Request.Options["quality"]) != "" || stringValue(initialCmd.Request.Options["vquality"]) != "" {
				t.Fatalf("首次冻结 options 不应污染空串或非法 quality/vquality: %+v", initialCmd.Request.Options)
			}
			if cnt, ok := testFloatNumber(initialCmd.Request.Options["count"]); !ok || cnt != 1 {
				t.Fatalf("首次冻结 options 应保留真实预检 count=1: %+v", initialCmd.Request.Options)
			}

			// 第一次重报价：仅修改提示词（零额外字段），确保纯冻结恢复链路 100% 通过。
			onlyPrompt, err := svc.ReviseAction(ctx, "u1", agentdto.ActionEditRequest{
				ApprovalID: card.Approval.ID, ProjectID: "p1", ConversationID: "c1",
				Version: card.Intent.Version, Digest: card.Intent.Digest,
				Args: map[string]any{"prompt": "仅微调提示词"},
			})
			if err != nil || onlyPrompt.Intent.Version != card.Intent.Version+1 || onlyPrompt.Approval.State != "pending" {
				t.Fatalf("仅改提示词重报价失败(%s): card=%+v err=%v", tc.name, onlyPrompt, err)
			}

			// 第二次重报价：附带全量修订参数与新模型选择。
			next, err := svc.ReviseAction(ctx, "u1", agentdto.ActionEditRequest{
				ApprovalID: onlyPrompt.Approval.ID, ProjectID: "p1", ConversationID: "c1",
				Version: onlyPrompt.Intent.Version, Digest: onlyPrompt.Intent.Digest,
				Args: tc.reviseArgs, Selection: tc.reviseSelection,
			})
			if err != nil || next.Intent.Version != onlyPrompt.Intent.Version+1 || next.Approval.State != "pending" {
				t.Fatalf("完整调参重报价失败(%s): card=%+v err=%v", tc.name, next, err)
			}
			if media.requestCount() != 0 {
				t.Fatalf("重报价期间不得执行扣费下单，实际 requests=%d", media.requestCount())
			}

			mu.Lock()
			lastPreflight := preflightInputs[len(preflightInputs)-1]
			mu.Unlock()
			tc.checkPreflight(t, lastPreflight)

			var revisedCmd payment.Command
			if err := json.Unmarshal([]byte(next.Intent.Command), &revisedCmd); err != nil {
				t.Fatalf("解码修订后冻结命令失败: %v", err)
			}
			tc.checkRevised(t, revisedCmd)
		})
	}
}

func TestReviseActionMergesCurrentModeSelectionMediaAndPrioritizesArgs(t *testing.T) {
	ctx := context.Background()
	ports, _, catalog, canvas, media, _ := newTestPorts()
	var mu sync.Mutex
	var preflightInputs []map[string]any
	catalog.preflight = func(input map[string]any) (map[string]any, error) {
		mu.Lock()
		preflightInputs = append(preflightInputs, cloneObjectMap(input))
		mu.Unlock()
		return realisticPreflightMediaResult(input), nil
	}
	_, svc := newTestService(t, ports)

	canvas.mu.Lock()
	canvas.project.Nodes = append(canvas.project.Nodes, map[string]any{
		"id": "node-vid-merge", "type": "video", "title": "视频节点",
		"position": map[string]any{"x": 420, "y": 0}, "width": 420.0, "height": 236.0,
		"metadata": map[string]any{"content": "", "status": "idle"},
	})
	canvas.mu.Unlock()

	card, err := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
		ProjectID: "p1", ConversationID: "c1", Execution: "exec-vid-merge", CallID: "call-vid-merge",
		Name: "generate_video",
		Args: map[string]any{
			"nodeId": "node-vid-merge", "prompt": "海边晨光", "sourceNodeIds": []any{},
			"size": "16:9", "seconds": 5,
		},
	})
	if err != nil {
		t.Fatalf("首次视频提案失败: %v", err)
	}

	// 1. 仅通过 d.Selection.Media["video"] 传入修订偏好（vquality / size / seconds / generateAudio），
	//    同时保留跨模式 d.Selection.Media["image"]，不再静默丢弃 k == mode。
	audioOn := true
	step1, err := svc.ReviseAction(ctx, "u1", agentdto.ActionEditRequest{
		ApprovalID: card.Approval.ID, ProjectID: "p1", ConversationID: "c1",
		Version: card.Intent.Version, Digest: card.Intent.Digest,
		Args: map[string]any{"prompt": "海边日出"},
		Selection: &agentdto.ModelSelection{
			Media: map[string]agentdto.MediaPreference{
				"video": {Vquality: "1080p", Size: "9:16", Seconds: 8, GenerateAudio: &audioOn},
				"image": {Quality: "high"},
			},
		},
	})
	if err != nil {
		t.Fatalf("通过 d.Selection.Media[video] 修订失败: %v", err)
	}
	mu.Lock()
	step1Preflight := preflightInputs[len(preflightInputs)-1]
	mu.Unlock()
	if sec, ok := testFloatNumber(step1Preflight["seconds"]); !ok || int(sec) != 8 ||
		step1Preflight["vquality"] != "1080p" || step1Preflight["size"] != "9:16" || step1Preflight["generateAudio"] != true {
		t.Fatalf("d.Selection.Media[video] 修订未生效: %+v", step1Preflight)
	}

	// 2. 同时传入 d.Selection.Media["video"] 与 d.Args 时：字段级合并，且 d.Args 显式覆盖优先。
	audioOff := false
	step2, err := svc.ReviseAction(ctx, "u1", agentdto.ActionEditRequest{
		ApprovalID: step1.Approval.ID, ProjectID: "p1", ConversationID: "c1",
		Version: step1.Intent.Version, Digest: step1.Intent.Digest,
		Args: map[string]any{
			"vquality": "720p",
			"size":     "4:3",
		},
		Selection: &agentdto.ModelSelection{
			Media: map[string]agentdto.MediaPreference{
				"video": {Vquality: "4k", Size: "1:1", Seconds: 12, GenerateAudio: &audioOff},
			},
		},
	})
	if err != nil {
		t.Fatalf("字段级合并修订失败: %v", err)
	}
	mu.Lock()
	step2Preflight := preflightInputs[len(preflightInputs)-1]
	mu.Unlock()
	if sec, ok := testFloatNumber(step2Preflight["seconds"]); !ok || int(sec) != 12 ||
		step2Preflight["vquality"] != "720p" || step2Preflight["size"] != "4:3" || step2Preflight["generateAudio"] != false {
		t.Fatalf("字段级合并未优先采用 d.Args 或未保留 d.Selection.Media[video] 其余字段: %+v", step2Preflight)
	}
	var step2Cmd payment.Command
	if err := json.Unmarshal([]byte(step2.Intent.Command), &step2Cmd); err != nil {
		t.Fatalf("解码 step2 冻结命令失败: %v", err)
	}
	if step2Cmd.Request.Options["vquality"] != "720p" || step2Cmd.Request.Options["size"] != "4:3" || step2Cmd.Request.VideoSeconds != 12 || step2Cmd.Request.Options["generateAudio"] != false {
		t.Fatalf("step2 冻结请求不符合预期: %+v", step2Cmd.Request)
	}
	if media.requestCount() != 0 {
		t.Fatalf("重报价期间不得执行下单: %d", media.requestCount())
	}
}

func TestReviseActionClearsOptionalPreferencesBackToDefault(t *testing.T) {
	ctx := context.Background()

	t.Run("explicit empty string in Args clears frozen quality and vquality without fallback", func(t *testing.T) {
		ports, _, catalog, canvas, _, _ := newTestPorts()
		var mu sync.Mutex
		var preflightInputs []map[string]any
		catalog.preflight = func(input map[string]any) (map[string]any, error) {
			mu.Lock()
			preflightInputs = append(preflightInputs, cloneObjectMap(input))
			mu.Unlock()
			return realisticPreflightMediaResult(input), nil
		}
		_, svc := newTestService(t, ports)

		canvas.mu.Lock()
		canvas.project.Nodes = append(canvas.project.Nodes,
			map[string]any{
				"id": "node-img-clear", "type": "image", "title": "图节点",
				"position": map[string]any{"x": 0, "y": 0}, "width": 320.0, "height": 240.0,
				"metadata": map[string]any{"content": "", "status": "idle"},
			},
			map[string]any{
				"id": "node-vid-clear", "type": "video", "title": "视频节点",
				"position": map[string]any{"x": 420, "y": 0}, "width": 420.0, "height": 236.0,
				"metadata": map[string]any{"content": "", "status": "idle"},
			},
		)
		canvas.mu.Unlock()

		// 图片：先写入 quality="high" + size="16:9"，再显式传 quality="" 清空回默认，保留 size="16:9"。
		imgCard, err := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
			ProjectID: "p1", ConversationID: "c1", Execution: "exec-img-clear", CallID: "call-img-clear",
			Name: "generate_image",
			Args: map[string]any{"nodeId": "node-img-clear", "prompt": "山谷", "sourceNodeIds": []any{}, "size": "16:9"},
		})
		if err != nil {
			t.Fatalf("图片首次提案失败: %v", err)
		}
		imgWithQuality, err := svc.ReviseAction(ctx, "u1", agentdto.ActionEditRequest{
			ApprovalID: imgCard.Approval.ID, ProjectID: "p1", ConversationID: "c1",
			Version: imgCard.Intent.Version, Digest: imgCard.Intent.Digest,
			Args: map[string]any{"quality": "high"},
		})
		if err != nil {
			t.Fatalf("图片写入 quality 失败: %v", err)
		}
		imgCleared, err := svc.ReviseAction(ctx, "u1", agentdto.ActionEditRequest{
			ApprovalID: imgWithQuality.Approval.ID, ProjectID: "p1", ConversationID: "c1",
			Version: imgWithQuality.Intent.Version, Digest: imgWithQuality.Intent.Digest,
			Args: map[string]any{"quality": ""},
		})
		if err != nil {
			t.Fatalf("图片清空 quality 失败: %v", err)
		}
		mu.Lock()
		lastImgPreflight := preflightInputs[len(preflightInputs)-1]
		mu.Unlock()
		if val, exists := lastImgPreflight["quality"]; exists && stringValue(val) != "" {
			t.Fatalf("显式清空 quality 后仍被旧 frozenOptions 顶回: %+v", lastImgPreflight)
		}
		if lastImgPreflight["size"] != "16:9" {
			t.Fatalf("仅清空 quality 不应丢弃原有 size: %+v", lastImgPreflight)
		}
		var imgCmd payment.Command
		if err := json.Unmarshal([]byte(imgCleared.Intent.Command), &imgCmd); err != nil {
			t.Fatalf("解码图片冻结命令失败: %v", err)
		}
		if stringValue(imgCmd.Request.Options["quality"]) != "" {
			t.Fatalf("图片新冻结 options.quality 应为空默认，实际=%+v", imgCmd.Request.Options)
		}

		// 视频（独立会话 c2 避免与图片待审批卡互斥）：先写入 vquality="1080p" + size="16:9" + seconds=10，再显式传 vquality="" 清空回默认。
		vidCard, err := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
			ProjectID: "p1", ConversationID: "c2", Execution: "exec-vid-clear", CallID: "call-vid-clear",
			Name: "generate_video",
			Args: map[string]any{"nodeId": "node-vid-clear", "prompt": "雪山", "sourceNodeIds": []any{}, "size": "16:9", "seconds": 10},
		})
		if err != nil {
			t.Fatalf("视频首次提案失败: %v", err)
		}
		vidWithVQ, err := svc.ReviseAction(ctx, "u1", agentdto.ActionEditRequest{
			ApprovalID: vidCard.Approval.ID, ProjectID: "p1", ConversationID: "c2",
			Version: vidCard.Intent.Version, Digest: vidCard.Intent.Digest,
			Args: map[string]any{"vquality": "1080p"},
		})
		if err != nil {
			t.Fatalf("视频写入 vquality 失败: %v", err)
		}
		vidCleared, err := svc.ReviseAction(ctx, "u1", agentdto.ActionEditRequest{
			ApprovalID: vidWithVQ.Approval.ID, ProjectID: "p1", ConversationID: "c2",
			Version: vidWithVQ.Intent.Version, Digest: vidWithVQ.Intent.Digest,
			Args: map[string]any{"vquality": ""},
		})
		if err != nil {
			t.Fatalf("视频清空 vquality 失败: %v", err)
		}
		mu.Lock()
		lastVidPreflight := preflightInputs[len(preflightInputs)-1]
		mu.Unlock()
		if val, exists := lastVidPreflight["vquality"]; exists && stringValue(val) != "" {
			t.Fatalf("显式清空 vquality 后仍被旧 frozenOptions 顶回: %+v", lastVidPreflight)
		}
		if lastVidPreflight["size"] != "16:9" {
			t.Fatalf("仅清空 vquality 不应丢弃原有 size: %+v", lastVidPreflight)
		}
		var vidCmd payment.Command
		if err := json.Unmarshal([]byte(vidCleared.Intent.Command), &vidCmd); err != nil {
			t.Fatalf("解码视频冻结命令失败: %v", err)
		}
		if stringValue(vidCmd.Request.Options["vquality"]) != "" {
			t.Fatalf("视频新冻结 options.vquality 应为空默认，实际=%+v", vidCmd.Request.Options)
		}
	})

	t.Run("empty Selection.Media[mode] resets mode optional preferences back to default", func(t *testing.T) {
		ports, _, catalog, canvas, _, _ := newTestPorts()
		var mu sync.Mutex
		var preflightInputs []map[string]any
		catalog.preflight = func(input map[string]any) (map[string]any, error) {
			mu.Lock()
			preflightInputs = append(preflightInputs, cloneObjectMap(input))
			mu.Unlock()
			return realisticPreflightMediaResult(input), nil
		}
		_, svc := newTestService(t, ports)

		canvas.mu.Lock()
		canvas.project.Nodes = append(canvas.project.Nodes, map[string]any{
			"id": "node-vid-reset", "type": "video", "title": "视频重置节点",
			"position": map[string]any{"x": 420, "y": 0}, "width": 420.0, "height": 236.0,
			"metadata": map[string]any{"content": "", "status": "idle"},
		})
		canvas.mu.Unlock()

		vidCard, err := svc.StagePlatformCall(ctx, "u1", agentdto.PlatformCall{
			ProjectID: "p1", ConversationID: "c1", Execution: "exec-vid-reset", CallID: "call-vid-reset",
			Name: "generate_video",
			Args: map[string]any{
				"nodeId": "node-vid-reset", "prompt": "海浪", "sourceNodeIds": []any{},
				"size": "16:9", "seconds": 10, "generateAudio": true,
			},
		})
		if err != nil {
			t.Fatalf("首次视频提案失败: %v", err)
		}
		withPrefs, err := svc.ReviseAction(ctx, "u1", agentdto.ActionEditRequest{
			ApprovalID: vidCard.Approval.ID, ProjectID: "p1", ConversationID: "c1",
			Version: vidCard.Intent.Version, Digest: vidCard.Intent.Digest,
			Args: map[string]any{"vquality": "1080p"},
		})
		if err != nil {
			t.Fatalf("写入 vquality 失败: %v", err)
		}
		// 通过 d.Selection.Media["video"] = MediaPreference{} 显式清空全部视频可选偏好。
		resetCard, err := svc.ReviseAction(ctx, "u1", agentdto.ActionEditRequest{
			ApprovalID: withPrefs.Approval.ID, ProjectID: "p1", ConversationID: "c1",
			Version: withPrefs.Intent.Version, Digest: withPrefs.Intent.Digest,
			Args: map[string]any{"prompt": "恢复默认参数"},
			Selection: &agentdto.ModelSelection{
				Media: map[string]agentdto.MediaPreference{
					"video": {},
				},
			},
		})
		if err != nil {
			t.Fatalf("清空 d.Selection.Media[video] 失败: %v", err)
		}
		mu.Lock()
		lastPreflight := preflightInputs[len(preflightInputs)-1]
		mu.Unlock()
		for _, cleared := range []string{"vquality", "size", "seconds", "generateAudio"} {
			if val, exists := lastPreflight[cleared]; exists && stringValue(val) != "" {
				t.Fatalf("d.Selection.Media[video] 清空后 %q 未回默认: %+v", cleared, lastPreflight)
			}
			if _, exists := lastPreflight[cleared]; exists && cleared != "vquality" && cleared != "size" {
				t.Fatalf("d.Selection.Media[video] 清空后 %q 不应再传入 preflight: %+v", cleared, lastPreflight)
			}
		}
		var resetCmd payment.Command
		if err := json.Unmarshal([]byte(resetCard.Intent.Command), &resetCmd); err != nil {
			t.Fatalf("解码重置后冻结命令失败: %v", err)
		}
		if stringValue(resetCmd.Request.Options["vquality"]) != "" || stringValue(resetCmd.Request.Options["size"]) != "" {
			t.Fatalf("重置后冻结 options 仍残留旧偏好: %+v", resetCmd.Request.Options)
		}
		if err := tools.ValidateArguments("generate_video", resetCmd.Args); err != nil {
			t.Fatalf("重置后冻结 args 未通过 Schema 校验: %v", err)
		}
	})
}

func testFloatNumber(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}
