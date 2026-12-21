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
	return baselineKey(v.Kind, v.From, v.To)
}

func assertBaseline(t *testing.T, kind, reason string, violations []violation) {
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
	if os.Getenv("UPDATE_ARCH_BASELINE") == "1" {
		if isCIEnvironment() {
			t.Fatal("CI 环境禁止设置 UPDATE_ARCH_BASELINE=1：基线只减不增且只能本地显式更新")
		}
		entries := make([]baselineEntry, 0, len(sorted))
		for _, item := range sorted {
			key := item.Key()
			entries = append(entries, baselineEntry{kind: kind, key: key, line: key + " # " + reason})
		}
		if err := writeBaselineKind(kind, entries); err != nil {
			t.Fatal(err)
		}
		return
	}
	baseline, err := loadBaseline()
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range sorted {
		if !baseline[item.Key()] {
			t.Errorf("新增架构违规（%s）：%s；%s", kind, item.Key(), reason)
		}
	}
}

// allowedModuleDeps 是计划 1.1 的模块依赖白名单；新增模块或依赖必须先更新计划与白名单。
var allowedModuleDeps = map[string]map[string]bool{
	"settings": {},
	"logs":     {"settings": true, "storage": true},
	"users":    {"settings": true, "storage": true},
	"auth":     {"users": true, "settings": true},
	"storage":  {"settings": true},
	"billing":  {"settings": true, "users": true},
	"channels": {"settings": true, "logs": true},
	"payment":  {"billing": true, "users": true, "storage": true, "settings": true},
	"generation": {
		"channels": true, "billing": true, "storage": true, "logs": true, "settings": true,
	},
	"canvas":    {"generation": true, "storage": true, "logs": true, "settings": true},
	"workflows": {"generation": true, "channels": true, "storage": true, "logs": true, "settings": true},
	"analytics": {"logs": true, "generation": true, "billing": true, "users": true, "storage": true, "channels": true},
	"admin": {
		"settings": true, "users": true, "storage": true, "logs": true, "billing": true,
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

func isHandlerPackage(importPath string) bool {
	if strings.HasPrefix(importPath, "mfncanvas/internal/handler") {
		return true
	}
	_, isModule := moduleName(importPath)
	return isModule && (strings.HasSuffix(importPath, "/handler") || strings.Contains(importPath, "/handler/"))
}

func forbiddenHandlerImport(importPath string) bool {
	if strings.HasPrefix(importPath, "gorm.io/") {
		return true
	}
	// handler 只能经模块 service/application 访问数据，禁止直接依赖 platform/database（GORM 事务/原始 SQL）。
	if importPath == "mfncanvas/internal/platform/database" || strings.HasPrefix(importPath, "mfncanvas/internal/platform/database/") {
		return true
	}
	for _, segment := range strings.Split(importPath, "/") {
		if segment == "repository" || segment == "model" {
			return true
		}
	}
	return false
}

func isMapResponse(expr ast.Expr) bool {
	for {
		if paren, ok := expr.(*ast.ParenExpr); ok {
			expr = paren.X
			continue
		}
		break
	}
	lit, ok := expr.(*ast.CompositeLit)
	if !ok {
		return false
	}
	switch typ := lit.Type.(type) {
	case *ast.MapType:
		return true
	case *ast.SelectorExpr:
		return typ.Sel.Name == "H"
	}
	return false
}

// responseOKName 识别直接或通过包选择器调用（如 httpx.OK / httpx.ResponseOK）以及常见响应 helper 的调用名。
func responseOKName(fun ast.Expr) (string, bool) {
	switch fn := fun.(type) {
	case *ast.Ident:
		if fn.Name == "OK" || fn.Name == "ResponseOK" {
			return fn.Name, true
		}
		lower := strings.ToLower(fn.Name)
		if strings.HasSuffix(lower, "ok") || strings.HasPrefix(lower, "respond") {
			return fn.Name, true
		}
	case *ast.SelectorExpr:
		if fn.Sel.Name == "OK" || fn.Sel.Name == "ResponseOK" || fn.Sel.Name == "WriteJSON" || fn.Sel.Name == "WriteJSONWithStatus" {
			return fn.Sel.Name, true
		}
	}
	return "", false
}

// isResponseCompositeWithMapData 识别 httpx.Response{Data: map[...]...} 这类绕过 OK helper 的 map 响应。
func isResponseCompositeWithMapData(expr ast.Expr) bool {
	lit, ok := expr.(*ast.CompositeLit)
	if !ok {
		return false
	}
	sel, ok := lit.Type.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Response" {
		return false
	}
	for _, element := range lit.Elts {
		kv, ok := element.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if ok && key.Name == "Data" && isMapResponse(kv.Value) {
			return true
		}
	}
	return false
}

func TestHandlerRules(t *testing.T) {
	graph := loadTestGraph(t)
	var importViolations []violation
	var mapViolations []violation
	for _, importPath := range graph.Order {
		pkg := graph.Packages[importPath]
		if !isHandlerPackage(pkg.ImportPath) {
			continue
		}
		parsedFiles := parsePackageFiles(t, pkg)
		for _, parsed := range parsedFiles {
			for _, imp := range parsed.File.Imports {
				dep, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					continue
				}
				if forbiddenHandlerImport(dep) {
					importViolations = append(importViolations, violation{
						Kind: "handler-import",
						From: pkg.ImportPath + "/" + parsed.Name,
						To:   dep,
					})
				}
			}
		}
		for _, parsed := range parsePackageFiles(t, pkg) {
			occurrence := 0
			ast.Inspect(parsed.File, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					if composite, isLit := node.(*ast.CompositeLit); isLit && isResponseCompositeWithMapData(composite) {
						occurrence++
						mapViolations = append(mapViolations, violation{
							Kind: "handler-map-response",
							From: pkg.ImportPath + "/" + parsed.Name,
							To:   "Response{Data:map}#" + strconv.Itoa(occurrence),
						})
					}
					return true
				}
				if len(call.Args) < 2 {
					return true
				}
				if name, ok := responseOKName(call.Fun); ok && isMapResponse(call.Args[len(call.Args)-1]) {
					occurrence++
					mapViolations = append(mapViolations, violation{
						Kind: "handler-map-response",
						From: pkg.ImportPath + "/" + parsed.Name,
						To:   name + "(map)#" + strconv.Itoa(occurrence),
					})
				}
				return true
			})
		}
	}
	assertBaseline(t, "handler-import", "handler 只依赖 httpx/kernel/middleware 与自身 service/dto（禁止 gorm/repository/model/platform/database）", importViolations)
	assertBaseline(t, "handler-map-response", "handler 响应必须是显式 DTO，禁止 map[string]any", mapViolations)
}

