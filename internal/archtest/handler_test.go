package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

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

func isMapTypeExpr(expr ast.Expr) bool {
	for {
		switch e := expr.(type) {
		case *ast.ParenExpr:
			expr = e.X
			continue
		case *ast.StarExpr:
			expr = e.X
			continue
		}
		break
	}
	switch typ := expr.(type) {
	case *ast.MapType:
		return true
	case *ast.SelectorExpr:
		return typ.Sel != nil && typ.Sel.Name == "H"
	}
	return false
}

func isMapResponseExpr(expr ast.Expr, mapVars map[string]bool) bool {
	for {
		switch e := expr.(type) {
		case *ast.ParenExpr:
			expr = e.X
			continue
		case *ast.UnaryExpr:
			if e.Op == token.AND {
				expr = e.X
				continue
			}
		}
		break
	}
	switch v := expr.(type) {
	case *ast.CompositeLit:
		return isMapTypeExpr(v.Type)
	case *ast.CallExpr:
		if id, ok := v.Fun.(*ast.Ident); ok && id.Name == "make" && len(v.Args) >= 1 {
			return isMapTypeExpr(v.Args[0])
		}
	case *ast.Ident:
		return mapVars != nil && mapVars[v.Name]
	}
	return false
}

// collectLocalMapVars 追踪函数体内声明/赋值为 map 或 gin.H 的局部变量，防止先赋给局部变量再传给 httpx.OK 绕过门禁。
func collectLocalMapVars(body *ast.BlockStmt) map[string]bool {
	vars := map[string]bool{}
	if body == nil {
		return vars
	}
	ast.Inspect(body, func(n ast.Node) bool {
		switch stmt := n.(type) {
		case *ast.ValueSpec:
			if stmt.Type != nil && isMapTypeExpr(stmt.Type) {
				for _, name := range stmt.Names {
					if name != nil && name.Name != "_" {
						vars[name.Name] = true
					}
				}
			}
			for i, val := range stmt.Values {
				if i < len(stmt.Names) && stmt.Names[i] != nil && stmt.Names[i].Name != "_" && isMapResponseExpr(val, vars) {
					vars[stmt.Names[i].Name] = true
				}
			}
		case *ast.AssignStmt:
			if len(stmt.Lhs) != len(stmt.Rhs) {
				return true
			}
			for i := range stmt.Lhs {
				lhs, ok := stmt.Lhs[i].(*ast.Ident)
				if !ok || lhs.Name == "_" {
					continue
				}
				if isMapResponseExpr(stmt.Rhs[i], vars) {
					vars[lhs.Name] = true
				}
			}
		}
		return true
	})
	return vars
}

// responseOKName 识别直接或通过包选择器调用的 JSON 响应输出函数，
// 包含 httpx.OK / OKConditional / OKCreated / ResponseOK / WriteJSON 与私有 writeJSON 辅助函数。
func responseOKName(fun ast.Expr) (string, bool) {
	switch fn := fun.(type) {
	case *ast.Ident:
		if fn.Name == "OK" || fn.Name == "OKConditional" || fn.Name == "OKCreated" || fn.Name == "ResponseOK" {
			return fn.Name, true
		}
		lower := strings.ToLower(fn.Name)
		if strings.HasSuffix(lower, "ok") || strings.HasPrefix(lower, "respond") || strings.Contains(lower, "writejson") {
			return fn.Name, true
		}
	case *ast.SelectorExpr:
		switch fn.Sel.Name {
		case "OK", "OKConditional", "OKCreated", "ResponseOK", "WriteJSON", "WriteJSONWithStatus":
			return fn.Sel.Name, true
		}
		if strings.Contains(strings.ToLower(fn.Sel.Name), "writejson") {
			return fn.Sel.Name, true
		}
	}
	return "", false
}

// isResponseCompositeWithMapData 识别 httpx.Response{Data: map[...]...} 或 Data 为局部 map 变量的绕过写法。
func isResponseCompositeWithMapData(expr ast.Expr, mapVars map[string]bool) bool {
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
		if ok && key.Name == "Data" && isMapResponseExpr(kv.Value, mapVars) {
			return true
		}
	}
	return false
}

