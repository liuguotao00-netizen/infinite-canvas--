package repository

import (
	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
)

func (store *Store) CountMembershipProductsByGroup(groupCode string) (int64, error) {
	db := store.DB()
	var err error
	var n int64
	err = db.Model(&billingmodel.TopupProduct{}).Where("kind = ? AND membership_group = ? AND enabled = ?", billingdto.TopupProductKindMembership, groupCode, true).Count(&n).Error
	return n, err
}
