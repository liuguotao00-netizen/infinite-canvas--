package model

import "strings"

// NormalizeCanvasLeaseField 统一租约字段路径：空串表示整节点；
// metadata. 前缀与裸字段视为同一字段（如 metadata.content 与 content）。
func NormalizeCanvasLeaseField(field string) string {
	field = strings.TrimSpace(field)
	if field == "" {
		return ""
	}
	if strings.HasPrefix(field, "metadata.") {
		field = strings.TrimPrefix(field, "metadata.")
	}
	return strings.TrimSpace(field)
}

// CanvasLeaseFieldsConflict 判断两个租约/凭据字段作用域是否冲突：
// 空字段表示整节点，与任意字段冲突；非空字段仅与同字段（归一化后）或整节点冲突。
func CanvasLeaseFieldsConflict(a, b string) bool {
	na, nb := NormalizeCanvasLeaseField(a), NormalizeCanvasLeaseField(b)
	if na == "" || nb == "" {
		return true
	}
	return na == nb
}
