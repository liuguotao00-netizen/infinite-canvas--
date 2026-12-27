package repository

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"
	database "mfncanvas/internal/platform/database"
)

// CreatePaymentAnomalyTx 在同一事务内幂等创建支付异常（唯一键 order_id+kind）。
func (store *Store) CreatePaymentAnomalyTx(tx *gorm.DB, anomaly *paymentdto.PaymentAnomaly) (*paymentdto.PaymentAnomaly, error) {
	if anomaly == nil || strings.TrimSpace(anomaly.OrderID) == "" || strings.TrimSpace(anomaly.Kind) == "" {
		return nil, errors.New("支付异常缺少订单或类型")
	}
	db := tx
	if db == nil {
		db = store.DB()
	}
	input := paymentmodel.PaymentAnomaly(*anomaly)
	if err := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "order_id"}, {Name: "kind"}},
		DoNothing: true,
	}).Create(&input).Error; err != nil {
		return nil, err
	}
	var row paymentmodel.PaymentAnomaly
	if err := db.Where("order_id = ? AND kind = ?", anomaly.OrderID, anomaly.Kind).First(&row).Error; err != nil {
		return nil, err
	}
	out := paymentdto.PaymentAnomaly(row)
	return &out, nil
}

func (store *Store) GetPaymentAnomaly(id string) (*paymentdto.PaymentAnomaly, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, nil
	}
	var row paymentmodel.PaymentAnomaly
	if err := store.DB().Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	out := paymentdto.PaymentAnomaly(row)
	return &out, nil
}

func (store *Store) ListPaymentAnomalies(status, providerID, orderID, from, to string, page, pageSize int) ([]paymentdto.PaymentAnomaly, int64, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	query := store.DB().Model(&paymentmodel.PaymentAnomaly{})
	if value := strings.TrimSpace(status); value != "" {
		query = query.Where("status = ?", value)
	}
	if value := strings.TrimSpace(providerID); value != "" {
		query = query.Where("provider_id = ?", value)
	}
	if value := strings.TrimSpace(orderID); value != "" {
		query = query.Where("order_id = ?", value)
	}
	if value := strings.TrimSpace(from); value != "" {
		if start, _, ok := database.DateStringRange(value); ok {
			query = query.Where("created_at >= ?", start)
		} else {
			query = query.Where("1 = 0")
		}
	}
	if value := strings.TrimSpace(to); value != "" {
		if _, nextDay, ok := database.DateStringRange(value); ok {
			query = query.Where("created_at < ?", nextDay)
		} else {
			query = query.Where("1 = 0")
		}
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []paymentmodel.PaymentAnomaly
	err := query.Order("created_at desc, id desc").Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error
	return paymentAnomaliesToDTO(rows), total, err
}

// ResolvePaymentAnomalyTx 以 CAS 仅允许 open -> resolved|ignored。
func (store *Store) ResolvePaymentAnomalyTx(tx *gorm.DB, id, status, resolution, note, externalRefundNo, actorID string, at time.Time) (bool, error) {
	db := tx
	if db == nil {
		db = store.DB()
	}
	atText := at.UTC().Format(time.RFC3339)
	result := db.Model(&paymentmodel.PaymentAnomaly{}).
		Where("id = ? AND status = ?", strings.TrimSpace(id), paymentdto.PaymentAnomalyStatusOpen).
		Updates(map[string]any{
			"status":             status,
			"resolution":         resolution,
			"resolution_note":    note,
			"external_refund_no": externalRefundNo,
			"resolved_by":        actorID,
			"resolved_at":        atText,
			"updated_at":         atText,
		})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}

func paymentAnomaliesToDTO(rows []paymentmodel.PaymentAnomaly) []paymentdto.PaymentAnomaly {
	if rows == nil {
		return nil
	}
	out := make([]paymentdto.PaymentAnomaly, len(rows))
	for i, row := range rows {
		out[i] = paymentdto.PaymentAnomaly(row)
	}
	return out
}
