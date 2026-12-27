package service

import (
	"encoding/json"
	"fmt"

	gorm "gorm.io/gorm"

	generationrepository "mfncanvas/internal/modules/generation/repository"

	generationmodel "mfncanvas/internal/modules/generation/model"
	"strconv"
	"strings"
	"time"
)

const GenerationLogLimit = 1000

func VideoGenerationPayloads(logs []generationmodel.VideoGenerationLog) []json.RawMessage {
	result := make([]json.RawMessage, 0, len(logs))
	for _, log := range logs {
		if strings.TrimSpace(log.PayloadJSON) != "" {
			result = append(result, json.RawMessage(log.PayloadJSON))
		}
	}
	return result
}

func ImageGenerationPayloads(logs []generationmodel.ImageGenerationLog) []json.RawMessage {
	result := make([]json.RawMessage, 0, len(logs))
	for _, log := range logs {
		if strings.TrimSpace(log.PayloadJSON) != "" {
			result = append(result, json.RawMessage(log.PayloadJSON))
		}
	}
	return result
}

func ParseGenerationLogRecord(raw json.RawMessage) map[string]any {
	var record map[string]any
	if err := json.Unmarshal(raw, &record); err != nil {
		return map[string]any{}
	}
	return record
}

func GenerationLogRecord(value any) map[string]any {
	if record, ok := value.(map[string]any); ok {
		return record
	}
	return map[string]any{}
}

func FirstGenerationLogRecord(values ...any) map[string]any {
	for _, value := range values {
		record := GenerationLogRecord(value)
		if len(record) > 0 {
			return record
		}
	}
	return map[string]any{}
}

func GenerationLogString(value any) string {
	switch item := value.(type) {
	case string:
		return strings.TrimSpace(item)
	case float64:
		if item == float64(int64(item)) {
			return strconv.FormatInt(int64(item), 10)
		}
		return fmt.Sprintf("%v", item)
	case bool:
		return strconv.FormatBool(item)
	default:
		return ""
	}
}

func GenerationLogCreatedAt(record map[string]any) string {
	for _, key := range []string{"createdAt", "time"} {
		value := GenerationLogString(record[key])
		if value != "" {
			return value
		}
	}
	return ""
}

func FirstGenerationLogValue(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func CleanupGenerationLogs(store *gorm.DB) {
	before := time.Now().UTC().Add(-7 * 24 * time.Hour).Format(time.RFC3339)
	_ = generationrepository.NewStore(store).CleanupDeletedVideoGenerationLogs(before)
	_ = generationrepository.NewStore(store).CleanupDeletedImageGenerationLogs(before)
}
