package service

import (
	"encoding/json"

	workflowsrepository "mfncanvas/internal/modules/workflows/repository"
)

// ClearComfyBridgeReference 清理渠道配置中的 Comfy Bridge 引用（供 settings/users 配置清除回调使用）。
func ClearComfyBridgeReference(raw []byte, channelsKey, bridgeID string) (json.RawMessage, bool, error) {
	return workflowsrepository.ClearComfyBridgeReference(raw, channelsKey, bridgeID)
}
