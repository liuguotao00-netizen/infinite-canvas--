package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
)

var (
	graphOnce sync.Once
	graphData *Graph
	graphErr  error
)

func loadTestGraph(t *testing.T) *Graph {
	t.Helper()
	graphOnce.Do(func() {
		graphData, graphErr = LoadGraph()
	})
	if graphErr != nil {
		t.Fatal(graphErr)
	}
	return graphData
}

type violation struct {
	Kind string
	From string
	To   string
}

func (v violation) Key() string {
	return v.Kind + "|" + v.From + "->" + v.To
}

// assertNoViolations 对架构违规采取零容忍策略，已移除迁移期基线豁免机制。
func assertNoViolations(t *testing.T, kind, reason string, violations []violation) {
	t.Helper()
	seen := map[string]bool{}
	sorted := make([]violation, 0, len(violations))
	for _, item := range violations {
		key := item.Key()
		if seen[key] {
			continue
		}
		seen[key] = true
		sorted = append(sorted, item)
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Key() < sorted[j].Key() })
	for _, item := range sorted {
		t.Errorf("架构违规（%s）：%s；%s", kind, item.Key(), reason)
	}
}

type parsedFile struct {
	Name string
	File *ast.File
}

func parsePackageFiles(t *testing.T, pkg *Package) []parsedFile {
	t.Helper()
	fset := token.NewFileSet()
	result := make([]parsedFile, 0, len(pkg.GoFiles))
	for _, name := range pkg.GoFiles {
		if strings.HasSuffix(name, "_test.go") || strings.HasPrefix(filepath.Base(name), "._") {
			continue
		}
		full := filepath.Join(pkg.Dir, name)
		file, err := parser.ParseFile(fset, full, nil, parser.ParseComments)
		if err != nil {
			t.Fatalf("parse %s: %v", full, err)
		}
		result = append(result, parsedFile{Name: filepath.Base(name), File: file})
	}
	return result
}

