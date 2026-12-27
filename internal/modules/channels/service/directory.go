package service

import (
	channelsmodel "mfncanvas/internal/modules/channels/model"

	"gorm.io/gorm"
)

// Directory 仅暴露渠道标识和名称，供分页前按渠道名筛选。
func Directory(db *gorm.DB) *gorm.DB {
	return db.Model(&channelsmodel.ModelChannel{}).Select("id", "name")
}
