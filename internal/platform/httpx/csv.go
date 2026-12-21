package httpx

import "strings"

// SafeCSVCell 防止 Excel/Sheets 把用户或上游可控字段解释为公式。
func SafeCSVCell(value string) string {
	if value == "" {
		return value
	}
	switch value[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + value
	default:
		return value
	}
}

func SafeCSVRow(values []string) []string {
	out := make([]string, len(values))
	for i, value := range values {
		out[i] = SafeCSVCell(strings.TrimRight(value, "\x00"))
	}
	return out
}