func inspectHandlerMapResponses(from string, file *ast.File) []violation {
	var out []violation
	occurrence := 0
	inspectBlock := func(body *ast.BlockStmt) {
		if body == nil {
			return
		}
		mapVars := collectLocalMapVars(body)
		ast.Inspect(body, func(node ast.Node) bool {
			if lit, ok := node.(*ast.FuncLit); ok && lit.Body != body {
				return false
			}
			call, ok := node.(*ast.CallExpr)
			if !ok {
				if composite, isLit := node.(*ast.CompositeLit); isLit && isResponseCompositeWithMapData(composite, mapVars) {
					occurrence++
					out = append(out, violation{
						Kind: "handler-map-response",
						From: from,
						To:   "Response{Data:map}#" + strconv.Itoa(occurrence),
					})
				}
				return true
			}
			if len(call.Args) < 2 {
				return true
			}
			if name, ok := responseOKName(call.Fun); ok && isMapResponseExpr(call.Args[len(call.Args)-1], mapVars) {
				occurrence++
				out = append(out, violation{
					Kind: "handler-map-response",
					From: from,
					To:   name + "(map)#" + strconv.Itoa(occurrence),
				})
			}
			return true
		})
	}
	ast.Inspect(file, func(node ast.Node) bool {
		switch fn := node.(type) {
		case *ast.FuncDecl:
			inspectBlock(fn.Body)
		case *ast.FuncLit:
			inspectBlock(fn.Body)
		}
		return true
	})
	return out
}

func importAliasesForPath(file *ast.File, targetImportPath string) map[string]bool {
	aliases := map[string]bool{}
	defaultName := targetImportPath
	if idx := strings.LastIndexByte(targetImportPath, '/'); idx >= 0 {
		defaultName = targetImportPath[idx+1:]
	}
	for _, imp := range file.Imports {
		dep, err := strconv.Unquote(imp.Path.Value)
		if err != nil || dep != targetImportPath {
			continue
		}
		if imp.Name != nil {
			if imp.Name.Name != "_" && imp.Name.Name != "." {
				aliases[imp.Name.Name] = true
			}
			continue
		}
		aliases[defaultName] = true
	}
	return aliases
}

func inspectHandlerRawJSONDecoder(from string, file *ast.File) []violation {
	jsonAliases := importAliasesForPath(file, "encoding/json")
	if len(jsonAliases) == 0 {
		return nil
	}
	var out []violation
	occurrence := 0
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || selector.Sel.Name != "NewDecoder" {
			return true
		}
		ident, ok := selector.X.(*ast.Ident)
		if !ok || !jsonAliases[ident.Name] {
			return true
		}
		occurrence++
		out = append(out, violation{
			Kind: "handler-raw-json-decoder",
			From: from,
			To:   ident.Name + ".NewDecoder#" + strconv.Itoa(occurrence),
		})
		return true
	})
	return out
}

var forbiddenGinContextMethods = map[string]bool{
	"ShouldBind": true, "ShouldBindJSON": true, "ShouldBindQuery": true, "ShouldBindUri": true,
	"BindJSON": true, "AbortWithStatusJSON": true, "Data": true, "JSON": true, "IndentedJSON": true,
}

func extractGinContextParamNames(params *ast.FieldList, ginAliases map[string]bool) map[string]bool {
	if params == nil || len(ginAliases) == 0 {
		return nil
	}
	names := map[string]bool{}
	for _, field := range params.List {
		star, ok := field.Type.(*ast.StarExpr)
		if !ok {
			continue
		}
		sel, ok := star.X.(*ast.SelectorExpr)
		if !ok || sel.Sel == nil || sel.Sel.Name != "Context" {
			continue
		}
		pkg, ok := sel.X.(*ast.Ident)
		if !ok || !ginAliases[pkg.Name] {
			continue
		}
		for _, id := range field.Names {
			if id != nil && id.Name != "" && id.Name != "_" {
				names[id.Name] = true
			}
		}
	}
	return names
}

func inspectHandlerRawBinding(from string, file *ast.File) []violation {
	ginAliases := importAliasesForPath(file, "github.com/gin-gonic/gin")
	if len(ginAliases) == 0 {
		return nil
	}
	var out []violation
	occurrence := 0
	checkFn := func(ft *ast.FuncType, body *ast.BlockStmt) {
		if ft == nil || body == nil {
			return
		}
		ctxNames := extractGinContextParamNames(ft.Params, ginAliases)
		if len(ctxNames) == 0 {
			return
		}
		var walk func(node ast.Node, active map[string]bool)
		walk = func(node ast.Node, active map[string]bool) {
			if node == nil || len(active) == 0 {
				return
			}
			ast.Inspect(node, func(n ast.Node) bool {
				if n == nil {
					return false
				}
				if lit, ok := n.(*ast.FuncLit); ok && n != node {
					childActive := cloneBoolMap(active)
					if lit.Type != nil && lit.Type.Params != nil {
						for _, field := range lit.Type.Params.List {
							for _, id := range field.Names {
								if id != nil {
									delete(childActive, id.Name)
								}
							}
						}
					}
					if lit.Body != nil {
						walk(lit.Body, childActive)
					}
					return false
				}
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				selector, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || !forbiddenGinContextMethods[selector.Sel.Name] {
					return true
				}
				ident, ok := selector.X.(*ast.Ident)
				if !ok || !active[ident.Name] {
					return true
				}
				occurrence++
				out = append(out, violation{
					Kind: "handler-raw-binding",
					From: from,
					To:   ident.Name + "." + selector.Sel.Name + "#" + strconv.Itoa(occurrence),
				})
				return true
			})
		}
		walk(body, ctxNames)
	}
	ast.Inspect(file, func(node ast.Node) bool {
		switch fn := node.(type) {
		case *ast.FuncDecl:
			checkFn(fn.Type, fn.Body)
		case *ast.FuncLit:
			checkFn(fn.Type, fn.Body)
		}
		return true
	})
	return out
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
			from := pkg.ImportPath + "/" + parsed.Name
			for _, imp := range parsed.File.Imports {
				dep, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					continue
				}
				if forbiddenHandlerImport(dep) {
					importViolations = append(importViolations, violation{
						Kind: "handler-import",
						From: from,
						To:   dep,
					})
				}
			}
			mapViolations = append(mapViolations, inspectHandlerMapResponses(from, parsed.File)...)
		}
	}
	assertNoViolations(t, "handler-import", "handler 只依赖 httpx/kernel/middleware 与自身 service/dto（禁止 gorm/repository/model/platform/database）", importViolations)
	assertNoViolations(t, "handler-map-response", "handler 响应必须是显式 DTO，禁止 map[string]any/gin.H（含先赋值局部变量、OKConditional 与私有 writeJSON）", mapViolations)
}