func repoRootForTest(t *testing.T) string {
	t.Helper()
	root, err := findRepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// allowedModuleDeps 是模块依赖白名单；新增模块或依赖必须先更新架构文档与白名单。
var allowedModuleDeps = map[string]map[string]bool{
	"settings":    {},
	"knowledge":   {},
	"poselibrary": {"storage": true, "settings": true},
	"logs":        {"settings": true, "storage": true},
	"users":       {"settings": true, "storage": true},
	"auth":        {"users": true, "settings": true},
	"storage":     {"settings": true},
	"billing":     {"settings": true, "users": true},
	"channels":    {"settings": true, "logs": true},
	"payment":     {"billing": true, "users": true, "storage": true, "settings": true},
	"generation": {
		"channels": true, "billing": true, "storage": true, "logs": true, "settings": true,
	},
	"canvas":    {"generation": true, "storage": true, "logs": true, "settings": true},
	"workflows": {"generation": true, "channels": true, "storage": true, "logs": true, "settings": true},
	"analytics": {"logs": true, "generation": true, "billing": true, "users": true, "storage": true, "channels": true},
	"agent":     {},
	"admin": {
		"settings": true, "knowledge": true, "poselibrary": true, "users": true, "storage": true, "logs": true, "billing": true,
		"channels": true, "payment": true, "workflows": true, "auth": true, "generation": true,
	},
}

func moduleName(importPath string) (string, bool) {
	const prefix = "mfncanvas/internal/modules/"
	if !strings.HasPrefix(importPath, prefix) {
		return "", false
	}
	rest := strings.TrimPrefix(importPath, prefix)
	if rest == "" {
		return "", false
	}
	name := rest
	if idx := strings.Index(rest, "/"); idx >= 0 {
		name = rest[:idx]
	}
	return name, true
}

func TestRepositoryNoCrossModuleServiceCalls(t *testing.T) {
	graph := loadTestGraph(t)
	const prefix = "mfncanvas/internal/modules/"
	for _, importPath := range graph.Order {
		pkg := graph.Packages[importPath]
		if !strings.HasPrefix(importPath, prefix) {
			continue
		}
		rest := strings.TrimPrefix(importPath, prefix)
		parts := strings.Split(rest, "/")
		if len(parts) < 2 || parts[1] != "repository" {
			continue
		}
		fromModule := parts[0]
		for _, dep := range pkg.Imports {
			if !strings.HasPrefix(dep, prefix) {
				continue
			}
			depRest := strings.TrimPrefix(dep, prefix)
			depParts := strings.Split(depRest, "/")
			if len(depParts) < 2 || depParts[0] == fromModule {
				continue
			}
			if depParts[1] == "service" || depParts[1] == "application" {
				t.Errorf("repository 禁止调用其他模块 service/application：%s -> %s", pkg.ImportPath, dep)
			}
		}
	}
}

func TestModuleDAG(t *testing.T) {
	graph := loadTestGraph(t)
	edges := map[string]map[string]bool{}
	for _, importPath := range graph.Order {
		pkg := graph.Packages[importPath]
		fromName, fromModule := moduleName(pkg.ImportPath)
		if !fromModule {
			continue
		}
		if _, ok := allowedModuleDeps[fromName]; !ok {
			t.Errorf("未在白名单登记的模块：%s", fromName)
			continue
		}
		for _, dep := range pkg.Imports {
			if strings.HasPrefix(dep, "mfncanvas/internal/handler") ||
				strings.HasPrefix(dep, "mfncanvas/internal/service") ||
				strings.HasPrefix(dep, "mfncanvas/internal/repository") ||
				strings.HasPrefix(dep, "mfncanvas/internal/model") ||
				strings.HasPrefix(dep, "mfncanvas/internal/transport/router") ||
				strings.HasPrefix(dep, "mfncanvas/internal/transport") ||
				strings.HasPrefix(dep, "mfncanvas/internal/bootstrap") ||
				strings.HasPrefix(dep, "mfncanvas/cmd/") {
				t.Errorf("模块包禁止依赖旧层/传输/装配：%s -> %s", pkg.ImportPath, dep)
			}
			toName, toModule := moduleName(dep)
			if !toModule || toName == fromName {
				continue
			}
			if !allowedModuleDeps[fromName][toName] {
				t.Errorf("模块依赖不在白名单：%s -> %s（包 %s -> %s）", fromName, toName, pkg.ImportPath, dep)
			}
			rest := strings.TrimPrefix(dep, "mfncanvas/internal/modules/"+toName)
			if strings.HasPrefix(rest, "/repository") || strings.HasPrefix(rest, "/model") ||
				strings.Contains(rest, "/repository/") || strings.Contains(rest, "/model/") {
				t.Errorf("禁止跨模块导入 repository/model：%s -> %s", pkg.ImportPath, dep)
			}
			if edges[fromName] == nil {
				edges[fromName] = map[string]bool{}
			}
			edges[fromName][toName] = true
		}
	}
	const (
		white = iota
		gray
		black
	)
	color := map[string]int{}
	var visit func(string)
	visit = func(name string) {
		color[name] = gray
		for next := range edges[name] {
			switch color[next] {
			case white:
				visit(next)
			case gray:
				t.Errorf("模块依赖成环：%s -> %s", name, next)
			}
		}
		color[name] = black
	}
	for name := range allowedModuleDeps {
		if color[name] == white {
			visit(name)
		}
	}
}

func TestPlatformSharedNoReverseDeps(t *testing.T) {
	graph := loadTestGraph(t)
	for _, importPath := range graph.Order {
		pkg := graph.Packages[importPath]
		isPlatform := strings.HasPrefix(pkg.ImportPath, "mfncanvas/internal/platform/")
		isShared := strings.HasPrefix(pkg.ImportPath, "mfncanvas/internal/shared/")
		if !isPlatform && !isShared {
			continue
		}
		for _, dep := range pkg.Imports {
			if strings.HasPrefix(dep, "mfncanvas/internal/modules/") ||
				strings.HasPrefix(dep, "mfncanvas/internal/handler") ||
				strings.HasPrefix(dep, "mfncanvas/internal/service") ||
				strings.HasPrefix(dep, "mfncanvas/internal/repository") ||
				strings.HasPrefix(dep, "mfncanvas/internal/model") ||
				strings.HasPrefix(dep, "mfncanvas/internal/transport/router") ||
				strings.HasPrefix(dep, "mfncanvas/internal/transport") ||
				strings.HasPrefix(dep, "mfncanvas/internal/bootstrap") ||
				strings.HasPrefix(dep, "mfncanvas/cmd/") {
				t.Errorf("platform/shared 禁止反向依赖上层：%s -> %s", pkg.ImportPath, dep)
			}
			if isPlatform && strings.HasPrefix(dep, "mfncanvas/internal/shared/") {
				t.Errorf("platform 禁止依赖 shared：%s -> %s", pkg.ImportPath, dep)
			}
		}
	}
}

// TestAnalyticsReadOnlyAggregateException 记录 analytics 模块的结构例外：
// 该模块只做跨域只读聚合与 handler 投影，不拥有 model/repository/service 目录与写表；
// 数据访问由 bootstrap 注入的只读查询端口完成（见 internal/bootstrap/wiring_analytics.go）。
func TestAnalyticsReadOnlyAggregateException(t *testing.T) {
	graph := loadTestGraph(t)
	found := false
	for _, importPath := range graph.Order {
		pkg := graph.Packages[importPath]
		if !strings.HasPrefix(pkg.ImportPath, "mfncanvas/internal/modules/analytics") {
			continue
		}
		found = true
		rest := strings.TrimPrefix(pkg.ImportPath, "mfncanvas/internal/modules/analytics")
		for _, forbidden := range []string{"/model", "/repository", "/service", "/application"} {
			if rest == forbidden || strings.HasPrefix(rest, forbidden+"/") {
				t.Errorf("analytics 只读聚合例外不得新增写层目录：%s", pkg.ImportPath)
			}
		}
	}
	if !found {
		t.Fatal("analytics module packages not found")
	}
}

// TestBootstrapNoModuleRepositoryOrModelAccess 确保装配层只通过模块公开 service/application/DTO/窄能力协作，
// 禁止直接导入其它模块的 model/repository/public 门面或在装配代码中调用 NewStore。
func TestBootstrapNoModuleRepositoryOrModelAccess(t *testing.T) {
	graph := loadTestGraph(t)
	var violations []violation
	for _, importPath := range graph.Order {
		pkg := graph.Packages[importPath]
		if pkg.ImportPath != "mfncanvas/internal/bootstrap" && !strings.HasPrefix(pkg.ImportPath, "mfncanvas/internal/bootstrap/") {
			continue
		}
		for _, parsed := range parsePackageFiles(t, pkg) {
			for _, imp := range parsed.File.Imports {
				dep, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					continue
				}
				rest := strings.TrimPrefix(dep, "mfncanvas/internal/modules/")
				if rest == dep {
					continue
				}
				parts := strings.Split(rest, "/")
				if len(parts) >= 2 && (parts[1] == "model" || parts[1] == "repository" || parts[1] == "public") {
					violations = append(violations, violation{
						Kind: "bootstrap-module-storage",
						From: pkg.ImportPath + "/" + parsed.Name,
						To:   dep,
					})
				}
			}
			occurrence := 0
			ast.Inspect(parsed.File, func(node ast.Node) bool {
				selector, ok := node.(*ast.SelectorExpr)
				if !ok || selector.Sel.Name != "NewStore" {
					return true
				}
				occurrence++
				violations = append(violations, violation{
					Kind: "bootstrap-module-storage",
					From: pkg.ImportPath + "/" + parsed.Name,
					To:   "NewStore#" + strconv.Itoa(occurrence),
				})
				return true
			})
		}
	}
	assertNoViolations(t, "bootstrap-module-storage", "bootstrap 只能调用模块公开 service/application/只读 DTO/窄能力，禁止直接访问 repository/model 或 NewStore", violations)
}

