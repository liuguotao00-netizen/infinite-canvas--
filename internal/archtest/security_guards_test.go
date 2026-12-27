package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"

	"mfncanvas/internal/shared/billingrules"
)

func pkgImportAlias(file *ast.File, targetPath string, defaultName string) (string, bool) {
	for _, imp := range file.Imports {
		value, err := strconv.Unquote(imp.Path.Value)
		if err != nil || value != targetPath {
			continue
		}
		if imp.Name != nil {
			if imp.Name.Name == "_" || imp.Name.Name == "." {
				return "", false
			}
			return imp.Name.Name, true
		}
		return defaultName, true
	}
	return "", false
}

func isOSFileType(expr ast.Expr, osAlias string) bool {
	if osAlias == "" || expr == nil {
		return false
	}
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	ident, ok := sel.X.(*ast.Ident)
	return ok && ident.Name == osAlias && sel.Sel.Name == "File"
}

func isOSFileProducerCall(expr ast.Expr, osAlias string) bool {
	if osAlias == "" || expr == nil {
		return false
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	ident, ok := sel.X.(*ast.Ident)
	if !ok || ident.Name != osAlias {
		return false
	}
	switch sel.Sel.Name {
	case "Open", "OpenFile", "Create", "CreateTemp", "NewFile":
		return true
	default:
		return false
	}
}

func exprCarriesOSFile(expr ast.Expr, fileVars map[string]bool, osAlias, ioAlias, bufioAlias string) bool {
	if expr == nil {
		return false
	}
	switch n := expr.(type) {
	case *ast.ParenExpr:
		return exprCarriesOSFile(n.X, fileVars, osAlias, ioAlias, bufioAlias)
	case *ast.Ident:
		return fileVars[n.Name]
	case *ast.CallExpr:
		if isOSFileProducerCall(n, osAlias) {
			return true
		}
		sel, ok := n.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		ident, ok := sel.X.(*ast.Ident)
		if !ok || len(n.Args) == 0 {
			return false
		}
		if ioAlias != "" && ident.Name == ioAlias {
			switch sel.Sel.Name {
			case "LimitReader", "NewSectionReader", "TeeReader":
				return exprCarriesOSFile(n.Args[0], fileVars, osAlias, ioAlias, bufioAlias)
			case "MultiReader":
				for _, arg := range n.Args {
					if exprCarriesOSFile(arg, fileVars, osAlias, ioAlias, bufioAlias) {
						return true
					}
				}
			}
		}
		if bufioAlias != "" && ident.Name == bufioAlias {
			switch sel.Sel.Name {
			case "NewReader", "NewReaderSize":
				return exprCarriesOSFile(n.Args[0], fileVars, osAlias, ioAlias, bufioAlias)
			}
		}
	}
	return false
}

func inspectNoNopCloserOnOSFile(from string, file *ast.File) []violation {
	ioAlias, hasIO := pkgImportAlias(file, "io", "io")
	if !hasIO {
		return nil
	}
	osAlias, _ := pkgImportAlias(file, "os", "os")
	bufioAlias, _ := pkgImportAlias(file, "bufio", "bufio")

	var violations []violation
	occurrence := 0

	inspectBlock := func(params *ast.FieldList, body *ast.BlockStmt) {
		if body == nil {
			return
		}
		fileVars := map[string]bool{}
		if params != nil {
			for _, field := range params.List {
				if isOSFileType(field.Type, osAlias) {
					for _, name := range field.Names {
						fileVars[name.Name] = true
					}
				}
			}
		}
		ast.Inspect(body, func(node ast.Node) bool {
			switch n := node.(type) {
			case *ast.ValueSpec:
				if isOSFileType(n.Type, osAlias) {
					for _, name := range n.Names {
						fileVars[name.Name] = true
					}
				}
				for idx, val := range n.Values {
					if idx < len(n.Names) && exprCarriesOSFile(val, fileVars, osAlias, ioAlias, bufioAlias) {
						fileVars[n.Names[idx].Name] = true
					}
				}
			case *ast.AssignStmt:
				// 形如 f, err := os.Open(...) 或 limited := io.LimitReader(f, n)
				if len(n.Rhs) == 1 && len(n.Lhs) >= 1 {
					if exprCarriesOSFile(n.Rhs[0], fileVars, osAlias, ioAlias, bufioAlias) {
						if id, ok := n.Lhs[0].(*ast.Ident); ok && id.Name != "_" {
							fileVars[id.Name] = true
						}
					}
				} else {
					for idx, rhs := range n.Rhs {
						if idx < len(n.Lhs) && exprCarriesOSFile(rhs, fileVars, osAlias, ioAlias, bufioAlias) {
							if id, ok := n.Lhs[idx].(*ast.Ident); ok && id.Name != "_" {
								fileVars[id.Name] = true
							}
						}
					}
				}
			case *ast.CallExpr:
				sel, ok := n.Fun.(*ast.SelectorExpr)
				if !ok || len(n.Args) != 1 {
					return true
				}
				ident, ok := sel.X.(*ast.Ident)
				if !ok || ident.Name != ioAlias || sel.Sel.Name != "NopCloser" {
					return true
				}
				if exprCarriesOSFile(n.Args[0], fileVars, osAlias, ioAlias, bufioAlias) {
					occurrence++
					violations = append(violations, violation{
						Kind: "nopcloser-on-os-file",
						From: from,
						To:   ioAlias + ".NopCloser(*os.File)#" + strconv.Itoa(occurrence),
					})
				}
			}
			return true
		})
	}

	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			inspectBlock(d.Type.Params, d.Body)
		}
	}
	return violations
}

