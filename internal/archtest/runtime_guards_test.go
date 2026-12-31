package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"mfncanvas/internal/platform/observability"
)

func httpImportAlias(file *ast.File) (string, bool) {
	for _, imp := range file.Imports {
		value, err := strconv.Unquote(imp.Path.Value)
		if err != nil || value != "net/http" {
			continue
		}
		if imp.Name != nil {
			if imp.Name.Name == "_" || imp.Name.Name == "." {
				return "", false
			}
			return imp.Name.Name, true
		}
		return "http", true
	}
	return "", false
}

func httpClientAllowed(importPath string) bool {
	return importPath == "mfncanvas/internal/platform/outbound" ||
		strings.HasPrefix(importPath, "mfncanvas/internal/outbound/") ||
		strings.HasPrefix(importPath, "mfncanvas/internal/platform/outbound")
}

// internalServiceClientAllowed 限定 NewInternalServiceClient（无 SSRF 公网过滤的集群内受信任服务客户端）
// 仅允许在 outbound 自身及 bootstrap/agentadapters（独立 agent-runner 内部通信）中调用，禁止任何业务模块借机绕过公网 SSRF 防护。
func internalServiceClientAllowed(importPath string) bool {
	return httpClientAllowed(importPath) ||
		importPath == "mfncanvas/internal/bootstrap/agentadapters"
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

func isHTTPClientOrTransportType(expr ast.Expr, alias string) (string, bool) {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return "", false
	}
	ident, ok := sel.X.(*ast.Ident)
	if ok && ident.Name == alias && (sel.Sel.Name == "Client" || sel.Sel.Name == "Transport") {
		return alias + "." + sel.Sel.Name, true
	}
	return "", false
}

func inspectBareHTTPClientFile(from string, file *ast.File, allowInternalClient bool) (bareViolations []violation, internalViolations []violation) {
	occurrence := 0
	internalOccurrence := 0
	for _, imp := range file.Imports {
		dep, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if forbiddenHTTPClientImports[dep] {
			occurrence++
			bareViolations = append(bareViolations, violation{
				Kind: "bare-http-client",
				From: from,
				To:   "import " + dep + "#" + strconv.Itoa(occurrence),
			})
		}
	}
	alias, hasHTTP := httpImportAlias(file)
	ast.Inspect(file, func(node ast.Node) bool {
		var target string
		switch n := node.(type) {
		case *ast.SelectorExpr:
			if hasHTTP {
				if ident, ok := n.X.(*ast.Ident); ok && ident.Name == alias && bareHTTPPackageFuncs[n.Sel.Name] {
					target = alias + "." + n.Sel.Name
				}
			}
			if !allowInternalClient && n.Sel.Name == "NewInternalServiceClient" {
				internalOccurrence++
				internalViolations = append(internalViolations, violation{
					Kind: "internal-service-client-scope",
					From: from,
					To:   "NewInternalServiceClient#" + strconv.Itoa(internalOccurrence),
				})
			}
		case *ast.CompositeLit:
			if hasHTTP {
				if typName, ok := isHTTPClientOrTransportType(n.Type, alias); ok {
					target = typName
				}
			}
		case *ast.CallExpr:
			// 拦截 new(http.Client) 与 new(http.Transport)。
			if hasHTTP && len(n.Args) == 1 {
				if id, ok := n.Fun.(*ast.Ident); ok && id.Name == "new" {
					if typName, hit := isHTTPClientOrTransportType(n.Args[0], alias); hit {
						target = "new(" + typName + ")"
					}
				}
			}
		case *ast.ValueSpec:
			// 拦截 var c http.Client / var tr http.Transport 零值隐式实例化。
			if hasHTTP && n.Type != nil {
				if typName, hit := isHTTPClientOrTransportType(n.Type, alias); hit {
					target = "var " + typName
				}
			}
		case *ast.StructType:
			// 拦截结构体嵌入或值类型字段 http.Client / http.Transport（指针注入字段 *http.Client 合法放行）。
			if hasHTTP && n.Fields != nil {
				for _, field := range n.Fields.List {
					if typName, hit := isHTTPClientOrTransportType(field.Type, alias); hit {
						occurrence++
						bareViolations = append(bareViolations, violation{
							Kind: "bare-http-client",
							From: from,
							To:   "struct{" + typName + "}#" + strconv.Itoa(occurrence),
						})
					}
				}
			}
		}
		if target != "" {
			occurrence++
			bareViolations = append(bareViolations, violation{
				Kind: "bare-http-client",
				From: from,
				To:   target + "#" + strconv.Itoa(occurrence),
			})
		}
		return true
	})
	return bareViolations, internalViolations
}

