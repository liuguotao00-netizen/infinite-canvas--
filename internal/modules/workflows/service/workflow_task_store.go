package service

import (
	logssvc "mfncanvas/internal/modules/logs/service"

	"encoding/json"
	"fmt"

	"strings"

	"github.com/google/uuid"
)

func WorkflowPublicStatus(status string) string {
	if status == "completed" || status == "succeeded" {
		return "succeeded"
	}
	if status == "failed" || status == "cancelled" {
		return "failed"
	}
	if status == "running" || status == "processing" {
		return "running"
	}
	return "queued"
}

func WorkflowTaskID(userID, capability, clientID string) string {
	if strings.TrimSpace(clientID) != "" {
		return "wf-" + capability + "-" + uuid.NewSHA1(uuid.NameSpaceOID, []byte(userID+":"+clientID)).String()
	}
	return "wf-" + capability + "-" + uuid.NewString()
}

func WorkflowLogJSON(raw, secret string) json.RawMessage {
	var payload any
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&payload); err != nil {
		if secret != "" {
			raw = strings.ReplaceAll(raw, secret, "[redacted]")
		}
		lower := strings.ToLower(strings.TrimSpace(raw))
		if strings.HasPrefix(lower, "data:") || strings.Contains(lower, "data:") && strings.Contains(lower, ";base64,") {
			raw = "[redacted media data]"
		} else {
			raw = logssvc.RedactLargePlainLogText(raw)
		}
		encoded, _ := json.Marshal(raw)
		return encoded
	}
	var redact func(any) any
	redact = func(value any) any {
		switch item := value.(type) {
		case string:
			if secret != "" {
				item = strings.ReplaceAll(item, secret, "[redacted]")
			}
			lower := strings.ToLower(strings.TrimSpace(item))
			if strings.HasPrefix(lower, "data:") || strings.Contains(lower, "data:") && strings.Contains(lower, ";base64,") {
				return "[redacted media data]"
			}
			if logssvc.IsLargeLogString(item) {
				return fmt.Sprintf("[redacted large string len=%d]", len(item))
			}
			return item
		case map[string]any:
			for key, child := range item {
				item[key] = redact(child)
			}
		case []any:
			for index, child := range item {
				item[index] = redact(child)
			}
		}
		return value
	}
	encoded, _ := json.Marshal(redact(payload))
	return encoded
}
