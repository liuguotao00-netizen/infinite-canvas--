package service

import (
	"testing"
)

func TestRunningHubNestedStatus(t *testing.T) {
	code, ok := RunningHubResponseCode(map[string]any{"code": float64(0), "data": map[string]any{"status": "running"}})
	if !ok || code != 804 {
		t.Fatalf("排队/运行状态不能被外层成功码覆盖：code=%d valid=%v", code, ok)
	}
}
