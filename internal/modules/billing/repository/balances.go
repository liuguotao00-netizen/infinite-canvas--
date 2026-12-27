package repository

import (
	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"

	"strings"
)

func (store *Store) TotalCreditBalance() (int64, error) {
	db := store.DB()
	var err error
	var total int64
	err = db.Model(&billingmodel.CreditAccount{}).
		Where("kind = ?", billingdto.CreditAccountPersonal).
		Select("COALESCE(SUM(available_microcredits + image_available_microcredits + video_available_microcredits), 0)").Scan(&total).Error
	return total, err
}

func (store *Store) BillingOrdersByIDs(ids []string) (map[string]billingdto.BillingOrder, error) {
	unique := make([]string, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		unique = append(unique, id)
	}
	result := map[string]billingdto.BillingOrder{}
	if len(unique) == 0 {
		return result, nil
	}
	db := store.DB()
	orders := make([]billingmodel.BillingOrder, 0, len(unique))
	const batchSize = 500
	for start := 0; start < len(unique); start += batchSize {
		end := start + batchSize
		if end > len(unique) {
			end = len(unique)
		}
		var batch []billingmodel.BillingOrder
		if err := db.Where("id IN ?", unique[start:end]).Find(&batch).Error; err != nil {
			return nil, err
		}
		orders = append(orders, batch...)
	}
	for _, order := range orders {
		result[order.ID] = toBillingOrderDTO(order)
	}
	return result, nil
}
