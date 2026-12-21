package service

import (
	logsdto "mfncanvas/internal/modules/logs/dto"
	logsrepository "mfncanvas/internal/modules/logs/repository"
	"time"

	"gorm.io/gorm"
)

// LatestUsage 仅读取同一用户、同一账单的成功调用用量，供结算端口复用。
func LatestUsage(store *gorm.DB, orderID, userID string) (TokenUsage, error) {
	usage, err := logsrepository.NewStore(store).LatestUsage(orderID, userID)
	if err != nil {
		return TokenUsage{}, err
	}
	return TokenUsage{
		InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens,
		CachedTokens: usage.CachedTokens, CacheWriteTokens: usage.CacheWriteTokens,
		Available: usage.Available,
	}, nil
}

func BillingOrderHasSuccessfulCreate(store *gorm.DB, orderID string) (bool, error) {
	return logsrepository.NewStore(store).BillingOrderHasSuccessfulCreate(orderID)
}

func GetAPICallLog(store *gorm.DB, id string) (*logsdto.ApiCallLog, error) {
	return logsrepository.NewStore(store).GetAPICallLog(id)
}

func APICallLogResourceReferences(store *gorm.DB, userID string, resourceIDs []string) ([]logsdto.ResourceReference, error) {
	return logsrepository.NewStore(store).APICallLogResourceReferences(userID, resourceIDs)
}

func CountAPICallLogsByUser(store *gorm.DB, userID string) (int64, error) {
	return logsrepository.NewStore(store).CountAPICallLogsByUser(userID)
}

func SumUserAPICallLogBytes(store *gorm.DB, userID string) (int64, error) {
	return logsrepository.NewStore(store).SumUserAPICallLogBytes(userID)
}

func AnalyticsCreateAPICallLogsPage(store *gorm.DB, filter logsdto.AnalyticsFilter, afterCreatedAt time.Time, afterID string, limit int) ([]logsdto.CallMetric, error) {
	return logsrepository.NewStore(store).AnalyticsCreateAPICallLogsPage(filter, afterCreatedAt, afterID, limit)
}

func AnalyticsAPICallLogsPage(store *gorm.DB, filter logsdto.AnalyticsFilter, afterCreatedAt time.Time, afterID string, limit int) ([]logsdto.CallMetric, error) {
	return logsrepository.NewStore(store).AnalyticsAPICallLogsPage(filter, afterCreatedAt, afterID, limit)
}
