package service

import (
	authrepository "mfncanvas/internal/modules/auth/repository"

	gorm "gorm.io/gorm"

	authdto "mfncanvas/internal/modules/auth/dto"

	kernel "mfncanvas/internal/platform/kernel"
	"strings"
	"time"
)

func ListAdminSmsLogs(store *gorm.DB, q kernel.Query) ([]authdto.SmsSendRecord, int64, error) {
	return authrepository.NewStore(store).ListSmsSendRecords(q)
}

func AdminSmsStats(store *gorm.DB, day string) (authdto.SmsSendStats, error) {
	if strings.TrimSpace(day) == "" {
		day = time.Now().Format("2006-01-02")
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