// TestSharedLayerPure 保证 internal/shared 只保留纯共享类型/规则：不含持久化 audit 与云存储驱动包，
// 且不直接依赖 GORM 或云厂商 SDK（持久化/驱动分别归属 platform/audit 与 platform/storage）。
func TestSharedLayerPure(t *testing.T) {
	for _, legacy := range []string{
		filepath.Join("internal", "shared", "audit"),
		filepath.Join("internal", "shared", "storage"),
	} {
		if _, err := os.Stat(filepath.Join(repoRootForTest(t), legacy)); err == nil {
			t.Errorf("shared 层禁止保留持久化/云驱动目录：%s", legacy)
		}
	}
	graph := loadTestGraph(t)
	forbiddenPrefixes := []string{
		"gorm.io/",
		"github.com/aws/",
		"github.com/aliyun/",
		"github.com/tencentyun/",
		"github.com/qiniu/",
		"github.com/volcengine/",
	}
	for _, importPath := range graph.Order {
		pkg := graph.Packages[importPath]
		if !strings.HasPrefix(pkg.ImportPath, "mfncanvas/internal/shared/") {
			continue
		}
		for _, dep := range pkg.Imports {
			for _, prefix := range forbiddenPrefixes {
				if strings.HasPrefix(dep, prefix) {
					t.Errorf("shared 层禁止依赖持久化/云 SDK：%s -> %s", pkg.ImportPath, dep)
				}
			}
		}
	}
}