func TestNoBareHTTPClient(t *testing.T) {
	graph := loadTestGraph(t)
	var violations []violation
	var internalClientViolations []violation
	for _, importPath := range graph.Order {
		pkg := graph.Packages[importPath]
		if httpClientAllowed(pkg.ImportPath) || strings.HasPrefix(pkg.ImportPath, "mfncanvas/internal/archtest") {
			continue
		}
		allowInternalClient := internalServiceClientAllowed(pkg.ImportPath)
		for _, parsed := range parsePackageFiles(t, pkg) {
			from := pkg.ImportPath + "/" + parsed.Name
			bare, internal := inspectBareHTTPClientFile(from, parsed.File, allowInternalClient)
			violations = append(violations, bare...)
			internalClientViolations = append(internalClientViolations, internal...)
		}
	}
	assertNoViolations(t, "bare-http-client", "出站请求必须走 platform/outbound（禁止 http.Get/Post/Head/DefaultClient/DefaultTransport、裸 http.Client/Transport、new/var/值嵌入与第三方 HTTP 客户端）", violations)
	assertNoViolations(t, "internal-service-client-scope", "outbound.NewInternalServiceClient 仅限集群内部受信任服务（bootstrap/agentadapters）使用，业务模块必须走带 SSRF 防护的 outbound.Pool", internalClientViolations)
}

