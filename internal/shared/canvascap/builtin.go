package canvascap

import "sync"

// SetVersion 是当前画布能力描述器集合的语义版本号，随节点规格或连线规则变更递增。
const SetVersion = "canvas-capabilities/v1"

var (
	builtinOnce sync.Once
	// archtest:immutable 内置只读画布节点能力注册表，启动后仅由 builtinOnce 一次性初始化，所有导出方法均不修改内部状态。
	builtinRegistry *Registry
)

// BuiltinRegistry 返回本仓库唯一权威的内置画布节点能力注册表（13 基础节点）。
func BuiltinRegistry() *Registry {
	builtinOnce.Do(func() {
		reg, err := NewRegistry(builtinDescriptors()...)
		if err != nil {
			panic("canvascap: invalid builtin registry: " + err.Error())
		}
		builtinRegistry = reg
	})
	return builtinRegistry
}

func baseGeometryPatchFields() map[string]PatchField {
	return map[string]PatchField{
		"title": {
			Path:        "title",
			Kind:        "string",
			Label:       "标题",
			Order:       1,
			Description: "节点显示标题",
			MaxRunes:    200,
		},
		"position.x": {
			Path:        "position.x",
			Kind:        "number",
			Label:       "水平坐标",
			Order:       2,
			Description: "节点左上角 X 世界坐标",
			Limit:       MaxNodeCoordLimit,
		},
		"position.y": {
			Path:        "position.y",
			Kind:        "number",
			Label:       "垂直坐标",
			Order:       3,
			Description: "节点左上角 Y 世界坐标",
			Limit:       MaxNodeCoordLimit,
		},
		"width": {
			Path:        "width",
			Kind:        "number",
			Label:       "宽度",
			Order:       4,
			Description: "节点宽度（世界坐标正数）",
			Limit:       MaxNodeCoordLimit,
			Positive:    true,
		},
		"height": {
			Path:        "height",
			Kind:        "number",
			Label:       "高度",
			Order:       5,
			Description: "节点高度（世界坐标正数）",
			Limit:       MaxNodeCoordLimit,
			Positive:    true,
		},
	}
}

func mergePatchFields(extra ...PatchField) map[string]PatchField {
	out := baseGeometryPatchFields()
	for _, field := range extra {
		out[field.Path] = field
	}
	return out
}

