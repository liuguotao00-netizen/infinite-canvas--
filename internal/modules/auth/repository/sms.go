package repository

import (
	authdto "mfncanvas/internal/modules/auth/dto"
	authmodel "mfncanvas/internal/modules/auth/model"
	database "mfncanvas/internal/platform/database"
	kernel "mfncanvas/internal/platform/kernel"
	"strings"

	"gorm.io/gorm"
)

func filterCreatedAtDate(tx *gorm.DB, day string) *gorm.DB {
	start, nextDay, ok := database.DateStringRange(day)
	if !ok {
		return tx.Where("1 = 0")
	}
	return tx.Where("created_at >= ? AND created_at < ?", start, nextDay)
}

// SaveSmsSendRecord 保存短信发送记录。
func (store *Store) SaveSmsSendRecord(record authdto.SmsSendRecord) error {
	db := store.DB()
	row := authmodel.SmsSendRecord(record)
	return db.Save(&row).Error
}

// UpdateSmsSendRecord 按 RequestID 更新发送状态。
func (store *Store) UpdateSmsSendRecord(requestID string, fields map[string]any) error {
	db := store.DB()
	return db.Model(&authmodel.SmsSendRecord{}).Where("request_id = ?", requestID).Updates(fields).Error
}

// GetSmsSendRecordByRequestID 按 RequestID 查询发送记录。
func (store *Store) GetSmsSendRecordByRequestID(requestID string) (authdto.SmsSendRecord, bool, error) {
	db := store.DB()
	var row authmodel.SmsSendRecord
	err := db.Where("request_id = ?", requestID).First(&row).Error
	if err == gorm.ErrRecordNotFound {
		return authdto.SmsSendRecord{}, false, nil
	}
	return authdto.SmsSendRecord(row), err == nil, err
}

// ListSmsSendRecords 分页查询短信发送记录。
func (store *Store) ListSmsSendRecords(q kernel.Query) ([]authdto.SmsSendRecord, int64, error) {
	db := store.DB()
	q.Normalize()
	tx := db.Model(&authmodel.SmsSendRecord{})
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
		tx = filterCreatedAtDate(tx, q.Date)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []authmodel.SmsSendRecord
	err := tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error
	return smsSendRecordsToDTO(rows), total, err
}

// SmsSendStats 统计当天发送情况。
func (store *Store) SmsSendStats(day string) (authdto.SmsSendStats, error) {
	db := store.DB()
	var stats authdto.SmsSendStats
	start, nextDay, ok := database.DateStringRange(day)
	if !ok {
		return stats, nil
	}
	base := db.Model(&authmodel.SmsSendRecord{}).Where("created_at >= ? AND created_at < ?", start, nextDay)
	if err := base.Count(&stats.TodayTotal).Error; err != nil {
		return stats, err
	}
	countStatus := func(status authdto.SmsSendStatus) (int64, error) {
		var count int64
		err := db.Model(&authmodel.SmsSendRecord{}).Where("created_at >= ? AND created_at < ? AND status = ?", start, nextDay, status).Count(&count).Error
		return count, err
	}
	var err error
	if stats.TodaySent, err = countStatus(authdto.SmsSendStatusSent); err != nil {
		return stats, err
	}
	if stats.TodayFailed, err = countStatus(authdto.SmsSendStatusFailed); err != nil {
		return stats, err
	}
	if stats.TodayPending, err = countStatus(authdto.SmsSendStatusPending); err != nil {
		return stats, err
	}
	if stats.TodayTotal > 0 {
		stats.SuccessRate = int(stats.TodaySent * 100 / stats.TodayTotal)
	}
	if err := db.Model(&authmodel.SmsSendRecord{}).Where("created_at >= ? AND created_at < ? AND provider = ? AND status = ?", start, nextDay, "aliyun", authdto.SmsSendStatusFailed).Count(&stats.AliyunFailed).Error; err != nil {
		return stats, err
	}
	if err := db.Model(&authmodel.SmsSendRecord{}).Where("created_at >= ? AND created_at < ? AND provider = ? AND status = ?", start, nextDay, "tencent", authdto.SmsSendStatusFailed).Count(&stats.TencentFailed).Error; err != nil {
		return stats, err
	}
	return stats, nil
}

// SaveRiskEvent 保存风控事件。
func (store *Store) SaveRiskEvent(event authdto.RiskEvent) error {
	db := store.DB()
	row := authmodel.RiskEvent(event)
	return db.Save(&row).Error
}

// ListRiskEvents 分页查询风控事件。
func (store *Store) ListRiskEvents(q kernel.Query) ([]authdto.RiskEvent, int64, error) {
	db := store.DB()
	q.Normalize()
	tx := db.Model(&authmodel.RiskEvent{})
	if keyword := strings.TrimSpace(q.Keyword); keyword != "" {
		like := "%" + keyword + "%"
		tx = tx.Where("phone_masked LIKE ? OR ip LIKE ? OR type LIKE ? OR detail LIKE ?", like, like, like, like)
	}
	if q.Type != "" {
		tx = tx.Where("type = ?", q.Type)
	}
	if q.Date != "" {
		tx = filterCreatedAtDate(tx, q.Date)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []authmodel.RiskEvent
	err := tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error
	return riskEventsToDTO(rows), total, err
}

// SaveLoginLog 保存登录日志。
func (store *Store) SaveLoginLog(log authdto.LoginLog) error {
	db := store.DB()
	row := authmodel.LoginLog(log)
	return db.Save(&row).Error
}

// ListLoginLogs 分页查询登录日志。
func (store *Store) ListLoginLogs(q kernel.Query) ([]authdto.LoginLog, int64, error) {
	db := store.DB()
	q.Normalize()
	tx := db.Model(&authmodel.LoginLog{})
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
		tx = filterCreatedAtDate(tx, q.Date)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []authmodel.LoginLog
	err := tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error
	return loginLogsToDTO(rows), total, err
}

func smsSendRecordsToDTO(rows []authmodel.SmsSendRecord) []authdto.SmsSendRecord {
	if rows == nil {
		return nil
	}
	out := make([]authdto.SmsSendRecord, len(rows))
	for i, row := range rows {
		out[i] = authdto.SmsSendRecord(row)
	}
	return out
}

func riskEventsToDTO(rows []authmodel.RiskEvent) []authdto.RiskEvent {
	if rows == nil {
		return nil
	}
	out := make([]authdto.RiskEvent, len(rows))
	for i, row := range rows {
		out[i] = authdto.RiskEvent(row)
	}
	return out
}

func loginLogsToDTO(rows []authmodel.LoginLog) []authdto.LoginLog {
	if rows == nil {
		return nil
	}
	out := make([]authdto.LoginLog, len(rows))
	for i, row := range rows {
		out[i] = authdto.LoginLog(row)
	}
	return out
}
