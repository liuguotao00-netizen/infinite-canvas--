package archtest

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	billingsvc "mfncanvas/internal/modules/billing/service"
	"mfncanvas/internal/platform/audit"
)

const backendGoFileHardMaxLines = 750

// walkNonTestGoFiles 遍历指定相对目录下的全部非测试 Go 文件（自动跳过 AppleDouble 隐藏文件 ._*.go）。
func walkNonTestGoFiles(t *testing.T, relDirs []string, skipArchtest bool, visit func(relPath, absPath string)) {
	t.Helper()
	root := repoRootForTest(t)
	for _, relDir := range relDirs {
		base := filepath.Join(root, filepath.FromSlash(relDir))
		err := filepath.WalkDir(base, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				if strings.HasPrefix(entry.Name(), ".") && entry.Name() != "." {
					return filepath.SkipDir
				}
				return nil
			}
			name := entry.Name()
			if strings.HasPrefix(name, "._") || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return nil
			}
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return relErr
			}
			slashRel := filepath.ToSlash(rel)
			if skipArchtest && strings.HasPrefix(slashRel, "internal/archtest/") {
				return nil
			}
			visit(slashRel, path)
			return nil
		})
		if err != nil {
			t.Fatalf("遍历目录 %s 失败: %v", relDir, err)
		}
	}
}

// TestNoBaseContextOnServer 禁止在 internal/bootstrap 的 http.Server 字面量中设置 BaseContext，
// 防止优雅关停一启动就提前取消在途普通写请求的 r.Context()。
func TestNoBaseContextOnServer(t *testing.T) {
	fset := token.NewFileSet()
	var offenders []string
	walkNonTestGoFiles(t, []string{"internal/bootstrap"}, true, func(relPath, absPath string) {
		file, err := parser.ParseFile(fset, absPath, nil, 0)
		if err != nil {
			t.Fatalf("解析 %s 失败: %v", relPath, err)
		}
		httpAlias, hasHTTP := httpImportAlias(file)
		if !hasHTTP {
			return
		}
		ast.Inspect(file, func(node ast.Node) bool {
			lit, ok := node.(*ast.CompositeLit)
			if !ok {
				return true
			}
			sel, ok := lit.Type.(*ast.SelectorExpr)
			if !ok || sel.Sel == nil || sel.Sel.Name != "Server" {
				return true
			}
			pkgIdent, ok := sel.X.(*ast.Ident)
			if !ok || pkgIdent.Name != httpAlias {
				return true
			}
			for _, elt := range lit.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				if keyIdent, ok := kv.Key.(*ast.Ident); ok && keyIdent.Name == "BaseContext" {
					pos := fset.Position(kv.Pos())
					offenders = append(offenders, relPath+":"+strconv.Itoa(pos.Line)+" -> http.Server{BaseContext: ...}")
				}
			}
			return true
		})
	})
	if len(offenders) > 0 {
		t.Fatalf("禁止在 bootstrap 的 http.Server 中设置 BaseContext（会导致优雅关停误杀在途写请求）：%v", offenders)
	}
}

// TestNoBlindCanceledSwallow 禁止重新引入已删除的盲吞 context.Canceled 辅助符号。
func TestNoBlindCanceledSwallow(t *testing.T) {
	forbidden := map[string]bool{
		"IsClientDisconnect":      true,
		"IsClientDisconnectError": true,
		"FailErrorWithRequest":    true,
	}
	fset := token.NewFileSet()
	var offenders []string
	walkNonTestGoFiles(t, []string{"internal"}, true, func(relPath, absPath string) {
		file, err := parser.ParseFile(fset, absPath, nil, 0)
		if err != nil {
			t.Fatalf("解析 %s 失败: %v", relPath, err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			ident, ok := node.(*ast.Ident)
			if ok && forbidden[ident.Name] {
				pos := fset.Position(ident.Pos())
				offenders = append(offenders, relPath+":"+strconv.Itoa(pos.Line)+" -> "+ident.Name)
			}
			return true
		})
	})
	if len(offenders) > 0 {
		t.Fatalf("禁止重新引入已删除的断连/取消吞错符号：%v", offenders)
	}
}

