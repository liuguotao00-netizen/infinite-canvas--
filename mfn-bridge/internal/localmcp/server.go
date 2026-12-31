// Package localmcp 实现 `mfn mcp` 正向 MCP Server（支持 stdio 与 loopback Streamable HTTP），
// 固定暴露精简的 16 个核心快捷工具与单源平台网关入口，避免动态平铺污染上下文。
package localmcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"mfncanvas/bridge/internal/cloudapi"
	"mfncanvas/bridge/internal/identity"
)

// BuildServer 构造固定注册 16 个核心+单源平台网关工具的 MCP Server 实例。
func BuildServer(_ context.Context, store *identity.Store) (*mcp.Server, error) {
	c := cloudapi.New(store)
	if _, err := c.Binding(); err != nil {
		return nil, err
	}

	server := mcp.NewServer(&mcp.Implementation{Name: "mfncanvas", Version: "2.2.0"}, nil)

	// === 1. 账号与算力余额 ===
	mcp.AddTool(server, &mcp.Tool{
		Name:        "mfn_whoami",
		Description: "获取当前已绑定的没烦恼工作台账号信息、设备信息、算力积分余额摘要与功能开关",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		raw, err := c.DoRaw(ctx, http.MethodGet, "/whoami", nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "mfn_wallet_balance",
		Description: "查询当前账号的可用算力积分与冻结积分余额",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
		raw, err := c.DoRaw(ctx, http.MethodGet, "/wallet/balance", nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	// === 2. 画布与全部 13 类一等节点 ===
	mcp.AddTool(server, &mcp.Tool{
		Name:        "mfn_list_canvases",
		Description: "列出当前绑定账号下的在线画布摘要（支持按标题关键词搜索与分页）",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		Search string `json:"search,omitempty" jsonschema:"可选：按标题关键词搜索"`
		Page   int    `json:"page,omitempty" jsonschema:"页码（默认1）"`
		Limit  int    `json:"limit,omitempty" jsonschema:"返回数量上限（默认20，最大50）"`
	}) (*mcp.CallToolResult, any, error) {
		q := url.Values{}
		if s := strings.TrimSpace(args.Search); s != "" {
			q.Set("search", s)
		}
		if args.Page > 0 {
			q.Set("page", strconv.Itoa(args.Page))
		}
		if args.Limit > 0 {
			q.Set("limit", strconv.Itoa(args.Limit))
		}
		path := "/canvases"
		if enc := q.Encode(); enc != "" {
			path += "?" + enc
		}
		raw, err := c.DoRaw(ctx, http.MethodGet, path, nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "mfn_create_canvas",
		Description: "在当前账号下新建一块在线无限画布，返回 canvasId 与初始 revision",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		Title       string `json:"title" jsonschema:"画布标题"`
		Description string `json:"description,omitempty" jsonschema:"可选：画布描述"`
	}) (*mcp.CallToolResult, any, error) {
		raw, err := c.DoRaw(ctx, http.MethodPost, "/canvases", map[string]any{
			"title":       args.Title,
			"description": args.Description,
		})
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "mfn_get_canvas",
		Description: "读取指定在线画布的节点、连线与当前 revision；默认 mode=summary 省上下文，传 nodeId 可精准读取单节点完整正文，传 mode=full 返回全量内容；canvasId 留空使用本地默认画布",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		CanvasID string `json:"canvasId,omitempty" jsonschema:"画布 ID（省略时自动使用本地默认画布）"`
		Mode     string `json:"mode,omitempty" jsonschema:"可选：summary（默认）或 full"`
		NodeID   string `json:"nodeId,omitempty" jsonschema:"可选：仅读取该单个节点的完整正文与元数据"`
	}) (*mcp.CallToolResult, any, error) {
		cid := cloudapi.ResolveCanvasID(store.Dir(), args.CanvasID)
		if cid == "" {
			return nil, nil, fmt.Errorf("未指定 canvasId 且本地未设置默认画布")
		}
		q := url.Values{}
		if m := strings.TrimSpace(args.Mode); m != "" {
			q.Set("mode", m)
		}
		if nid := strings.TrimSpace(args.NodeID); nid != "" {
			q.Set("nodeId", nid)
		}
		path := "/canvases/" + url.PathEscape(cid)
		if enc := q.Encode(); enc != "" {
			path += "?" + enc
		}
		raw, err := c.DoRaw(ctx, http.MethodGet, path, nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "mfn_apply_canvas_ops",
		Description: "原子批量修改在线画布（支持 add_node / update_node / connect_nodes / delete_node），完整支持全部 13 类一等节点（image, panorama, text, config, video, audio, colorgrade, media-conversion, director, group, note, character, product），带 revision 乐观锁",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		CanvasID         string           `json:"canvasId,omitempty" jsonschema:"画布 ID（省略时自动使用本地默认画布）"`
		ExpectedRevision int64            `json:"expectedRevision,omitempty" jsonschema:"读取画布时拿到的 revision"`
		Ops              []map[string]any `json:"ops" jsonschema:"画布操作数组（1-25 项）"`
	}) (*mcp.CallToolResult, any, error) {
		cid := cloudapi.ResolveCanvasID(store.Dir(), args.CanvasID)
		if cid == "" {
			return nil, nil, fmt.Errorf("未指定 canvasId 且本地未设置默认画布")
		}
		raw, err := c.DoRaw(ctx, http.MethodPost, "/canvases/"+url.PathEscape(cid)+"/ops", map[string]any{
			"expectedRevision": args.ExpectedRevision,
			"ops":              args.Ops,
		})
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	// === 3. 素材、资源、模型探索与任务状态 ===
	mcp.AddTool(server, &mcp.Tool{
		Name:        "mfn_list_assets",
		Description: "列出当前账号下的在线素材库元数据摘要",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		Limit int `json:"limit,omitempty" jsonschema:"返回数量上限（默认20，最大50）"`
	}) (*mcp.CallToolResult, any, error) {
		path := "/assets"
		if args.Limit > 0 {
			path = fmt.Sprintf("/assets?limit=%d", args.Limit)
		}
		raw, err := c.DoRaw(ctx, http.MethodGet, path, nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "mfn_list_resources",
		Description: "列出当前账号云端存储中已就绪的媒体资源摘要（图片/视频/音频/文件）",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		Kind  string `json:"kind,omitempty" jsonschema:"可选过滤：image | video | audio | file"`
		Limit int    `json:"limit,omitempty" jsonschema:"返回数量上限（默认20，最大50）"`
	}) (*mcp.CallToolResult, any, error) {
		q := url.Values{}
		if k := strings.TrimSpace(args.Kind); k != "" {
			q.Set("kind", k)
		}
		if args.Limit > 0 {
			q.Set("limit", strconv.Itoa(args.Limit))
		}
		path := "/resources"
		if enc := q.Encode(); enc != "" {
			path += "?" + enc
		}
		raw, err := c.DoRaw(ctx, http.MethodGet, path, nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "mfn_get_resource",
		Description: "按 resourceId 查询单个已就绪云端媒体资源的完整元数据（尺寸、时长、MIME 与对象键）",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		ResourceID string `json:"resourceId" jsonschema:"云端资源 ID"`
	}) (*mcp.CallToolResult, any, error) {
		rid := strings.TrimSpace(args.ResourceID)
		if rid == "" {
			return nil, nil, fmt.Errorf("缺少必填参数 resourceId")
		}
		raw, err := c.DoRaw(ctx, http.MethodGet, "/resources/"+url.PathEscape(rid), nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "mfn_list_models",
		Description: "动态探索当前账号可用的文本/图片/视频/音频逻辑模型清单与基础能力",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		Capability string `json:"capability,omitempty" jsonschema:"可选过滤：text | image | video | audio"`
		Search     string `json:"search,omitempty" jsonschema:"可选：按模型名/ID 搜索"`
	}) (*mcp.CallToolResult, any, error) {
		q := url.Values{}
		if capName := strings.TrimSpace(args.Capability); capName != "" {
			q.Set("capability", capName)
		}
		if s := strings.TrimSpace(args.Search); s != "" {
			q.Set("search", s)
		}
		path := "/models"
		if enc := q.Encode(); enc != "" {
			path += "?" + enc
		}
		raw, err := c.DoRaw(ctx, http.MethodGet, path, nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "mfn_get_model_schema",
		Description: "查询指定模型实时支持的参数约束（画幅、时长、分辨率、参考图能力等）",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		ModelID string `json:"modelId" jsonschema:"逻辑模型 ID"`
	}) (*mcp.CallToolResult, any, error) {
		raw, err := c.DoRaw(ctx, http.MethodGet, "/models/"+url.PathEscape(strings.TrimSpace(args.ModelID))+"/schema", nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "mfn_get_task",
		Description: "查询指定在线生成任务的状态、进度与结果",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args struct {
		TaskID string `json:"taskId" jsonschema:"任务 ID"`
	}) (*mcp.CallToolResult, any, error) {
		raw, err := c.DoRaw(ctx, http.MethodGet, "/tasks/"+url.PathEscape(strings.TrimSpace(args.TaskID)), nil)
		if err != nil {
			return nil, nil, err
		}
		return jsonTextResult(raw), nil, nil
	})

	// === 4. 单源外部平台工具通用网关入口（不再动态平铺服务端工具） ===
	registerPlatformTools(server, store, c)

	return server, nil
}

// ServeStdio 在标准输入输出上运行 MCP 服务。
func ServeStdio(ctx context.Context, store *identity.Store) error {
	server, err := BuildServer(ctx, store)
	if err != nil {
		return err
	}
	return server.Run(ctx, &mcp.StdioTransport{})
}

func jsonTextResult(raw json.RawMessage) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: string(raw)},
		},
	}
}
