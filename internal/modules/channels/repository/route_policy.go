package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	channelsmodel "mfncanvas/internal/modules/channels/model"
)

// DefaultRoutePolicyRowID 是 channel_route_policies 单行策略记录的固定主键。
const DefaultRoutePolicyRowID = "default"

// RoutePolicyRecord 是渠道路由与巡检策略表行的读写投影（避免向上层泄露 GORM 实体类型）。
type RoutePolicyRecord struct {
	PolicyJSON       string
	UpdatedBy        string
	LastMonitorRunAt *time.Time
	UpdatedAt        time.Time
}

// GetRoutePolicy 读取当前持久化的渠道路由与巡检策略原文；未初始化时返回 found=false。
func (store *Store) GetRoutePolicy(ctx context.Context) (RoutePolicyRecord, bool, error) {
	if store == nil || store.db == nil {
		return RoutePolicyRecord{}, false, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var row channelsmodel.ChannelRoutePolicy
	err := store.db.WithContext(ctx).Where("id = ?", DefaultRoutePolicyRowID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return RoutePolicyRecord{}, false, nil
	}
	if err != nil {
		return RoutePolicyRecord{}, false, err
	}
	return RoutePolicyRecord{
		PolicyJSON:       row.PolicyJSON,
		UpdatedBy:        row.UpdatedBy,
		LastMonitorRunAt: row.LastMonitorRunAt,
		UpdatedAt:        row.UpdatedAt,
	}, true, nil
}

// GetRoutePolicyForUpdate 在事务内以 FOR UPDATE 行锁读取全局路由策略行，防止并发保存与巡检回写交叉覆写。
func (store *Store) GetRoutePolicyForUpdate(ctx context.Context) (RoutePolicyRecord, bool, error) {
	if store == nil || store.db == nil {
		return RoutePolicyRecord{}, false, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var row channelsmodel.ChannelRoutePolicy
	err := store.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ?", DefaultRoutePolicyRowID).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return RoutePolicyRecord{}, false, nil
	}
	if err != nil {
		return RoutePolicyRecord{}, false, err
	}
	return RoutePolicyRecord{
		PolicyJSON:       row.PolicyJSON,
		UpdatedBy:        row.UpdatedBy,
		LastMonitorRunAt: row.LastMonitorRunAt,
		UpdatedAt:        row.UpdatedAt,
	}, true, nil
}

// SaveRoutePolicy 幂等 upsert 渠道路由与巡检策略记录（保留既有最近巡检时间戳）。
func (store *Store) SaveRoutePolicy(ctx context.Context, policyJSON, actorID string, updatedAt time.Time) error {
	if store == nil || store.db == nil {
		return errors.New("数据库连接未初始化")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	row := channelsmodel.ChannelRoutePolicy{
		ID:         DefaultRoutePolicyRowID,
		PolicyJSON: strings.TrimSpace(policyJSON),
		UpdatedBy:  strings.TrimSpace(actorID),
		UpdatedAt:  updatedAt.UTC(),
	}
	return store.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"policy_json", "updated_by", "updated_at"}),
	}).Create(&row).Error
}

// TouchMonitorRunTimestamp 原子更新最近一次巡检的执行时间（行不存在时幂等补建默认行）。
func (store *Store) TouchMonitorRunTimestamp(ctx context.Context, monitorRunAt *time.Time, defaultPolicyJSON string) error {
	if store == nil || store.db == nil || monitorRunAt == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	now := time.Now().UTC()
	row := channelsmodel.ChannelRoutePolicy{
		ID:               DefaultRoutePolicyRowID,
		PolicyJSON:       strings.TrimSpace(defaultPolicyJSON),
		UpdatedBy:        "system:channel-monitor",
		LastMonitorRunAt: monitorRunAt,
		UpdatedAt:        now,
	}
	return store.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"last_monitor_run_at"}),
	}).Create(&row).Error
}