// TestAuditTargetTypesMatchFrontend 确保后端 audit.AllTargetTypes() 与管理端审计详情抽屉目标类型映射 1:1 双向一致。
func TestAuditTargetTypesMatchFrontend(t *testing.T) {
	backendTypes := audit.AllTargetTypes()
	if len(backendTypes) == 0 {
		t.Fatal("audit.AllTargetTypes() 返回为空")
	}
	backendSet := make(map[string]bool, len(backendTypes))
	for _, item := range backendTypes {
		key := string(item)
		if backendSet[key] {
			t.Fatalf("audit.AllTargetTypes() 存在重复目标类型 %q", key)
		}
		backendSet[key] = true
	}

	drawerSrc := readRepoFile(t, "web/src/features/admin/workspace/audit-events/audit-detail-drawer.tsx")
	frontendSet := map[string]bool{}

	if start := strings.Index(drawerSrc, "AUDIT_TARGET_TYPE_OPTIONS"); start >= 0 {
		rest := drawerSrc[start:]
		end := strings.Index(rest, "];")
		if end < 0 {
			t.Fatal("audit-detail-drawer.tsx 中 AUDIT_TARGET_TYPE_OPTIONS 格式无法解析")
		}
		block := rest[:end]
		re := regexp.MustCompile(`value\s*:\s*"([a-z0-9_]+)"`)
		for _, m := range re.FindAllStringSubmatch(block, -1) {
			if frontendSet[m[1]] {
				t.Errorf("audit-detail-drawer.tsx 存在重复审计目标类型 %q", m[1])
			}
			frontendSet[m[1]] = true
		}
	} else if start := strings.Index(drawerSrc, "TARGET_TYPE_LABELS"); start >= 0 {
		rest := drawerSrc[start:]
		end := strings.Index(rest, "};")
		if end < 0 {
			t.Fatal("audit-detail-drawer.tsx 中 TARGET_TYPE_LABELS 格式无法解析")
		}
		block := rest[:end]
		re := regexp.MustCompile(`(?m)^\s*"?([a-z0-9_]+)"?\s*:`)
		for _, m := range re.FindAllStringSubmatch(block, -1) {
			if frontendSet[m[1]] {
				t.Errorf("audit-detail-drawer.tsx 存在重复审计目标类型 %q", m[1])
			}
			frontendSet[m[1]] = true
		}
	} else {
		t.Fatal("audit-detail-drawer.tsx 缺少 AUDIT_TARGET_TYPE_OPTIONS / TARGET_TYPE_LABELS 映射定义")
	}

	var missingInFrontend, extraInFrontend []string
	for key := range backendSet {
		if !frontendSet[key] {
			missingInFrontend = append(missingInFrontend, key)
		}
	}
	for key := range frontendSet {
		if !backendSet[key] {
			extraInFrontend = append(extraInFrontend, key)
		}
	}
	sort.Strings(missingInFrontend)
	sort.Strings(extraInFrontend)
	if len(missingInFrontend) > 0 || len(extraInFrontend) > 0 {
		t.Fatalf("审计目标类型前后端漂移（后端 %d 项，前端 %d 项）：前端缺失=%v，前端多余=%v",
			len(backendSet), len(frontendSet), missingInFrontend, extraInFrontend)
	}
}

