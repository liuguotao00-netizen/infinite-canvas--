package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

var directGormQueryMethods = map[string]bool{
	"Where": true, "First": true, "Take": true, "Last": true, "Find": true,
	"Scan": true, "Model": true, "Table": true, "Raw": true, "Exec": true,
	"Create": true, "Save": true, "Update": true, "Updates": true, "Delete": true,
	"Pluck": true, "Count": true,
}

// gormChainExclusiveMethods 属于 GORM 查询构建链高置信度方法，即便未显式导入 gorm.io/gorm 也可识别链式 GORM 构造。
var gormChainExclusiveMethods = map[string]bool{
	"Where": true, "First": true, "Take": true, "Last": true,
	"Model": true, "Table": true, "Updates": true, "Pluck": true,
	"Clauses": true, "Preload": true, "Joins": true, "Order": true, "Limit": true,
}

var gormChainReceiverNames = map[string]bool{
	"tx": true, "db": true, "store": true,
}

// gormChainRootIdent 沿链式调用（如 tx.WithContext(ctx).Clauses(...).Where(...) 或 svc.store.Model(...)）
// 向下追溯调用根标识符，供 agentadapters 等历史规则检测使用。
func gormChainRootIdent(expr ast.Expr) (string, bool) {
	for {
		switch e := expr.(type) {
		case *ast.Ident:
			return e.Name, gormChainReceiverNames[e.Name]
		case *ast.SelectorExpr:
			if gormChainReceiverNames[e.Sel.Name] {
				return e.Sel.Name, true
			}
			expr = e.X
		case *ast.CallExpr:
			sel, ok := e.Fun.(*ast.SelectorExpr)
			if !ok {
				return "", false
			}
			expr = sel.X
		case *ast.ParenExpr:
			expr = e.X
		default:
			return "", false
		}
	}
}

// importedPkgLocalNames 收集当前文件全部导入包的本地别名，用于区分 `strings.Count` 等包级函数与实例方法调用。
func importedPkgLocalNames(file *ast.File) map[string]bool {
	names := map[string]bool{}
	for _, imp := range file.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if imp.Name != nil {
			if imp.Name.Name != "_" && imp.Name.Name != "." {
				names[imp.Name.Name] = true
			}
			continue
		}
		if idx := strings.LastIndexByte(p, '/'); idx >= 0 {
			names[p[idx+1:]] = true
		} else {
			names[p] = true
		}
	}
	return names
}

// exprRootLabel 返回链式调用最底层根标识符名（用于诊断信息，不限定具体变量名）。
func exprRootLabel(expr ast.Expr) (string, bool) {
	for {
		switch e := expr.(type) {
		case *ast.Ident:
			return e.Name, true
		case *ast.SelectorExpr:
			expr = e.X
		case *ast.CallExpr:
			sel, ok := e.Fun.(*ast.SelectorExpr)
			if !ok {
				return "", false
			}
			expr = sel.X
		case *ast.ParenExpr:
			expr = e.X
		default:
			return "", false
		}
	}
}

// hasChainedGormMethod 判断 expr 自身是否已经包含链式 GORM 方法调用（如 q.Where(...).First(...)）。
func hasChainedGormMethod(expr ast.Expr) bool {
	for {
		switch e := expr.(type) {
		case *ast.CallExpr:
			sel, ok := e.Fun.(*ast.SelectorExpr)
			if !ok {
				return false
			}
			if directGormQueryMethods[sel.Sel.Name] || gormChainExclusiveMethods[sel.Sel.Name] {
				return true
			}
			expr = sel.X
		case *ast.ParenExpr:
			expr = e.X
		default:
			return false
		}
	}
}

// detectDirectGormQueriesInFile 扫描 application 源文件，基于 GORM 方法集识别任意变量名上的直写/链式 GORM 查询。
func detectDirectGormQueriesInFile(fset *token.FileSet, rel string, file *ast.File) []string {
	importsGorm := len(gormImportAliases(file)) > 0
	pkgNames := importedPkgLocalNames(file)
	var hits []string

	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || !directGormQueryMethods[sel.Sel.Name] {
			return true
		}
		// 包级函数调用（如 strings.Count、bytes.Count、os.Create）绝不是 GORM 实例查询。
		if ident, ok := sel.X.(*ast.Ident); ok && pkgNames[ident.Name] {
			return true
		}
		// 若文件未导入 gorm.io/gorm，仅拦截明确的 GORM 链式/独占方法调用，避免误伤 redis.Pipeliner.Exec(ctx) 等非 DB 对象。
		if !importsGorm && !gormChainExclusiveMethods[sel.Sel.Name] && !hasChainedGormMethod(sel.X) {
			return true
		}
		// 若文件导入了 gorm.io/gorm，仍排除明确的 Redis Pipeline（通常叫 pipe.Exec(ctx) 且无上游 GORM 链）。
		if sel.Sel.Name == "Exec" && !hasChainedGormMethod(sel.X) {
			if ident, ok := sel.X.(*ast.Ident); ok && strings.Contains(strings.ToLower(ident.Name), "pipe") {
				return true
			}
		}
		rootLabel, _ := exprRootLabel(sel.X)
		if rootLabel == "" {
			rootLabel = "<expr>"
		}
		pos := fset.Position(call.Pos())
		hits = append(hits, rel+":"+strconv.Itoa(pos.Line)+": application 层禁止直接或链式构造 GORM 查询 ("+rootLabel+"."+sel.Sel.Name+")，请下沉至 repository")
		return true
	})
	return hits
}

