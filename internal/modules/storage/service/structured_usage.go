package service

import "gorm.io/gorm"

// StructuredUsage 仅用于展示，配额准入仍在原事务内执行带错误检查的查询。
type StructuredUsage struct {
	CanvasBytes, CanvasCount int64
	AssetBytes, AssetCount   int64
	TaskBytes, TaskCount     int64
}

// UsageQuery 由装配层组合各领域的个人统计，透传当前连接及用户标识。
// 任一分区查询失败必须返回错误，禁止把失败伪装成 0。
type UsageQuery func(db *gorm.DB, userID string) (StructuredUsage, error)
