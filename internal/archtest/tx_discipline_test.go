package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

// gormLifecycleHookMethods 是 GORM 规定的模型生命周期钩子签名（接收 *gorm.DB，但纯字段默认值填充不需要访问 DB）。
var gormLifecycleHookMethods = map[string]bool{
	"BeforeCreate": true, "AfterCreate": true,
	"BeforeSave": true, "AfterSave": true,
	"BeforeUpdate": true, "AfterUpdate": true,
	"BeforeDelete": true, "AfterDelete": true,
	"AfterFind": true,
}

// txHandleParamNames 识别明确表示事务/连接句柄的 *gorm.DB 参数名，区分于 directory/failedIDs 等子查询表达式参数。
var txHandleParamNames = map[string]bool{
	"tx": true, "store": true, "db": true, "unittx": true, "txdb": true, "conn": true,
}

func isTxHandleParamName(name string) bool {
	return txHandleParamNames[strings.ToLower(strings.TrimSpace(name))]
}

func isPoolFieldName(name string) bool {
	switch name {
	case "store", "db", "Store", "DB":
		return true
	}
	return false
}

// TestNoDiscardedTxParam 静态扫描 internal/modules、internal/bootstrap、internal/platform 全部非测试 Go 文件：
//  1. 禁止函数体内通过 `_ = <param>` 丢弃 *gorm.DB 参数；
//  2. 禁止函数签名使用空白参数 `_ *gorm.DB`（仅放行 GORM 标准模型生命周期钩子）；
//  3. 禁止函数签名声明具名 *gorm.DB 参数但在函数体内完全未引用；
//  4. 禁止接收 tx/store/db/unitTx 等 *gorm.DB 句柄参数的方法在非安全 nil 回退分支内访问外层接收者字段 svc.store/s.db/store.DB()，
//     防止在已持行锁的 PG 事务内绕回外层连接池导致连接池自死锁与事务快照撕裂。
func TestNoDiscardedTxParam(t *testing.T) {
	root, err := findRepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var violations []string

	scanRoots := []string{
		filepath.Join(root, "internal", "modules"),
		filepath.Join(root, "internal", "bootstrap"),
		filepath.Join(root, "internal", "platform"),
	}
	for _, scanRoot := range scanRoots {
		err = filepath.WalkDir(scanRoot, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				return nil
			}
			name := d.Name()
			if strings.HasPrefix(name, "._") || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			file, parseErr := parser.ParseFile(fset, path, nil, 0)
			if parseErr != nil {
				return parseErr
			}
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				rel = path
			}
			rel = filepath.ToSlash(rel)
			violations = append(violations, inspectTxDisciplineFile(fset, rel, file)...)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, violation := range violations {
		t.Error(violation)
	}
}

func inspectTxDisciplineFile(fset *token.FileSet, rel string, file *ast.File) []string {
	gormAliases := gormImportAliases(file)
	if len(gormAliases) == 0 {
		return nil
	}
	var violations []string
	ast.Inspect(file, func(n ast.Node) bool {
		switch fn := n.(type) {
		case *ast.FuncDecl:
			if fn.Body == nil || fn.Type == nil {
				return true
			}
			allowBlank := fn.Recv != nil && fn.Name != nil && gormLifecycleHookMethods[fn.Name.Name]
			recvName := receiverIdentName(fn.Recv)
			violations = append(violations, inspectTxFunction(fset, rel, fn.Name.Name, recvName, fn.Type, fn.Body, gormAliases, allowBlank)...)
		case *ast.FuncLit:
			if fn.Body == nil || fn.Type == nil {
				return true
			}
			violations = append(violations, inspectTxFunction(fset, rel, "<func literal>", "", fn.Type, fn.Body, gormAliases, false)...)
		}
		return true
	})
	return violations
}

func receiverIdentName(recv *ast.FieldList) string {
	if recv == nil || len(recv.List) == 0 || len(recv.List[0].Names) == 0 {
		return ""
	}
	name := recv.List[0].Names[0].Name
	if name == "_" {
		return ""
	}
	return name
}

