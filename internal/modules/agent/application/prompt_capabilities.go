package application

import (
	"strings"

	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/shared/canvascap"
)

// canvasCapabilitiesPromptSection 构造从 canvascap.BuiltinRegistry() 权威单源派生的节点能力提示段，
// 让模型在每轮推理中显式感知节点用途、默认尺寸、连线边界、角色卡变体保护及注册表指纹。
func canvasCapabilitiesPromptSection() promptSection {
	summary := strings.TrimSpace(canvascap.BuiltinRegistry().PromptSummary())
	if summary == "" {
		return promptSection{}
	}
	return promptSection{
		Category: agentservice.ContextCategorySystemPrompt,
		Text:     "\n【画布节点权威能力规范】\n" + summary + "\n",
	}
}