func moduleImportAliases(file *ast.File) map[string]string {
	aliases := map[string]string{}
	for _, imp := range file.Imports {
		dep, err := strconv.Unquote(imp.Path.Value)
		if err != nil || !strings.HasPrefix(dep, "mfncanvas/internal/modules/") {
			continue
		}
		local := dep[strings.LastIndex(dep, "/")+1:]
		if imp.Name != nil && imp.Name.Name != "" && imp.Name.Name != "_" && imp.Name.Name != "." {
			local = imp.Name.Name
		}
		aliases[local] = dep
	}
	return aliases
}

// isModuleScopedType 判断类型表达式是否指向业务模块（mfncanvas/internal/modules/...）的类型，并返回导入路径与类型信息。
func isModuleScopedType(expr ast.Expr, modAliases map[string]string) (depPath, typeName, typeLabel string, isPointer bool, ok bool) {
	if expr == nil {
		return "", "", "", false, false
	}
	if star, isStar := expr.(*ast.StarExpr); isStar {
		isPointer = true
		expr = star.X
	}
	selector, isSel := expr.(*ast.SelectorExpr)
	if !isSel || selector.Sel == nil {
		return "", "", "", false, false
	}
	pkgIdent, isIdent := selector.X.(*ast.Ident)
	if !isIdent {
		return "", "", "", false, false
	}
	dep, isMod := modAliases[pkgIdent.Name]
	if !isMod {
		return "", "", "", false, false
	}
	return dep, selector.Sel.Name, pkgIdent.Name + "." + selector.Sel.Name, isPointer, true
}

// isPureModuleDataValue 判断函数内非闭包捕获的局部 var 是否属于纯数据/错误载体（如 /dto、/document 或 *Result/*Error）。
func isPureModuleDataValue(depPath, typeName string, isPtr bool) bool {
	if strings.HasSuffix(depPath, "/dto") || strings.Contains(depPath, "/dto/") ||
		strings.HasSuffix(depPath, "/document") || strings.Contains(depPath, "/document/") {
		return true
	}
	if isPtr {
		return false
	}
	for _, suffix := range []string{"Result", "Request", "Response", "Error", "Payload", "View", "Evidence", "Usage", "Snapshot", "Summary", "Entry", "Event"} {
		if strings.HasSuffix(typeName, suffix) {
			return true
		}
	}
	return false
}

// collectClosureCapturedIdents 收集函数体内「在闭包外声明、被嵌套闭包捕获引用」的标识符，
// 精准拦截「先 var 声明、再由闭包捕获、最后回填」的延迟绑定，同时排除闭包自身内部声明的局部解码变量。
func collectClosureCapturedIdents(body *ast.BlockStmt) map[string]bool {
	captured := map[string]bool{}
	if body == nil {
		return captured
	}
	ast.Inspect(body, func(n ast.Node) bool {
		lit, ok := n.(*ast.FuncLit)
		if !ok || lit.Body == nil {
			return true
		}
		localDeclared := map[string]bool{}
		if lit.Type != nil && lit.Type.Params != nil {
			for _, field := range lit.Type.Params.List {
				for _, id := range field.Names {
					if id != nil {
						localDeclared[id.Name] = true
					}
				}
			}
		}
		ast.Inspect(lit.Body, func(inner ast.Node) bool {
			switch s := inner.(type) {
			case *ast.ValueSpec:
				for _, id := range s.Names {
					if id != nil {
						localDeclared[id.Name] = true
					}
				}
			case *ast.AssignStmt:
				if s.Tok == token.DEFINE {
					for _, lhs := range s.Lhs {
						if id, ok := lhs.(*ast.Ident); ok {
							localDeclared[id.Name] = true
						}
					}
				}
			}
			return true
		})
		ast.Inspect(lit.Body, func(inner ast.Node) bool {
			if id, ok := inner.(*ast.Ident); ok && !localDeclared[id.Name] {
				captured[id.Name] = true
			}
			return true
		})
		return true
	})
	return captured
}

