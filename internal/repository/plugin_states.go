package repository

import (
	"errors"

	"mfncanvas/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func PluginPlatformState(pluginID string) (*model.PluginPlatformState, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var state model.PluginPlatformState
	if err := db.First(&state, "plugin_id = ?", pluginID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &state, nil
}

func PluginPlatformStates() ([]model.PluginPlatformState, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var states []model.PluginPlatformState
	err = db.Order("plugin_id asc").Find(&states).Error
	return states, err
}

func SavePluginPlatformState(state *model.PluginPlatformState) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "plugin_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"available", "updated_by", "updated_at"}),
	}).Create(state).Error
}

func DeletePluginPlatformState(pluginID string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Delete(&model.PluginPlatformState{}, "plugin_id = ?", pluginID).Error
}

func UserPluginState(userID string, pluginID string) (*model.UserPluginState, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var state model.UserPluginState
	if err := db.First(&state, "user_id = ? AND plugin_id = ?", userID, pluginID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &state, nil
}

func UserPluginStates(userID string) ([]model.UserPluginState, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var states []model.UserPluginState
	err = db.Where("user_id = ?", userID).Order("plugin_id asc").Find(&states).Error
	return states, err
}

func SaveUserPluginState(state *model.UserPluginState) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "plugin_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"enabled", "updated_at"}),
	}).Create(state).Error
}

func DeleteUserPluginStates(pluginID string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Delete(&model.UserPluginState{}, "plugin_id = ?", pluginID).Error
}

func EnabledPluginUserCounts() (map[string]int64, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	type countRow struct {
		PluginID string
		Count    int64
	}
	var rows []countRow
	if err := db.Model(&model.UserPluginState{}).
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