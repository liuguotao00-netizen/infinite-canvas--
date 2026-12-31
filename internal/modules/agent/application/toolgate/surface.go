package toolgate

import (
	"regexp"
	"strings"

	"mfncanvas/internal/modules/agent/toolcatalog"
)

// SurfaceSignals 汇总单步模型调用进行工具面按需裁剪所需的纯值上下文信号。
// 该结构体不含任何数据库句柄或服务指针，所有判定均为确定性纯函数。
type SurfaceSignals struct {
	PermissionMode      string
	NodeCount           int
	NodeTypes           map[string]int
	ConnectionCount     int
	HasUserImages       bool
	HasMediaTasks       bool
	HasActiveMediaBatch bool
	HasAnyProfile       bool
	PromptText          string
	UsedToolNames       map[string]bool
}

var (
	// archtest:immutable 只读编译正则表，用于确定性按需激活领域工具切片。
	surfaceAnchorCardRe   = regexp.MustCompile(`(?i)角色|人物|演员|主角|配角|定妆|换装|服装|四视图|设定表|商品|产品|卖点|电商|主图|详情页|锚点卡|character|product`)
	surfaceImageEditRe    = regexp.MustCompile(`(?i)改图|修图|局部|重绘|擦除|扩图|抠图|换背景|换装|标注|圈出|涂鸦|文字识别|图内文字|ocr|看图|检查图|审图|分析图|放大看|inspect|edit`)
	surfaceVideoRe        = regexp.MustCompile(`(?i)视频|镜头|动画|运镜|短片|宣传片|广告片|mv|首尾帧|动起来|分镜视频|续写|一镜到底|video|clip`)
	surfaceAudioRe        = regexp.MustCompile(`(?i)音频|配音|旁白|语音|音色|朗读|口播|音效|bgm|音乐|对白|声音|audio|voice|tts`)
	surfaceBatchRe        = regexp.MustCompile(`(?i)批量|套图|多张|多组|系列|宫格|九宫格|四视图|详情页|分镜|关键帧|连续镜头|一并生成|同时生成|batch|[2-9]\s*张|[1-9]\d+\s*张`)
	surfaceBatchControlRe = regexp.MustCompile(`(?i)继续批量|续跑|重试失败|恢复批次|批次进度|media_batch`)
	surfaceScriptRe       = regexp.MustCompile(`(?i)剧本|脚本|故事|梗概|大纲|分镜|短片|广告|宣传片|企划|script|storyboard`)
	surfaceCleanupRe      = regexp.MustCompile(`(?i)删除|移除|去掉|清理|清空|断开|解绑|取消连线|重做|替换|delete|remove|clean`)
)

// coreAlwaysVisibleTools 是画布基础感知、规划、文本编排与高频生图的常驻核心集合。
// archtest:immutable 只读核心工具名查找表。
var coreAlwaysVisibleTools = map[string]bool{
	"get_canvas_summary":    true,
	"get_selected_nodes":    true,
	"query_canvas_nodes":    true,
	"get_node":              true,
	"set_agent_state":       true,
	"present_choices":       true,
	"list_models":           true,
	"preflight_media":       true,
	"get_generation_config": true,
	"create_text_node":      true,
	"update_text_node":      true,
	"update_node":           true,
	"create_connection":     true,
	"create_group":          true,
	"arrange_nodes":         true,
	"apply_canvas_batch":    true,
	"generate_image":        true,
	// 以下工具本身已受严格静态条件（local_bridge_available / skill_pool_available / knowledge_available / memory_enabled）门控，
	// 只要静态条件已放行即直接随需可见，不再重复做关键词猜测。
	"skill_search":             true,
	"read_skill_file":          true,
	"knowledge_search":         true,
	"memory_search":            true,
	"memory_update":            true,
	"bridge_list_devices":      true,
	"bridge_list_capabilities": true,
	"bridge_submit_job":        true,
	"bridge_get_job":           true,
	"bridge_cancel_job":        true,
}

// BuildSurfaceSignalsFromCanvas 从画布快照与当前运行状态提取纯值工具裁剪信号。
func BuildSurfaceSignalsFromCanvas(
	nodes []map[string]any,
	connections []map[string]any,
	permissionMode string,
	promptText string,
	hasUserImages bool,
	hasActiveMediaBatch bool,
	hasPendingMediaTasks bool,
	hasAnyProfile bool,
	usedToolNames map[string]bool,
) SurfaceSignals {
	nodeTypes := make(map[string]int, 8)
	hasMediaTasks := hasPendingMediaTasks
	for _, node := range nodes {
		if node == nil {
			continue
		}
		nodeType, _ := node["type"].(string)
		nodeType = strings.TrimSpace(strings.ToLower(nodeType))
		if nodeType != "" {
			nodeTypes[nodeType]++
		}
		if !hasMediaTasks {
			if meta, ok := node["metadata"].(map[string]any); ok && meta != nil {
				if taskID, _ := meta["taskId"].(string); strings.TrimSpace(taskID) != "" {
					hasMediaTasks = true
				}
			}
		}
	}
	return SurfaceSignals{
		PermissionMode:      strings.TrimSpace(strings.ToLower(permissionMode)),
		NodeCount:           len(nodes),
		NodeTypes:           nodeTypes,
		ConnectionCount:     len(connections),
		HasUserImages:       hasUserImages,
		HasMediaTasks:       hasMediaTasks,
		HasActiveMediaBatch: hasActiveMediaBatch,
		HasAnyProfile:       hasAnyProfile,
		PromptText:          strings.TrimSpace(promptText),
		UsedToolNames:       usedToolNames,
	}
}

