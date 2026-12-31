package toolgate

import (
	"regexp"
	"strings"
)

// slimToolDescriptions 为 Top 15 高字节重度工具提供高信噪比引擎态精简指令。
// 仅保留会触发报错的硬约束、前置依赖、合法模式与枚举语义，砍掉背景铺垫与重复解释。
// archtest:immutable 只读引擎态精简描述查找表。
var slimToolDescriptions = map[string]string{
	"generate_media_batch":       "批量生成同模式媒体(1-40条，mode=image|video|audio)。每项可传已有空占位nodeId，或省略nodeId传prompt+title+sourceNodeIds自动建节点连线；groupTitle在≥2新建节点时建编组；canary=true先试跑第1条再由media_batch_control放行。",
	"knowledge_search":           "检索系统内置知识库及画布挂载/#点名的用户私有知识库，返回摘要与溯源。严禁将通用方法论当作具体商品的真实材质/功效/尺寸/认证事实。",
	"place_anchor_card":          "将anchor_card_search查到的角色卡(character)或商品卡(product)放入当前画布，返回nodeId供媒体工具作sourceNodeIds引用。sourceNodeIds仅用于就近排布，不建入边。",
	"upsert_character_card_node": "创建或更新角色卡(character)节点并同步卡库。传nodeId更新已有节点；新建必须绑定画布已就绪图片节点(imageNodeId或outfits至少一项)，禁建无图空壳卡。",
	"generate_video":             "创建视频节点并提交生成。sourceNodeIds仅放真实直接来源(独立生成传[])，图/视/音分别按序编号；传已有未完成/失败节点nodeId可复用重试。",
	"canvas_inspect_image":       "读取画布1-16个image/panorama/character/product节点真实像素送入视觉模型(不改画布、不扣费；卡类看激活主图)。判断构图/外观/文字前必调，禁凭标题猜图。",
	"upsert_product_card_node":   "创建或更新商品卡(product)节点并同步卡库，回执含合规警告。传nodeId更新已有节点；新建必填images(1-5张画布已就绪商品图节点)。",
	"bridge_submit_job":          "向本地电脑派发受控创作任务（ComfyUI/RAG/剪映草稿/FFmpeg质检/本地MCP）。非auto模式需人工审批；跨机产物仅用inputArtifactIds与outputFilename，严禁传本机绝对路径或凭据。",
	"image_annotation_render":    "按归一化坐标(0..1)为画布image/panorama/character/product节点生成标注覆层PNG临时资源(不改画布、不扣费)，供编辑或对照引用。",
	"image_text_detect":          "校验画布image/panorama/character/product节点并准备图内文字识别契约(不改画布、不扣费)。须配合canvas_inspect_image看图，禁凭本工具猜文字。",
	"generate_audio":             "创建音频节点并提交生成。prompt为朗读文本，instructions为音色/演绎说明；sourceNodeIds仅放真实直接来源(独立生成传[])；传nodeId可复用未完成/失败节点重试。",
	"media_batch_control":        "控制已批准媒体批次：continue(试跑后放行其余)、retry(额度内重跑指定项)、cancel(取消未提交项)、status(查进度)。items中index与nodeId二选一。",
	"anchor_card_search":         "检索用户跨画布角色卡/商品卡库(kind=character|product|all)；传cardId精确读单卡完整定义。策划或建新卡前优先调用以复用。",
	"generate_image":             "创建图片节点并提交生成。sourceNodeIds仅放真实直接来源(独立生成传[])，图片按序编号为图片1、图片2；传已有未完成/失败节点nodeId可复用重试。",
	"edit_image":                 "创建图片编辑节点并提交编辑。sourceNodeIds必填至少1个真实图片来源节点并按序编号；传已有未完成/失败节点nodeId可复用重试。",
}

var (
	// archtest:immutable 只读正则：识别仅限某模式/类型的字段说明，提取为极简标签。
	slimModeOnlyRe = regexp.MustCompile(`仅\s*([a-zA-Z]+)`)
	// archtest:immutable 只读正则：用于识别必须保留的硬约束/排他/安全提示。
	slimRuleKeepRe = regexp.MustCompile(`严禁|禁止|二选一|不会连|不建入边|0-based|试跑|新建时必填|同步卡库`)
	// archtest:immutable 只读正则：剥离参数描述中冗长的括号举例与“可选：”前缀。
	slimOptionalPrefixRe = regexp.MustCompile(`^可选[（(]?[^）)：:]*[）)]?[：:]\s*`)
	slimExampleParenRe   = regexp.MustCompile(`[（(](?:如|例如|最多|默认|1\s*[到–-]\s*[0-9]+|[0-9]+\s*[到–-]\s*[0-9]+)[^）)]*[）)]`)
	slimExampleTailRe    = regexp.MustCompile(`[，,]\s*例如[：:].*$`)
)

// SlimToolDescription 返回面向模型推理态的精简工具描述；
// 命中 Top 15 重度工具时返回高信噪比精简指令，其余工具原样返回。
func SlimToolDescription(name, fullDesc string) string {
	trimmed := strings.TrimSpace(name)
	if slim, ok := slimToolDescriptions[trimmed]; ok {
		return slim
	}
	return fullDesc
}

