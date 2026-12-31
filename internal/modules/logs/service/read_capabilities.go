package service

import (
	"context"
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

func CountAPICallLogsByUser(store *gorm.DB, userID string) (int64, error) {
	return logsrepository.NewStore(store).CountAPICallLogsByUser(userID)
}

func SumUserAPICallLogBytes(store *gorm.DB, userID string) (int64, error) {
	return logsrepository.NewStore(store).SumUserAPICallLogBytes(userID)
}

func AnalyticsCreateAPICallLogsPage(store *gorm.DB, filter logsdto.AnalyticsFilter, afterCreatedAt time.Time, afterID string, limit int) ([]logsdto.CallMetric, error) {
	return logsrepository.NewStore(store).AnalyticsCreateAPICallLogsPage(filter, afterCreatedAt, afterID, limit)
}

func ModelPerformanceAggregates(ctx context.Context, store *gorm.DB, filter logsdto.ModelPerformanceFilter) (*logsdto.ModelPerformanceRawAggregate, error) {
	return logsrepository.NewStore(store).QueryModelPerformanceAggregates(ctx, filter)
}

// APICallLogQueryFilter 是 logs 单表分页与导出查询的纯服务层筛选参数。
type APICallLogQueryFilter struct {
	AnalyticsFilter  logsdto.AnalyticsFilter
	RecordType       string
	Keyword          string
	SearchBody       bool
	Status           string
	IDs              []string
	Page             int
	Limit            int
	UserDirectory    *gorm.DB
	ChannelDirectory *gorm.DB
}

func toRepoAPICallLogFilter(filter APICallLogQueryFilter) logsrepository.APICallLogFilter {
	return logsrepository.APICallLogFilter{
		AnalyticsFilter:  filter.AnalyticsFilter,
		RecordType:       filter.RecordType,
		Keyword:          filter.Keyword,
		SearchBody:       filter.SearchBody,
		Status:           filter.Status,
		IDs:              filter.IDs,
		Page:             filter.Page,
		Limit:            filter.Limit,
		UserDirectory:    filter.UserDirectory,
		ChannelDirectory: filter.ChannelDirectory,
	}
}

// QueryAPICallLogs 执行纯单表分页查询（供顶层 admin 组合跨模块水合使用）。
func QueryAPICallLogs(store *gorm.DB, filter APICallLogQueryFilter) ([]logsdto.ApiCallLog, int64, error) {
	return logsrepository.NewStore(store).QueryAPICallLogs(toRepoAPICallLogFilter(filter))
}

// ExportAPICallLogs 执行纯单表受限导出查询（供顶层 admin 组合 CSV 导出使用）。
func ExportAPICallLogs(store *gorm.DB, filter APICallLogQueryFilter, maxRows int) ([]logsdto.ApiCallLog, error) {
	return logsrepository.NewStore(store).ExportAPICallLogs(toRepoAPICallLogFilter(filter), maxRows)
}
