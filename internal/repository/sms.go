package repository

import (
	"strings"

	"mfncanvas/internal/model"
	"gorm.io/gorm"
)

// SaveSmsSendRecord 保存短信发送记录。
func SaveSmsSendRecord(record model.SmsSendRecord) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Save(&record).Error
}

// UpdateSmsSendRecord 按 RequestID 更新发送状态。
func UpdateSmsSendRecord(requestID string, fields map[string]any) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Model(&model.SmsSendRecord{}).Where("request_id = ?", requestID).Updates(fields).Error
}

// GetSmsSendRecordByRequestID 按 RequestID 查询发送记录。
func GetSmsSendRecordByRequestID(requestID string) (model.SmsSendRecord, bool, error) {
	db, err := DB()
	if err != nil {
		return model.SmsSendRecord{}, false, err
	}
	record := model.SmsSendRecord{}
	err = db.Where("request_id = ?", requestID).First(&record).Error
	if err == gorm.ErrRecordNotFound {
		return model.SmsSendRecord{}, false, nil
	}
	return record, err == nil, err
}

// ListSmsSendRecords 分页查询短信发送记录。
func ListSmsSendRecords(q model.Query) ([]model.SmsSendRecord, int64, error) {
	db, err := DB()
	if err != nil {
		return nil, 0, err
	}
	q.Normalize()
	tx := db.Model(&model.SmsSendRecord{})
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
	var records []model.SmsSendRecord
	err = tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&records).Error
	return records, total, err
}

// SmsSendStats 统计当天发送情况。
func SmsSendStats(day string) (model.SmsSendStats, error) {
	db, err := DB()
	if err != nil {
		return model.SmsSendStats{}, err
	}
	var stats model.SmsSendStats
	base := db.Model(&model.SmsSendRecord{}).Where("SUBSTR(created_at, 1, 10) = ?", day)
	if err := base.Count(&stats.TodayTotal).Error; err != nil {
		return stats, err
	}
	countStatus := func(status model.SmsSendStatus) int64 {
		var count int64
		_ = db.Model(&model.SmsSendRecord{}).Where("SUBSTR(created_at, 1, 10) = ? AND status = ?", day, status).Count(&count).Error
		return count
	}
	stats.TodaySent = countStatus(model.SmsSendStatusSent)
	stats.TodayFailed = countStatus(model.SmsSendStatusFailed)
	stats.TodayPending = countStatus(model.SmsSendStatusPending)
	if stats.TodayTotal > 0 {
		stats.SuccessRate = int(stats.TodaySent * 100 / stats.TodayTotal)
	}
	_ = db.Model(&model.SmsSendRecord{}).Where("SUBSTR(created_at, 1, 10) = ? AND provider = ? AND status = ?", day, "aliyun", model.SmsSendStatusFailed).Count(&stats.AliyunFailed).Error
	_ = db.Model(&model.SmsSendRecord{}).Where("SUBSTR(created_at, 1, 10) = ? AND provider = ? AND status = ?", day, "tencent", model.SmsSendStatusFailed).Count(&stats.TencentFailed).Error
	return stats, nil
}

// SaveRiskEvent 保存风控事件。
func SaveRiskEvent(event model.RiskEvent) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Save(&event).Error
}

// ListRiskEvents 分页查询风控事件。
func ListRiskEvents(q model.Query) ([]model.RiskEvent, int64, error) {
	db, err := DB()
	if err != nil {
		return nil, 0, err
	}
	q.Normalize()
	tx := db.Model(&model.RiskEvent{})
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
	var events []model.RiskEvent
	err = tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&events).Error
	return events, total, err
}

// SaveLoginLog 保存登录日志。
func SaveLoginLog(log model.LoginLog) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Save(&log).Error
}

// ListLoginLogs 分页查询登录日志。
func ListLoginLogs(q model.Query) ([]model.LoginLog, int64, error) {
	db, err := DB()
	if err != nil {
		return nil, 0, err
	}
	q.Normalize()
	tx := db.Model(&model.LoginLog{})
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
	var logs []model.LoginLog
	err = tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&logs).Error
	return logs, total, err
}
