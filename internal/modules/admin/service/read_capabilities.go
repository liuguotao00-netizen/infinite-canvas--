package service

import (
	admindto "mfncanvas/internal/modules/admin/dto"
	adminrepository "mfncanvas/internal/modules/admin/repository"

	"gorm.io/gorm"
)

func SavePluginPlatformState(store *gorm.DB, state *admindto.PluginPlatformState) error {
	return adminrepository.NewStore(store).SavePluginPlatformState(state)
}

func ToolForUser(store *gorm.DB, userID string, toolID int64) (admindto.Tool, error) {
	return adminrepository.NewStore(store).ToolForUser(userID, toolID)
}

// SeedBundledPluginPlatformStates 为官方 bundled 插件写入平台可用种子（装配层启动用例）。
func SeedBundledPluginPlatformStates(store *gorm.DB) error {
	return adminrepository.SeedBundledPluginPlatformStates(store)
}
