package archtest

import (
	"strings"
	"testing"
)

const agentModulePrefix = "mfncanvas/internal/modules/agent/"

func agentPackages(t *testing.T) map[string][]string {
	t.Helper()
	graph := loadTestGraph(t)
	result := map[string][]string{}
	for importPath, pkg := range graph.Packages {
		if !strings.HasPrefix(importPath, agentModulePrefix) {
			continue
		}
		result[importPath] = pkg.Imports
	}
	return result
}

func isAgentSubpackage(importPath, suffix string) bool {
	return strings.HasPrefix(importPath, agentModulePrefix+suffix)
}

func TestAgentStrictPortBoundary(t *testing.T) {
	for importPath, imports := range agentPackages(t) {
		for _, dep := range imports {
			if moduleName, ok := moduleName(dep); ok && moduleName != "agent" {
				t.Errorf("agent 模块禁止导入其他业务模块：%s -> %s", importPath, dep)
			}
		}
	}
}

func TestAgentRepositoryBoundary(t *testing.T) {
	for importPath, imports := range agentPackages(t) {
		if !isAgentSubpackage(importPath, "repository") {
			continue
		}
		for _, dep := range imports {
			if strings.HasPrefix(dep, agentModulePrefix) && !strings.HasPrefix(dep, agentModulePrefix+"dto") && !strings.HasPrefix(dep, agentModulePrefix+"model") {
				t.Errorf("agent repository 仅可依赖 dto/model：%s -> %s", importPath, dep)
			}
			if strings.Contains(dep, "gorm.io/") && dep != "gorm.io/gorm" && dep != "gorm.io/gorm/clause" {
				t.Errorf("agent repository 仅允许 gorm 直接访问：%s -> %s", importPath, dep)
			}
		}
	}
}

func TestAgentRuntimeBoundary(t *testing.T) {
	for importPath, imports := range agentPackages(t) {
		if !isAgentSubpackage(importPath, "runtime") {
			continue
		}
		for _, dep := range imports {
			if strings.HasPrefix(dep, agentModulePrefix) && !strings.HasPrefix(dep, agentModulePrefix+"dto") {
				t.Errorf("agent runtime 仅可依赖 dto：%s -> %s", importPath, dep)
			}
			for _, forbidden := range []string{"net/http", "gorm.io/", "database/sql"} {
				if dep == forbidden || strings.HasPrefix(dep, forbidden) {
					t.Errorf("agent runtime 禁止 HTTP/DB 依赖：%s -> %s", importPath, dep)
				}
			}
		}
	}
}

func TestAgentHandlerBoundaries(t *testing.T) {
	for importPath, imports := range agentPackages(t) {
		inBridge := isAgentSubpackage(importPath, "handler/bridge")
		inPublicHandler := isAgentSubpackage(importPath, "handler") && !inBridge
		for _, dep := range imports {
			if inPublicHandler {
				if strings.HasPrefix(dep, agentModulePrefix+"repository") || strings.HasPrefix(dep, agentModulePrefix+"runtime") || strings.HasPrefix(dep, "gorm.io/") {
					t.Errorf("agent handler 禁止依赖 repository/runtime/GORM：%s -> %s", importPath, dep)
				}
			}
			if inBridge {
				if strings.HasPrefix(dep, "mfncanvas/internal/") &&
					!strings.HasPrefix(dep, agentModulePrefix+"application") &&
					!strings.HasPrefix(dep, agentModulePrefix+"dto") &&
					!strings.HasPrefix(dep, "mfncanvas/internal/platform/httpx") &&
					!strings.HasPrefix(dep, "mfncanvas/internal/platform/redis") {
					t.Errorf("agent handler/bridge 只允许依赖 application/dto/httpx/redis：%s -> %s", importPath, dep)
				}
				if strings.HasPrefix(dep, agentModulePrefix+"repository") || strings.HasPrefix(dep, "gorm.io/") {
					t.Errorf("agent handler/bridge 禁止依赖 repository/DB：%s -> %s", importPath, dep)
				}
			}
		}
	}
}

func TestAgentToolsBoundary(t *testing.T) {
	for importPath, imports := range agentPackages(t) {
		if !isAgentSubpackage(importPath, "application/tools") {
			continue
		}
		for _, dep := range imports {
			for _, forbidden := range []string{
				agentModulePrefix + "repository", agentModulePrefix + "runtime",
				agentModulePrefix + "handler", "net/http", "gorm.io/",
			} {
				if dep == forbidden || strings.HasPrefix(dep, forbidden+"/") {
					t.Errorf("agent tools 禁止依赖 repository/runtime/handler/HTTP/DB：%s -> %s", importPath, dep)
				}
			}
			if strings.HasPrefix(dep, agentModulePrefix) && !strings.HasPrefix(dep, agentModulePrefix+"dto") &&
				!strings.HasPrefix(dep, agentModulePrefix+"service") && strings.HasPrefix(dep, agentModulePrefix+"application") && !strings.HasPrefix(dep, agentModulePrefix+"application/tools") {
				// tools 不得反向依赖 application 根包，避免循环。
				t.Errorf("agent tools 不得依赖 application 根包：%s -> %s", importPath, dep)
			}
		}
	}
}

func TestAgentApplicationDoesNotImportOtherModules(t *testing.T) {
	for importPath, imports := range agentPackages(t) {
		if !strings.HasPrefix(importPath, agentModulePrefix+"application") {
			continue
		}
		for _, dep := range imports {
			if moduleName, ok := moduleName(dep); ok && moduleName != "agent" {
				t.Errorf("agent application 禁止导入业务模块：%s -> %s", importPath, dep)
			}
		}
	}
}
