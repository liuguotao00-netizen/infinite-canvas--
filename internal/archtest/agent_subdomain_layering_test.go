package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAgentSubdomainLayering 永久守卫 agent 模块 9 个纯子包的单向 DAG 分层与 ISP 仓储隔离边界：
//   - 5 个零 DB 纯子包（toolgate / tools / mediainspect / prompting / stuckguard）严禁依赖 repository、model、gorm、runtime、handler、application 根包及其他子包；
//   - 4 个窄仓储持久化子包（payment / waiting / mediabatch / memory）严禁依赖 repository 具体包、gorm、runtime、handler、application 根包及其他子包；
//   - handler 与 handler/bridge 严禁穿透依赖全部 9 个业务子包（通过 handler.MemoryUseCase 等领域窄接口解耦）。
func TestAgentSubdomainLayering(t *testing.T) {
	pkgs := agentPackages(t)

	zeroDBSubpackages := []string{
		"application/toolgate",
		"application/tools",
		"application/mediainspect",
		"application/prompting",
		"application/stuckguard",
	}
	narrowStoreSubpackages := []string{
		"application/payment",
		"application/waiting",
		"application/mediabatch",
		"application/memory",
	}
	allSubpackages := append(append([]string{}, zeroDBSubpackages...), narrowStoreSubpackages...)

	for importPath, imports := range pkgs {
		for _, sub := range zeroDBSubpackages {
			if !isAgentSubpackage(importPath, sub) {
				continue
			}
			for _, dep := range imports {
				if dep == agentModulePrefix+"application" {
					t.Errorf("零 DB 子包 %s 禁止反向依赖 application 根包: %s", sub, dep)
				}
				for _, other := range allSubpackages {
					if other != sub && isAgentSubpackage(dep, other) {
						t.Errorf("agent 子包禁止横向互相依赖: %s -> %s", importPath, dep)
					}
				}
				for _, forbidden := range []string{
					agentModulePrefix + "repository",
					agentModulePrefix + "model",
					agentModulePrefix + "runtime",
					agentModulePrefix + "handler",
					"gorm.io/",
				} {
					if dep == forbidden || strings.HasPrefix(dep, forbidden) {
						t.Errorf("零 DB 子包 %s 禁止依赖持久化/运行时/传输层: %s -> %s", sub, importPath, dep)
					}
				}
			}
		}

		for _, sub := range narrowStoreSubpackages {
			if !isAgentSubpackage(importPath, sub) {
				continue
			}
			for _, dep := range imports {
				if dep == agentModulePrefix+"application" {
					t.Errorf("窄仓储子包 %s 禁止反向依赖 application 根包: %s", sub, dep)
				}
				for _, other := range allSubpackages {
					if other != sub && isAgentSubpackage(dep, other) {
						t.Errorf("agent 子包禁止横向互相依赖: %s -> %s", importPath, dep)
					}
				}
				for _, forbidden := range []string{
					agentModulePrefix + "repository",
					agentModulePrefix + "runtime",
					agentModulePrefix + "handler",
					"gorm.io/",
				} {
					if dep == forbidden || strings.HasPrefix(dep, forbidden) {
						t.Errorf("窄仓储子包 %s 必须走本包窄 Store 接口，禁止依赖 repository/gorm/runtime/handler: %s -> %s", sub, importPath, dep)
					}
				}
			}
		}

		if isAgentSubpackage(importPath, "handler/bridge") {
			for _, dep := range imports {
				for _, sub := range allSubpackages {
					if isAgentSubpackage(dep, sub) {
						t.Errorf("handler/bridge 禁止穿透依赖业务子包: %s -> %s", importPath, dep)
					}
				}
			}
		} else if isAgentSubpackage(importPath, "handler") {
			for _, dep := range imports {
				for _, sub := range allSubpackages {
					if isAgentSubpackage(dep, sub) {
						t.Errorf("handler 禁止穿透依赖子包 %s: %s -> %s", sub, importPath, dep)
					}
				}
			}
		}
	}
}

// TestAgentApplicationServiceScaleGuard 永久防反弹门禁：
// 锁定 internal/modules/agent/application 根包的非测试文件数与 *Service 方法总数上限（当前精简后值 + 0 余量），
// 同时禁止包级函数以 *Service / Service 为参数来绕过方法数统计，防止重复逻辑回流堆积在 application 根包。
func TestAgentApplicationServiceScaleGuard(t *testing.T) {
	const (
		maxRootNonTestFiles = 42
		maxServiceMethods   = 158
	)
	appDir := filepath.Join(repoRootForTest(t), "internal", "modules", "agent", "application")
	entries, err := os.ReadDir(appDir)
	if err != nil {
		t.Fatalf("read agent application dir: %v", err)
	}
	fset := token.NewFileSet()
	fileCount := 0
	methodCount := 0
	isServiceTypeExpr := func(expr ast.Expr) bool {
		if star, isPtr := expr.(*ast.StarExpr); isPtr {
			expr = star.X
		}
		id, isIdent := expr.(*ast.Ident)
		return isIdent && id.Name == "Service"
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, "._") || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		fileCount++
		parsed, parseErr := parser.ParseFile(fset, filepath.Join(appDir, name), nil, 0)
		if parseErr != nil {
			t.Fatalf("parse %s: %v", name, parseErr)
		}
		for _, decl := range parsed.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			if fn.Recv != nil && len(fn.Recv.List) > 0 {
				if isServiceTypeExpr(fn.Recv.List[0].Type) {
					methodCount++
				}
				continue
			}
			// 禁止包级函数以 *Service / Service 作为参数变相规避方法数上限。
			if fn.Type != nil && fn.Type.Params != nil {
				for _, field := range fn.Type.Params.List {
					if isServiceTypeExpr(field.Type) {
						t.Errorf("agent/application/%s 包级函数 %s 禁止接收 *Service/Service 参数以规避门禁，请下沉至独立子包", name, fn.Name.Name)
					}
				}
			}
		}
	}
	if fileCount > maxRootNonTestFiles {
		t.Errorf("agent/application 根包非测试文件数超出防反弹上限: got=%d max=%d（请将新能力下沉到独立子包）", fileCount, maxRootNonTestFiles)
	}
	if methodCount > maxServiceMethods {
		t.Errorf("*application.Service 方法数超出防反弹上限: got=%d max=%d（禁止继续往 god-service 堆砌方法）", methodCount, maxServiceMethods)
	}
}
