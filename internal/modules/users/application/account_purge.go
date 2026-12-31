package application

import (
	"context"

	"gorm.io/gorm"

	userssvc "mfncanvas/internal/modules/users/service"
)

// PurgeUserCardsAndVoicesTx 在删号/注销外层事务内级联删除指定用户的角色卡、商品卡、个人音色
// 及其对应的全部 resource_references，供 bootstrap 装配接入 auth.PurgeUserDataTx。
func (svc Service) PurgeUserCardsAndVoicesTx(ctx context.Context, tx *gorm.DB, userID string) error {
	return userssvc.PurgeUserCardsAndVoicesTx(ctx, tx, userID)
}
