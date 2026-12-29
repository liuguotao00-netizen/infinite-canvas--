package runtime

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

const (
	maxNDJSONLineBytes = 16 << 20
	maxStderrLineBytes = 64 * 1024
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

// readBoundedLine 使用 bufio.Reader 读取单行并在超过 limit 字节时流式丢弃该行剩余字节直至换行符或 EOF，
// 确保读取端永不因单行超限而提前停止消费管道、进而阻塞子进程写端。
func readBoundedLine(reader *bufio.Reader, limit int) ([]byte, bool, error) {
	var (
		buf       []byte
		oversized bool
	)
	for {
		frag, err := reader.ReadSlice('\n')
		if !oversized && len(frag) > 0 {
			if len(buf)+len(frag) > limit {
				oversized = true
				// 仅保留前 500 字节用于日志/错误摘要，后续字节全部流式丢弃以防内存膨胀。
				keep := 500
				if limit < keep {
					keep = limit
				}
				if len(buf) < keep {
					need := keep - len(buf)
					if need > len(frag) {
						need = len(frag)
					}
					buf = append(buf, frag[:need]...)
				}
			} else {
				buf = append(buf, frag...)
			}
		}
		if err == nil {
			return buf, oversized, nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if errors.Is(err, io.EOF) {
			return buf, oversized, io.EOF
		}
		return nil, false, err
	}
}

// ReadNDJSON 逐行读取并解析 NDJSON；单行上限 16MiB，超限或非法行均产出 protocol_error 并继续消费至 EOF，永不阻塞子进程。
func ReadNDJSON(r io.Reader, onLine func(NDJSONLine)) error {
	return readNDJSONWithLimit(r, maxNDJSONLineBytes, onLine)
}

func readNDJSONWithLimit(r io.Reader, limit int, onLine func(NDJSONLine)) error {
	reader := bufio.NewReaderSize(r, 64*1024)
	for {
		raw, oversized, err := readBoundedLine(reader, limit)
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if oversized {
			onLine(NDJSONLine{
				Type:    "protocol_error",
				Message: "NDJSON line exceeds limit: " + truncateLine(strings.TrimSpace(string(raw))),
			})
		} else {
			line := strings.TrimSpace(string(raw))
			if line != "" {
				var parsed NDJSONLine
				if unmarshalErr := json.Unmarshal([]byte(line), &parsed); unmarshalErr != nil {
					onLine(NDJSONLine{Type: "protocol_error", Message: truncateLine(line)})
				} else {
					onLine(parsed)
				}
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
	}
}

func truncateLine(line string) string {
	if len(line) > 500 {
		return line[:500] + "…"
	}
	return line
}