// SelectStepTools 在 toolgate.Evaluate 硬准入之后，按当前画布结构与本轮意图动态裁剪发往上游 LLM 的工具列表。
// 设计原则：
//   - read_only 会话直接剔除全部 Write / Billing 工具，避免模型浪费 Token 阅读无权调用的写入 Schema；
//   - 本 Run 历史已调用过的工具（UsedToolNames）强制粘性保留，保证多步上下文连续性；
//   - 仅影响模型可见工具面，不收缩底层 toolDecisions 执行白名单，防止误杀合法工具调用。
func SelectStepTools(items []map[string]any, signals SurfaceSignals) []map[string]any {
	if len(items) == 0 {
		return items
	}
	readOnly := signals.PermissionMode == "read_only"
	prompt := signals.PromptText

	hasVisualNodes := signals.NodeTypes["image"] > 0 ||
		signals.NodeTypes["panorama"] > 0 ||
		signals.NodeTypes["character"] > 0 ||
		signals.NodeTypes["product"] > 0 ||
		signals.NodeTypes["colorgrade"] > 0 ||
		signals.NodeTypes["media-conversion"] > 0
	hasVideoNodes := signals.NodeTypes["video"] > 0
	hasDirectorNodes := signals.NodeTypes["director"] > 0
	hasAudioNodes := signals.NodeTypes["audio"] > 0
	hasAnchorNodes := signals.NodeTypes["character"] > 0 || signals.NodeTypes["product"] > 0
	hasMediaNodes := hasVisualNodes || hasVideoNodes || hasAudioNodes

	enableAnchorCards := hasAnchorNodes || surfaceAnchorCardRe.MatchString(prompt)
	enableImageInspect := hasVisualNodes || signals.HasUserImages || surfaceImageEditRe.MatchString(prompt)
	enableVideoGen := hasVideoNodes || hasDirectorNodes || surfaceVideoRe.MatchString(prompt)
	enableAudioGen := hasAudioNodes || signals.NodeTypes["character"] > 0 || surfaceAudioRe.MatchString(prompt)
	enableMediaBatch := signals.HasActiveMediaBatch ||
		signals.UsedToolNames["generate_media_batch"] ||
		surfaceBatchRe.MatchString(prompt)
	enableBatchControl := signals.HasActiveMediaBatch ||
		signals.UsedToolNames["generate_media_batch"] ||
		surfaceBatchControlRe.MatchString(prompt)
	enableTopology := signals.ConnectionCount > 0
	enableMediaTaskQuery := signals.HasMediaTasks || hasMediaNodes
	enablePrimaryScript := surfaceScriptRe.MatchString(prompt) || signals.NodeTypes["text"] > 0
	enableDeleteNode := signals.NodeCount > 0 && (surfaceCleanupRe.MatchString(prompt) || signals.NodeCount >= 4)

	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		name := ToolNameFromOpenAIItem(item)
		if name == "" {
			continue
		}
		if readOnly {
			if policy, ok := toolcatalog.PolicyFor(name); ok && (policy.Write || policy.Billing) {
				continue
			}
		}
		if signals.UsedToolNames[name] || coreAlwaysVisibleTools[name] {
			out = append(out, item)
			continue
		}
		if shouldIncludeDynamicTool(name, dynamicSliceFlags{
			enableAnchorCards:    enableAnchorCards,
			enableImageInspect:   enableImageInspect,
			enableVideoGen:       enableVideoGen,
			hasVideoNodes:        hasVideoNodes,
			enableAudioGen:       enableAudioGen,
			enableMediaBatch:     enableMediaBatch,
			enableBatchControl:   enableBatchControl,
			enableTopology:       enableTopology,
			enableMediaTaskQuery: enableMediaTaskQuery,
			enablePrimaryScript:  enablePrimaryScript,
			enableDeleteNode:     enableDeleteNode,
			hasAnyProfile:        signals.HasAnyProfile,
		}) {
			out = append(out, item)
		}
	}
	return out
}

type dynamicSliceFlags struct {
	enableAnchorCards    bool
	enableImageInspect   bool
	enableVideoGen       bool
	hasVideoNodes        bool
	enableAudioGen       bool
	enableMediaBatch     bool
	enableBatchControl   bool
	enableTopology       bool
	enableMediaTaskQuery bool
	enablePrimaryScript  bool
	enableDeleteNode     bool
	hasAnyProfile        bool
}

func shouldIncludeDynamicTool(name string, f dynamicSliceFlags) bool {
	switch name {
	case "anchor_card_search", "place_anchor_card", "upsert_character_card_node", "upsert_product_card_node":
		return f.enableAnchorCards
	case "edit_image", "canvas_inspect_image", "image_annotation_render", "image_text_detect":
		return f.enableImageInspect
	case "generate_video":
		return f.enableVideoGen
	case "analyze_video":
		return f.hasVideoNodes
	case "generate_audio":
		return f.enableAudioGen
	case "generate_media_batch":
		return f.enableMediaBatch
	case "media_batch_control":
		return f.enableBatchControl
	case "get_upstream_nodes", "get_downstream_nodes", "get_connected_nodes", "delete_connection":
		return f.enableTopology
	case "delete_node":
		return f.enableDeleteNode
	case "get_generation_task", "get_media_task_status":
		return f.enableMediaTaskQuery
	case "create_primary_script_node":
		return f.enablePrimaryScript
	case "agent_profile_read":
		return f.hasAnyProfile
	default:
		// 未来新增未显式归组的工具默认放行，避免静默丢失。
		return true
	}
}
