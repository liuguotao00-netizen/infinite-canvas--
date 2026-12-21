package service

import (
	"encoding/json"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/settings/repository"
)

// ClearBridgeConfig 在系统私有配置中清理指定 Bridge 引用，事务由调用方传入。
func ClearBridgeConfig(tx *gorm.DB, ownerID, id string, edit func([]byte, string, string) (json.RawMessage, bool, error)) error {
	return repository.EditBridgeConfig(tx, ownerID, id, edit)
}