func TestNoSwallowedAgentErrorsAndActivityQueries(t *testing.T) {
	root, err := findRepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	bootDir := filepath.Join(root, "internal", "bootstrap")
	entries, err := os.ReadDir(bootDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() || strings.HasPrefix(entry.Name(), "._") || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		path := filepath.Join(bootDir, entry.Name())
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			assign, ok := n.(*ast.AssignStmt)
			if !ok || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
				return true
			}
			ident, ok := assign.Lhs[0].(*ast.Ident)
			if !ok || ident.Name != "_" {
				return true
			}
			call, ok := assign.Rhs[0].(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if recv, ok := sel.X.(*ast.Ident); ok && strings.Contains(strings.ToLower(recv.Name), "agent") {
				t.Errorf("%s: 禁止丢弃 Agent 调用错误: _ = %s.%s(...)", fset.Position(assign.Pos()), recv.Name, sel.Sel.Name)
			}
			return true
		})
	}

	adaptersDir := filepath.Join(bootDir, "agentadapters")
	adapterEntries, err := os.ReadDir(adaptersDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range adapterEntries {
		if entry.IsDir() || strings.HasPrefix(entry.Name(), "._") || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		adapterPath := filepath.Join(adaptersDir, entry.Name())
		adapterFile, err := parser.ParseFile(fset, adapterPath, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(adapterFile, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || !directGormQueryMethods[sel.Sel.Name] {
				return true
			}
			if rootName, isGorm := gormChainRootIdent(sel.X); isGorm {
				t.Errorf("%s: agentadapters/%s 禁止直接或链式构造 GORM 查询 (%s.%s)", fset.Position(call.Pos()), entry.Name(), rootName, sel.Sel.Name)
			}
			return true
		})
	}
}

// TestNoDirectGormQueriesInApplication 覆盖全部 14 个业务模块的 internal/modules/*/application，
// 严禁在用例编排层直接或链式构造 GORM 查询（不限于固定变量名 tx/db/store），所有持久化查询必须下沉至模块 repository。
func TestNoDirectGormQueriesInApplication(t *testing.T) {
	root, err := findRepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	modulesDir := filepath.Join(root, "internal", "modules")
	entries, err := os.ReadDir(modulesDir)
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	scannedModules := 0

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		appDir := filepath.Join(modulesDir, entry.Name(), "application")
		if info, statErr := os.Stat(appDir); statErr != nil || !info.IsDir() {
			continue
		}
		scannedModules++
		walkErr := filepath.WalkDir(appDir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil || d.IsDir() {
				return walkErr
			}
			name := d.Name()
			if strings.HasPrefix(name, "._") || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			file, parseErr := parser.ParseFile(fset, path, nil, 0)
			if parseErr != nil {
				return parseErr
			}
			rel, _ := filepath.Rel(root, path)
			for _, hit := range detectDirectGormQueriesInFile(fset, filepath.ToSlash(rel), file) {
				t.Error(hit)
			}
			return nil
		})
		if walkErr != nil {
			t.Fatal(walkErr)
		}
	}
	if scannedModules == 0 {
		t.Fatal("未扫描到任何模块的 application 目录")
	}
}

// TestNoDirectGormQueriesInApplicationDetectsArbitraryVarNames 验证基于 GORM 方法集的识别不依赖固定变量名，且不误报 strings.Count / Redis pipe.Exec。
func TestNoDirectGormQueriesInApplicationDetectsArbitraryVarNames(t *testing.T) {
	src := `package application

import (
	"context"
	"strings"
	"gorm.io/gorm"
)

type redisPipe interface{ Exec(context.Context) ([]any, error) }

func bad(conn *gorm.DB, handle *gorm.DB, pipe redisPipe) {
	_ = strings.Count("a-b", "-")
	_, _ = pipe.Exec(context.Background())
	var row any
	_ = conn.Where("id = ?", "1").First(&row)
	_ = handle.Model(&row).Updates(map[string]any{"x": 1})
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "sample.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	hits := detectDirectGormQueriesInFile(fset, "sample.go", file)
	if len(hits) != 4 {
		t.Fatalf("expected 4 hits (conn.Where, conn.First, handle.Model, handle.Updates), got %d: %v", len(hits), hits)
	}
}