func inspectTxFunction(
	fset *token.FileSet,
	relPath, funcName, recvName string,
	ft *ast.FuncType,
	body *ast.BlockStmt,
	gormAliases map[string]bool,
	allowBlankHook bool,
) []string {
	if ft == nil || ft.Params == nil || body == nil {
		return nil
	}
	var found []string
	namedParams := map[string]bool{}
	txHandles := map[string]bool{}
	for _, field := range ft.Params.List {
		if !isGormDBPtrType(field.Type, gormAliases) {
			continue
		}
		if len(field.Names) == 0 {
			if !allowBlankHook {
				pos := fset.Position(field.Pos())
				found = append(found, relPath+":"+strconv.Itoa(pos.Line)+": 函数 "+funcName+" 禁止未命名的 *gorm.DB 参数")
			}
			continue
		}
		for _, ident := range field.Names {
			if ident == nil {
				continue
			}
			if ident.Name == "_" {
				if !allowBlankHook {
					pos := fset.Position(ident.Pos())
					found = append(found, relPath+":"+strconv.Itoa(pos.Line)+": 函数 "+funcName+" 禁止空白丢弃参数 _ *gorm.DB")
				}
				continue
			}
			namedParams[ident.Name] = true
			if isTxHandleParamName(ident.Name) {
				txHandles[ident.Name] = true
			}
		}
	}
	if len(namedParams) == 0 {
		return found
	}

	// 1) 显式 `_ = <param>` 丢弃与完全未引用检测。
	used := map[string]bool{}
	discarded := map[string]bool{}
	found = append(found, findDiscardedAndTrackUsage(fset, relPath, funcName, body, namedParams, used, discarded)...)
	for param := range namedParams {
		if !used[param] && !discarded[param] {
			pos := fset.Position(ft.Pos())
			found = append(found, relPath+":"+strconv.Itoa(pos.Line)+": 函数 "+funcName+" 声明了 *gorm.DB 参数 "+param+" 但函数体内完全未引用")
		}
	}

	// 2) 接收 tx/store/db/unitTx 句柄参数的方法内禁止绕回外层接收者连接池字段（svc.store/s.db/store.DB()）。
	if recvName != "" && len(txHandles) > 0 {
		found = append(found, findReceiverPoolEscapes(fset, relPath, funcName, recvName, body, txHandles)...)
	}
	return found
}

func gormImportAliases(file *ast.File) map[string]bool {
	aliases := map[string]bool{}
	for _, spec := range file.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil || importPath != "gorm.io/gorm" {
			continue
		}
		if spec.Name != nil {
			if spec.Name.Name != "_" && spec.Name.Name != "." {
				aliases[spec.Name.Name] = true
			}
			continue
		}
		aliases["gorm"] = true
	}
	return aliases
}

func isGormDBPtrType(expr ast.Expr, gormAliases map[string]bool) bool {
	star, ok := expr.(*ast.StarExpr)
	if !ok {
		return false
	}
	sel, ok := star.X.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "DB" {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && gormAliases[pkg.Name]
}

// findDiscardedAndTrackUsage 遍历函数体（尊重嵌套闭包参数遮蔽），同时拦截 `_ = <param>` 与统计参数是否被有效引用。
func findDiscardedAndTrackUsage(fset *token.FileSet, relPath, funcName string, body *ast.BlockStmt, txParams, used, discarded map[string]bool) []string {
	var found []string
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
						for _, ident := range field.Names {
							if ident != nil {
								delete(childActive, ident.Name)
							}
						}
					}
				}
				if lit.Body != nil {
					walk(lit.Body, childActive)
				}
				return false
			}
			if assign, ok := n.(*ast.AssignStmt); ok && assign.Tok == token.ASSIGN && len(assign.Lhs) == len(assign.Rhs) {
				hasDiscard := false
				for i := range assign.Lhs {
					lhs, okL := assign.Lhs[i].(*ast.Ident)
					rhs, okR := assign.Rhs[i].(*ast.Ident)
					if okL && okR && lhs.Name == "_" && active[rhs.Name] {
						hasDiscard = true
						discarded[rhs.Name] = true
						pos := fset.Position(assign.Pos())
						found = append(found, relPath+":"+strconv.Itoa(pos.Line)+": 函数 "+funcName+" 禁止丢弃 *gorm.DB 参数: _ = "+rhs.Name)
					}
				}
				if hasDiscard {
					return false
				}
			}
			if ident, ok := n.(*ast.Ident); ok && active[ident.Name] {
				used[ident.Name] = true
			}
			return true
		})
	}
	walk(body, txParams)
	return found
}

// isNilCheckOf 判断条件是否为 `<ident> == nil`（允许在事务参数为 nil 时回退默认连接池）。
func isNilCheckOf(cond ast.Expr, names map[string]bool) bool {
	bin, ok := cond.(*ast.BinaryExpr)
	if !ok || bin.Op != token.EQL {
		return false
	}
	return (isIdentInSet(bin.X, names) && isNilIdent(bin.Y)) || (isIdentInSet(bin.Y, names) && isNilIdent(bin.X))
}

