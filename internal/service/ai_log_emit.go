package service

import (
	"encoding/json"
	"fmt"
	"strings"

	"mfncanvas/internal/model"
)

const aiLogResponseBodyLimit = 256 * 1024

// summarizeAICallRequestBody 生成可写日志的请求体摘要（JSON 脱敏；其它类型只记字节数）。
func summarizeAICallRequestBody(body any) string {
	if body == nil {
		return ""
	}
	switch typed := body.(type) {
	case string:
		return summarizeAICallRequestText(typed)
	case []byte:
		return fmt.Sprintf("[binary body len=%d]", len(typed))
	default:
		return truncateLogText(formatAICallLogPayload(string(encodeAICallLogJSON(typed))), aiLogRequestTextLimit)
	}
}

// summarizeAICallRequestText 脱敏并压缩原始请求文本（JSON 或表单/二进制摘要）。
func summarizeAICallRequestText(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "{") || strings.HasPrefix(raw, "[") {
		return truncateLogText(formatAICallLogPayload(raw), aiLogRequestTextLimit)
	}
	return truncateLogText(redactLargePlainLogText(raw), aiLogRequestTextLimit)
}

func summarizeAICallResponseBody(body []byte) string {
	if len(body) == 0 {
		return ""
	}
	if len(body) > aiLogResponseBodyLimit {
		body = body[:aiLogResponseBodyLimit]
	}
	return truncateLogText(string(body), aiLogResponseBodyLimit)
}

func boolPtr(value bool) *bool {
	return &value
}

func encodeAICallLogJSON(value any) []byte {
	encoded, err := json.Marshal(value)
	if err != nil {
		return []byte(fmt.Sprintf("%v", value))
	}
	return encoded
}

func aiCallRequestKindFromMethod(method string) string {
	switch strings.ToUpper(strings.TrimSpace(method)) {
	case "GET", "HEAD":
		return model.AICallRequestKindPoll
	case "DELETE":
		return "cancel"
	default:
		return model.AICallRequestKindCreate
	}
}
