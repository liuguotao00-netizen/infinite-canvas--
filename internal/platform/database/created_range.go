package database

import (
	"time"

	"gorm.io/gorm"
)

func CreatedRange(query *gorm.DB, column string, from, to time.Time) *gorm.DB {
	if query == nil {
		return nil
	}
	switch column {
	case "created_at", "api_call_logs.created_at":
	default:
		return query.Where("1 = 0")
	}
	if query.Dialector.Name() == "sqlite" {
		epochColumn := column + "_epoch"
		switch {
		case !from.IsZero() && !to.IsZero():
			return query.Where(epochColumn+" >= ? AND "+epochColumn+" < ?", from.Unix(), to.Unix())
		case !from.IsZero():
			return query.Where(epochColumn+" >= ?", from.Unix())
		case !to.IsZero():
			return query.Where(epochColumn+" < ?", to.Unix())
		default:
			return query
		}
	}
	switch {
	case !from.IsZero() && !to.IsZero():
		return query.Where(column+" >= ? AND "+column+" < ?", from, to)
	case !from.IsZero():
		return query.Where(column+" >= ?", from)
	case !to.IsZero():
		return query.Where(column+" < ?", to)
	default:
		return query
	}
}
