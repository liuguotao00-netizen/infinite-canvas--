package service

import (
	usersmodel "mfncanvas/internal/modules/users/model"

	"gorm.io/gorm"
)

// Directory 仅暴露用户标识、用户名和展示昵称，供分页前按用户筛选。
func Directory(db *gorm.DB) *gorm.DB {
	return db.Model(&usersmodel.User{}).Select("id", "username", "display_name")
}