func httpImportAlias(file *ast.File) string {
	alias := "http"
	for _, imp := range file.Imports {
		value, err := strconv.Unquote(imp.Path.Value)
		if err != nil || value != "net/http" {
			continue
		}
		if imp.Name != nil && imp.Name.Name != "" && imp.Name.Name != "_" && imp.Name.Name != "." {
			return imp.Name.Name
		}
		return alias
	}
	return alias
}

func httpClientAllowed(importPath string) bool {
	return importPath == "mfncanvas/internal/platform/outbound" ||
		strings.HasPrefix(importPath, "mfncanvas/internal/outbound/") ||
		strings.HasPrefix(importPath, "mfncanvas/internal/platform/outbound")
}

// bareHTTPPackageFuncs 是 net/http 直接发起出站请求的包级入口与全局传输器；不在统一 outbound 包内禁止使用。
var bareHTTPPackageFuncs = map[string]bool{
	"Get": true, "Post": true, "Head": true, "PostForm": true,
	"DefaultClient": true, "DefaultTransport": true,
}

// forbiddenHTTPClientImports 是绕过 platform/outbound 的常见第三方 HTTP 客户端库。
var forbiddenHTTPClientImports = map[string]bool{
	"github.com/go-resty/resty/v2":          true,
	"github.com/imroc/req/v3":               true,
	"github.com/hashicorp/go-retryablehttp": true,
	"github.com/levigross/grequests":        true,
	"github.com/monaco-io/request":          true,
	"github.com/carlmjohnson/requests":      true,
}

