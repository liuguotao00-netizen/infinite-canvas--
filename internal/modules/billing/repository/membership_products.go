package repository

import (
	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
)

func (store *Store) CountMembershipProductsByGroup(groupCode string) (int64, error) {
	db := store.DB()
	var err error
	var n int64
	// 统计引用指定用户组的全部会员商品（不论启停），防止删除被已下架/停用会员卡引用的用户组导致历史配置断链。
	err = db.Model(&billingmodel.TopupProduct{}).Where("kind = ? AND membership_group = ?", billingdto.TopupProductKindMembership, groupCode).Count(&n).Error
	return n, err
}
