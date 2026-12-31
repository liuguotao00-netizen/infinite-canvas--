package tools

import (
	"context"
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/toolcatalog"
)

// Registry 是服务端工具执行入口。
type Registry struct {
	deps executeDeps
}

// VideoAnalyzer 是应用层视频分析用例端口；工具层只转发请求，不承担分段、预算或复查编排。
type VideoAnalyzer interface {
	AnalyzeVideo(ctx context.Context, req agentdto.MediaAnalyzeRequest) (map[string]any, error)
}

func NewRegistry(canvas agentdto.CanvasPort, catalog agentdto.CatalogPort, skills agentdto.SkillPort, media agentdto.MediaTaskPort, memory agentdto.MemoryToolPort, video VideoAnalyzer, prepare ImagePreparer) *Registry {
	return &Registry{deps: executeDeps{canvas: canvas, catalog: catalog, skills: skills, media: media, memory: memory, video: video, prepare: prepare}}
}

// WithKnowledge 返回注入知识库端口的新 Registry 实例，不破坏原有构造签名与无知识库测试。
func (r *Registry) WithKnowledge(knowledge agentdto.KnowledgePort) *Registry {
	next := r.deps
	next.knowledge = knowledge
	return &Registry{deps: next}
}

// WithMediaAssets 返回注入素材库幂等登记端口的新 Registry 实例，确保 Agent 媒体写回画布前自动对齐素材库。
func (r *Registry) WithMediaAssets(assets agentdto.MediaAssetPort) *Registry {
	next := r.deps
	next.assets = assets
	return &Registry{deps: next}
}

// WithAnchorCards 返回注入跨画布角色卡/商品卡库端口的新 Registry 实例。
func (r *Registry) WithAnchorCards(anchorCards agentdto.AnchorCardPort) *Registry {
	next := r.deps
	next.anchorCards = anchorCards
	return &Registry{deps: next}
}

// WithLocalBridge 返回注入本地连接（mfn-bridge）端口的新 Registry 实例。
func (r *Registry) WithLocalBridge(localBridge agentdto.LocalBridgePort) *Registry {
	next := r.deps
	next.localBridge = localBridge
	return &Registry{deps: next}
}

// Execute 校验白名单/参数并分发到域实现。返回值 terminate 表示应结束当前 Run（present_choices）。
func (r *Registry) Execute(execCtx *ExecContext, name string, args map[string]any) (map[string]any, bool, error) {
	name = strings.TrimSpace(name)
	if !isAllowed(name) {
		return errorResult("unsupported_tool", "模型返回了不允许的工具 "+name), false, nil
	}
	if err := ValidateArguments(name, args); err != nil {
		return errorResult("invalid_arguments", err.Error()), false, nil
	}
	if args == nil {
		args = map[string]any{}
	}
	ctx := execCtx.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	switch name {
	case "set_agent_state":
		return r.setAgentState(execCtx, args)
	case "skill_search":
		return r.skillSearch(execCtx, args)
	case "read_skill_file":
		return r.readSkillFile(ctx, execCtx, args)
	case "knowledge_search":
		return r.knowledgeSearch(ctx, execCtx, args)
	case "anchor_card_search":
		return r.executeAnchorCardSearch(ctx, execCtx, args)
	case "memory_search":
		return r.memorySearch(ctx, execCtx, args)
	case "agent_profile_read":
		return r.agentProfileRead(ctx, execCtx)
	case "get_canvas_summary", "get_selected_nodes", "query_canvas_nodes", "get_node",
		"get_upstream_nodes", "get_downstream_nodes", "get_connected_nodes",
		"get_generation_config", "list_models", "preflight_media",
		"get_generation_task", "get_media_task_status", "analyze_video":
		return r.executeQuery(ctx, execCtx, name, args)
	case "canvas_inspect_image", "image_text_detect", "image_annotation_render":
		return r.executePrepare(ctx, execCtx, name, args)
	case "create_primary_script_node", "create_text_node", "update_text_node", "update_node",
		"delete_node", "create_connection", "delete_connection", "create_group", "arrange_nodes",
		"place_anchor_card", "upsert_character_card_node", "upsert_product_card_node":
		return r.executeCanvasWrite(ctx, execCtx, name, args)
	case "apply_canvas_batch":
		return r.executeCanvasBatch(ctx, execCtx, args)
	case "generate_image", "edit_image", "generate_video", "generate_audio":
		return r.executeMedia(execCtx, name, args)
	case "bridge_list_devices", "bridge_list_capabilities", "bridge_get_job":
		return r.executeBridgeRead(ctx, execCtx, name, args)
	case "bridge_submit_job", "bridge_cancel_job":
		return r.executeBridgeWrite(ctx, execCtx, name, args)
	default:
		return errorResult("unsupported_tool", "未实现工具 "+name), false, nil
	}
}

func isAllowed(name string) bool {
	return toolcatalog.IsAllowed(name)
}
