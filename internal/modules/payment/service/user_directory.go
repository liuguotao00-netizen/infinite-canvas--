package service

import (
	"errors"

	"gorm.io/gorm"

	usersservice "mfncanvas/internal/modules/users/service"
)

// userDirectory 取得 users 模块提供的只读用户投影子查询，供管理端支付订单在同一连接上组合分页搜索。
func userDirectory(store *gorm.DB) (*gorm.DB, error) {
	if store == nil {
		return nil, errors.New("用户目录查询缺少数据库连接")
	}
	directory := usersservice.Directory(store)
	if directory == nil {
		return nil, errors.New("用户目录投影不可用")
	}
	return directory, nil
}
