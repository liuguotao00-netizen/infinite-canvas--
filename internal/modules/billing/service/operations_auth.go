package service

import (
	billingdto "mfncanvas/internal/modules/billing/dto"

	gorm "gorm.io/gorm"

	billingrepository "mfncanvas/internal/modules/billing/repository"

	kernel "mfncanvas/internal/platform/kernel"
)

func ListAdminWalletLedger(store *gorm.DB, q kernel.Query) (billingdto.CreditLedgerList, error) {
	directory, err := userDirectory(store)
	if err != nil {
		return billingdto.CreditLedgerList{}, err
	}
	logs, total, err := billingrepository.NewStore(store).AdminWalletHistory(directory, q)
	if err != nil {
		return billingdto.CreditLedgerList{}, err
	}
	return billingdto.CreditLedgerList{Items: logs, Total: int(total)}, nil
}
