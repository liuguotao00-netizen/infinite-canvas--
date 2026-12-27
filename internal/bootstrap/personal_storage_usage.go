package bootstrap

import (
	"fmt"

	canvas "mfncanvas/internal/modules/canvas/service"
	generation "mfncanvas/internal/modules/generation/service"
	logs "mfncanvas/internal/modules/logs/service"
	storage "mfncanvas/internal/modules/storage/service"
	users "mfncanvas/internal/modules/users/service"

	"gorm.io/gorm"
)

// personalStorageUsage 组合各域只读用量。查询失败显式返回，禁止把失败当成 0。
// 可见历史任务 = 本账号 AND execution_kind != agent_draft AND user_hidden_at IS NULL；
// 任务本体字节由 generation 汇总可见任务与独立图片/视频历史，日志字节由 logs 提供。
func personalStorageUsage(db *gorm.DB, userID string) (storage.StructuredUsage, error) {
	canvasBytes, canvasCount, err := canvas.CanvasStorageUsage(db, userID)
	if err != nil {
		return storage.StructuredUsage{}, fmt.Errorf("画布用量查询失败: %w", err)
	}
	assetBytes, assetCount, err := users.AssetStorageUsage(db, userID)
	if err != nil {
		return storage.StructuredUsage{}, fmt.Errorf("素材用量查询失败: %w", err)
	}
	taskBytes, taskCount, err := generation.TaskStorageUsageChecked(db, userID)
	if err != nil {
		return storage.StructuredUsage{}, fmt.Errorf("任务用量查询失败: %w", err)
	}
	logBytes, err := logs.SumUserAPICallLogBytes(db, userID)
	if err != nil {
		return storage.StructuredUsage{}, fmt.Errorf("请求日志字节查询失败: %w", err)
	}
	return storage.StructuredUsage{
		CanvasBytes: canvasBytes,
		CanvasCount: canvasCount,
		AssetBytes:  assetBytes,
		AssetCount:  assetCount,
		TaskBytes:   taskBytes + logBytes,
		TaskCount:   taskCount,
	}, nil
}