// collectDecodeTargetVars 收集函数体内作为 json.Unmarshal(..., &v) 或 errors.As(..., &v) 目标输出的局部变量名；
// 这类零值值类型用于反序列化/错误解包，不属于延迟绑定的模块服务变量。
func collectDecodeTargetVars(body *ast.BlockStmt) map[string]bool {
	targets := map[string]bool{}
	if body == nil {
		return targets
	}
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) < 2 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel == nil {
			return true
		}
		if sel.Sel.Name != "Unmarshal" && sel.Sel.Name != "As" {
			return true
		}
		unary, ok := call.Args[len(call.Args)-1].(*ast.UnaryExpr)
		if !ok || unary.Op != token.AND {
			return true
		}
		if id, ok := unary.X.(*ast.Ident); ok {
			targets[id.Name] = true
		}
		return true
	})
	return targets
}

func inspectBootstrapDelayedModuleVars(from string, file *ast.File) []violation {
	modAliases := moduleImportAliases(file)
	if len(modAliases) == 0 {
		return nil
	}
	var violations []violation
	occurrence := 0
	checkDecls := func(node ast.Node, isPkgLevel bool, decodeTargets, closureCaptured map[string]bool) {
		ast.Inspect(node, func(n ast.Node) bool {
			if _, ok := n.(*ast.FuncDecl); ok && n != node {
				return false
			}
			decl, ok := n.(*ast.GenDecl)
			if !ok || decl.Tok != token.VAR {
				return true
			}
			for _, spec := range decl.Specs {
				valueSpec, ok := spec.(*ast.ValueSpec)
				if !ok || len(valueSpec.Values) > 0 {
					continue
				}
				depPath, typeName, typeLabel, isPtr, isModType := isModuleScopedType(valueSpec.Type, modAliases)
				if !isModType {
					continue
				}
				for _, name := range valueSpec.Names {
					if name == nil || name.Name == "_" {
						continue
					}
					// 包级未初始化模块变量、或任意被闭包捕获的模块变量（典型延迟回填）一律零容忍拦截。
					if !isPkgLevel && !closureCaptured[name.Name] {
						if (!isPtr && decodeTargets[name.Name]) || isPureModuleDataValue(depPath, typeName, isPtr) {
							continue
						}
					}
					occurrence++
					violations = append(violations, violation{
						Kind: "bootstrap-delayed-service",
						From: from,
						To:   name.Name + "(" + typeLabel + ")#" + strconv.Itoa(occurrence),
					})
				}
			}
			return true
		})
	}
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.GenDecl:
			if d.Tok == token.VAR {
				checkDecls(d, true, nil, nil)
			}
		case *ast.FuncDecl:
			if d.Body != nil {
				checkDecls(d.Body, false, collectDecodeTargetVars(d.Body), collectClosureCapturedIdents(d.Body))
			}
		}
	}
	return violations
}

// TestBootstrapNoDelayedServiceVariables 禁止装配层用包级/局部未初始化 var 声明任何指向业务模块类型的变量做延迟绑定
// （不再限于硬编码的 7 个类型名；拦截所有模块服务/组件类型及任何被闭包捕获的未初始化模块变量）。
// 所有模块服务与运行时组件必须按无环顺序由构造函数一次性返回并显式注入。
func TestBootstrapNoDelayedServiceVariables(t *testing.T) {
	graph := loadTestGraph(t)
	var violations []violation
	for _, importPath := range graph.Order {
		pkg := graph.Packages[importPath]
		if pkg.ImportPath != "mfncanvas/internal/bootstrap" && !strings.HasPrefix(pkg.ImportPath, "mfncanvas/internal/bootstrap/") {
			continue
		}
		for _, parsed := range parsePackageFiles(t, pkg) {
			from := pkg.ImportPath + "/" + parsed.Name
			violations = append(violations, inspectBootstrapDelayedModuleVars(from, parsed.File)...)
		}
	}
	assertNoViolations(t, "bootstrap-delayed-service", "bootstrap 禁止未初始化延迟绑定任何业务模块类型变量/指针", violations)
}