// isNotNilCheckOf 判断条件是否为 `<ident> != nil`。
func isNotNilCheckOf(cond ast.Expr, names map[string]bool) bool {
	bin, ok := cond.(*ast.BinaryExpr)
	if !ok || bin.Op != token.NEQ {
		return false
	}
	return (isIdentInSet(bin.X, names) && isNilIdent(bin.Y)) || (isIdentInSet(bin.Y, names) && isNilIdent(bin.X))
}

func isIdentInSet(expr ast.Expr, names map[string]bool) bool {
	id, ok := expr.(*ast.Ident)
	return ok && names[id.Name]
}

func isNilIdent(expr ast.Expr) bool {
	id, ok := expr.(*ast.Ident)
	return ok && id.Name == "nil"
}

func isReceiverPoolSelector(expr ast.Expr, recvName string) (*ast.SelectorExpr, bool) {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || !isPoolFieldName(sel.Sel.Name) {
		return nil, false
	}
	id, ok := sel.X.(*ast.Ident)
	return sel, ok && id.Name == recvName
}

// isNilFallbackHelperBody 识别极简的 nil 回退 helper（如 `if tx != nil { return tx }; return s.store`）。
func isNilFallbackHelperBody(body *ast.BlockStmt, txAliases map[string]bool) bool {
	if body == nil || len(body.List) != 2 {
		return false
	}
	ifStmt, ok := body.List[0].(*ast.IfStmt)
	if !ok || ifStmt.Else != nil || !isNotNilCheckOf(ifStmt.Cond, txAliases) {
		return false
	}
	if len(ifStmt.Body.List) != 1 {
		return false
	}
	if _, ok := ifStmt.Body.List[0].(*ast.ReturnStmt); !ok {
		return false
	}
	_, ok = body.List[1].(*ast.ReturnStmt)
	return ok
}

// findReceiverPoolEscapes 在持事务句柄的方法内检测访问外层接收者池字段（svc.store/s.db/store.DB()）的连接池逃逸。
// 仅放行：
//   - `if tx == nil { ... }`（或 `db := tx; if db == nil { ... }`）内的安全 nil 回退分支；
//   - 极简 nil 回退 helper（`if tx != nil { return tx }; return s.store`）；
//   - `WithStore`/`withStore` 风格的字段赋左值 `svc.store = tx` 与指针比较 `tx != svc.store`。
func findReceiverPoolEscapes(fset *token.FileSet, relPath, funcName, recvName string, body *ast.BlockStmt, txHandles map[string]bool) []string {
	aliases := cloneBoolMap(txHandles)
	// 追踪同函数内 `db := tx` 这类局部别名，便于识别 `if db == nil { db = s.store }` 的安全 nil 回退。
	ast.Inspect(body, func(n ast.Node) bool {
		assign, ok := n.(*ast.AssignStmt)
		if !ok || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
			return true
		}
		lhs, okL := assign.Lhs[0].(*ast.Ident)
		rhs, okR := assign.Rhs[0].(*ast.Ident)
		if okL && okR && aliases[rhs.Name] && lhs.Name != "_" {
			aliases[lhs.Name] = true
		}
		return true
	})

	if isNilFallbackHelperBody(body, aliases) {
		return nil
	}

	var found []string
	var visit func(node ast.Node)
	visit = func(node ast.Node) {
		if node == nil {
			return
		}
		switch n := node.(type) {
		case *ast.IfStmt:
			if n.Init != nil {
				visit(n.Init)
			}
			visit(n.Cond)
			// `if tx == nil { ... }` 分支内允许回退读取外层默认连接池；但 Else 分支仍处于 tx != nil 路径必须检查。
			if !isNilCheckOf(n.Cond, aliases) {
				visit(n.Body)
			}
			if n.Else != nil {
				visit(n.Else)
			}
			return
		case *ast.AssignStmt:
			// 允许 `svc.store = tx` 这类浅拷贝构造赋值（左值写入接收者字段本身不发起外层查询）。
			for _, lhs := range n.Lhs {
				if _, isPool := isReceiverPoolSelector(lhs, recvName); isPool {
					continue
				}
				visit(lhs)
			}
			for _, rhs := range n.Rhs {
				visit(rhs)
			}
			return
		case *ast.BinaryExpr:
			// 允许 `tx != svc.store` / `tx == svc.store` 指针相等判断。
			if n.Op == token.EQL || n.Op == token.NEQ {
				_, leftPool := isReceiverPoolSelector(n.X, recvName)
				_, rightPool := isReceiverPoolSelector(n.Y, recvName)
				if (leftPool && isIdentInSet(n.Y, aliases)) || (rightPool && isIdentInSet(n.X, aliases)) {
					return
				}
			}
		case *ast.SelectorExpr:
			if sel, isPool := isReceiverPoolSelector(n, recvName); isPool {
				pos := fset.Position(sel.Pos())
				found = append(found, relPath+":"+strconv.Itoa(pos.Line)+": 方法 "+funcName+" 已接收事务 *gorm.DB 参数，禁止在非 nil 回退路径访问外层 "+recvName+"."+sel.Sel.Name+"（连接池逃逸）")
				return
			}
		}
		ast.Inspect(node, func(child ast.Node) bool {
			if child == nil || child == node {
				return true
			}
			visit(child)
			return false
		})
	}
	visit(body)
	return found
}