// TestNoNopCloserOnOSFile 永久禁止使用 io.NopCloser 直接或经 LimitReader/SectionReader/bufio 间接包装 *os.File，
// 避免调用方 Close() 时静默丢弃底层文件句柄导致 FD 泄漏（BLK-08 永久门禁）。
func TestNoNopCloserOnOSFile(t *testing.T) {
	graph := loadTestGraph(t)
	var violations []violation
	for _, importPath := range graph.Order {
		pkg := graph.Packages[importPath]
		if strings.HasPrefix(pkg.ImportPath, "mfncanvas/internal/archtest") {
			continue
		}
		for _, parsed := range parsePackageFiles(t, pkg) {
			from := pkg.ImportPath + "/" + parsed.Name
			violations = append(violations, inspectNoNopCloserOnOSFile(from, parsed.File)...)
		}
	}
	assertNoViolations(t, "nopcloser-on-os-file", "禁止对 *os.File（含 LimitReader/SectionReader/bufio 包装）调用 io.NopCloser，必须使用绑定 file.Close() 的 ReadCloser（如 limitReadCloser）防 FD 泄漏", violations)
}

func TestNoNopCloserOnOSFileDetectsViolations(t *testing.T) {
	src := `package sample

import (
	"bufio"
	"bytes"
	"io"
	"os"
)

func badDirect(f *os.File) io.ReadCloser {
	return io.NopCloser(f)
}

func badLimited() io.ReadCloser {
	f, _ := os.Open("/tmp/a")
	r := io.LimitReader(f, 1024)
	return io.NopCloser(r)
}

func badBuffered() io.ReadCloser {
	f, _ := os.CreateTemp("", "x")
	return io.NopCloser(bufio.NewReader(f))
}

func okBytes(data []byte) io.ReadCloser {
	return io.NopCloser(bytes.NewReader(data))
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "sample.go", src, 0)
	if err != nil {
		t.Fatalf("parse sample: %v", err)
	}
	got := inspectNoNopCloserOnOSFile("sample/sample.go", file)
	if len(got) != 3 {
		t.Fatalf("expected 3 violations, got %d: %+v", len(got), got)
	}
}

// billingQuoteForbiddenControlKeys 是计费上下文严禁出现的高危控制键（防止用户借 input / imageParameters 注入篡改扣费主体、分组、上限或单价，BLK-01 永久门禁）。
var billingQuoteForbiddenControlKeys = []string{
	"accountId",
	"account_id",
	"billingAccountId",
	"billing_account_id",
	"creditAccountId",
	"credit_account_id",
	"userId",
	"user_id",
	"ownerId",
	"owner_id",
	"teamId",
	"team_id",
	"userGroup",
	"user_group",
	"chargeLimit",
	"charge_limit",
	"chargeLimitMicrocredits",
	"priceOverride",
	"price_override",
	"unitPrice",
	"costMicrocredits",
	"amountMicrocredits",
	"skipBilling",
	"skip_billing",
	"free",
	"discount",
	"rate",
	"multiplier",
	"channelId",
	"channel_id",
	"modelId",
	"model_id",
	"__proto__",
}

// TestBillingQuoteContextNoControlKeys 同时执行运行时黑盒断言与 AST 静态扫描，
// 永久保证 billingrules.BuildBillingQuoteContext 白名单不放行任何控制键，且业务层绝不直接向 QuoteContext 注入控制键（BLK-01 永久门禁）。
func TestBillingQuoteContextNoControlKeys(t *testing.T) {
	// 1. 运行时黑盒校验：在顶层 input 与嵌套 imageParameters 同时注入全部控制键，结果必须 100% 剔除。
	rawInput := map[string]any{
		"size":               "1024x1024",
		"quality":            "high",
		"videoSeconds":       5,
		"videoGenerateAudio": true,
	}
	nestedParams := map[string]any{
		"aspect_ratio": "16:9",
		"resolution":   "2K",
	}
	for _, key := range billingQuoteForbiddenControlKeys {
		rawInput[key] = "evil-injected"
		nestedParams[key] = "evil-injected"
	}
	rawInput["imageParameters"] = nestedParams

	got := billingrules.BuildBillingQuoteContext(rawInput)
	forbiddenSet := make(map[string]bool, len(billingQuoteForbiddenControlKeys))
	for _, key := range billingQuoteForbiddenControlKeys {
		forbiddenSet[key] = true
		forbiddenSet[strings.ToLower(key)] = true
	}
	for k := range got {
		if forbiddenSet[k] || forbiddenSet[strings.ToLower(k)] {
			t.Fatalf("BuildBillingQuoteContext 泄漏控制键 %q: got=%v", k, got)
		}
	}
	if got["size"] != "1024x1024" || got["aspect_ratio"] != "16:9" {
		t.Fatalf("BuildBillingQuoteContext 合法白名单键缺失: got=%v", got)
	}

	// 2. AST 静态门禁：禁止 billing/channels/generation/shared/billingrules 向名为 quoteCtx/quoteContext/QuoteContext 的 map 写入控制键字面量。
	graph := loadTestGraph(t)
	var violations []violation
	for _, importPath := range graph.Order {
		if !strings.HasPrefix(importPath, "mfncanvas/internal/modules/billing") &&
			!strings.HasPrefix(importPath, "mfncanvas/internal/modules/channels") &&
			!strings.HasPrefix(importPath, "mfncanvas/internal/modules/generation") &&
			!strings.HasPrefix(importPath, "mfncanvas/internal/shared/billingrules") {
			continue
		}
		pkg := graph.Packages[importPath]
		for _, parsed := range parsePackageFiles(t, pkg) {
			from := pkg.ImportPath + "/" + parsed.Name
			ast.Inspect(parsed.File, func(node ast.Node) bool {
				assign, ok := node.(*ast.AssignStmt)
				if !ok {
					return true
				}
				for _, lhs := range assign.Lhs {
					idxExpr, ok := lhs.(*ast.IndexExpr)
					if !ok {
						continue
					}
					mapName := strings.ToLower(exprBaseName(idxExpr.X))
					if !strings.Contains(mapName, "quotecontext") && !strings.Contains(mapName, "quotectx") {
						continue
					}
					lit, ok := idxExpr.Index.(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						continue
					}
					key, err := strconv.Unquote(lit.Value)
					if err != nil {
						continue
					}
					if forbiddenSet[key] || forbiddenSet[strings.ToLower(key)] {
						violations = append(violations, violation{
							Kind: "billing-quote-context-control-key",
							From: from,
							To:   mapName + "[" + strconv.Quote(key) + "]",
						})
					}
				}
				return true
			})
		}
	}
	assertNoViolations(t, "billing-quote-context-control-key", "严禁向计费 QuoteContext 写入扣费主体/分组/限额/单价等控制键（必须走显式强类型字段）", violations)
}

func exprBaseName(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return e.Sel.Name
	default:
		return ""
	}
}