// SlimStepTools 对发往上游 LLM 的 OpenAI function tool 列表做不可变深拷贝与瘦身：
//   - 替换 function.description 为 SlimToolDescription；
//   - 递归清理 function.parameters 中纯属重复字段名/无硬约束的冗长 description，
//     同时 100% 保留 type/enum/required/minimum/maximum/minItems/maxItems/minLength/maxLength/additionalProperties 等全部校验约束。
//
// 该函数绝不修改入参原切片或其嵌套 map/slice，确保 ExposedToolSchemas 持有的完整契约不受影响。
func SlimStepTools(items []map[string]any) []map[string]any {
	if len(items) == 0 {
		return items
	}
	out := make([]map[string]any, len(items))
	for i, item := range items {
		out[i] = slimOpenAIToolItem(item)
	}
	return out
}

func slimOpenAIToolItem(item map[string]any) map[string]any {
	if item == nil {
		return nil
	}
	cloned := make(map[string]any, len(item))
	for k, v := range item {
		if k == "function" {
			if fn, ok := v.(map[string]any); ok && fn != nil {
				cloned[k] = slimOpenAIFunction(fn)
				continue
			}
		}
		cloned[k] = deepCloneAny(v)
	}
	return cloned
}

func slimOpenAIFunction(fn map[string]any) map[string]any {
	name, _ := fn["name"].(string)
	cloned := make(map[string]any, len(fn))
	for k, v := range fn {
		switch k {
		case "description":
			if desc, ok := v.(string); ok {
				cloned[k] = SlimToolDescription(name, desc)
			} else {
				cloned[k] = deepCloneAny(v)
			}
		case "parameters":
			if params, ok := v.(map[string]any); ok && params != nil {
				cloned[k] = slimSchemaNode(params, false)
			} else {
				cloned[k] = deepCloneAny(v)
			}
		default:
			cloned[k] = deepCloneAny(v)
		}
	}
	return cloned
}

// slimSchemaNode 递归深拷贝 JSON Schema 节点，并按需裁剪纯冗余的 description 文本，
// 绝不删改任何结构字段（type/enum/required/数值与长度边界/additionalProperties）。
func slimSchemaNode(node map[string]any, isProperty bool) map[string]any {
	if node == nil {
		return nil
	}
	out := make(map[string]any, len(node))
	for k, v := range node {
		switch k {
		case "description":
			if !isProperty {
				// 顶层 schema 很少带 description，若存在同样做冗余检查。
				if desc, ok := v.(string); ok {
					if kept := slimParamDescription(desc); kept != "" {
						out[k] = kept
					}
				}
				continue
			}
			if desc, ok := v.(string); ok {
				if kept := slimParamDescription(desc); kept != "" {
					out[k] = kept
				}
			}
		case "properties":
			if props, ok := v.(map[string]any); ok && props != nil {
				nextProps := make(map[string]any, len(props))
				for propName, propVal := range props {
					if propSchema, ok := propVal.(map[string]any); ok && propSchema != nil {
						nextProps[propName] = slimSchemaNode(propSchema, true)
					} else {
						nextProps[propName] = deepCloneAny(propVal)
					}
				}
				out[k] = nextProps
			} else {
				out[k] = deepCloneAny(v)
			}
		case "items":
			if itemSchema, ok := v.(map[string]any); ok && itemSchema != nil {
				out[k] = slimSchemaNode(itemSchema, false)
			} else {
				out[k] = deepCloneAny(v)
			}
		case "oneOf", "anyOf", "allOf":
			if list, ok := v.([]any); ok {
				nextList := make([]any, len(list))
				for i, elem := range list {
					if elemMap, ok := elem.(map[string]any); ok && elemMap != nil {
						nextList[i] = slimSchemaNode(elemMap, false)
					} else {
						nextList[i] = deepCloneAny(elem)
					}
				}
				out[k] = nextList
			} else {
				out[k] = deepCloneAny(v)
			}
		default:
			out[k] = deepCloneAny(v)
		}
	}
	return out
}

// slimParamDescription 保留包含硬约束/模式限定/排他规则的关键提示，移除纯重复字段名或类型范围的冗长说明。
func slimParamDescription(desc string) string {
	trimmed := strings.TrimSpace(desc)
	if trimmed == "" {
		return ""
	}
	if m := slimModeOnlyRe.FindStringSubmatch(trimmed); len(m) == 2 && !slimRuleKeepRe.MatchString(trimmed) {
		return "仅" + m[1]
	}
	if !slimRuleKeepRe.MatchString(trimmed) {
		return ""
	}
	compact := slimOptionalPrefixRe.ReplaceAllString(trimmed, "")
	compact = slimExampleParenRe.ReplaceAllString(compact, "")
	compact = slimExampleTailRe.ReplaceAllString(compact, "")
	compact = strings.TrimSpace(strings.TrimRight(compact, "。；;"))
	return compact
}

func deepCloneAny(v any) any {
	switch typed := v.(type) {
	case map[string]any:
		if typed == nil {
			return nil
		}
		out := make(map[string]any, len(typed))
		for k, val := range typed {
			out[k] = deepCloneAny(val)
		}
		return out
	case []any:
		if typed == nil {
			return nil
		}
		out := make([]any, len(typed))
		for i, val := range typed {
			out[i] = deepCloneAny(val)
		}
		return out
	case []string:
		if typed == nil {
			return nil
		}
		out := make([]string, len(typed))
		copy(out, typed)
		return out
	default:
		return v
	}
}
