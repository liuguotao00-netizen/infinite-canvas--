package service

import (
	billingdto "mfncanvas/internal/modules/billing/dto"

	"time"
)

const MaxTopupCreditsMicrocredits = int64(1_000_000_000) * 1_000_000

type TopupProductRequest struct {
	ID                  string                       `json:"id"`
	Name                string                       `json:"name"`
	Description         string                       `json:"description"`
	Kind                billingdto.TopupProductKind  `json:"kind"`
	AmountFen           int64                        `json:"amountFen"`
	Currency            string                       `json:"currency"`
	CreditsMicrocredits int64                        `json:"creditsMicrocredits"`
	StorageBytes        int64                        `json:"storageBytes"`
	StorageDurationDays int                          `json:"storageDurationDays"`
	Enabled             bool                         `json:"enabled"`
	SortOrder           int                          `json:"sortOrder"`
	SaleStrategy        billingdto.TopupSaleStrategy `json:"saleStrategy"`
	PeriodDays          int                          `json:"periodDays"`
	PeriodPurchaseLimit int                          `json:"periodPurchaseLimit"`
	StockTotal          int64                        `json:"stockTotal"`
	SaleStartAt         *time.Time                   `json:"saleStartAt"`
	SaleEndAt           *time.Time                   `json:"saleEndAt"`
}

func DecorateTopupProducts(products []billingdto.TopupProduct, now time.Time) []billingdto.TopupProduct {
	for i := range products {
		p := &products[i]
		if p.SaleStrategy == "" {
			p.SaleStrategy = billingdto.TopupSaleStrategyUnlimited
		}
		p.CanPurchase = p.Enabled
		p.SaleStatus = "on_sale"
		if !p.Enabled {
			p.CanPurchase = false
			p.SaleStatus = "disabled"
		} else if p.SaleStrategy == billingdto.TopupSaleStrategyInventory && p.StockRemaining <= 0 {
			p.CanPurchase = false
			p.SaleStatus = "sold_out"
		} else if p.SaleStrategy == billingdto.TopupSaleStrategyTimed {
			if p.SaleStartAt != nil && now.Before(*p.SaleStartAt) {
				p.CanPurchase = false
				p.SaleStatus = "upcoming"
			} else if p.SaleEndAt != nil && !now.Before(*p.SaleEndAt) {
				p.CanPurchase = false
				p.SaleStatus = "ended"
			}
		}
	}
	return products
}