func TestNoBareHTTPClient(t *testing.T) {
	graph := loadTestGraph(t)
	var violations []violation
	for _, importPath := range graph.Order {
		pkg := graph.Packages[importPath]
		if httpClientAllowed(pkg.ImportPath) || strings.HasPrefix(pkg.ImportPath, "mfncanvas/internal/archtest") {
			continue
		}
		for _, parsed := range parsePackageFiles(t, pkg) {
			alias := httpImportAlias(parsed.File)
			occurrence := 0
			for _, imp := range parsed.File.Imports {
				dep, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					continue
				}
				if forbiddenHTTPClientImports[dep] {
					occurrence++
					violations = append(violations, violation{
						Kind: "bare-http-client",
						From: pkg.ImportPath + "/" + parsed.Name,
						To:   "import " + dep + "#" + strconv.Itoa(occurrence),
					})
				}
			}
			ast.Inspect(parsed.File, func(node ast.Node) bool {
				var target string
				switch n := node.(type) {
				case *ast.SelectorExpr:
					if ident, ok := n.X.(*ast.Ident); ok && ident.Name == alias && bareHTTPPackageFuncs[n.Sel.Name] {
						target = alias + "." + n.Sel.Name
					}
				case *ast.CompositeLit:
					sel, ok := n.Type.(*ast.SelectorExpr)
					if !ok {
						return true
					}
					ident, ok := sel.X.(*ast.Ident)
					if ok && ident.Name == alias && (sel.Sel.Name == "Client" || sel.Sel.Name == "Transport") {
						target = alias + "." + sel.Sel.Name
					}
				}
				if target != "" {
					occurrence++
					violations = append(violations, violation{
						Kind: "bare-http-client",
						From: pkg.ImportPath + "/" + parsed.Name,
						To:   target + "#" + strconv.Itoa(occurrence),
					})
				}
				return true
			})
		}
	}
	assertBaseline(t, "bare-http-client", "出站请求必须走 platform/outbound（禁止 http.Get/Post/Head/DefaultClient/DefaultTransport、裸 http.Client/Transport 与第三方 HTTP 客户端）", violations)
}

func TestNoInitSideEffects(t *testing.T) {
	graph := loadTestGraph(t)
	var violations []violation
	for _, importPath := range graph.Order {
		pkg := graph.Packages[importPath]
		if strings.HasPrefix(pkg.ImportPath, "mfncanvas/internal/archtest") {
			continue
		}
		for _, parsed := range parsePackageFiles(t, pkg) {
			occurrence := 0
			for _, decl := range parsed.File.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if ok && fn.Recv == nil && fn.Name != nil && fn.Name.Name == "init" {
					occurrence++
					violations = append(violations, violation{
						Kind: "init-side-effect",
						From: pkg.ImportPath + "/" + parsed.Name,
						To:   "func init#" + strconv.Itoa(occurrence),
					})
				}
			}
		}
	}
	assertBaseline(t, "init-side-effect", "禁止包级 init 副作用（使用显式构造/注册）", violations)
}

var basicImmutableVarTypes = map[string]bool{
	"string": true, "bool": true, "byte": true, "rune": true,
	"int": true, "int8": true, "int16": true, "int32": true, "int64": true,
	"uint": true, "uint8": true, "uint16": true, "uint32": true, "uint64": true,
	"float32": true, "float64": true, "uintptr": true, "error": true,
}

func isMutableVarType(expr ast.Expr) bool {
	switch typ := expr.(type) {
	case *ast.MapType, *ast.ArrayType, *ast.StarExpr, *ast.StructType, *ast.FuncType, *ast.ChanType, *ast.InterfaceType:
		return true
	case *ast.SelectorExpr:
		if ident, ok := typ.X.(*ast.Ident); ok {
			if ident.Name == "sync" {
				return typ.Sel.Name == "Map" || typ.Sel.Name == "Mutex" || typ.Sel.Name == "RWMutex"
			}
			// embed.FS 是只读嵌入文件系统。
			if ident.Name == "embed" && typ.Sel.Name == "FS" {
				return false
			}
		}
		return true
	case *ast.Ident:
		return !basicImmutableVarTypes[typ.Name]
	}
	return false
}

// hasImmutableMarker 判断包级变量是否显式标注为只读不可变哨兵/配置（// archtest:immutable ...）。
func hasImmutableMarker(gen *ast.GenDecl, spec *ast.ValueSpec) bool {
	marker := "archtest:immutable"
	if gen != nil && gen.Doc != nil && strings.Contains(gen.Doc.Text(), marker) {
		return true
	}
	if spec != nil && spec.Doc != nil && strings.Contains(spec.Doc.Text(), marker) {
		return true
	}
	if spec != nil && spec.Comment != nil && strings.Contains(spec.Comment.Text(), marker) {
		return true
	}
	return false
}

// immutableGlobalConstructors 是返回不可变哨兵/只读对象的安全构造器，允许出现在包级变量初始化中。
var immutableGlobalConstructors = map[string]bool{
	"errors.New":           true,
	"fmt.Errorf":           true,
	"regexp.MustCompile":   true,
	"time.FixedZone":       true,
	"validator.New":        true,
	"redis.NewScript":      true,
	"protocol.NewRegistry": true,
	"newID":                true, // 返回随机字符串，不持有可变状态
}

