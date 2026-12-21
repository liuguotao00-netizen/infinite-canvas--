package service

import (
	"gorm.io/gorm"

	usersrepository "mfncanvas/internal/modules/users/repository"
)

// UserExists 供其它模块校验用户是否存在，不向外暴露用户模型。
func UserExists(db *gorm.DB, id string) (bool, error) {
	_, ok, err := usersrepository.NewStore(db).GetUserByID(id)
	return ok, err
}
