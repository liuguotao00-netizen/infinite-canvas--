package service

import (
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

func ListAdminSmsLogs(q model.Query) ([]model.SmsSendRecord, int64, error) {
	return repository.ListSmsSendRecords(q)
}

func AdminSmsStats(day string) (model.SmsSendStats, error) {
	if strings.TrimSpace(day) == "" {
		day = time.Now().Format("2006-01-02")
	}
	return repository.SmsSendStats(day)
}

func ListAdminLoginLogs(q model.Query) ([]model.LoginLog, int64, error) {
	return repository.ListLoginLogs(q)
}

func ListAdminRiskEvents(q model.Query) ([]model.RiskEvent, int64, error) {
	return repository.ListRiskEvents(q)
}

func SmsSendRecordByRequestID(requestID string) (model.SmsSendRecord, bool, error) {
	return repository.GetSmsSendRecordByRequestID(strings.TrimSpace(requestID))
}
