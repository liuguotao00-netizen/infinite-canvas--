package repository

import (
	"errors"
	admindto "mfncanvas/internal/modules/admin/dto"
	adminmodel "mfncanvas/internal/modules/admin/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (store *Store) PluginPlatformState(pluginID string) (*admindto.PluginPlatformState, error) {
	db := store.DB()
	var state adminmodel.PluginPlatformState
	if err := db.First(&state, "plugin_id = ?", pluginID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	dto := admindto.PluginPlatformState(state)
	return &dto, nil
}

// PluginPlatformStates 批量读取平台状态，避免按插件逐个查询（N+1）。
func (store *Store) PluginPlatformStates(pluginIDs []string) (map[string]*admindto.PluginPlatformState, error) {
	result := make(map[string]*admindto.PluginPlatformState, len(pluginIDs))
	if len(pluginIDs) == 0 {
		return result, nil
	}
	var rows []adminmodel.PluginPlatformState
	if err := store.DB().Where("plugin_id IN ?", pluginIDs).Find(&rows).Error; err != nil {
		return nil, err
	}
	for index := range rows {
		dto := admindto.PluginPlatformState(rows[index])
		result[dto.PluginID] = &dto
	}
	return result, nil
}

// UserPluginStates 批量读取某用户的插件启用状态。
func (store *Store) UserPluginStates(userID string, pluginIDs []string) (map[string]*adminmodel.UserPluginState, error) {
	result := make(map[string]*adminmodel.UserPluginState, len(pluginIDs))
	if len(pluginIDs) == 0 {
		return result, nil
	}
	var rows []adminmodel.UserPluginState
	if err := store.DB().Where("user_id = ? AND plugin_id IN ?", userID, pluginIDs).Find(&rows).Error; err != nil {
		return nil, err
	}
	for index := range rows {
		result[rows[index].PluginID] = &rows[index]
	}
	return result, nil
}

func (store *Store) SavePluginPlatformState(state *admindto.PluginPlatformState) error {
	db := store.DB()
	row := adminmodel.PluginPlatformState(*state)
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "plugin_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"available", "updated_by", "updated_at"}),
	}).Create(&row).Error
}

func (store *Store) DeletePluginPlatformState(pluginID string) error {
	db := store.DB()
	return db.Delete(&adminmodel.PluginPlatformState{}, "plugin_id = ?", pluginID).Error
}

func (store *Store) UserPluginState(userID string, pluginID string) (*adminmodel.UserPluginState, error) {
	db := store.DB()
	var state adminmodel.UserPluginState
	if err := db.First(&state, "user_id = ? AND plugin_id = ?", userID, pluginID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &state, nil
}

func (store *Store) SaveUserPluginState(state *adminmodel.UserPluginState) error {
	db := store.DB()
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "plugin_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"enabled", "updated_at"}),
	}).Create(state).Error
}

func (store *Store) DeleteUserPluginStates(pluginID string) error {
	db := store.DB()
	return db.Delete(&adminmodel.UserPluginState{}, "plugin_id = ?", pluginID).Error
}

func (store *Store) EnabledPluginUserCounts() (map[string]int64, error) {
	db := store.DB()
	type countRow struct {
		PluginID string
		Count    int64
	}
	var rows []countRow
	if err := db.Model(&adminmodel.UserPluginState{}).
		Select("plugin_id, COUNT(*) AS count").
		Where("enabled = ?", true).
		Group("plugin_id").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	result := make(map[string]int64, len(rows))
	for _, row := range rows {
		result[row.PluginID] = row.Count
	}
	return result, nil
}
