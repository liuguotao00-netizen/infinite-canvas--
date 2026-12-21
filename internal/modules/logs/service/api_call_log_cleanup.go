package service

import (
	gorm "gorm.io/gorm"

	logsrepository "mfncanvas/internal/modules/logs/repository"

	"time"
)

const (
	DefaultAPILogCron      = "0 3 * * *"
	DefaultAPILogRetention = 14
)

func DeleteAPICallLogsOlderThan(store *gorm.DB, days int) (int, error) {
	if days <= 0 {
		days = DefaultAPILogRetention
	}
	cutoff := time.Now().AddDate(0, 0, -days)
	return logsrepository.NewStore(store).DeleteAPICallLogsBefore(cutoff)
}
