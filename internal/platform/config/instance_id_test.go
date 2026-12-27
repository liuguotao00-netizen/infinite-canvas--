package config

import (
	"strings"
	"testing"
)

func TestInstanceIDPriorityAndStability(t *testing.T) {
	previous := Cfg.AgentInstanceID
	t.Cleanup(func() { Cfg.AgentInstanceID = previous })

	Cfg.AgentInstanceID = "  node-alpha-01  "
	if got := InstanceID(); got != "node-alpha-01" {
		t.Fatalf("InstanceID() = %q, want node-alpha-01", got)
	}

	// 超长实例名必须安全截断至 128 字节以内，避免写库超宽报错。
	Cfg.AgentInstanceID = strings.Repeat("x", 200)
	if got := InstanceID(); len(got) != maxInstanceIDBytes {
		t.Fatalf("clipped InstanceID len = %d, want %d", len(got), maxInstanceIDBytes)
	}

	// 未显式配置时应回退主机名或启动期稳定 ID，且同一进程内多次调用结果稳定一致。
	Cfg.AgentInstanceID = ""
	first := InstanceID()
	second := InstanceID()
	if first == "" || first != second {
		t.Fatalf("fallback InstanceID not stable: first=%q second=%q", first, second)
	}
}