func callTargetName(fun ast.Expr) string {
	switch fn := fun.(type) {
	case *ast.Ident:
		return fn.Name
	case *ast.SelectorExpr:
		if ident, ok := fn.X.(*ast.Ident); ok {
			return ident.Name + "." + fn.Sel.Name
		}
		return fn.Sel.Name
	}
	return ""
}

func isMutableVarValue(expr ast.Expr) bool {
	switch value := expr.(type) {
	case *ast.CompositeLit:
		if value.Type == nil {
			return false
		}
		switch value.Type.(type) {
		case *ast.MapType, *ast.ArrayType, *ast.StructType:
			return true
		case *ast.SelectorExpr:
			return true
		}
	case *ast.CallExpr:
		// 函数字面量立即执行初始化的 map/slice/缓存属于包级可变状态。
		if _, ok := value.Fun.(*ast.FuncLit); ok {
			return true
		}
		name := callTargetName(value.Fun)
		if ident, ok := value.Fun.(*ast.Ident); ok && (ident.Name == "make" || ident.Name == "new") {
			return true
		}
		if immutableGlobalConstructors[name] {
			return false
		}
		// var cache = newXState() / NewCache() 等构造函数返回的指针/状态对象同样属于包级可变全局状态。
		base := name
		if idx := strings.LastIndex(base, "."); idx >= 0 {
			base = base[idx+1:]
		}
		if strings.HasPrefix(strings.ToLower(base), "new") && len(base) > 3 {
			return true
		}
	case *ast.FuncLit, *ast.UnaryExpr:
		return true
	}
	return false
}

func TestNoPackageLevelMutableCache(t *testing.T) {
	graph := loadTestGraph(t)
	var violations []violation
	for _, importPath := range graph.Order {
		pkg := graph.Packages[importPath]
		if strings.HasPrefix(pkg.ImportPath, "mfncanvas/internal/archtest") {
			continue
		}
		for _, parsed := range parsePackageFiles(t, pkg) {
			for _, decl := range parsed.File.Decls {
				gen, ok := decl.(*ast.GenDecl)
				if !ok || gen.Tok != token.VAR {
					continue
				}
				for _, spec := range gen.Specs {
					valueSpec, ok := spec.(*ast.ValueSpec)
					if !ok {
						continue
					}
					if hasImmutableMarker(gen, valueSpec) {
						continue
					}
					mutable := valueSpec.Type != nil && isMutableVarType(valueSpec.Type)
					if !mutable {
						for _, value := range valueSpec.Values {
							if isMutableVarValue(value) {
								mutable = true
								break
							}
						}
					}
					if !mutable {
						continue
					}
					for _, name := range valueSpec.Names {
						if name.Name == "_" {
							continue
						}
						violations = append(violations, violation{Kind: "package-mutable-var", From: pkg.ImportPath, To: name.Name})
					}
				}
			}
		}
	}
	assertBaseline(t, "package-mutable-var", "禁止包级可变缓存/单例，状态归模块实例所有并可 Reset/Close", violations)
}

// TestHandlerNoRawJSONDecoder 确保模块 handler 统一使用 httpx.DecodeJSON/DecodeJSONWithLimit，
// 禁止再直接使用 json.NewDecoder(r.Body)。
func TestHandlerNoRawJSONDecoder(t *testing.T) {
	graph := loadTestGraph(t)
	var violations []violation
	for _, importPath := range graph.Order {
		pkg := graph.Packages[importPath]
		if !isHandlerPackage(pkg.ImportPath) {
			continue
		}
		for _, parsed := range parsePackageFiles(t, pkg) {
			occurrence := 0
			ast.Inspect(parsed.File, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				selector, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || selector.Sel.Name != "NewDecoder" {
					return true
				}
				ident, ok := selector.X.(*ast.Ident)
				if !ok || ident.Name != "json" {
					return true
				}
				occurrence++
				violations = append(violations, violation{
					Kind: "handler-raw-json-decoder",
					From: pkg.ImportPath + "/" + parsed.Name,
					To:   "json.NewDecoder#" + strconv.Itoa(occurrence),
				})
				return true
			})
		}
	}
	assertBaseline(t, "handler-raw-json-decoder", "handler 必须使用 httpx.DecodeJSON/DecodeJSONWithLimit 统一解码", violations)
}

// TestAnalyticsReadOnlyAggregateException 记录 analytics 模块的结构例外：
// 该模块只做跨域只读聚合与 handler 投影，不拥有 model/repository/service 目录与写表；
// 数据访问由 bootstrap 注入的只读查询端口完成（见 internal/bootstrap/http_analytics.go）。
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
	assertBaseline(t, "bootstrap-module-storage", "bootstrap 只能调用模块公开 service/application/只读 DTO/窄能力，禁止直接访问 repository/model 或 NewStore", violations)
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

