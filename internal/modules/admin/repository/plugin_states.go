package repository

import (
	"errors"
	admindto "mfncanvas/internal/modules/admin/dto"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (store *Store) PluginPlatformState(pluginID string) (*admindto.PluginPlatformState, error) {
	db := store.DB()
	var state admindto.PluginPlatformState
	if err := db.First(&state, "plugin_id = ?", pluginID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &state, nil
}

func (store *Store) SavePluginPlatformState(state *admindto.PluginPlatformState) error {
	db := store.DB()
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "plugin_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"available", "updated_by", "updated_at"}),
	}).Create(state).Error
}

func (store *Store) DeletePluginPlatformState(pluginID string) error {
	db := store.DB()
	return db.Delete(&admindto.PluginPlatformState{}, "plugin_id = ?", pluginID).Error
}

func (store *Store) UserPluginState(userID string, pluginID string) (*admindto.UserPluginState, error) {
	db := store.DB()
	var state admindto.UserPluginState
	if err := db.First(&state, "user_id = ? AND plugin_id = ?", userID, pluginID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &state, nil
}

func (store *Store) SaveUserPluginState(state *admindto.UserPluginState) error {
	db := store.DB()
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "plugin_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"enabled", "updated_at"}),
	}).Create(state).Error
}

func (store *Store) DeleteUserPluginStates(pluginID string) error {
	db := store.DB()
	return db.Delete(&admindto.UserPluginState{}, "plugin_id = ?", pluginID).Error
}

func (store *Store) EnabledPluginUserCounts() (map[string]int64, error) {
	db := store.DB()
	type countRow struct {
		PluginID string
		Count    int64
	}
	var rows []countRow
	if err := db.Model(&admindto.UserPluginState{}).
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
