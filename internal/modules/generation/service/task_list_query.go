package service

import (
	"fmt"
	"strings"

	taskstate "mfncanvas/internal/shared/taskstate"
)

// CleanTaskQueryValues 去掉空白查询值，保留调用方传入的顺序。
func CleanTaskQueryValues(values []string) []string {
	out := make([]string, 0, len(values))
	seen := map[string]struct{}{}
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

// ResolveTaskListStatuses 解析列表 status/activeOnly：非法状态报错；二者同时存在时取交集，空交集表示无匹配。
func ResolveTaskListStatuses(activeOnly bool, statuses []string) ([]string, bool, error) {
	cleaned := CleanTaskQueryValues(statuses)
	for _, status := range cleaned {
		if !taskstate.IsTaskStatus(status) {
			return nil, false, fmt.Errorf("任务状态无效")
		}
	}
	if !activeOnly {
		return cleaned, false, nil
	}
	active := make([]string, 0, 2)
	for _, status := range taskstate.ActiveTaskStatuses() {
		active = append(active, string(status))
	}
	if len(cleaned) == 0 {
		return active, false, nil
	}
	allowed := map[string]struct{}{}
	for _, status := range active {
		allowed[status] = struct{}{}
	}
	intersected := make([]string, 0, len(cleaned))
	for _, status := range cleaned {
		if _, ok := allowed[status]; ok {
			intersected = append(intersected, status)
		}
	}
	if len(intersected) == 0 {
		return nil, true, nil
	}
	return intersected, false, nil
}