func builtinDescriptors() []Descriptor {
	promptField := PatchField{
		Path:        "metadata.prompt",
		Kind:        "string",
		Label:       "提示词",
		Order:       10,
		Description: "用于生成或引导内容的提示词",
		MaxRunes:    20000,
	}
	return []Descriptor{
		{
			Type:           "image",
			Version:        SetVersion,
			Label:          "图片",
			Purpose:        "承载上传图片或文生图/图生图结果，并作为视觉参考输入下游节点",
			GoodFor:        []string{"文生图与图生图产物展示", "为图片/视频/导演台提供视觉参考"},
			NotIdealFor:    []string{"长篇纯文本编辑", "音频或视频直接输入"},
			Actions:        []string{"create", "update", "connect", "generate"},
			DefaultWidth:   420,
			DefaultHeight:  236,
			InputKind:      "image",
			GenerationMode: "image",
			Connection: ConnectionPolicy{
				CanSource:          true,
				CanTarget:          true,
				CanReference:       true,
				RejectedInputKinds: []string{"video", "audio"},
			},
			CanUpdate:   true,
			PatchFields: mergePatchFields(promptField),
		},
		{
			Type:           "panorama",
			Version:        SetVersion,
			Label:          "全景图",
			Purpose:        "承载 2:1 球形全景图生成结果与展示，语义与图片节点同属视觉输入",
			GoodFor:        []string{"文生全景与图生全景", "360 度场景预览及下游视觉参考"},
			NotIdealFor:    []string{"普通非全景裁切图", "视频或音频输入"},
			Actions:        []string{"create", "update", "connect", "generate"},
			DefaultWidth:   340,
			DefaultHeight:  170,
			InputKind:      "image",
			GenerationMode: "image",
			Connection: ConnectionPolicy{
				CanSource:          true,
				CanTarget:          true,
				CanReference:       true,
				RejectedInputKinds: []string{"video", "audio"},
			},
			CanUpdate:   true,
			PatchFields: mergePatchFields(promptField),
		},
		{
			Type:           "text",
			Version:        SetVersion,
			Label:          "文本",
			Purpose:        "承载脚本、提示词、大纲与说明文案，可作为任意下游生成节点的文本输入",
			GoodFor:        []string{"提示词与脚本撰写", "多模态理解与文本生成"},
			NotIdealFor:    []string{"音频直接作为输入参考"},
			Actions:        []string{"create", "update", "connect", "generate"},
			DefaultWidth:   340,
			DefaultHeight:  240,
			InputKind:      "text",
			GenerationMode: "text",
			Connection: ConnectionPolicy{
				CanSource:          true,
				CanTarget:          true,
				CanReference:       true,
				RejectedInputKinds: []string{"audio"},
			},
			CanUpdate: true,
			PatchFields: mergePatchFields(
				PatchField{
					Path:        "metadata.content",
					Kind:        "string",
					Label:       "正文",
					Order:       10,
					Description: "文本节点正文内容",
					MaxRunes:    100000,
				},
				PatchField{
					Path:        "metadata.prompt",
					Kind:        "string",
					Label:       "提示词",
					Order:       11,
					Description: "文本生成提示词",
					MaxRunes:    20000,
				},
				PatchField{
					Path:        "metadata.fontSize",
					Kind:        "number",
					Label:       "字号",
					Order:       12,
					Description: "文本节点字号",
					Limit:       256,
					Positive:    true,
				},
			),
		},
		{
			Type:           "config",
			Version:        SetVersion,
			Label:          "生成配置",
			Purpose:        "集中声明模型、尺寸、数量与参考输入顺序，驱动下游批量生成",
			GoodFor:        []string{"复用统一生成参数", "编排多路参考输入顺序"},
			NotIdealFor:    []string{"与另一配置节点串联"},
			Actions:        []string{"create", "update", "connect"},
			DefaultWidth:   440,
			DefaultHeight:  240,
			InputKind:      "config",
			GenerationMode: "image",
			Connection: ConnectionPolicy{
				CanSource:          true,
				CanTarget:          true,
				CanReference:       false,
				RejectedInputKinds: []string{"config"},
			},
			CanUpdate: true,
			PatchFields: mergePatchFields(
				promptField,
				PatchField{
					Path:        "metadata.content",
					Kind:        "string",
					Label:       "配置提示内容",
					Order:       11,
					Description: "生成配置默认提示词内容",
					MaxRunes:    20000,
				},
				PatchField{
					Path:        "metadata.generationMode",
					Kind:        "enum",
					Label:       "生成模式",
					Order:       12,
					Description: "配置节点绑定的生成类型",
					EnumValues:  []string{"image", "video", "audio", "text"},
				},
			),
		},
		{
			Type:           "video",
			Version:        SetVersion,
			Label:          "视频",
			Purpose:        "承载上传视频或文生视频/图生视频/音视频参考生成结果",
			GoodFor:        []string{"首尾帧与多参考图生视频", "视频预览与二次延续生成"},
			Actions:        []string{"create", "update", "connect", "generate"},
			DefaultWidth:   420,
			DefaultHeight:  236,
			InputKind:      "video",
			GenerationMode: "video",
			Connection: ConnectionPolicy{
				CanSource:    true,
				CanTarget:    true,
				CanReference: true,
			},
			CanUpdate:   true,
			PatchFields: mergePatchFields(promptField),
		},
		{
			Type:           "audio",
			Version:        SetVersion,
			Label:          "音频",
			Purpose:        "承载配音、旁白、音效或音乐参考资源",
			GoodFor:        []string{"语音合成与音乐生成", "为视频节点提供音频参考"},
			NotIdealFor:    []string{"接入视频作为参考输入"},
			Actions:        []string{"create", "update", "connect", "generate"},
			DefaultWidth:   340,
			DefaultHeight:  160,
			InputKind:      "audio",
			GenerationMode: "audio",
			Connection: ConnectionPolicy{
				CanSource:          true,
				CanTarget:          true,
				CanReference:       true,
				RejectedInputKinds: []string{"video", "product"},
			},
			CanUpdate:   true,
			PatchFields: mergePatchFields(promptField),
		},
		{
			Type:          "colorgrade",
			Version:       SetVersion,
			Label:         "调色",
			Purpose:       "吃上游图片做非破坏性实时调色预览（亮度/对比度/饱和度/色相），下游生成时自动烘焙为视觉参考",
			GoodFor:       []string{"实时调节图片色调与光影对比", "零上传非破坏性连线给下游生图/生视频"},
			NotIdealFor:   []string{"接收视频或音频输入"},
			Actions:       []string{"create", "update", "connect"},
			DefaultWidth:  320,
			DefaultHeight: 340,
			InputKind:     "image",
			Connection: ConnectionPolicy{
				CanSource:          true,
				CanTarget:          true,
				CanReference:       true,
				RejectedInputKinds: []string{"video", "audio"},
			},
			CanUpdate:   true,
			PatchFields: baseGeometryPatchFields(),
		},
		{
			Type:          "media-conversion",
			Version:       SetVersion,
			Label:         "图像预处理",
			Purpose:       "在浏览器本地将上游图片转换为灰度图、Canny 边缘线稿、反色线稿或 Sobel 素描底图，供下游控图生成",
			GoodFor:       []string{"本地离线提取线稿与边缘轮廓", "为图生图/视频提供结构控制底图"},
			NotIdealFor:   []string{"接收视频或音频输入"},
			Actions:       []string{"create", "update", "connect"},
			DefaultWidth:  340,
			DefaultHeight: 320,
			InputKind:     "image",
			Connection: ConnectionPolicy{
				CanSource:          true,
				CanTarget:          true,
				CanReference:       true,
				RejectedInputKinds: []string{"video", "audio"},
			},
			CanUpdate:   true,
			PatchFields: baseGeometryPatchFields(),
		},
		{
			Type:          "director",
			Version:       SetVersion,
			Label:         "导演台",
			Purpose:       "3D 场景、角色与机位控制节点，仅接收图片、全景图、角色卡或商品卡视觉输入，支持输出连接到图片、全景图或视频节点",
			GoodFor:       []string{"多机位构图控制", "输出视觉参考图或导演台视频"},
			NotIdealFor:   []string{"接收非视觉输入或输出到文本/音频/配置/分组节点"},
			Actions:       []string{"create", "update", "connect"},
			DefaultWidth:  360,
			DefaultHeight: 320,
			InputKind:     "director",
			Connection: ConnectionPolicy{
				CanSource:          true,
				CanTarget:          true,
				CanReference:       true,
				AcceptedInputKinds: []string{"image", "character", "product"},
			},
			CanUpdate:   true,
			PatchFields: mergePatchFields(promptField),
		},
		{
			Type:          "group",
			Version:       SetVersion,
			Label:         "组",
			Purpose:       "用于组织、归纳与折叠画布区域的容器节点，不参与任何连线",
			GoodFor:       []string{"分镜/阶段区域归纳", "批量移动与折叠管理"},
			NotIdealFor:   []string{"作为生成输入或输出连线端点"},
			Actions:       []string{"create", "update"},
			DefaultWidth:  760,
			DefaultHeight: 480,
			InputKind:     "group",
			Connection: ConnectionPolicy{
				CanSource:    false,
				CanTarget:    false,
				CanReference: false,
			},
			CanUpdate: true,
			PatchFields: mergePatchFields(
				PatchField{
					Path:        "metadata.collapsed",
					Kind:        "bool",
					Label:       "折叠状态",
					Order:       10,
					Description: "分组节点是否折叠隐藏内部节点",
				},
				PatchField{
					Path:        "metadata.accentColor",
					Kind:        "enum",
					Label:       "分组颜色",
					Order:       11,
					Description: "分组主题色标识（与前端 7 色语义背板严格一致）",
					EnumValues:  []string{"blue", "green", "violet", "amber", "rose", "teal", "slate"},
				},
				PatchField{
					Path:        "metadata.expandedHeight",
					Kind:        "number",
					Label:       "展开高度",
					Order:       12,
					Description: "分组节点折叠前保存的展开高度（世界坐标正数）",
					Limit:       MaxNodeCoordLimit,
					Positive:    true,
				},
				PatchField{
					Path:        "metadata.groupKind",
					Kind:        "enum",
					Label:       "容器形态",
					Order:       13,
					Description: "分组容器形态：frame 为区域画框，stack 为紧凑卡叠",
					EnumValues:  []string{"frame", "stack"},
				},
			),
		},
		{
			Type:          "note",
			Version:       SetVersion,
			Label:         "便笺",
			Purpose:       "用于画布批注、灵感记录与分镜备注的轻量便笺节点，不参与连线与模型生成",
			GoodFor:       []string{"随手记录想法、审稿批注与分镜说明", "画布分区标题与协作提醒"},
			NotIdealFor:   []string{"作为生成输入或输出连线端点"},
			Actions:       []string{"create", "update"},
			DefaultWidth:  260,
			DefaultHeight: 220,
			InputKind:     "note",
			Connection: ConnectionPolicy{
				CanSource:    false,
				CanTarget:    false,
				CanReference: false,
			},
			CanUpdate: true,
			PatchFields: mergePatchFields(
				PatchField{
					Path:        "metadata.content",
					Kind:        "string",
					Label:       "便笺正文",
					Order:       10,
					Description: "便笺节点正文内容",
					MaxRunes:    10000,
				},
				PatchField{
					Path:        "metadata.accentColor",
					Kind:        "enum",
					Label:       "便笺颜色",
					Order:       11,
					Description: "便笺纸感主题色（复用 7 色语义色板，默认 amber）",
					EnumValues:  []string{"blue", "green", "violet", "amber", "rose", "teal", "slate"},
				},
				PatchField{
					Path:        "metadata.fontSize",
					Kind:        "number",
					Label:       "字号",
					Order:       12,
					Description: "便笺正文字号",
					Limit:       128,
					Positive:    true,
				},
			),
		},
		{
			Type:          "character",
			Version:       SetVersion,
			Label:         "角色卡",
			Purpose:       "承载跨画布角色/模特档案、多套服装定妆照与音色绑定，作为图文复合锚点输出到下游图片/全景/视频/导演台/文本/音频节点",
			GoodFor:       []string{"跨分镜保持角色外貌、服装与音色一致", "换装切图后直接注入下游视觉生成"},
			NotIdealFor:   []string{"作为连线目标接收其他节点输入"},
			Actions:       []string{"create", "update", "connect"},
			DefaultWidth:  280,
			DefaultHeight: 360,
			InputKind:     "character",
			Connection: ConnectionPolicy{
				CanSource:    true,
				CanTarget:    false,
				CanReference: true,
			},
			CanUpdate:   true,
			PatchFields: baseGeometryPatchFields(),
		},
		{
			Type:          "product",
			Version:       SetVersion,
			Label:         "商品卡",
			Purpose:       "承载跨画布商品/SKU 多角度实拍图（含透明抠图主体）、外观视觉锚点、已核对规格、核心卖点与禁编造约束，作为图文复合锚点输出到下游生成节点",
			GoodFor:       []string{"电商商品图/带货视频一致性锁图与锁外观", "多角度实拍勾选与禁编造约束控制"},
			NotIdealFor:   []string{"作为连线目标接收其他节点输入", "直接接入音频节点"},
			Actions:       []string{"create", "update", "connect"},
			DefaultWidth:  280,
			DefaultHeight: 360,
			InputKind:     "product",
			Connection: ConnectionPolicy{
				CanSource:    true,
				CanTarget:    false,
				CanReference: true,
			},
			CanUpdate:   true,
			PatchFields: baseGeometryPatchFields(),
		},
	}
}