// TestBootstrapNoDelayedServiceVariablesDetectsArbitraryTypes 验证不再局限于旧 7 个类型名，任何未初始化模块服务/闭包回填 var 均会被拦截。
func TestBootstrapNoDelayedServiceVariablesDetectsArbitraryTypes(t *testing.T) {
	src := `package bootstrap

import (
	agentapp "mfncanvas/internal/modules/agent/application"
	canvasmod "mfncanvas/internal/modules/canvas"
	genservice "mfncanvas/internal/modules/generation/service"
)

var globalHub *canvasmod.RealtimeHub

func wire() {
	var coordinator *agentapp.Coordinator
	var customEngine genservice.CustomEngine
	_ = func() { _ = coordinator; _ = customEngine; _ = globalHub }
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "sample.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := inspectBootstrapDelayedModuleVars("sample.go", file)
	if len(got) != 3 {
		t.Fatalf("expected 3 delayed module var violations, got %d: %v", len(got), got)
	}
}

// TestNoMiniredisInProduction 禁止全仓任何非测试包导入内存模拟库 github.com/alicebob/miniredis，
// 确保生产构建不包含测试替身依赖。
func TestNoMiniredisInProduction(t *testing.T) {
	root := repoRootForTest(t)
	fset := token.NewFileSet()
	var violations []violation

	for _, base := range []string{"internal", "cmd", "payment-sdk", "payment-plugins"} {
		dir := filepath.Join(root, base)
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(dir, func(path string, d os.DirEntry, walkErr error) error {
			if walkErr != nil || d.IsDir() {
				return walkErr
			}
			name := d.Name()
			if strings.HasPrefix(name, "._") || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			file, parseErr := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if parseErr != nil {
				return parseErr
			}
			rel, _ := filepath.Rel(root, path)
			rel = filepath.ToSlash(rel)
			for _, imp := range file.Imports {
				dep, uerr := strconv.Unquote(imp.Path.Value)
				if uerr != nil {
					continue
				}
				if dep == "github.com/alicebob/miniredis/v2" || strings.HasPrefix(dep, "github.com/alicebob/miniredis/") {
					violations = append(violations, violation{
						Kind: "miniredis-in-production",
						From: rel,
						To:   dep,
					})
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", base, err)
		}
	}
	assertNoViolations(t, "miniredis-in-production", "非测试包禁止导入 github.com/alicebob/miniredis", violations)
}

// TestNoUnusedExportedFunctionsAndTypes 检查仓库内没有任何引用的导出函数/类型（死导出）。
// 导出符号必须被生产代码或测试引用；删除旧兼容/死代码而非保留无用 API。
func TestNoUnusedExportedFunctionsAndTypes(t *testing.T) {
	root := repoRootForTest(t)
	fset := token.NewFileSet()
	identCounts := map[string]int{}
	declarations := map[string][]string{}
	parse := func(path string, isTest bool) {
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			if ident, ok := node.(*ast.Ident); ok && ident.IsExported() {
				identCounts[ident.Name]++
			}
			return true
		})
		if isTest {
			return
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil && d.Name != nil && d.Name.IsExported() {
					declarations[d.Name.Name] = append(declarations[d.Name.Name], rel)
				}
			case *ast.GenDecl:
				if d.Tok != token.TYPE {
					continue
				}
				for _, spec := range d.Specs {
					typeSpec, ok := spec.(*ast.TypeSpec)
					if ok && typeSpec.Name != nil && typeSpec.Name.IsExported() {
						declarations[typeSpec.Name.Name] = append(declarations[typeSpec.Name.Name], rel)
					}
				}
			}
		}
	}
	for _, base := range []string{"internal", "cmd", "payment-plugins", "payment-sdk"} {
		dir := filepath.Join(root, base)
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			continue
		}
		err := filepath.Walk(dir, func(path string, info os.FileInfo, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if info == nil || info.IsDir() {
				return nil
			}
			name := info.Name()
			if !strings.HasSuffix(name, ".go") || strings.HasPrefix(name, "._") {
				return nil
			}
			if strings.Contains(filepath.ToSlash(path), "/internal/archtest/") {
				return nil
			}
			parse(path, strings.HasSuffix(name, "_test.go"))
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	var violations []violation
	for name, files := range declarations {
		if len(files) > 1 {
			continue
		}
		if identCounts[name] <= 1 {
			violations = append(violations, violation{Kind: "unused-exported-api", From: files[0], To: name})
		}
	}
	assertNoViolations(t, "unused-exported-api", "导出函数/类型必须被生产代码或测试引用；无引用死导出应删除", violations)
}

// TestNoModuleFacadeReexports 禁止模块 service/public 门面通过 type alias/var/const 重导出 model/repository，
// 也禁止保留 public_facade.go 文件；对外 DTO 必须归属模块 dto 包，跨包窄能力必须是显式函数用例。
func TestNoModuleFacadeReexports(t *testing.T) {
	root := repoRootForTest(t)
	graph := loadTestGraph(t)
	var violations []violation

	modRoot := filepath.Join(root, "internal", "modules")
	_ = filepath.Walk(modRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return nil
		}
		if info.Name() == "public_facade.go" {
			rel, _ := filepath.Rel(root, path)
			violations = append(violations, violation{
				Kind: "module-facade-reexport",
				From: filepath.ToSlash(rel),
				To:   "public_facade.go",
			})
		}
		return nil
	})

	for _, importPath := range graph.Order {
		pkg := graph.Packages[importPath]
		if _, ok := moduleName(pkg.ImportPath); !ok {
			continue
		}
		for _, parsed := range parsePackageFiles(t, pkg) {
			modelAliases := map[string]string{}
			for _, imp := range parsed.File.Imports {
				dep, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					continue
				}
				if !strings.HasSuffix(dep, "/model") && !strings.HasSuffix(dep, "/repository") {
					continue
				}
				local := dep[strings.LastIndex(dep, "/")+1:]
				if imp.Name != nil && imp.Name.Name != "" && imp.Name.Name != "_" && imp.Name.Name != "." {
					local = imp.Name.Name
				}
				modelAliases[local] = dep[strings.LastIndex(dep, "/")+1:]
			}
			if len(modelAliases) == 0 {
				continue
			}
			from := pkg.ImportPath + "/" + parsed.Name
			for _, decl := range parsed.File.Decls {
				gen, ok := decl.(*ast.GenDecl)
				if !ok || (gen.Tok != token.TYPE && gen.Tok != token.VAR && gen.Tok != token.CONST) {
					continue
				}
				for _, spec := range gen.Specs {
					switch s := spec.(type) {
					case *ast.TypeSpec:
						if !s.Assign.IsValid() {
							continue
						}
						sel, ok := s.Type.(*ast.SelectorExpr)
						if !ok {
							continue
						}
						ident, ok := sel.X.(*ast.Ident)
						if !ok {
							continue
						}
						if target, ok := modelAliases[ident.Name]; ok {
							violations = append(violations, violation{
								Kind: "module-facade-reexport",
								From: from,
								To:   "type " + s.Name.Name + " = " + target + "." + sel.Sel.Name,
							})
						}
					case *ast.ValueSpec:
						keyword := "var"
						if gen.Tok == token.CONST {
							keyword = "const"
						}
						for i, value := range s.Values {
							sel, ok := value.(*ast.SelectorExpr)
							if !ok {
								continue
							}
							ident, ok := sel.X.(*ast.Ident)
							if !ok {
								continue
							}
							if target, ok := modelAliases[ident.Name]; ok {
								name := ""
								if i < len(s.Names) {
									name = s.Names[i].Name
								}
								violations = append(violations, violation{
									Kind: "module-facade-reexport",
									From: from,
									To:   keyword + " " + name + " = " + target + "." + sel.Sel.Name,
								})
							}
						}
					}
				}
			}
		}
	}
	assertNoViolations(t, "module-facade-reexport", "禁止模块门面重导出 model/repository（对外 DTO 归属 dto 包，窄能力为显式函数）", violations)
}
