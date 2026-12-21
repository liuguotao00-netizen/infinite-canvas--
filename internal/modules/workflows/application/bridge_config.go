package application

import (
	"errors"

	"gorm.io/gorm"
)

// ClearBridgeConfig 清理系统或个人配置中引用的 Bridge 信息。
// 个人渠道已下线，个人配置中不再保存 Bridge 引用，保持幂等成功。
func (svc Service) ClearBridgeConfig(tx *gorm.DB, scope, ownerID, id string) error {
	switch scope {
	case "system":
		if svc.deps.ClearSystemBridgeConfig == nil {
			return errors.New("系统 Bridge 配置清理未初始化")
		}
		return svc.deps.ClearSystemBridgeConfig(tx, ownerID, id)
	case "personal":
		return nil
	default:
		return errors.New("Bridge 归属类型无效")
	}
}