func repoRootForTest(t *testing.T) string {
	t.Helper()
	root, err := findRepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	return root
}

var delayedServiceTypeNames = map[string]bool{
	"Service":              true,
	"Operations":           true,
	"Pricing":              true,
	"MembershipService":    true,
	"TopupService":         true,
	"UserDetailAggregator": true,
	"Plugins":              true,
}

func delayedServiceType(expr ast.Expr) bool {
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	selector, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	return delayedServiceTypeNames[selector.Sel.Name]
}

// TestBootstrapNoDelayedServiceVariables 禁止装配层用包级/局部 var 声明模块 service 类型变量做延迟绑定。
// 所有模块服务必须按无环顺序由构造函数一次性返回并显式注入。
func TestBootstrapNoDelayedServiceVariables(t *testing.T) {
	graph := loadTestGraph(t)
	var violations []violation
	for _, importPath := range graph.Order {
		pkg := graph.Packages[importPath]
		if pkg.ImportPath != "mfncanvas/internal/bootstrap" && !strings.HasPrefix(pkg.ImportPath, "mfncanvas/internal/bootstrap/") {
			continue
		}
		for _, parsed := range parsePackageFiles(t, pkg) {
			occurrence := 0
			ast.Inspect(parsed.File, func(node ast.Node) bool {
				decl, ok := node.(*ast.GenDecl)
				if !ok || decl.Tok != token.VAR {
					return true
				}
				for _, spec := range decl.Specs {
					valueSpec, ok := spec.(*ast.ValueSpec)
					if !ok || !delayedServiceType(valueSpec.Type) {
						continue
					}
					for _, name := range valueSpec.Names {
						occurrence++
						violations = append(violations, violation{
							Kind: "bootstrap-delayed-service",
							From: pkg.ImportPath + "/" + parsed.Name,
							To:   name.Name + "#" + strconv.Itoa(occurrence),
						})
					}
				}
				return true
			})
		}
	}
	assertBaseline(t, "bootstrap-delayed-service", "bootstrap 禁止延迟绑定模块 service 变量/指针", violations)
}

// TestHandlerNoRawBinding 确保 handler 不绕过 httpx 自建绑定或直接输出 map/JSON。
func TestHandlerNoRawBinding(t *testing.T) {
	graph := loadTestGraph(t)
	forbidden := map[string]bool{
		"ShouldBind": true, "ShouldBindJSON": true, "ShouldBindQuery": true, "ShouldBindUri": true,
		"BindJSON": true, "AbortWithStatusJSON": true, "Data": true, "JSON": true, "IndentedJSON": true,
	}
	var violations []violation
	for _, importPath := range graph.Order {
		pkg := graph.Packages[importPath]
		if !isHandlerPackage(pkg.ImportPath) {
			continue
		}
		for _, parsed := range parsePackageFiles(t, pkg) {
			occurrence := 0
			ast.Inspect(parsed.File, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				selector, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || !forbidden[selector.Sel.Name] {
					return true
				}
				// 仅拦截请求上下文 c 的输出/绑定方法，避免误伤业务对象同名字段。
				ident, ok := selector.X.(*ast.Ident)
				if !ok || ident.Name != "c" {
					return true
				}
				occurrence++
				violations = append(violations, violation{
					Kind: "handler-raw-binding",
					From: pkg.ImportPath + "/" + parsed.Name,
					To:   "c." + selector.Sel.Name + "#" + strconv.Itoa(occurrence),
				})
				return true
			})
		}
	}
	assertBaseline(t, "handler-raw-binding", "handler 必须使用 httpx 解码与显式 DTO 响应", violations)
}

// TestNoModuleFacadeReexports 禁止模块 service/public 门面通过 type alias/var/const 重导出 model/repository，
// 也禁止保留 public_facade.go 文件；对外 DTO 必须归属模块 dto 包，跨包窄能力必须是显式函数用例。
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
			// 同名导出在多个文件/包声明时无法用简单计数判断，跳过以避免误报。
			continue
		}
		if identCounts[name] <= 1 {
			violations = append(violations, violation{Kind: "unused-exported-api", From: files[0], To: name})
		}
	}
	assertBaseline(t, "unused-exported-api", "导出函数/类型必须被生产代码或测试引用；无引用死导出应删除", violations)
}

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
	assertBaseline(t, "module-facade-reexport", "禁止模块门面重导出 model/repository（对外 DTO 归属 dto 包，窄能力为显式函数）", violations)
}