func cloneBoolMap(src map[string]bool) map[string]bool {
	dst := make(map[string]bool, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

// TestRepositoryRequiresContext 守护所有含 repository/ 的 13 个业务模块：
// 其 Store 类型必须提供 `WithContext(context.Context) *Store` 方法，防止请求取消/超时链路退化。
func TestRepositoryRequiresContext(t *testing.T) {
	root, err := findRepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	modulesDir := filepath.Join(root, "internal", "modules")
	entries, err := os.ReadDir(modulesDir)
	if err != nil {
		t.Fatalf("read modules dir: %v", err)
	}
	fset := token.NewFileSet()
	repoCount := 0

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		repoDir := filepath.Join(modulesDir, entry.Name(), "repository")
		if info, statErr := os.Stat(repoDir); statErr != nil || !info.IsDir() {
			continue
		}
		repoCount++
		hasStoreType := false
		hasWithContext := false

		walkErr := filepath.WalkDir(repoDir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			name := d.Name()
			if strings.HasPrefix(name, "._") || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			file, parseErr := parser.ParseFile(fset, path, nil, 0)
			if parseErr != nil {
				return parseErr
			}
			ctxAliases := map[string]bool{}
			for _, imp := range file.Imports {
				p, uerr := strconv.Unquote(imp.Path.Value)
				if uerr != nil || p != "context" {
					continue
				}
				alias := "context"
				if imp.Name != nil && imp.Name.Name != "" && imp.Name.Name != "_" && imp.Name.Name != "." {
					alias = imp.Name.Name
				}
				ctxAliases[alias] = true
			}
			for _, decl := range file.Decls {
				switch d := decl.(type) {
				case *ast.GenDecl:
					if d.Tok != token.TYPE {
						continue
					}
					for _, spec := range d.Specs {
						if ts, ok := spec.(*ast.TypeSpec); ok && ts.Name != nil && ts.Name.Name == "Store" {
							hasStoreType = true
						}
					}
				case *ast.FuncDecl:
					if d.Recv == nil || d.Name == nil || d.Name.Name != "WithContext" || d.Type == nil {
						continue
					}
					if !isPtrToIdent(d.Recv.List[0].Type, "Store") {
						continue
					}
					if d.Type.Params == nil || len(d.Type.Params.List) != 1 || !isContextType(d.Type.Params.List[0].Type, ctxAliases) {
						continue
					}
					if d.Type.Results == nil || len(d.Type.Results.List) != 1 || !isPtrToIdent(d.Type.Results.List[0].Type, "Store") {
						continue
					}
					hasWithContext = true
				}
			}
			return nil
		})
		if walkErr != nil {
			t.Fatalf("walk %s: %v", repoDir, walkErr)
		}
		if !hasStoreType {
			t.Errorf("模块 %s 的 repository 缺少 Store 类型定义", entry.Name())
		}
		if !hasWithContext {
			t.Errorf("模块 %s 的 repository.(*Store) 缺少 WithContext(context.Context) *Store 方法", entry.Name())
		}
	}
	if repoCount < 13 {
		t.Fatalf("预期至少扫描 13 个含 repository/ 的模块，实际仅发现 %d 个", repoCount)
	}
}

func isPtrToIdent(expr ast.Expr, name string) bool {
	star, ok := expr.(*ast.StarExpr)
	if !ok {
		return false
	}
	id, ok := star.X.(*ast.Ident)
	return ok && id.Name == name
}

func isContextType(expr ast.Expr, ctxAliases map[string]bool) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "Context" {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && ctxAliases[id.Name]
}

