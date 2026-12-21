package service

import (
	"encoding/json"

	"strings"
)

func ParseAudioDurationMs(responseBody string) int64 {
	responseBody = strings.TrimSpace(responseBody)
	if responseBody == "" {
		return 0
	}
	var payload struct {
		Duration        float64 `json:"duration"`
		DurationSeconds float64 `json:"duration_seconds"`
		DurationMs      float64 `json:"duration_ms"`
	}
	if json.Unmarshal([]byte(responseBody), &payload) != nil {
		return 0
	}
	if payload.DurationMs > 0 {
		return int64(payload.DurationMs)
	}
	if payload.DurationSeconds > 0 {
		return int64(payload.DurationSeconds * 1000)
	}
	if payload.Duration > 0 {
		if payload.Duration > 3600 {
			return int64(payload.Duration)
		}
		return int64(payload.Duration * 1000)
	}
	return 0
}
