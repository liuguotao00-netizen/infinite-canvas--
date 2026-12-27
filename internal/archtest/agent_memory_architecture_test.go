package archtest

import (
	"strings"
	"testing"
)

// TestAgentMemoryPackageLayering 固化 Agent 记忆子域的单向依赖，防止后续改动形成循环或越层耦合。
func TestAgentMemoryPackageLayering(t *testing.T) {
	graph := loadTestGraph(t)
	pkg := func(suffix string) *Package {
		item := graph.Packages["mfncanvas/internal/modules/agent/"+suffix]
		if item == nil {
			t.Fatalf("缺少 Agent 包：%s", suffix)
		}
		return item
	}
	forbidden := map[string]map[string]bool{
		"dto": {
			"mfncanvas/internal/modules/agent/application":        true,
			"mfncanvas/internal/modules/agent/application/memory": true,
			"mfncanvas/internal/modules/agent/application/tools":  true,
			"mfncanvas/internal/modules/agent/repository":         true,
			"mfncanvas/internal/modules/agent/service":            true,
			"mfncanvas/internal/modules/agent/handler":            true,
			"mfncanvas/internal/modules/agent/runtime":            true,
		},
		"toolcatalog": {
			"mfncanvas/internal/modules/agent/application":        true,
			"mfncanvas/internal/modules/agent/application/memory": true,
			"mfncanvas/internal/modules/agent/application/tools":  true,
			"mfncanvas/internal/modules/agent/repository":         true,
			"mfncanvas/internal/modules/agent/service":            true,
			"mfncanvas/internal/modules/agent/handler":            true,
			"mfncanvas/internal/modules/agent/runtime":            true,
		},
		"service": {
			"mfncanvas/internal/modules/agent/application":        true,
			"mfncanvas/internal/modules/agent/application/memory": true,
			"mfncanvas/internal/modules/agent/application/tools":  true,
			"mfncanvas/internal/modules/agent/repository":         true,
			"mfncanvas/internal/modules/agent/handler":            true,
			"mfncanvas/internal/modules/agent/runtime":            true,
		},
		"repository": {
			"mfncanvas/internal/modules/agent/application":        true,
			"mfncanvas/internal/modules/agent/application/memory": true,
			"mfncanvas/internal/modules/agent/application/tools":  true,
			"mfncanvas/internal/modules/agent/service":            true,
			"mfncanvas/internal/modules/agent/handler":            true,
			"mfncanvas/internal/modules/agent/runtime":            true,
			"mfncanvas/internal/modules/agent/toolcatalog":        true,
		},
		"application/memory": {
			"mfncanvas/internal/modules/agent/application":       true,
			"mfncanvas/internal/modules/agent/application/tools": true,
			"mfncanvas/internal/modules/agent/handler":           true,
			"mfncanvas/internal/modules/agent/runtime":           true,
		},
		"application/tools": {
			"mfncanvas/internal/modules/agent/application":        true,
			"mfncanvas/internal/modules/agent/application/memory": true,
			"mfncanvas/internal/modules/agent/repository":         true,
			"mfncanvas/internal/modules/agent/handler":            true,
			"mfncanvas/internal/modules/agent/runtime":            true,
		},
		"handler": {
			"mfncanvas/internal/modules/agent/application/memory": true,
			"mfncanvas/internal/modules/agent/application/tools":  true,
			"mfncanvas/internal/modules/agent/repository":         true,
			"mfncanvas/internal/modules/agent/runtime":            true,
			"mfncanvas/internal/modules/agent/service":            true,
		},
	}
	for suffix, blocked := range forbidden {
		item := pkg(suffix)
		for _, dep := range item.Imports {
			if blocked[dep] {
				t.Errorf("Agent 包分层违规：%s 不得导入 %s", item.ImportPath, dep)
			}
			if strings.HasPrefix(dep, "mfncanvas/internal/modules/") && !strings.HasPrefix(dep, "mfncanvas/internal/modules/agent/") && dep != "mfncanvas/internal/modules/agent" {
				// dto/service/repository/memory 均不得直接依赖其他业务模块；handler/application 的跨模块依赖通过 ports。
				if suffix == "dto" || suffix == "service" || suffix == "repository" || suffix == "application/memory" || suffix == "application/tools" || suffix == "handler" {
					t.Errorf("Agent 包跨模块违规：%s 不得导入 %s", item.ImportPath, dep)
				}
			}
		}
	}
}
