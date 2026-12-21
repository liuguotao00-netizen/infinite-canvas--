package service

import (
	channelsdto "mfncanvas/internal/modules/channels/dto"

	"gorm.io/gorm"
)

// Directory 仅暴露渠道标识和名称，供分页前按渠道名筛选。
func Directory(db *gorm.DB) *gorm.DB {
	return db.Model(&channelsdto.ModelChannel{}).Select("id", "name")
}
