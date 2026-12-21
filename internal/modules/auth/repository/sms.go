package repository

import (
	authdto "mfncanvas/internal/modules/auth/dto"
	kernel "mfncanvas/internal/platform/kernel"
	"strings"

	"gorm.io/gorm"
)

// SaveSmsSendRecord 保存短信发送记录。
func (store *Store) SaveSmsSendRecord(record authdto.SmsSendRecord) error {
	db := store.DB()
	return db.Save(&record).Error
}

// UpdateSmsSendRecord 按 RequestID 更新发送状态。
func (store *Store) UpdateSmsSendRecord(requestID string, fields map[string]any) error {
	db := store.DB()
	return db.Model(&authdto.SmsSendRecord{}).Where("request_id = ?", requestID).Updates(fields).Error
}

// GetSmsSendRecordByRequestID 按 RequestID 查询发送记录。
func (store *Store) GetSmsSendRecordByRequestID(requestID string) (authdto.SmsSendRecord, bool, error) {
	db := store.DB()
	var err error
	record := authdto.SmsSendRecord{}
	err = db.Where("request_id = ?", requestID).First(&record).Error
	if err == gorm.ErrRecordNotFound {
		return authdto.SmsSendRecord{}, false, nil
	}
	return record, err == nil, err
}

// ListSmsSendRecords 分页查询短信发送记录。
func (store *Store) ListSmsSendRecords(q kernel.Query) ([]authdto.SmsSendRecord, int64, error) {
	db := store.DB()
	var err error
	q.Normalize()
	tx := db.Model(&authdto.SmsSendRecord{})
	if keyword := strings.TrimSpace(q.Keyword); keyword != "" {
		like := "%" + keyword + "%"
		tx = tx.Where("phone_masked LIKE ? OR request_id LIKE ? OR last_error LIKE ?", like, like, like)
	}
	if q.Scene != "" {
		tx = tx.Where("scene = ?", q.Scene)
	}
	if q.Status != "" {
		tx = tx.Where("status = ?", q.Status)
	}
	if q.Provider != "" {
		tx = tx.Where("provider = ?", q.Provider)
	}
	if q.Date != "" {
		tx = tx.Where("SUBSTR(created_at, 1, 10) = ?", q.Date)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var records []authdto.SmsSendRecord
	err = tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&records).Error
	return records, total, err
}

// SmsSendStats 统计当天发送情况。
func (store *Store) SmsSendStats(day string) (authdto.SmsSendStats, error) {
	db := store.DB()
	var stats authdto.SmsSendStats
	base := db.Model(&authdto.SmsSendRecord{}).Where("SUBSTR(created_at, 1, 10) = ?", day)
	if err := base.Count(&stats.TodayTotal).Error; err != nil {
		return stats, err
	}
	countStatus := func(status authdto.SmsSendStatus) int64 {
		var count int64
		_ = db.Model(&authdto.SmsSendRecord{}).Where("SUBSTR(created_at, 1, 10) = ? AND status = ?", day, status).Count(&count).Error
		return count
	}
	stats.TodaySent = countStatus(authdto.SmsSendStatusSent)
	stats.TodayFailed = countStatus(authdto.SmsSendStatusFailed)
	stats.TodayPending = countStatus(authdto.SmsSendStatusPending)
	if stats.TodayTotal > 0 {
		stats.SuccessRate = int(stats.TodaySent * 100 / stats.TodayTotal)
	}
	_ = db.Model(&authdto.SmsSendRecord{}).Where("SUBSTR(created_at, 1, 10) = ? AND provider = ? AND status = ?", day, "aliyun", authdto.SmsSendStatusFailed).Count(&stats.AliyunFailed).Error
	_ = db.Model(&authdto.SmsSendRecord{}).Where("SUBSTR(created_at, 1, 10) = ? AND provider = ? AND status = ?", day, "tencent", authdto.SmsSendStatusFailed).Count(&stats.TencentFailed).Error
	return stats, nil
}

// SaveRiskEvent 保存风控事件。
func (store *Store) SaveRiskEvent(event authdto.RiskEvent) error {
	db := store.DB()
	return db.Save(&event).Error
}

// ListRiskEvents 分页查询风控事件。
func (store *Store) ListRiskEvents(q kernel.Query) ([]authdto.RiskEvent, int64, error) {
	db := store.DB()
	var err error
	q.Normalize()
	tx := db.Model(&authdto.RiskEvent{})
	if keyword := strings.TrimSpace(q.Keyword); keyword != "" {
		like := "%" + keyword + "%"
		tx = tx.Where("phone_masked LIKE ? OR ip LIKE ? OR type LIKE ? OR detail LIKE ?", like, like, like, like)
	}
	if q.Type != "" {
		tx = tx.Where("type = ?", q.Type)
	}
	if q.Date != "" {
		tx = tx.Where("SUBSTR(created_at, 1, 10) = ?", q.Date)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var events []authdto.RiskEvent
	err = tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&events).Error
	return events, total, err
}

// SaveLoginLog 保存登录日志。
func (store *Store) SaveLoginLog(log authdto.LoginLog) error {
	db := store.DB()
	return db.Save(&log).Error
}

// ListLoginLogs 分页查询登录日志。
func (store *Store) ListLoginLogs(q kernel.Query) ([]authdto.LoginLog, int64, error) {
	db := store.DB()
	var err error
	q.Normalize()
	tx := db.Model(&authdto.LoginLog{})
	if keyword := strings.TrimSpace(q.Keyword); keyword != "" {
		like := "%" + keyword + "%"
		tx = tx.Where("username LIKE ? OR ip LIKE ? OR reason LIKE ?", like, like, like)
	}
	if q.Method != "" {
		tx = tx.Where("method = ?", q.Method)
	}
	if q.Result != "" {
		tx = tx.Where("result = ?", q.Result)
	}
	if q.Date != "" {
		tx = tx.Where("SUBSTR(created_at, 1, 10) = ?", q.Date)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var logs []authdto.LoginLog
	err = tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&logs).Error
	return logs, total, err
}
