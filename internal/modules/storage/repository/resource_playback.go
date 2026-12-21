package repository

import (
	storagedto "mfncanvas/internal/modules/storage/dto"
	"time"
)

// ClaimResourcePlaybackTranscode 以 CAS 方式把资源标记为转码中，避免重复转码。
func (store *Store) ClaimResourcePlaybackTranscode(resourceID string) bool {
	db := store.DB()
	res := db.Model(&storagedto.Resource{}).
		Where("id = ? AND (playback_status = '' OR playback_status IS NULL OR playback_status = ?)", resourceID, storagedto.PlaybackStatusNone).
		Updates(map[string]any{
			"playback_status":     storagedto.PlaybackStatusProcessing,
			"playback_error":      "",
			"playback_object_key": "",
			"updated_at":          time.Now(),
		})
	return res.Error == nil && res.RowsAffected > 0
}

// SaveResourcePlaybackFields 只更新播放副本相关字段，不改 Resource.Size。
func (store *Store) SaveResourcePlaybackFields(id, status, objectKey, playbackError string, attempts int) error {
	db := store.DB()
	if attempts <= 0 {
		attempts = 1
	}
	var last error
	for attempt := 0; attempt < attempts; attempt++ {
		last = db.Model(&storagedto.Resource{}).Where("id = ?", id).Updates(map[string]any{
			"playback_status":     status,
			"playback_object_key": objectKey,
			"playback_error":      playbackError,
			"updated_at":          time.Now(),
		}).Error
		if last == nil {
			return nil
		}
	}
	return last
}