// TestNoDiscardedTxParamDetectsViolations 验证静态门禁能精准检出全部 4 类违规写法且不误报正常用法。
func TestNoDiscardedTxParamDetectsViolations(t *testing.T) {
	src := `package sample

import (
	gormdb "gorm.io/gorm"
)

type Service struct{ store *gormdb.DB }
type Model struct{}

func (m *Model) BeforeCreate(_ *gormdb.DB) error { return nil }

func badDirect(store *gormdb.DB) {
	_ = store
}

func badMulti(tx *gormdb.DB, other int) {
	_, _ = tx, other
}

func badBlank(_ *gormdb.DB) {}

func badUnused(tx *gormdb.DB) {}

func (svc Service) badPoolEscape(tx *gormdb.DB) {
	_ = tx.Error
	_ = svc.store.Error
}

func badClosure() {
	fn := func(tx *gormdb.DB) {
		if true {
			_ = tx
		}
	}
	_ = fn
}

func (svc Service) okNilFallback(tx *gormdb.DB) *gormdb.DB {
	if tx == nil {
		tx = svc.store
	}
	return tx
}

func (svc Service) okWithStore(tx *gormdb.DB) Service {
	if tx == nil {
		return svc
	}
	if tx != svc.store {
		svc.store = tx
	}
	return svc
}

func okUsedAndShadowed(tx *gormdb.DB) {
	inner := func(tx int) {
		_ = tx
	}
	inner(1)
	_ = tx.Error
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "sample.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	hits := inspectTxDisciplineFile(fset, "sample.go", file)
	if len(hits) != 6 {
		t.Fatalf("expected exactly 6 violations (badDirect/badMulti/badBlank/badUnused/badPoolEscape/badClosure), got %d: %v", len(hits), hits)
	}
}

// TestNoNilTxHandleArg 使用 go/types 全仓扫描 cmd/... 与 internal/... 生产代码：
// 凡接收事务/连接句柄 *gorm.DB（形参名属 txHandleParamNames 或被调函数/方法名以 Tx/InTx 结尾），
// 严禁任何调用点传入字面量 nil，从根源杜绝“传 nil 兼做非事务调用”导致的运行期 nil pointer panic。
func TestNoNilTxHandleArg(t *testing.T) {
	root, err := findRepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	cfg := &packages.Config{
		Dir:  root,
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo,
	}
	pkgs, err := packages.Load(cfg, "./cmd/...", "./internal/...")
	if err != nil {
		t.Fatalf("load packages: %v", err)
	}
	var violations []string
	for _, pkg := range pkgs {
		if strings.Contains(pkg.PkgPath, "/archtest") {
			continue
		}
		if len(pkg.Errors) > 0 {
			t.Fatalf("package %s has type errors: %v", pkg.PkgPath, pkg.Errors)
		}
		for _, f := range pkg.Syntax {
			posFile := pkg.Fset.File(f.Pos())
			if posFile == nil || strings.HasSuffix(posFile.Name(), "_test.go") {
				continue
			}
			ast.Inspect(f, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sig, ok := pkg.TypesInfo.TypeOf(call.Fun).(*types.Signature)
				if !ok {
					return true
				}
				calleeName := calledFuncBaseName(call.Fun)
				isTxCallee := strings.HasSuffix(calleeName, "Tx") || strings.HasSuffix(calleeName, "InTx")
				params := sig.Params()
				for i, arg := range call.Args {
					if i >= params.Len() {
						break
					}
					param := params.At(i)
					if param.Type() == nil || param.Type().String() != "*gorm.io/gorm.DB" {
						continue
					}
					if !isTxCallee && !isTxHandleParamName(param.Name()) {
						continue
					}
					if isNilLiteralExpr(arg, pkg.TypesInfo) {
						pos := pkg.Fset.Position(call.Pos())
						rel, relErr := filepath.Rel(root, pos.Filename)
						if relErr != nil {
							rel = pos.Filename
						}
						violations = append(violations, filepath.ToSlash(rel)+":"+strconv.Itoa(pos.Line)+": 禁止向 "+types.ExprString(call.Fun)+" 的事务/连接句柄参数 "+param.Name()+" (*gorm.DB) 传入 nil")
					}
				}
				return true
			})
		}
	}
	for _, violation := range violations {
		t.Error(violation)
	}
}

func calledFuncBaseName(fun ast.Expr) string {
	switch expr := fun.(type) {
	case *ast.Ident:
		return expr.Name
	case *ast.SelectorExpr:
		if expr.Sel != nil {
			return expr.Sel.Name
		}
	}
	return ""
}

func isNilLiteralExpr(expr ast.Expr, info *types.Info) bool {
	ident, ok := expr.(*ast.Ident)
	if !ok || ident.Name != "nil" {
		return false
	}
	_, isNil := info.Uses[ident].(*types.Nil)
	return isNil
}
