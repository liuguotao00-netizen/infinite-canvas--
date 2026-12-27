package runtime

import (
	"bufio"
	"encoding/json"
	"io"
	"strings"
)

// NDJSONLine 是 Node stdout 的一行 JSON 输出。
type NDJSONLine struct {
	Type          string          `json:"type"`
	Event         json.RawMessage `json:"event,omitempty"`
	SessionJSONL  string          `json:"sessionJsonl,omitempty"`
	Aborted       bool            `json:"aborted,omitempty"`
	Code          string          `json:"code,omitempty"`
	Message       string          `json:"message,omitempty"`
	Level         string          `json:"level,omitempty"`
	PID           int             `json:"pid,omitempty"`
	ContextUsage  json.RawMessage `json:"contextUsage,omitempty"`
	ModelFallback string          `json:"modelFallbackMessage,omitempty"`
}

// ReadNDJSON 逐行读取并解析 NDJSON；单行上限 16MiB，非法行作为 error Line 返回而不中断进程。
func ReadNDJSON(r io.Reader, onLine func(NDJSONLine)) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 16<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var parsed NDJSONLine
		if err := json.Unmarshal([]byte(line), &parsed); err != nil {
			onLine(NDJSONLine{Type: "protocol_error", Message: truncateLine(line)})
			continue
		}
		onLine(parsed)
	}
	return scanner.Err()
}

func truncateLine(line string) string {
	if len(line) > 500 {
		return line[:500] + "…"
	}
	return line
}