// TestNoBareHTTPClientDetectsExtendedForms 验证 new(http.Client)、var c http.Client 及结构体值/嵌入字段均被拦截，且指针注入 *http.Client 不误报。
func TestNoBareHTTPClientDetectsExtendedForms(t *testing.T) {
	src := `package sample

import stdhttp "net/http"

type badEmbed struct {
	stdhttp.Client
}

type badField struct {
	tr stdhttp.Transport
}

type okInjected struct {
	client *stdhttp.Client
}

func bad() {
	_ = new(stdhttp.Client)
	var c stdhttp.Client
	_ = c
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "sample.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	bare, _ := inspectBareHTTPClientFile("sample.go", file, true)
	if len(bare) != 4 {
		t.Fatalf("expected 4 bare-http-client violations (embed/field/new/var), got %d: %v", len(bare), bare)
	}
}

// allowedManagedGoroutines 是全仓 internal/ 非测试代码中经审计托管或短生命周期结构化并发的最小精确清单（key = relPath:funcName）。
// 任何新增未登记的 `go` 语句都将被 TestNoUnmanagedGoroutines 零容忍拦截，兑现 AGENTS.md 生命周期托管约束。
var allowedManagedGoroutines = map[string]string{
	"internal/bootstrap/bootstrap.go:Run":                                                                       "服务启动主生命周期内托管关停监听",
	"internal/bootstrap/lifecycle.go:Lifecycle.GoTask":                                                          "统一有界异步任务生命周期托管原语",
	"internal/bootstrap/lifecycle.go:Lifecycle.GoWorker":                                                        "统一后台常驻 worker 生命周期托管原语",
	"internal/bootstrap/agentadapters/runtime_bridge_adapter.go:RemoteRunner.StartSession":                      "独立 agent-runner 远端会话流读泵（受 ctx 取消与 done 通道回收）",
	"internal/bootstrap/agentadapters/runtime_bridge_adapter.go:remoteSession.Cancel":                           "独立 agent-runner 优雅取消请求异步触发（带超时子 ctx）",
	"internal/modules/agent/application/conversation_delete.go:Service.waitForRunProcessStop":                   "有界超时等待目标 Run 进程退出",
	"internal/modules/agent/application/conversation_delete.go:StopAgentRunSessions":                            "并发停止已提交取消的 Run 进程（sync.WaitGroup 结构化并发）",
	"internal/modules/agent/application/coordinator.go:Service.Close":                                           "优雅关停超时等待 WaitGroup 完成",
	"internal/modules/agent/application/coordinator.go:Service.spawnManaged":                                    "互斥锁 + WaitGroup 托管的 Agent Run 协程入口",
	"internal/modules/agent/application/mediabatch/runner.go:Runner.Start":                                      "由 rootCtx + sync.WaitGroup + Close() 严格托管的批量并发媒体调度协程",
	"internal/modules/agent/application/waiting/media_waiter.go:MediaWaiterPool.Watch":                          "由 rootCtx + sync.WaitGroup + Close() 严格托管的异步媒体任务零轮询观察协程",
	"internal/modules/agent/application/coordinator_runner.go:Service.executeRun":                               "单次 Run 租约心跳续约协程（随 Run 退出停止并 Wait）",
	"internal/modules/agent/application/events.go:EventBroker.RunRemoteListener":                                "由 Lifecycle.GoWorker 托管的 Redis PubSub 监听与有界转发协程",
	"internal/modules/agent/handler/bridge/server.go:Server.startLocked":                                        "受控共享 Bridge HTTP Server 监听循环（Close 等待 serveDone）",
	"internal/modules/agent/runtime/process_runner.go:Manager.Start":                                            "单次本地 Pi 子进程 stdin/stdout/stderr/wait 管道结构化并发",
	"internal/modules/auth/service/sms/worker.go:RunWorker":                                                     "由 Lifecycle.GoWorker 托管的短信发送工作池",
	"internal/modules/bridge/handler/device_v1_handler.go:Endpoints.Connect":                                    "mfn-bridge 设备 WSS 反向通道受管读泵（含 RecoverGoroutine，随连接断开与 ctx 结束退出）",
	"internal/modules/canvas/handler/canvas_realtime.go:Handler.CanvasProjectRealtime":                          "WebSocket 读泵（随连接断开与 ctx 结束退出）",
	"internal/modules/canvas/realtime.go:RealtimeHub.Open":                                                      "Redis PubSub 画布实时广播读泵（随 Hub.Close 退出）",
	"internal/modules/generation/application/provider_task_recovery.go:Service.AdminBatchQueryFailedVideoTasks": "有界信号量 + sync.WaitGroup 批量并发恢复查询",
	"internal/modules/generation/application/task_worker.go:Service.processClaimedUnifiedTask":                  "单次生成任务租约心跳协程（随任务结束退出）",
	"internal/modules/generation/runtime.go:Runtime.Run":                                                        "统一生成任务调度器工作槽位（带 WaitGroup 与 RecoverGoroutine）",
	"internal/modules/payment/application/payment_worker.go:Service.RunWorker":                                  "由 Lifecycle.GoWorker 托管的支付轮询/关单工作循环",
	"internal/modules/payment/service/gateway/rpc.go:RPCProvider.call":                                          "支付插件 RPC 子进程 stdout/stderr 有界并发读取（WaitGroup 收敛）",
	"internal/platform/observability/health.go:Health.Readiness":                                                "有界超时并发 /readyz 探针（含 RecoverGoroutine）",
}

func isHandlerRelPath(rel string) bool {
	return strings.HasPrefix(rel, "internal/modules/") &&
		(strings.Contains(rel, "/handler/") || strings.HasSuffix(filepath.Dir(rel), "/handler"))
}

func funcDeclFullName(fn *ast.FuncDecl) string {
	if fn == nil || fn.Name == nil {
		return "<unknown>"
	}
	name := fn.Name.Name
	if fn.Recv != nil && len(fn.Recv.List) > 0 {
		recv := fn.Recv.List[0].Type
		if star, ok := recv.(*ast.StarExpr); ok {
			recv = star.X
		}
		if id, ok := recv.(*ast.Ident); ok {
			return id.Name + "." + name
		}
	}
	return name
}

func inspectUnmanagedGoroutinesInFile(fset *token.FileSet, rel string, file *ast.File, allow map[string]string, hitKeys map[string]bool) []violation {
	var out []violation
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		key := rel + ":" + funcDeclFullName(fn)
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			gs, ok := n.(*ast.GoStmt)
			if !ok {
				return true
			}
			if _, allowed := allow[key]; allowed {
				if hitKeys != nil {
					hitKeys[key] = true
				}
				return true
			}
			pos := fset.Position(gs.Pos())
			kind := "unmanaged-goroutine"
			if isHandlerRelPath(rel) {
				kind = "handler-bare-goroutine"
			}
			out = append(out, violation{
				Kind: kind,
				From: key,
				To:   "go@L" + strconv.Itoa(pos.Line),
			})
			return true
		})
	}
	return out
}

// TestNoUnmanagedGoroutines 用 go/ast 遍历 internal/ 全部非测试 Go 文件（排除 outboundtest 与 archtest）：
// 仅放行精确最小允许清单中已审计的托管/结构化并发函数；硬禁 handler 层除 WS/SSE 读泵与托管 Bridge 外的裸 go；
// 拦截任何新增未登记的裸 go 语句，同时校验白名单不存在已失效的冗余条目。
func TestNoUnmanagedGoroutines(t *testing.T) {
	root := repoRootForTest(t)
	internalDir := filepath.Join(root, "internal")
	fset := token.NewFileSet()
	hitKeys := map[string]bool{}
	var violations []violation

	err := filepath.WalkDir(internalDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return walkErr
		}
		name := d.Name()
		if strings.HasPrefix(name, "._") || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(rel, "internal/archtest/") || strings.Contains(rel, "/outboundtest/") || strings.HasPrefix(rel, "internal/platform/outbound/outboundtest/") {
			return nil
		}
		file, parseErr := parser.ParseFile(fset, path, nil, 0)
		if parseErr != nil {
			return parseErr
		}
		violations = append(violations, inspectUnmanagedGoroutinesInFile(fset, rel, file, allowedManagedGoroutines, hitKeys)...)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	assertNoViolations(t, "unmanaged-goroutine", "禁止未登记的裸 go 语句（handler 仅允许已审计 WS/SSE 读泵与托管 Bridge）；后台任务请接入 bootstrap.Lifecycle 或经审计登记", violations)

	// 校验允许清单无过期条目，保持最小精确集合。
	stale := make([]string, 0)
	for key := range allowedManagedGoroutines {
		if !hitKeys[key] {
			stale = append(stale, key)
		}
	}
	sort.Strings(stale)
	for _, key := range stale {
		t.Errorf("allowedManagedGoroutines 包含已不存在 go 语句的过期白名单项：%s（请删除）", key)
	}
}

// TestNoUnmanagedGoroutinesDetectsUnlisted 验证任意未登记函数及 handler 裸 go 均会被准确拦截。
func TestNoUnmanagedGoroutinesDetectsUnlisted(t *testing.T) {
	src := `package handler

func Handle() {
	go func() {}()
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "h.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	hits := inspectUnmanagedGoroutinesInFile(fset, "internal/modules/users/handler/h.go", file, allowedManagedGoroutines, nil)
	if len(hits) != 1 || hits[0].Kind != "handler-bare-goroutine" {
		t.Fatalf("expected 1 handler-bare-goroutine violation, got %v", hits)
	}
	hits2 := inspectUnmanagedGoroutinesInFile(fset, "internal/modules/users/application/a.go", file, allowedManagedGoroutines, nil)
	if len(hits2) != 1 || hits2[0].Kind != "unmanaged-goroutine" {
		t.Fatalf("expected 1 unmanaged-goroutine violation, got %v", hits2)
	}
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
	assertNoViolations(t, "init-side-effect", "禁止包级 init 副作用（使用显式构造/注册）", violations)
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
	assertNoViolations(t, "package-mutable-var", "禁止包级可变缓存/单例，状态归模块实例所有并可 Reset/Close", violations)
}

// TestRecoverGoroutineComponentsRegistered AST 扫描全仓 internal/ 与 cmd/ 非测试 Go 文件，
// 确保每一处 observability.RecoverGoroutine / RecoverGoroutineWith 传入的字面量组件名均已在
// observability.NormalizePanicComponent 白名单登记（绝不意外落入 "other" 高基数黑洞）。
func TestRecoverGoroutineComponentsRegistered(t *testing.T) {
	fset := token.NewFileSet()
	var offenders []string
	walkNonTestGoFiles(t, []string{"internal", "cmd"}, true, func(relPath, absPath string) {
		file, err := parser.ParseFile(fset, absPath, nil, 0)
		if err != nil {
			t.Fatalf("解析 %s 失败: %v", relPath, err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			var fnName string
			switch fn := call.Fun.(type) {
			case *ast.SelectorExpr:
				if fn.Sel != nil {
					fnName = fn.Sel.Name
				}
			case *ast.Ident:
				fnName = fn.Name
			}
			var argIdx int
			switch fnName {
			case "RecoverGoroutine":
				argIdx = 0
			case "RecoverGoroutineWith":
				argIdx = 2
			default:
				return true
			}
			if len(call.Args) <= argIdx {
				return true
			}
			lit, ok := call.Args[argIdx].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			val, unquoteErr := strconv.Unquote(lit.Value)
			if unquoteErr != nil {
				return true
			}
			if observability.NormalizePanicComponent(val) == "other" {
				pos := fset.Position(lit.Pos())
				offenders = append(offenders, relPath+":"+strconv.Itoa(pos.Line)+" -> "+val)
			}
			return true
		})
	})
	sort.Strings(offenders)
	if len(offenders) > 0 {
		t.Fatalf("存在未在 observability.NormalizePanicComponent 登记的 RecoverGoroutine 组件名：%v", offenders)
	}
}
