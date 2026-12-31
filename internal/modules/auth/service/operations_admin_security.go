package service

import (
	"context"
	"strings"
	"time"

	gorm "gorm.io/gorm"

	authdto "mfncanvas/internal/modules/auth/dto"
	authrepository "mfncanvas/internal/modules/auth/repository"
	kernel "mfncanvas/internal/platform/kernel"
)

func ListAdminSmsLogs(store *gorm.DB, q kernel.Query) ([]authdto.SmsSendRecord, int64, error) {
	return authrepository.NewStore(store).ListSmsSendRecords(q)
}

func AdminSmsStats(store *gorm.DB, day string) (authdto.SmsSendStats, error) {
	return AdminSmsStatsContext(context.Background(), store, day)
}

// AdminSmsStatsContext 沿请求 ctx 统计指定日期的短信发送明细。
func AdminSmsStatsContext(ctx context.Context, store *gorm.DB, day string) (authdto.SmsSendStats, error) {
	if strings.TrimSpace(day) == "" {
		day = time.Now().Format("2006-01-02")
	}
	if ctx != nil && store != nil {
		store = store.WithContext(ctx)
	}
	return authrepository.NewStore(store).SmsSendStats(day)
}

func ListAdminLoginLogs(store *gorm.DB, q kernel.Query) ([]authdto.LoginLog, int64, error) {
	return authrepository.NewStore(store).ListLoginLogs(q)
}

func ListAdminRiskEvents(store *gorm.DB, q kernel.Query) ([]authdto.RiskEvent, int64, error) {
	return authrepository.NewStore(store).ListRiskEvents(q)
}

func SmsSendRecordByRequestID(store *gorm.DB, requestID string) (authdto.SmsSendRecord, bool, error) {
	return authrepository.NewStore(store).GetSmsSendRecordByRequestID(strings.TrimSpace(requestID))
}
