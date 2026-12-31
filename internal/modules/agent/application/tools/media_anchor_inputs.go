package tools

import (
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/shared/anchorcard"
)

// preflightSourceTypesForNodes 计算 preflight_media 所需的有效来源媒体类型列表：
// 角色卡按激活造型图 +（视频/音频模式下）声音样本展开；商品卡按 1-5 张激活商品图展开，确保模型容量与计费档位预检精确一致。
func preflightSourceTypesForNodes(nodes []map[string]any, sourceIDs []string, mode string) ([]string, string) {
	sourceTypes := make([]string, 0, len(sourceIDs))
	for _, id := range sourceIDs {
		node := findNode(nodes, id)
		if node == nil {
			return nil, id
		}
		nodeType := nodeTypeOf(node)
		switch nodeType {
		case "character":
			if imgs := anchorcard.ActiveImages(node); len(imgs) > 0 {
				sourceTypes = append(sourceTypes, "image")
			}
			if mode == "video" || mode == "audio" {
				if _, hasVoice := anchorcard.VoiceSampleFromNode(node); hasVoice {
					sourceTypes = append(sourceTypes, "audio")
				}
			}
		case "product":
			for range anchorcard.ActiveImages(node) {
				sourceTypes = append(sourceTypes, "image")
			}
		default:
			sourceTypes = append(sourceTypes, nodeType)
		}
	}
	return sourceTypes, ""
}

// expandMediaSourcesWithAnchorCards 委托唯一单源 agentservice.ExpandMediaSourcesWithAnchorCards 展开来源节点。
func expandMediaSourcesWithAnchorCards(nodes []map[string]any, sourceIDs []string, mode string) (agentservice.ExpandedMediaSources, string) {
	return agentservice.ExpandMediaSourcesWithAnchorCards(nodes, sourceIDs, mode, nil)
}

// composePromptWithAnchorBlock 委托唯一单源 agentservice.ComposePromptWithAnchorBlock 拼接锚点卡锁定词。
func composePromptWithAnchorBlock(rawPrompt, anchorBlock string) string {
	return agentservice.ComposePromptWithAnchorBlock(rawPrompt, anchorBlock)
}
