package analytics

import (
	logsdto "mfncanvas/internal/modules/logs/dto"
	"strings"
	"time"
)

type Query struct {
	From       string
	To         string
	TZ         string
	UserID     string
	Model      string
	ChannelID  string
	Capability string
}

func NormalizeFilter(query Query) logsdto.AnalyticsFilter {
	loc := analyticsLocation(query.TZ)
	now := time.Now().In(loc)
	to := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, 1)
	from := to.AddDate(0, 0, -30)
	if parsed, ok := parseAnalyticsDate(query.From, loc); ok {
		from = parsed
	}
	if parsed, ok := parseAnalyticsDate(query.To, loc); ok {
		to = parsed.AddDate(0, 0, 1)
	}
	if !to.After(from) {
		from = to.AddDate(0, 0, -30)
	}
	if from.Before(to.AddDate(0, 0, -366)) {
		from = to.AddDate(0, 0, -366)
	}
	return logsdto.AnalyticsFilter{
		From:       from,
		To:         to,
		Location:   loc,
		UserID:     strings.TrimSpace(query.UserID),
		Model:      strings.TrimSpace(query.Model),
		ChannelID:  strings.TrimSpace(query.ChannelID),
		Capability: strings.TrimSpace(query.Capability),
	}
}

func analyticsLocation(tz string) *time.Location {
	tz = strings.TrimSpace(tz)
	if tz == "" {
		return time.UTC
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return time.UTC
	}
	return loc
}

func parseAnalyticsDate(value string, loc *time.Location) (time.Time, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, false
	}
	parsed, err := time.ParseInLocation(time.DateOnly, value, loc)
	if err != nil {
		return time.Time{}, false
	}
	return parsed, true
}
