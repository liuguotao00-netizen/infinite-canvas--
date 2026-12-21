package service

import (
	"bytes"

	"net/http"
	"strings"
)

type ProviderTaskQueryResult struct {
	Task           *TaskSummary `json:"task"`
	ProviderStatus string       `json:"providerStatus"`
	Recovered      bool         `json:"recovered"`
	BillingSettled bool         `json:"billingSettled"`
	Error          string       `json:"error,omitempty"`
}

type ProviderTaskRecoveryItem struct {
	LogID          string `json:"logId"`
	Recovered      bool   `json:"recovered"`
	ProviderStatus string `json:"providerStatus,omitempty"`
	Error          string `json:"error,omitempty"`
}

type ProviderTaskRecoveryBatchResult struct {
	Items   []ProviderTaskRecoveryItem `json:"items"`
	Success int                        `json:"success"`
	Failed  int                        `json:"failed"`
	Skipped int                        `json:"skipped"`
}

func DetectRecoveredVideoMime(declared string, payload []byte) (string, bool) {
	if len(payload) >= 12 {
		switch {
		case bytes.Equal(payload[4:8], []byte("ftyp")):
			return "video/mp4", true
		case bytes.HasPrefix(payload, []byte{0x1a, 0x45, 0xdf, 0xa3}):
			return "video/webm", true
		case bytes.HasPrefix(payload, []byte("OggS")):
			return "video/ogg", true
		case bytes.HasPrefix(payload, []byte("RIFF")) && bytes.Equal(payload[8:12], []byte("AVI ")):
			return "video/x-msvideo", true
		case bytes.HasPrefix(payload, []byte("FLV")):
			return "video/x-flv", true
		case bytes.HasPrefix(payload, []byte{0x47}) && len(payload) > 188 && payload[188] == 0x47:
			return "video/mp2t", true
		}
	}
	headerMime := strings.ToLower(strings.TrimSpace(strings.Split(declared, ";")[0]))
	if strings.HasPrefix(headerMime, "video/") && len(payload) > 0 {
		detected := strings.ToLower(strings.TrimSpace(strings.Split(http.DetectContentType(payload), ";")[0]))
		if detected == "application/octet-stream" || strings.HasPrefix(detected, "video/") {
			return headerMime, true
		}
	}
	return "", false
}
