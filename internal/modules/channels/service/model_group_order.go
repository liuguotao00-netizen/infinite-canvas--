package service

import (
	"strings"
	"unicode/utf8"

	"mfncanvas/internal/platform/kernel"
)

const maxModelGroupOrderCount = 200

// ModelGroupOrderConfig 持久化在 settings 表 model_group_order_v1 键中的双分组排序配置：
// ModelGroupOrder 控制管理端分组排序，DisplayGroupOrder 控制前台选模器一级聚合模型排序。
type ModelGroupOrderConfig struct {
	ModelGroupOrder   []string `json:"modelGroupOrder"`
	DisplayGroupOrder []string `json:"displayGroupOrder"`
}

// NormalizeModelGroupOrder 校验并清洗分组名称列表（去空白、去重、最多 200 项、单项不超过 160 字）。
func NormalizeModelGroupOrder(order []string) ([]string, error) {
	if len(order) > maxModelGroupOrderCount {
		return nil, kernel.BadRequest("目录分组数量不能超过 200")
	}
	seen := make(map[string]bool, len(order))
	out := make([]string, 0, len(order))
	for _, raw := range order {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if utf8.RuneCountInString(name) > 160 {
			return nil, kernel.BadRequest("目录分组名称不能超过 160 字")
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out, nil
}
