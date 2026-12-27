package service

import (
	adminrepository "mfncanvas/internal/modules/admin/repository"

	"gorm.io/gorm"
)

// SeedBundledPluginPlatformStates 为官方 bundled 插件写入平台可用种子（装配层启动用例）。
func SeedBundledPluginPlatformStates(store *gorm.DB) error {
	return adminrepository.SeedBundledPluginPlatformStates(store)
}