// TestHandlerNoRawJSONDecoder 确保模块 handler 统一使用 httpx.DecodeJSON/DecodeJSONWithLimit，
// 基于 import 路径 "encoding/json" 追踪任意别名，禁止直接使用 NewDecoder。
func TestHandlerNoRawJSONDecoder(t *testing.T) {
	graph := loadTestGraph(t)
	var violations []violation
	for _, importPath := range graph.Order {
		pkg := graph.Packages[importPath]
		if !isHandlerPackage(pkg.ImportPath) {
			continue
		}
		for _, parsed := range parsePackageFiles(t, pkg) {
			from := pkg.ImportPath + "/" + parsed.Name
			violations = append(violations, inspectHandlerRawJSONDecoder(from, parsed.File)...)
		}
	}
	assertNoViolations(t, "handler-raw-json-decoder", "handler 必须使用 httpx.DecodeJSON/DecodeJSONWithLimit 统一解码", violations)
}

// TestHandlerNoRawBinding 确保 handler 不绕过 httpx 自建绑定或直接输出 map/JSON，
// 追踪全部 *gin.Context 任意参数名（不再硬编码 c）。
func TestHandlerNoRawBinding(t *testing.T) {
	graph := loadTestGraph(t)
	var violations []violation
	for _, importPath := range graph.Order {
		pkg := graph.Packages[importPath]
		if !isHandlerPackage(pkg.ImportPath) {
			continue
		}
		for _, parsed := range parsePackageFiles(t, pkg) {
			from := pkg.ImportPath + "/" + parsed.Name
			violations = append(violations, inspectHandlerRawBinding(from, parsed.File)...)
		}
	}
	assertNoViolations(t, "handler-raw-binding", "handler 必须使用 httpx 解码与显式 DTO 响应", violations)
}

// TestHandlerGuardsDetectBypassPatterns 验证三项 handler 门禁能拦截局部变量 map、别名 encoding/json 及非 c 命名的 *gin.Context。
func TestHandlerGuardsDetectBypassPatterns(t *testing.T) {
	src := `package sample

import (
	stdjson "encoding/json"
	mygin "github.com/gin-gonic/gin"
	"net/http"
)

type dto struct{ OK bool }

func bad(w http.ResponseWriter, r *http.Request, ginCtx *mygin.Context) {
	payload := map[string]any{"ok": true}
	var h mygin.H
	m := make(map[string]string)
	OK(w, payload)
	OK(w, h)
	_ = httpx.Response{Data: m}
	_ = stdjson.NewDecoder(r.Body)
	_ = ginCtx.ShouldBindJSON(&dto{})
	ginCtx.JSON(200, dto{OK: true})
}

func ok(w http.ResponseWriter, ginCtx *mygin.Context) {
	OK(w, dto{OK: true})
	_ = ginCtx.Param("id")
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "sample.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := inspectHandlerMapResponses("sample.go", file); len(got) != 3 {
		t.Fatalf("expected 3 local-map violations, got %d: %v", len(got), got)
	}
	if got := inspectHandlerRawJSONDecoder("sample.go", file); len(got) != 1 {
		t.Fatalf("expected 1 aliased json.NewDecoder violation, got %d: %v", len(got), got)
	}
	if got := inspectHandlerRawBinding("sample.go", file); len(got) != 2 {
		t.Fatalf("expected 2 non-c gin.Context binding violations, got %d: %v", len(got), got)
	}
}
