package localmcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"mfncanvas/bridge/internal/cloudapi"
	"mfncanvas/bridge/internal/identity"
	"mfncanvas/bridge/internal/protocol"
)

// registerPlatformTools 注册 4 个单源外部平台工具网关入口；
// 不再在启动时动态拉取并平铺服务端全部工具，保持一级 tools/list 精简稳定。
func registerPlatformTools(server *mcp.Server, store *identity.Store, c *cloudapi.Client) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "mfn_list_platform_tools",
		Description: "拉取服务端单源 external 平台工具 Schema 清单（包含知识库检索、角色/商品卡、模型目录与受控生图/生视频提案工具）",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		raw, err := c.DoRaw(ctx, http.MethodGet, "/tools", nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "mfn_query_platform_tool",
		Description: "调用服务端单源只读平台工具（如 knowledge_search, anchor_card_search, list_models, get_canvas_summary 等）",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		Name            string         `json:"name" jsonschema:"只读平台工具名（如 knowledge_search、anchor_card_search、list_models、get_canvas_summary）"`
		Args            map[string]any `json:"args,omitempty" jsonschema:"工具输入参数对象"`
		ProjectID       string         `json:"projectId,omitempty" jsonschema:"画布项目 ID（省略时自动使用本地默认画布）"`
		ConversationID  string         `json:"conversationId,omitempty" jsonschema:"协作会话 ID（省略时自动复用本地默认会话）"`
		SelectedNodeIDs []string       `json:"selectedNodeIds,omitempty" jsonschema:"可选：画布当前选中节点 ID 列表"`
	}) (*mcp.CallToolResult, any, error) {
		raw, err := invokePlatformEndpoint(ctx, store, c, true, args.Name, args.ProjectID, args.ConversationID, "", args.Args, args.SelectedNodeIDs, 0)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "mfn_propose_platform_action",
		Description: "向服务端提交单源写操作或受会话权限与网页审批卡保护的计费媒体生成提案（如 place_anchor_card, upsert_character_card_node, upsert_product_card_node, generate_image, generate_video, generate_audio, generate_media_batch 等）",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		Name           string         `json:"name" jsonschema:"平台写/生成工具名（如 place_anchor_card、generate_image、generate_video）"`
		Args           map[string]any `json:"args,omitempty" jsonschema:"工具输入参数对象"`
		ProjectID      string         `json:"projectId,omitempty" jsonschema:"画布项目 ID（省略时自动使用本地默认画布）"`
		ConversationID string         `json:"conversationId,omitempty" jsonschema:"协作会话 ID（省略时自动复用本地默认会话）"`
		CallID         string         `json:"callId,omitempty" jsonschema:"可选幂等调用 ID"`
		Budget         float64        `json:"budget,omitempty" jsonschema:"可选单轮积分上限收紧值"`
	}) (*mcp.CallToolResult, any, error) {
		raw, err := invokePlatformEndpoint(ctx, store, c, false, args.Name, args.ProjectID, args.ConversationID, args.CallID, args.Args, nil, args.Budget)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "mfn_platform_work",
		Description: "查询或推进指定画布会话的协作状态、待审批动作卡与表单确认进度（op=read 时调用 GET /tools/work，其他调用 POST /tools/work）",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		Op             string         `json:"op,omitempty" jsonschema:"操作类型：read（默认）| propose | acknowledge"`
		ProjectID      string         `json:"projectId,omitempty" jsonschema:"画布项目 ID（省略时自动使用本地默认画布）"`
		ConversationID string         `json:"conversationId,omitempty" jsonschema:"协作会话 ID（省略时自动复用本地默认会话）"`
		Payload        map[string]any `json:"payload,omitempty" jsonschema:"POST /tools/work 时的可选请求字段"`
	}) (*mcp.CallToolResult, any, error) {
		pid := cloudapi.ResolveCanvasID(store.Dir(), args.ProjectID)
		if pid == "" {
			return nil, nil, fmt.Errorf("未指定 projectId 且本地未设置默认画布")
		}
		convID := cloudapi.EnsureConversationID(store.Dir(), args.ConversationID)
		op := strings.ToLower(strings.TrimSpace(args.Op))
		if op == "" || op == "read" {
			q := url.Values{}
			q.Set("projectId", pid)
			q.Set("conversationId", convID)
			raw, err := c.DoRaw(ctx, http.MethodGet, "/tools/work?"+q.Encode(), nil)
			if err != nil {
				return nil, nil, err
			}
			return jsonTextResult(raw), nil, nil
		}
		body := make(map[string]any, len(args.Payload)+4)
		for k, v := range args.Payload {
			body[k] = v
		}
		body["op"] = op
		body["projectId"] = pid
		body["conversationId"] = convID
		if _, ok := body["runtime"]; !ok {
			body["runtime"] = "external"
		}
		raw, err := c.DoRaw(ctx, http.MethodPost, "/tools/work", body)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})
}

func invokePlatformEndpoint(
	ctx context.Context,
	store *identity.Store,
	c *cloudapi.Client,
	readOnly bool,
	toolName, projectID, conversationID, callID string,
	toolArgs map[string]any,
	selectedNodeIDs []string,
	budget float64,
) (json.RawMessage, error) {
	name := strings.TrimSpace(toolName)
	if name == "" {
		return nil, fmt.Errorf("缺少平台工具名称 name")
	}
	pid := cloudapi.ResolveCanvasID(store.Dir(), projectID)
	convID := cloudapi.EnsureConversationID(store.Dir(), conversationID)
	cid := strings.TrimSpace(callID)
	if cid == "" {
		cid, _ = protocol.GenerateOpaqueToken("call_", 10)
	}
	if toolArgs == nil {
		toolArgs = map[string]any{}
	}
	payload := map[string]any{
		"projectId":      pid,
		"conversationId": convID,
		"execution":      "mfn-bridge-mcp",
		"callId":         cid,
		"name":           name,
		"args":           toolArgs,
	}
	if len(selectedNodeIDs) > 0 {
		payload["selectedNodeIds"] = selectedNodeIDs
	}
	if budget > 0 {
		payload["budget"] = budget
	}
	endpoint := "/tools/propose"
	if readOnly {
		endpoint = "/tools/query"
	}
	return c.DoRaw(ctx, http.MethodPost, endpoint, payload)
}
