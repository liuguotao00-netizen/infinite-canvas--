package repository

import (
	"encoding/json"
	workflowsmodel "mfncanvas/internal/modules/workflows/model"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (store *Store) SaveComfyBridge(bridge workflowsmodel.ComfyBridge) error {
	db := store.DB()
	return db.Create(&bridge).Error
}

func (store *Store) UpdateComfyBridgeHeartbeat(bridge workflowsmodel.ComfyBridge) error {
	db := store.DB()
	updated := db.Model(&workflowsmodel.ComfyBridge{}).Where("id = ? AND enabled = ?", bridge.ID, true).Updates(map[string]any{"last_seen_at": bridge.LastSeenAt, "capabilities_json": bridge.CapabilitiesJSON, "updated_at": bridge.UpdatedAt})
	if updated.Error != nil {
		return updated.Error
	}
	if updated.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (store *Store) ListComfyBridges(scope, ownerID string) ([]workflowsmodel.ComfyBridge, error) {
	db := store.DB()
	var err error
	var bridges []workflowsmodel.ComfyBridge
	err = db.Where("owner_scope = ? AND owner_id = ?", scope, ownerID).Order("created_at DESC").Limit(200).Find(&bridges).Error
	return bridges, err
}

func (store *Store) GetComfyBridge(id string) (workflowsmodel.ComfyBridge, error) {
	db := store.DB()
	var err error
	var bridge workflowsmodel.ComfyBridge
	err = db.First(&bridge, "id = ?", id).Error
	return bridge, err
}

func (store *Store) GetComfyBridgeByTokenHash(hash string) (workflowsmodel.ComfyBridge, error) {
	db := store.DB()
	var err error
	var bridge workflowsmodel.ComfyBridge
	err = db.First(&bridge, "token_hash = ? AND enabled = ?", hash, true).Error
	return bridge, err
}

func ClearComfyBridgeReference(raw []byte, channelsKey, bridgeID string) (json.RawMessage, bool, error) {
	if len(raw) == 0 {
		return raw, false, nil
	}
	var data map[string]json.RawMessage
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, false, err
	}
	rawChannels, ok := data[channelsKey]
	if !ok {
		return raw, false, nil
	}
	var channels []map[string]json.RawMessage
	if err := json.Unmarshal(rawChannels, &channels); err != nil {
		return nil, false, err
	}
	changed := false
	for _, channel := range channels {
		var currentBridgeID string
		_ = json.Unmarshal(channel["bridgeId"], &currentBridgeID)
		if currentBridgeID != "" && currentBridgeID == bridgeID {
			delete(channel, "bridgeId")
			changed = true
		}
	}
	if !changed {
		return raw, false, nil
	}
	encodedChannels, err := json.Marshal(channels)
	if err != nil {
		return nil, false, err
	}
	data[channelsKey] = encodedChannels
	encoded, err := json.Marshal(data)
	return encoded, true, err
}

func (store *Store) DeleteComfyBridge(clear func(*gorm.DB, string, string, string) error, id, scope, ownerID string) ([]string, error) {
	db := store.DB()
	var err error
	var taskIDs []string
	now := time.Now()
	err = db.Transaction(func(tx *gorm.DB) error {
		deleted := tx.Where("id = ? AND owner_scope = ? AND owner_id = ?", id, scope, ownerID).Delete(&workflowsmodel.ComfyBridge{})
		if deleted.Error != nil {
			return deleted.Error
		}
		if deleted.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		if err := clear(tx, scope, ownerID, id); err != nil {
			return err
		}
		activeStatuses := []string{"pending", "claimed"}
		var requests []workflowsmodel.ComfyBridgeRequest
		if err := tx.Model(&workflowsmodel.ComfyBridgeRequest{}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id", "task_id").
			Where("bridge_id = ? AND status IN ?", id, activeStatuses).
			Find(&requests).Error; err != nil {
			return err
		}
		inspectIDs := make([]string, 0)
		for _, request := range requests {
			taskIDs = append(taskIDs, request.TaskID)
			if request.TaskID == "" {
				inspectIDs = append(inspectIDs, request.ID)
			}
		}
		if err := tx.Model(&workflowsmodel.ComfyBridgeRequest{}).
			Where(
				"bridge_id = ? AND status IN ? AND cleanup_ready_at IS NULL",
				id,
				[]string{"succeeded", "failed"},
			).
			Updates(map[string]any{
				"cleanup_ready_at": now,
				"updated_at":       now,
			}).Error; err != nil {
			return err
		}
		if err := tx.Model(&workflowsmodel.ComfyBridgeRequest{}).
			Where("bridge_id = ? AND status IN ?", id, activeStatuses).
			Updates(map[string]any{
				"status":       "failed",
				"error":        "Bridge 设备已删除",
				"completed_at": now,
				"updated_at":   now,
			}).Error; err != nil {
			return err
		}
		if len(inspectIDs) == 0 {
			return nil
		}
		return tx.Model(&workflowsmodel.ComfyBridgeRequest{}).
			Where("id IN ?", inspectIDs).
			Updates(map[string]any{
				"cleanup_ready_at": now,
				"updated_at":       now,
			}).Error
	})
	return taskIDs, err
}
