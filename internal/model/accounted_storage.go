package model

import "unicode/utf8"

// AccountedTextBytes 统计计入任务数据配额的 UTF-8 字节长度（与 DB LENGTH 在 utf8 文本上一致）。
func AccountedTextBytes(parts ...string) int64 {
	var total int64
	for _, part := range parts {
		if part == "" {
			continue
		}
		total += int64(len([]byte(part)))
	}
	return total
}

// AccountedRuneBytes 用 rune 计数近似字节（仅测试或显示）；配额以 AccountedTextBytes 为准。
func AccountedRuneBytes(parts ...string) int64 {
	var total int64
	for _, part := range parts {
		if part == "" {
			continue
		}
		total += int64(utf8.RuneCountInString(part))
	}
	return total
}

func (t *Task) syncCountedStorageBytes() {
	if t == nil {
		return
	}
	t.StorageBytes = AccountedTextBytes(t.Prompt, t.InputJSON, t.ResultJSON, t.Error, t.TextDraft)
}

func (a *ApiCallLog) syncCountedStorageBytes() {
	if a == nil {
		return
	}
	a.StorageBytes = AccountedTextBytes(a.RequestBody, a.ResponseBody, a.Error)
}

func (l *ImageGenerationLog) syncCountedStorageBytes() {
	if l == nil {
		return
	}
	if l.DeletedAt != "" {
		l.StorageBytes = 0
		return
	}
	l.StorageBytes = AccountedTextBytes(l.PayloadJSON)
}

func (l *VideoGenerationLog) syncCountedStorageBytes() {
	if l == nil {
		return
	}
	if l.DeletedAt != "" {
		l.StorageBytes = 0
		return
	}
	l.StorageBytes = AccountedTextBytes(l.PayloadJSON)
}