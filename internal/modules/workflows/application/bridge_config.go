package application

import (
	"encoding/json"
	"errors"

	"gorm.io/gorm"

	workflowsrepository "mfncanvas/internal/modules/workflows/repository"
)

// ClearSystemBridgeConfig 在删除系统 Comfy Bridge 的同一事务内清理系统私有配置中残留的 bridgeId 引用。
func (svc Service) ClearSystemBridgeConfig(tx *gorm.DB, id string) error {
	if svc.deps.ClearSystemBridgeConfig == nil {
		return errors.New("系统 Bridge 配置清理未初始化")
	}
	return svc.deps.ClearSystemBridgeConfig(tx, id, func(raw []byte, bridgeID string) (json.RawMessage, bool, error) {
		return workflowsrepository.ClearComfyBridgeReference(raw, "channels", bridgeID)
	})
}
