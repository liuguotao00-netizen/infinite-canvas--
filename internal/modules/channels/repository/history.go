package repository

import (
	channelsdto "mfncanvas/internal/modules/channels/dto"
)

func (store *Store) HistoricalSystemChannelReferences() ([]channelsdto.ModelChannel, error) {
	db := store.DB()
	var err error
	var channels []channelsdto.ModelChannel
	// 历史渠道名仅用于补全日志展示，限制 1000 条。
	err = db.Unscoped().Select("id", "name").Limit(1000).Find(&channels).Error
	return channels, err
}