// TestBackendGoFileMaxLines 硬门禁全仓后端 internal/ 与 cmd/ 非测试 Go 文件单文件严格小于 750 行。
func TestBackendGoFileMaxLines(t *testing.T) {
	var offenders []string
	walkNonTestGoFiles(t, []string{"internal", "cmd"}, false, func(relPath, absPath string) {
		raw, err := os.ReadFile(absPath)
		if err != nil {
			t.Fatalf("读取 %s 失败: %v", relPath, err)
		}
		lines := bytes.Count(raw, []byte{'\n'})
		if len(raw) > 0 && raw[len(raw)-1] != '\n' {
			lines++
		}
		if lines >= backendGoFileHardMaxLines {
			offenders = append(offenders, relPath+" ("+strconv.Itoa(lines)+" 行)")
		}
	})
	sort.Strings(offenders)
	if len(offenders) > 0 {
		t.Fatalf("以下后端非测试 Go 文件违反单文件 < %d 行硬门禁：%v", backendGoFileHardMaxLines, offenders)
	}
}

// redisHardcodedPrefixPattern 匹配硬编码小写命名空间冒号前缀的 Redis Key 字面量（如 "mfncanvas:..."、"canvas:..."），
// 排除含 "://" 的 URL scheme 与数字开头的 host:port（如 "127.0.0.1:0"）。
var redisHardcodedPrefixPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]*:[a-z0-9_:%.-]+$`)

// TestRedisKeysUsePlatformPrefix 确保所有跨实例 Redis Key/频道构造统一走 platformredis.Key，禁止硬编码冒号前缀。
func TestRedisKeysUsePlatformPrefix(t *testing.T) {
	root := repoRootForTest(t)
	var targetRelPaths []string

	canvasMatches, err := filepath.Glob(filepath.Join(root, "internal", "modules", "canvas", "realtime*.go"))
	if err != nil {
		t.Fatalf("匹配 canvas/realtime*.go 失败: %v", err)
	}
	for _, abs := range canvasMatches {
		base := filepath.Base(abs)
		if strings.HasPrefix(base, "._") || strings.HasSuffix(base, "_test.go") {
			continue
		}
		rel, _ := filepath.Rel(root, abs)
		targetRelPaths = append(targetRelPaths, filepath.ToSlash(rel))
	}
	if len(targetRelPaths) == 0 {
		t.Fatal("未匹配到任何 internal/modules/canvas/realtime*.go 非测试文件")
	}

	targetRelPaths = append(targetRelPaths,
		"internal/modules/channels/service/route_circuit_breaker.go",
		"internal/modules/storage/cache_pubsub.go",
		"internal/modules/agent/handler/bridge/server.go",
		"internal/shared/pluginruntime/store_port.go",
		"internal/bootstrap/agentadapters/runtime_bridge_adapter.go",
	)

	fset := token.NewFileSet()
	for _, relPath := range targetRelPaths {
		absPath := filepath.Join(root, filepath.FromSlash(relPath))
		file, parseErr := parser.ParseFile(fset, absPath, nil, 0)
		if parseErr != nil {
			t.Fatalf("解析 %s 失败: %v", relPath, parseErr)
		}

		redisAlias := ""
		for _, imp := range file.Imports {
			pkgPath, unquoteErr := strconv.Unquote(imp.Path.Value)
			if unquoteErr != nil || pkgPath != "mfncanvas/internal/platform/redis" {
				continue
			}
			if imp.Name != nil {
				redisAlias = imp.Name.Name
			} else {
				redisAlias = "redis"
			}
		}
		if redisAlias == "" || redisAlias == "_" || redisAlias == "." {
			t.Errorf("%s 必须导入 mfncanvas/internal/platform/redis 并通过其 Key 构造 Redis 键", relPath)
			continue
		}

		callsPlatformKey := false
		ast.Inspect(file, func(node ast.Node) bool {
			switch n := node.(type) {
			case *ast.CallExpr:
				sel, ok := n.Fun.(*ast.SelectorExpr)
				if ok && sel.Sel != nil && sel.Sel.Name == "Key" {
					if ident, ok := sel.X.(*ast.Ident); ok && ident.Name == redisAlias {
						callsPlatformKey = true
					}
				}
			case *ast.BasicLit:
				if n.Kind != token.STRING {
					return true
				}
				val, unquoteErr := strconv.Unquote(n.Value)
				if unquoteErr != nil || strings.Contains(val, "://") {
					return true
				}
				if redisHardcodedPrefixPattern.MatchString(val) {
					pos := fset.Position(n.Pos())
					t.Errorf("%s:%d 禁止硬编码冒号前缀 Redis 键字面量 %q（请改用 %s.Key）", relPath, pos.Line, val, redisAlias)
				}
			}
			return true
		})

		if !callsPlatformKey {
			t.Errorf("%s 未调用 %s.Key(...) 构造带平台前缀的 Redis 键", relPath, redisAlias)
		}
	}
}

// TestNoLegacyDeletedSymbols 确保已彻底下线的历史死代码与废弃字段零回归。
func TestNoLegacyDeletedSymbols(t *testing.T) {
	forbiddenIdent := map[string]bool{
		"RepairPurgedCanvasMediaOnLoad": true,
		"ReclaimExpiredCanvasProjects":  true,
		"ToolFavorite":                  true,
		"TaskLog":                       true,
	}
	fset := token.NewFileSet()
	var offenders []string
	walkNonTestGoFiles(t, []string{"internal", "cmd"}, true, func(relPath, absPath string) {
		file, err := parser.ParseFile(fset, absPath, nil, 0)
		if err != nil {
			t.Fatalf("解析 %s 失败: %v", relPath, err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			ident, ok := node.(*ast.Ident)
			if ok && forbiddenIdent[ident.Name] {
				pos := fset.Position(ident.Pos())
				offenders = append(offenders, relPath+":"+strconv.Itoa(pos.Line)+" -> "+ident.Name)
			}
			return true
		})
	})
	if len(offenders) > 0 {
		t.Fatalf("检测到已下线历史符号回归：%v", offenders)
	}

	settlementType := reflect.TypeOf(billingsvc.SettlementSources{})
	if _, exists := settlementType.FieldByName("RestoreRefundedBilling"); exists {
		t.Fatal("billing/service.SettlementSources 禁止重新引入已删除的 RestoreRefundedBilling 字段")
	}
}

// directExecViolation 检查单个调用表达式是否直接触发 os/exec 子进程或 ProbeStoredMedia。
func directExecViolation(call *ast.CallExpr, execAlias string) string {
	switch fn := call.Fun.(type) {
	case *ast.SelectorExpr:
		if fn.Sel == nil {
			return ""
		}
		if fn.Sel.Name == "ProbeStoredMedia" {
			return "ProbeStoredMedia"
		}
		if execAlias != "" && (fn.Sel.Name == "Command" || fn.Sel.Name == "CommandContext") {
			if pkgIdent, ok := fn.X.(*ast.Ident); ok && pkgIdent.Name == execAlias {
				return execAlias + "." + fn.Sel.Name
			}
		}
	case *ast.Ident:
		if fn.Name == "ProbeStoredMedia" {
			return "ProbeStoredMedia"
		}
	}
	return ""
}

// collectBlockDirectExec 检测代码块内是否直接调用了禁止的外部子进程/媒体探测。
func collectBlockDirectExec(body *ast.BlockStmt, execAlias string) string {
	if body == nil {
		return ""
	}
	found := ""
	ast.Inspect(body, func(node ast.Node) bool {
		if found != "" {
			return false
		}
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if v := directExecViolation(call, execAlias); v != "" {
			found = v
			return false
		}
		return true
	})
	return found
}

// TestNoExecInDBTransaction AST 扫描 internal/ 非测试 Go 文件，
// 禁止在 .Transaction(func(...) ...) 闭包或 db.Begin() 所在函数体内直接调用或经同包 helper 间接调用
// exec.Command / exec.CommandContext / ProbeStoredMedia，防止事务内启动长耗时外部子进程造成行锁放大与连接池耗尽。
func TestNoExecInDBTransaction(t *testing.T) {
	type parsedFile struct {
		relPath     string
		dir         string
		file        *ast.File
		execAlias   string
		importNames map[string]bool
	}

	fset := token.NewFileSet()
	var parsed []parsedFile
	pkgExecHelpers := make(map[string]map[string]string)

	walkNonTestGoFiles(t, []string{"internal"}, true, func(relPath, absPath string) {
		file, err := parser.ParseFile(fset, absPath, nil, 0)
		if err != nil {
			t.Fatalf("解析 %s 失败: %v", relPath, err)
		}
		execAlias := ""
		importNames := make(map[string]bool, len(file.Imports))
		for _, imp := range file.Imports {
			pkgPath, unquoteErr := strconv.Unquote(imp.Path.Value)
			if unquoteErr != nil {
				continue
			}
			var alias string
			if imp.Name != nil {
				alias = imp.Name.Name
			} else {
				parts := strings.Split(pkgPath, "/")
				alias = parts[len(parts)-1]
			}
			if alias != "" && alias != "_" && alias != "." {
				importNames[alias] = true
			}
			if pkgPath == "os/exec" {
				execAlias = alias
			}
		}
		dir := filepath.Dir(absPath)
		parsed = append(parsed, parsedFile{
			relPath:     relPath,
			dir:         dir,
			file:        file,
			execAlias:   execAlias,
			importNames: importNames,
		})

		// 第一遍：收集同包中直接调用 exec.Command[Context] / ProbeStoredMedia 的顶层函数与方法。
		for _, decl := range file.Decls {
			fnDecl, ok := decl.(*ast.FuncDecl)
			if !ok || fnDecl.Name == nil || fnDecl.Body == nil {
				continue
			}
			if reason := collectBlockDirectExec(fnDecl.Body, execAlias); reason != "" {
				if pkgExecHelpers[dir] == nil {
					pkgExecHelpers[dir] = make(map[string]string)
				}
				pkgExecHelpers[dir][fnDecl.Name.Name] = reason
			}
		}
	})

	var offenders []string
	inspectBodyForExec := func(pf parsedFile, scopeLabel string, body *ast.BlockStmt) {
		helpers := pkgExecHelpers[pf.dir]
		ast.Inspect(body, func(inner ast.Node) bool {
			innerCall, ok := inner.(*ast.CallExpr)
			if !ok {
				return true
			}
			if v := directExecViolation(innerCall, pf.execAlias); v != "" {
				pos := fset.Position(innerCall.Pos())
				offenders = append(offenders, pf.relPath+":"+strconv.Itoa(pos.Line)+" -> "+scopeLabel+" 禁止调用 "+v)
				return true
			}
			if len(helpers) == 0 {
				return true
			}
			switch fn := innerCall.Fun.(type) {
			case *ast.Ident:
				if via, hit := helpers[fn.Name]; hit {
					pos := fset.Position(innerCall.Pos())
					offenders = append(offenders, pf.relPath+":"+strconv.Itoa(pos.Line)+" -> "+scopeLabel+" 禁止调用同包 helper "+fn.Name+"（内含 "+via+"）")
				}
			case *ast.SelectorExpr:
				if fn.Sel == nil {
					return true
				}
				// 排除外部包调用（例如 otherpkg.Foo），仅追踪同包接收者方法调用。
				if pkgIdent, ok := fn.X.(*ast.Ident); ok && pf.importNames[pkgIdent.Name] {
					return true
				}
				if via, hit := helpers[fn.Sel.Name]; hit {
					pos := fset.Position(innerCall.Pos())
					offenders = append(offenders, pf.relPath+":"+strconv.Itoa(pos.Line)+" -> "+scopeLabel+" 禁止调用同包方法 "+fn.Sel.Name+"（内含 "+via+"）")
				}
			}
			return true
		})
	}

	blockCallsBegin := func(body *ast.BlockStmt) bool {
		if body == nil {
			return false
		}
		found := false
		ast.Inspect(body, func(node ast.Node) bool {
			if found {
				return false
			}
			// 不深入嵌套闭包，嵌套闭包单独检查。
			if _, isLit := node.(*ast.FuncLit); isLit {
				return false
			}
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if ok && sel.Sel != nil && sel.Sel.Name == "Begin" && len(call.Args) == 0 {
				found = true
				return false
			}
			return true
		})
		return found
	}

	for _, pf := range parsed {
		ast.Inspect(pf.file, func(node ast.Node) bool {
			switch n := node.(type) {
			case *ast.CallExpr:
				sel, ok := n.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel == nil || sel.Sel.Name != "Transaction" {
					return true
				}
				for _, arg := range n.Args {
					fnLit, ok := arg.(*ast.FuncLit)
					if !ok || fnLit.Body == nil {
						continue
					}
					inspectBodyForExec(pf, "Transaction 闭包内", fnLit.Body)
				}
			case *ast.FuncDecl:
				if blockCallsBegin(n.Body) {
					inspectBodyForExec(pf, "Begin() 事务函数内", n.Body)
				}
			case *ast.FuncLit:
				if blockCallsBegin(n.Body) {
					inspectBodyForExec(pf, "Begin() 事务闭包内", n.Body)
				}
			}
			return true
		})
	}

	sort.Strings(offenders)
	if len(offenders) > 0 {
		t.Fatalf("禁止在数据库事务内直接或经同包 helper 调用外部子进程或媒体探测：%v", offenders)
	}
}

// isDiscardBlankAssign 判断语句是否为纯丢弃参数的空赋值（例如 `_ = ctx`、`_ = a`）。
func isDiscardBlankAssign(stmt ast.Stmt) bool {
	assign, ok := stmt.(*ast.AssignStmt)
	if !ok || assign.Tok != token.ASSIGN || len(assign.Lhs) == 0 {
		return false
	}
	for _, lhs := range assign.Lhs {
		ident, ok := lhs.(*ast.Ident)
		if !ok || ident.Name != "_" {
			return false
		}
	}
	for _, rhs := range assign.Rhs {
		switch rhs.(type) {
		case *ast.Ident, *ast.SelectorExpr:
		default:
			return false
		}
	}
	return true
}

// isZeroValueExpr 判断表达式是否为零值字面量或空复合字面量。
func isZeroValueExpr(expr ast.Expr) bool {
	switch v := expr.(type) {
	case *ast.Ident:
		return v.Name == "nil" || v.Name == "false"
	case *ast.BasicLit:
		return v.Value == `""` || v.Value == "0"
	case *ast.CompositeLit:
		return len(v.Elts) == 0
	default:
		return false
	}
}

// isNoOpBlock 判断函数体是否为明显无操作的空钩子（空函数体，或仅含 `_ = ...` 丢弃语句及返回 nil/零值字面量）。
func isNoOpBlock(body *ast.BlockStmt) bool {
	if body == nil {
		return false
	}
	var effective []ast.Stmt
	for _, stmt := range body.List {
		if isDiscardBlankAssign(stmt) {
			continue
		}
		effective = append(effective, stmt)
	}
	if len(effective) == 0 {
		return true
	}
	if len(effective) != 1 {
		return false
	}
	ret, ok := effective[0].(*ast.ReturnStmt)
	if !ok {
		return false
	}
	for _, res := range ret.Results {
		if !isZeroValueExpr(res) {
			return false
		}
	}
	return true
}

func isNoOpFuncName(name string) bool {
	lower := strings.ToLower(name)
	return strings.Contains(lower, "noop") || strings.Contains(lower, "no_op")
}

func compositeLitTypeName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.SelectorExpr:
		if t.Sel != nil {
			return t.Sel.Name
		}
	}
	return ""
}

func isHookWiringStructType(typeName string) bool {
	if typeName == "" {
		return false
	}
	if strings.Contains(typeName, "SettlementSources") {
		return true
	}
	for _, suffix := range []string{"Deps", "Dependencies", "Config", "Options", "Hooks", "Ports", "Callbacks"} {
		if strings.HasSuffix(typeName, suffix) {
			return true
		}
	}
	return false
}

// TestNoEmptyHook AST 扫描 cmd/ 与 internal/ 非测试 Go 文件，
// 禁止在 SettlementSources / *Deps / *Dependencies / *Config / *Options / *Hooks / *Ports / *Callbacks
// 结构体装配字面量中将业务端口字段赋值为空 no-op 函数（含 `_ = ctx` 空返回与命名 noop 函数）。
func TestNoEmptyHook(t *testing.T) {
	fset := token.NewFileSet()
	var offenders []string
	walkNonTestGoFiles(t, []string{"cmd", "internal"}, true, func(relPath, absPath string) {
		file, err := parser.ParseFile(fset, absPath, nil, 0)
		if err != nil {
			t.Fatalf("解析 %s 失败: %v", relPath, err)
		}
		localNoOpFuncs := map[string]bool{}
		for _, decl := range file.Decls {
			fnDecl, ok := decl.(*ast.FuncDecl)
			if !ok || fnDecl.Recv != nil || fnDecl.Name == nil || fnDecl.Body == nil {
				continue
			}
			if isNoOpBlock(fnDecl.Body) {
				localNoOpFuncs[fnDecl.Name.Name] = true
			}
		}

		ast.Inspect(file, func(node ast.Node) bool {
			lit, ok := node.(*ast.CompositeLit)
			if !ok {
				return true
			}
			typeName := compositeLitTypeName(lit.Type)
			if !isHookWiringStructType(typeName) {
				return true
			}
			for _, elt := range lit.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				fieldName := ""
				if keyIdent, ok := kv.Key.(*ast.Ident); ok {
					fieldName = keyIdent.Name
				}
				switch v := kv.Value.(type) {
				case *ast.FuncLit:
					if isNoOpBlock(v.Body) {
						pos := fset.Position(kv.Pos())
						offenders = append(offenders, relPath+":"+strconv.Itoa(pos.Line)+" -> "+typeName+"."+fieldName+" 为空 no-op 钩子")
					}
				case *ast.Ident:
					if localNoOpFuncs[v.Name] || isNoOpFuncName(v.Name) {
						pos := fset.Position(kv.Pos())
						offenders = append(offenders, relPath+":"+strconv.Itoa(pos.Line)+" -> "+typeName+"."+fieldName+" 引用了命名 no-op 钩子 "+v.Name)
					}
				case *ast.SelectorExpr:
					if v.Sel != nil && isNoOpFuncName(v.Sel.Name) {
						pos := fset.Position(kv.Pos())
						offenders = append(offenders, relPath+":"+strconv.Itoa(pos.Line)+" -> "+typeName+"."+fieldName+" 引用了命名 no-op 钩子 "+v.Sel.Name)
					}
				}
			}
			return true
		})
	})
	sort.Strings(offenders)
	if len(offenders) > 0 {
		t.Fatalf("检测到生产装配中存在空业务钩子（no-op hook）：%v", offenders)
	}
}

// TestDocsNoRemovedRoutes 扫描 AGENTS.md、README.md、CHANGELOG.md 与 docs/（排除历史进度归档 docs/progress/）下的全部 Markdown 文档，
// 禁止将已彻底下线的历史路由作为现存活跃端点描述。
func TestDocsNoRemovedRoutes(t *testing.T) {
	type removedRouteRule struct {
		label string
		re    *regexp.Regexp
	}
	removedRoutes := []removedRouteRule{
		{label: "/api/v1/tools/:id/favorite", re: regexp.MustCompile(`/api/v1/tools/[^/\s` + "`" + `]+/favorite\b`)},
		{label: "/api/v1/tools", re: regexp.MustCompile(`/api/v1/tools\b`)},
		{label: "/api/v1/comfy-bridges", re: regexp.MustCompile(`/api/v1/comfy-bridges\b`)},
		{label: "/api/admin/settings/channels", re: regexp.MustCompile(`/api/admin/settings/channels\b`)},
		{label: "GET /api/admin/settings", re: regexp.MustCompile(`(?i)\bGET\s+/api/admin/settings(?:$|[\s` + "`" + `"'，。、）\)；;])`)},
		{label: "POST /api/plugins/:id/enable|disable", re: regexp.MustCompile(`/api/plugins/[^/\s` + "`" + `]+/(?:enable|disable)\b`)},
		{label: "DELETE /api/v1/generation-logs/{images,videos}/:id", re: regexp.MustCompile(`(?i)(?:\bDELETE\s+/api/v1/generation-logs/(?:images|videos|\{images,videos\})/|/api/v1/generation-logs/(?:images|videos|\{images,videos\})/:id\b)`)},
		{label: "/api/v1/tasks/:id/route-switch", re: regexp.MustCompile(`/api/v1/tasks/[^/\s` + "`" + `]+/route-switch\b`)},
		{label: "/api/v1/generation/plans", re: regexp.MustCompile(`/api/v1/generation/plans\b`)},
	}
	// 仅精确放行明确声明为历史/已删/禁止恢复的语境，避免“删除收藏”等普通业务动词误放行。
	historicalMarkers := []string{
		"已删除", "已移除", "已下线", "已废除", "已彻底", "彻底删除", "彻底移除", "彻底下线", "彻底废除",
		"禁止恢复", "严禁恢复", "不得恢复", "禁止重新", "替代旧", "废弃", "删整包",
		"removed", "deleted", "deprecated",
	}

	root := repoRootForTest(t)
	var mdFiles []string
	for _, rootDoc := range []string{"AGENTS.md", "README.md", "CHANGELOG.md"} {
		abs := filepath.Join(root, rootDoc)
		if _, statErr := os.Stat(abs); statErr == nil {
			mdFiles = append(mdFiles, abs)
		}
	}
	err := filepath.WalkDir(filepath.Join(root, "docs"), func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			rel, relErr := filepath.Rel(root, path)
			if relErr == nil && filepath.ToSlash(rel) == "docs/progress" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(entry.Name(), "._") || !strings.HasSuffix(strings.ToLower(entry.Name()), ".md") {
			return nil
		}
		mdFiles = append(mdFiles, path)
		return nil
	})
	if err != nil {
		t.Fatalf("遍历 docs/ 失败: %v", err)
	}

	var offenders []string
	for _, absPath := range mdFiles {
		raw, readErr := os.ReadFile(absPath)
		if readErr != nil {
			t.Fatalf("读取 %s 失败: %v", absPath, readErr)
		}
		rel, _ := filepath.Rel(root, absPath)
		slashRel := filepath.ToSlash(rel)
		lines := strings.Split(string(raw), "\n")
		for idx, line := range lines {
			matchedRoute := ""
			for _, rule := range removedRoutes {
				if rule.re.MatchString(line) {
					matchedRoute = rule.label
					break
				}
			}
			if matchedRoute == "" {
				continue
			}
			lower := strings.ToLower(line)
			isHistorical := false
			for _, marker := range historicalMarkers {
				if strings.Contains(lower, marker) {
					isHistorical = true
					break
				}
			}
			if !isHistorical {
				offenders = append(offenders, slashRel+":"+strconv.Itoa(idx+1)+" -> 现行文档误引用已下线路由 "+matchedRoute)
			}
		}
	}
	sort.Strings(offenders)
	if len(offenders) > 0 {
		t.Fatalf("文档中发现已下线路由被作为现存端点描述：%v", offenders)
	}
}
