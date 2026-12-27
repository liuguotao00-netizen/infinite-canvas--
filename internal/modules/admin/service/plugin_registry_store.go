package service

import (
	"gorm.io/gorm"

	adminrepository "mfncanvas/internal/modules/admin/repository"
	"mfncanvas/internal/shared/pluginruntime"
)

// NewPluginRegistryStore 构造基于 PostgreSQL 的多实例插件注册表持久层实现，
// 供 bootstrap 注入 pluginruntime.Center，避免装配层直接导入 admin/repository。
func NewPluginRegistryStore(db *gorm.DB) pluginruntime.RegistryStore {
	return adminrepository.NewPluginRegistryStore(db)
}
