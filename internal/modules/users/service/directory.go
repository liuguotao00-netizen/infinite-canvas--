package service

import (
	usersdto "mfncanvas/internal/modules/users/dto"

	"gorm.io/gorm"
)

// Directory 仅暴露用户标识和显示名，供分页前按用户名筛选。
func Directory(db *gorm.DB) *gorm.DB { return db.Model(&usersdto.User{}).Select("id", "username") }
