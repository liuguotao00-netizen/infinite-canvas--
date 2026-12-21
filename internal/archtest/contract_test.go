package archtest

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	adminhandler "mfncanvas/internal/modules/admin/handler"
	billingsvc "mfncanvas/internal/modules/billing/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagesvc "mfncanvas/internal/modules/storage/service"
	initschema "mfncanvas/internal/platform/database/migrations/initschema"
	"mfncanvas/internal/platform/httpx"
	"mfncanvas/internal/shared/assets"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func readRepoFile(t *testing.T, rel string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(repoRootForTest(t), filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(raw)
}

func structJSONKeys(typ reflect.Type) map[string]bool {
	keys := map[string]bool{}
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		if !field.IsExported() {
			continue
		}
		tag := field.Tag.Get("json")
		if tag == "" || tag == "-" {
			continue
		}
		name := strings.Split(tag, ",")[0]
		if name != "" && name != "-" {
			keys[name] = true
		}
	}
	return keys
}

func tsTypeBlock(source, typeName string) string {
	patterns := []string{
		"export type " + typeName + " = {",
		"type " + typeName + " = {",
	}
	for _, prefix := range patterns {
		start := strings.Index(source, prefix)
		if start < 0 {
			continue
		}
		rest := source[start:]
		end := strings.Index(rest, "\n};")
		if end < 0 {
			return rest
		}
		return rest[:end]
	}
	return ""
}

var tsFieldPattern = regexp.MustCompile(`(?m)(?:^|[;{,\s])([A-Za-z_][A-Za-z0-9_]*)\??\s*:`)

func tsBlockKeys(block string) map[string]bool {
	keys := map[string]bool{}
	for _, match := range tsFieldPattern.FindAllStringSubmatch(block, -1) {
		keys[match[1]] = true
	}
	return keys
}

func TestHighRiskHTTPContractJSONKeys(t *testing.T) {
	root := repoRootForTest(t)

	// 1) 统一任务：后端 TaskSummary JSON tag 必须被前端 GenerationTask 类型覆盖。
	taskGo := structJSONKeys(reflect.TypeOf(generationsvc.TaskSummary{}))
	taskTS := tsBlockKeys(tsTypeBlock(readRepoFile(t, "web/src/shared/api/generation-task/generation-task-types.ts"), "GenerationTask"))
	for key := range taskGo {
		if !taskTS[key] {
			t.Errorf("任务契约漂移：后端 TaskSummary 字段 %q 未出现在前端 GenerationTask", key)
		}
	}
	for _, forbidden := range []string{"task_id", "errorDetail"} {
		if taskGo[forbidden] {
			t.Errorf("任务契约禁止旧字段 %q", forbidden)
		}
	}
	tasksHandler := readRepoFile(t, "internal/modules/generation/handler/tasks.go")
	for _, param := range []string{`query["status"]`, `query.Get("activeOnly")`, `query.Get("projectId")`, `query["type"]`, `query["source"]`} {
		if !strings.Contains(tasksHandler, param) {
			t.Errorf("任务列表 handler 缺少查询参数解析 %s", param)
		}
	}

	// 2) 支付：管理端支付订单 DTO 与前端 AdminPaymentOrder 关键字段一致。
	paymentGo := structJSONKeys(reflect.TypeOf(paymentdto.PaymentOrder{}))
	paymentTS := tsBlockKeys(tsTypeBlock(readRepoFile(t, "web/src/features/admin/services/types/finance.ts"), "AdminPaymentOrder"))
	paymentCritical := []string{
		"id", "userId", "productName", "productId", "productKind", "creditsMicrocredits",
		"amountFen", "chargeAmountFen", "currency", "chargeCurrency", "merchantOrderNo",
		"providerId", "status", "paidAt", "creditedAt", "createdAt", "updatedAt",
	}
	for _, key := range paymentCritical {
		if !paymentGo[key] {
			t.Errorf("支付契约漂移：后端 PaymentOrder 缺少 %q", key)
		}
		if !paymentTS[key] {
			t.Errorf("支付契约漂移：前端 AdminPaymentOrder 缺少 %q", key)
		}
	}

	// 3) 设置：公开设置/功能开关/运行时策略 DTO 与前端类型关键字段一致。
	settingsSource := readRepoFile(t, "web/src/shared/types/public-settings.ts")
	settingsTS := tsBlockKeys(tsTypeBlock(settingsSource, "AdminPublicSettings"))
	for key := range tsBlockKeys(tsTypeBlock(settingsSource, "AdminPublicModelChannelSettings")) {
		settingsTS[key] = true
	}
	for key := range structJSONKeys(reflect.TypeOf(settingsdto.PublicSetting{})) {
		if !settingsTS[key] && key != "site" {
			t.Errorf("设置契约漂移：后端 PublicSetting 字段 %q 未出现在前端 AdminPublicSettings", key)
		}
	}
	for key := range structJSONKeys(reflect.TypeOf(settingsdto.PublicModelChannelSetting{})) {
		if !settingsTS[key] {
			t.Errorf("设置契约漂移：后端 PublicModelChannelSetting 字段 %q 未出现在前端 AdminPublicModelChannelSettings", key)
		}
	}
	featureTS := tsBlockKeys(tsTypeBlock(settingsSource, "AdminPublicSettings"))
	for key := range structJSONKeys(reflect.TypeOf(settingsdto.PublicFeatureAvailability{})) {
		if !featureTS[key] && !strings.Contains(settingsSource, key+":") {
			t.Errorf("设置契约漂移：后端 PublicFeatureAvailability 字段 %q 未出现在前端公开设置类型", key)
		}
	}
	adminSettingsSource := readRepoFile(t, "web/src/features/admin/services/types/settings.ts")
	runtimeTS := tsBlockKeys(tsTypeBlock(adminSettingsSource, "AdminRuntimeResourcePolicy"))
	for key := range structJSONKeys(reflect.TypeOf(settingsdto.RuntimeResourcePolicy{})) {
		if !runtimeTS[key] {
			t.Errorf("设置契约漂移：后端 RuntimeResourcePolicy 字段 %q 未出现在前端 AdminRuntimeResourcePolicy", key)
		}
	}
	runtimeStorageTS := tsBlockKeys(tsTypeBlock(adminSettingsSource, "AdminRuntimeStoragePolicy"))
	for key := range structJSONKeys(reflect.TypeOf(settingsdto.RuntimeStoragePolicy{})) {
		if !runtimeStorageTS[key] {
			t.Errorf("设置契约漂移：后端 RuntimeStoragePolicy 字段 %q 未出现在前端 AdminRuntimeStoragePolicy", key)
		}
	}
	if !strings.Contains(adminSettingsSource, "public: AdminPublicSettings") || !strings.Contains(adminSettingsSource, "private: AdminPrivateSettings") {
		t.Fatal("AdminSettings 前端类型缺少 public/private 顶层结构")
	}

	// 4) 资源：Resource 与批量访问结果字段与前端类型一致；批量项错误保持稳定 code/reason/msg。
	resourceTS := tsBlockKeys(tsTypeBlock(readRepoFile(t, "web/src/shared/api/resources.ts"), "ResourceAccess"))
	for key := range structJSONKeys(reflect.TypeOf(assets.ResourceAccess{})) {
		if !resourceTS[key] {
			t.Errorf("资源契约漂移：后端 ResourceAccess 字段 %q 未出现在前端 ResourceAccess", key)
		}
	}
	resourceResultTS := readRepoFile(t, "web/src/shared/api/resources.ts")
	if !strings.Contains(resourceResultTS, "error?: { code: number; reason: string; msg: string }") {
		t.Fatal("资源批量访问错误项契约变化：前端仍期望 error.code/reason/msg")
	}
	failureKeys := structJSONKeys(reflect.TypeOf(storagesvc.ResourceAccessFailure{}))
	for _, key := range []string{"code", "reason", "msg"} {
		if !failureKeys[key] {
			t.Errorf("资源批量访问错误项缺少稳定字段 %q", key)
		}
	}
	resourceGo := structJSONKeys(reflect.TypeOf(storagedto.Resource{}))
	for _, key := range []string{"id", "userId", "kind", "status", "provider", "objectKey", "mimeType", "size", "width", "height", "durationMs", "createdAt", "updatedAt"} {
		if !resourceGo[key] {
			t.Errorf("资源契约漂移：后端 Resource 缺少 %q", key)
		}
	}

	// 5) 路由 golden 必须包含高风险入口。
	golden := readRepoFile(t, "internal/transport/router/testdata/routes.golden")
	for _, route := range []string{
		"GET /api/v1/tasks\n", "POST /api/v1/tasks\n", "POST /api/v1/resources/access\n",
		"GET /api/admin/settings\n", "GET /api/payments/membership\n",
	} {
		if !strings.Contains(golden, route) {
			t.Errorf("路由 golden 缺少高风险路由 %q", strings.TrimSpace(route))
		}
	}
	if strings.Contains(golden, "/api/v1/files/") {
		t.Error("路由 golden 仍包含已下线的 /api/v1/files/")
	}
	_ = root
}

func TestCreditsProjectionContractComesFromCreditAccount(t *testing.T) {
	// users 表与模型不得再持久化 credits 字段；会话/用户 DTO 的 credits 只能由算力账户投影。
	userModel := readRepoFile(t, "internal/modules/users/dto/user.go")
	if strings.Contains(userModel, `json:"credits"`) || regexp.MustCompile(`\bCredits\s+float64`).MatchString(userModel) {
		t.Fatal("users/model 仍定义持久化 credits 字段")
	}
	initUserType := reflect.TypeOf(initschema.User{})
	for i := 0; i < initUserType.NumField(); i++ {
		field := initUserType.Field(i)
		if strings.EqualFold(field.Name, "Credits") || strings.Split(field.Tag.Get("json"), ",")[0] == "credits" {
			t.Fatal("initschema User 表仍包含 credits 列")
		}
	}
	// initschema 中的 AuthUser 仅作为 DTO 携带 credits 投影，不是 users 表列。
	initAuthUser := reflect.TypeOf(initschema.AuthUser{})
	hasProjectedCredits := false
	for i := 0; i < initAuthUser.NumField(); i++ {
		if strings.Split(initAuthUser.Field(i).Tag.Get("json"), ",")[0] == "credits" {
			hasProjectedCredits = true
		}
	}
	if !hasProjectedCredits {
		t.Fatal("initschema AuthUser 缺少 credits 投影字段")
	}
	authBootstrap := readRepoFile(t, "internal/bootstrap/auth_application.go")
	if !strings.Contains(authBootstrap, "billingsvc.AvailableCredits") {
		t.Fatal("auth 用户 credits 投影不再来自 billing 算力账户")
	}
	authApp := readRepoFile(t, "internal/modules/auth/application/auth.go")
	if !strings.Contains(authApp, "积分账户投影未初始化") {
		t.Fatal("auth 应用层缺少 credits 投影缺失显式报错（不得静默回退）")
	}
	adminBind := readRepoFile(t, "internal/bootstrap/http_admin.go")
	if !strings.Contains(adminBind, "float64(credit.AvailableMicrocredits) / 1_000_000") {
		t.Fatal("管理端用户详情 credits 不再由 CreditAccount.AvailableMicrocredits 投影")
	}
	usersMetricsDTO := readRepoFile(t, "internal/modules/users/dto/metrics.go")
	if strings.Contains(usersMetricsDTO, "json.RawMessage") || strings.Contains(usersMetricsDTO, "any") {
		t.Fatal("管理端用户列表仍使用 any/json.RawMessage 透传 credits")
	}
	// 前端通用池展示仍可能读取 user.credits；后端以账户投影填充，契约测试保护该字段。
	principal := readRepoFile(t, "internal/shared/userprincipal/principal.go")
	if !strings.Contains(principal, `json:"credits"`) {
		t.Fatal("共享登录用户 DTO 缺少 credits 投影字段")
	}
	usersAlias := readRepoFile(t, "internal/modules/users/handler/principal_aliases.go")
	if !strings.Contains(usersAlias, "type AuthUser = userprincipal.AuthUser") {
		t.Fatal("users handler 未复用共享登录用户 DTO")
	}
}

func TestBackendDatabaseDocListsAllRuntimeTables(t *testing.T) {
	doc := readRepoFile(t, "docs/backend/backend-database.md")
	heading := "## 3. 表与模型归属"
	start := strings.Index(doc, heading)
	if start < 0 {
		t.Fatalf("backend-database.md 缺少 %q 章节", heading)
	}
	section := doc[start+len(heading):]
	if end := strings.Index(section, "\n## "); end >= 0 {
		section = section[:end]
	}
	docTables := map[string]bool{}
	tableToken := regexp.MustCompile("`([a-z][a-z0-9_]*)`")
	for _, line := range strings.Split(section, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "|") {
			continue
		}
		for _, match := range tableToken.FindAllStringSubmatch(line, -1) {
			docTables[match[1]] = true
		}
	}
	for _, model := range runtimeModelInstances() {
		namer, ok := model.(tableNamer)
		if !ok {
			continue
		}
		if table := namer.TableName(); !docTables[table] {
			t.Errorf("backend-database.md 表归属矩阵缺少运行时表 %s (%T)", table, model)
		}
	}
}

func TestNoLegacyErrorCodeContract(t *testing.T) {
	root := repoRootForTest(t)
	var offenders []string
	err := filepath.WalkDir(filepath.Join(root, "internal"), func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || strings.HasPrefix(entry.Name(), "._") {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		if strings.Contains(filepath.ToSlash(rel), "archtest/") {
			return nil
		}
		raw, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		text := string(raw)
		if strings.Contains(text, "interface{ Code() string }") {
			offenders = append(offenders, filepath.ToSlash(rel)+" -> interface{ Code() string }")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(offenders) > 0 {
		t.Fatalf("仍存在旧 Code() string 错误契约：%v", offenders)
	}
	handler := readRepoFile(t, "internal/platform/httpx/response.go")
	if strings.Contains(handler, "Code() string") {
		t.Fatal("httpx.FailError 仍保留旧 Code() string 分支")
	}
	if !strings.Contains(handler, "Reason") {
		t.Fatal("httpx 响应缺少 reason 字段")
	}
}

func TestPaymentAnomalyContractJSONKeys(t *testing.T) {
	anomalyTS := tsBlockKeys(tsTypeBlock(readRepoFile(t, "web/src/features/admin/services/types/finance.ts"), "AdminPaymentAnomaly"))
	anomalyGo := structJSONKeys(reflect.TypeOf(paymentdto.PaymentAnomaly{}))
	for key := range anomalyGo {
		if !anomalyTS[key] {
			t.Errorf("支付异常契约漂移：后端 PaymentAnomaly 字段 %q 未出现在前端 AdminPaymentAnomaly", key)
		}
	}
	for _, key := range []string{"id", "providerId", "orderId", "kind", "providerTradeNo", "amountFen", "currency", "status", "resolution", "resolutionNote", "externalRefundNo", "resolvedBy", "resolvedAt", "createdAt", "updatedAt"} {
		if !anomalyGo[key] {
			t.Errorf("支付异常契约漂移：后端 PaymentAnomaly 缺少 %q", key)
		}
		if !anomalyTS[key] {
			t.Errorf("支付异常契约漂移：前端 AdminPaymentAnomaly 缺少 %q", key)
		}
	}
	financeSource := readRepoFile(t, "web/src/features/admin/services/types/finance.ts")
	financeAPISource := readRepoFile(t, "web/src/features/admin/services/finance.ts")
	panelSource := readRepoFile(t, "web/src/features/admin/workspace/billing/payment-anomalies-panel.tsx")
	for _, value := range []string{paymentdto.PaymentAnomalyKindClosedOrderPaid, paymentdto.PaymentAnomalyStatusOpen, paymentdto.PaymentAnomalyStatusResolved, paymentdto.PaymentAnomalyStatusIgnored, paymentdto.PaymentAnomalyResolutionManualRefund, paymentdto.PaymentAnomalyResolutionWaived, paymentdto.PaymentAnomalyResolutionOther} {
		if !strings.Contains(financeSource, value) && !strings.Contains(panelSource, value) {
			t.Errorf("支付异常枚举值 %q 未出现在前端支付异常类型或面板", value)
		}
	}
	if !strings.Contains(financeAPISource, "/api/admin/payment/anomalies") {
		t.Error("前端支付异常接口路径缺少 /api/admin/payment/anomalies")
	}
}

func TestTaskActiveStatusesContract(t *testing.T) {
	active := taskstate.ActiveTaskStatuses()
	if len(active) != 2 || active[0] != taskstate.TaskStatusQueued || active[1] != taskstate.TaskStatusRunning {
		t.Fatalf("active task statuses = %v", active)
	}
	if taskstate.IsTaskStatus("bogus") || !taskstate.IsTaskStatus(string(taskstate.TaskStatusFailed)) {
		t.Fatal("task status validation drifted")
	}
	if !strings.Contains(readRepoFile(t, "internal/modules/generation/service/task_list_query.go"), "ResolveTaskListStatuses") {
		t.Fatal("任务状态解析入口缺失")
	}
}

func assertKeySets(t *testing.T, label string, got map[string]bool, want []string) {
	t.Helper()
	wantSet := map[string]bool{}
	for _, key := range want {
		wantSet[key] = true
		if !got[key] {
			t.Errorf("%s 缺少字段 %q", label, key)
		}
	}
	for key := range got {
		if !wantSet[key] {
			t.Errorf("%s 存在未声明字段 %q", label, key)
		}
	}
}

// TestAdminUserStrictDTOContract 固化管理端用户严格请求/响应 DTO 与自定义渠道字段移除。
func TestAdminUserStrictDTOContract(t *testing.T) {
	saveKeys := structJSONKeys(reflect.TypeOf(adminhandler.AdminUserSaveRequest{}))
	assertKeySets(t, "AdminUserSaveRequest", saveKeys, []string{"id", "username", "phone", "role", "status", "userGroup", "password"})
	viewKeys := structJSONKeys(reflect.TypeOf(adminhandler.AdminUserView{}))
	for _, key := range []string{"id", "username", "phone", "role", "userGroup", "status", "credits", "creditAccount"} {
		if !viewKeys[key] {
			t.Errorf("AdminUserView 缺少关键字段 %q", key)
		}
	}
	for _, forbidden := range []string{"allowCustomChannel", "creditsAccount", "passwordHash"} {
		if saveKeys[forbidden] {
			t.Errorf("AdminUserSaveRequest 不应接受字段 %q", forbidden)
		}
	}
	handlerSource := readRepoFile(t, "internal/modules/admin/handler/admin_users_detail.go")
	if !strings.Contains(handlerSource, "httpx.DecodeJSON") {
		t.Fatal("AdminSaveUser 必须使用 httpx.DecodeJSON 严格解码（拒绝未知字段）")
	}
	if strings.Contains(handlerSource, "json.Unmarshal") {
		t.Fatal("AdminSaveUser 不得使用松散 json.Unmarshal")
	}
	viewSource := readRepoFile(t, "internal/modules/admin/handler/contracts.go")
	adminUserStart := strings.Index(viewSource, "// AdminUserView")
	adminUserEnd := strings.Index(viewSource, "type AdminUserDetailView")
	if adminUserStart < 0 || adminUserEnd <= adminUserStart {
		t.Fatal("contracts.go 缺少 AdminUserView/AdminUserSaveRequest 类型定义")
	}
	adminUserSection := viewSource[adminUserStart:adminUserEnd]
	for _, forbidden := range []string{"AllowCustomChannel", "json.RawMessage", "any"} {
		if strings.Contains(adminUserSection, forbidden) {
			t.Errorf("管理端用户 DTO 契约仍残留 %s", forbidden)
		}
	}

	// users 表模型不得再有 allow_custom_channel 列。
	userType := reflect.TypeOf(initschema.User{})
	for i := 0; i < userType.NumField(); i++ {
		field := userType.Field(i)
		tag := field.Tag.Get("json") + " " + field.Tag.Get("gorm")
		if strings.Contains(strings.ToLower(field.Name), "customchannel") || strings.Contains(strings.ToLower(tag), "allow_custom_channel") {
			t.Fatalf("initschema User 仍包含自定义渠道字段: %s", field.Name)
		}
	}

	// 代码与文档不得残留已下线的自定义渠道开关/字段名（测试文件中的负向断言除外）。
	forbiddenTokens := []string{"customChannelsEnabled", "CustomChannelsEnabled", "allowCustomChannel", "AllowCustomChannel", "allow_custom_channel"}
	root := repoRootForTest(t)
	targets := []string{
		"internal/modules", "internal/platform", "internal/shared", "internal/bootstrap", "internal/transport",
		"cmd", "docs", "AGENTS.md", "README.md", ".env.example", "scripts",
	}
	var offenders []string
	checkFile := func(path string) {
		base := filepath.Base(path)
		if strings.HasPrefix(base, "._") || strings.HasSuffix(base, "_test.go") {
			return
		}
		if strings.Contains(filepath.ToSlash(path), "/internal/archtest/") {
			return
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return
		}
		text := string(raw)
		for _, token := range forbiddenTokens {
			if strings.Contains(text, token) {
				rel, _ := filepath.Rel(root, path)
				offenders = append(offenders, filepath.ToSlash(rel)+" -> "+token)
			}
		}
	}
	for _, target := range targets {
		full := filepath.Join(root, filepath.FromSlash(target))
		info, err := os.Stat(full)
		if err != nil {
			continue
		}
		if !info.IsDir() {
			checkFile(full)
			continue
		}
		walkErr := filepath.WalkDir(full, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				if strings.HasPrefix(entry.Name(), ".") && entry.Name() != "." {
					return filepath.SkipDir
				}
				return nil
			}
			checkFile(path)
			return nil
		})
		if walkErr != nil {
			t.Fatal(walkErr)
		}
	}
	if len(offenders) > 0 {
		t.Fatalf("仍残留已下线的自定义渠道字段/开关：%v", offenders)
	}
}

// TestPaymentReconciliationPaginationContract 固化对账详情分页/真实 total 与支付异常管理端契约。
func TestPaymentReconciliationPaginationContract(t *testing.T) {
	runKeys := structJSONKeys(reflect.TypeOf(paymentdto.PaymentReconciliationRun{}))
	for _, key := range []string{"id", "providerId", "configId", "billDate", "kind", "status", "scanned", "paid", "closed", "failed", "matchItems", "recoveredItems", "startedAt", "completedAt", "createdAt"} {
		if !runKeys[key] {
			t.Errorf("PaymentReconciliationRun 缺少字段 %q", key)
		}
	}
	itemKeys := structJSONKeys(reflect.TypeOf(paymentdto.PaymentReconciliationItem{}))
	for _, key := range []string{"id", "runId", "paymentOrderId", "merchantOrderNo", "providerId", "result", "detail", "createdAt"} {
		if !itemKeys[key] {
			t.Errorf("PaymentReconciliationItem 缺少字段 %q", key)
		}
	}
	handlerSource := readRepoFile(t, "internal/modules/payment/handler/payment.go")
	for _, want := range []string{"AdminPaymentReconciliationItems", "query.Page", "query.PageSize", `r.URL.Query().Get("result")`} {
		if !strings.Contains(handlerSource, want) {
			t.Errorf("对账详情 handler 缺少分页/筛选实现片段 %q", want)
		}
	}
	responseSource := readRepoFile(t, "internal/modules/payment/handler/response_types.go")
	for _, want := range []string{`json:"run"`, `json:"items"`, `json:"total"`, `json:"page"`, `json:"pageSize"`, `json:"runs"`} {
		if !strings.Contains(responseSource, want) {
			t.Errorf("对账响应 DTO 缺少 %q", want)
		}
	}
	golden := readRepoFile(t, "internal/transport/router/testdata/routes.golden")
	for _, route := range []string{
		"GET /api/admin/payment-reconcile/runs\n",
		"GET /api/admin/payment-reconcile/:id/items\n",
		"POST /api/admin/payment-reconcile/trade-bill\n",
		"GET /api/admin/payment/anomalies\n",
		"GET /api/admin/payment/anomalies/:id\n",
		"POST /api/admin/payment/anomalies/:id/resolve\n",
	} {
		if !strings.Contains(golden, route) {
			t.Errorf("路由 golden 缺少支付对账/异常路由 %q", strings.TrimSpace(route))
		}
	}
	reconcileSource := readRepoFile(t, "internal/modules/payment/application/payment_reconciliation.go")
	if strings.Contains(reconcileSource, "closed_paid_anomaly") {
		t.Fatal("对账流程不得再创建 closed_paid_anomaly 伪批次（应写 payment_anomalies 一等模型）")
	}
}

// TestBillingReviewRoutesContract 固化待核对账单人工结算/退款/恢复补扣路由与请求证据字段。
func TestBillingReviewRoutesContract(t *testing.T) {
	golden := readRepoFile(t, "internal/transport/router/testdata/routes.golden")
	for _, route := range []string{
		"GET /api/admin/billing-orders\n",
		"POST /api/admin/billing-orders/batch-review\n",
		"POST /api/admin/billing-orders/:id/reconcile\n",
		"POST /api/admin/billing-orders/:id/settle-uncertain\n",
		"POST /api/admin/billing-orders/:id/refund-uncertain\n",
		"POST /api/admin/billing-orders/:id/restore-refunded\n",
	} {
		if !strings.Contains(golden, route) {
			t.Errorf("路由 golden 缺少计费人工复核路由 %q", strings.TrimSpace(route))
		}
	}
	for _, route := range []string{
		"POST /api/admin/billing-orders/batch-resolve\n",
		"POST /api/admin/billing-orders/:id/resolve\n",
	} {
		if strings.Contains(golden, route) {
			t.Errorf("路由 golden 仍保留旧人工核对路由 %q", strings.TrimSpace(route))
		}
	}
	handlerSource := readRepoFile(t, "internal/modules/billing/handler/credits/credit_ops.go")
	for _, want := range []string{"AdminReconcileBillingOrder", "AdminBatchReviewBillingOrders", "AdminSettleUncertainBillingOrder", "AdminRefundUncertainBillingOrder", "AdminRestoreRefundedBillingOrder", "httpx.DecodeJSON"} {
		if !strings.Contains(handlerSource, want) {
			t.Errorf("计费人工复核 handler 缺少 %q", want)
		}
	}
	orderKeys := structJSONKeys(reflect.TypeOf(billingsvc.AdminBillingOrderItem{}))
	for _, key := range []string{"reviewVersion", "allowedActions", "taskStatus", "taskActive", "evidenceAvailable", "reviewReason"} {
		if !orderKeys[key] {
			t.Errorf("AdminBillingOrderReview 缺少字段 %q", key)
		}
	}
	evidenceKeys := structJSONKeys(reflect.TypeOf(billingsvc.AdminSettlementEvidenceRequest{}))
	for _, key := range []string{"reviewVersion", "amountMicrocredits", "durationMs", "inputTokens", "outputTokens", "cachedTokens", "cacheWriteTokens", "providerRequestId", "note"} {
		if !evidenceKeys[key] {
			t.Errorf("AdminSettlementEvidenceRequest 缺少字段 %q", key)
		}
	}
	refundKeys := structJSONKeys(reflect.TypeOf(billingsvc.AdminRefundUncertainRequest{}))
	if !refundKeys["note"] {
		t.Fatal("AdminRefundUncertainRequest 必须包含 note 字段")
	}
}

// TestSettingsStrictAndFeatureContract 固化公开设置字段、严格解析与行锁并发保存实现。
func TestSettingsStrictAndFeatureContract(t *testing.T) {
	assertKeySets(t, "PublicFeatureAvailability", structJSONKeys(reflect.TypeOf(settingsdto.PublicFeatureAvailability{})),
		[]string{"creditsEnabled", "frontendModelsEnabled", "pluginCenterEnabled", "systemPluginsVisibleToUsers"})
	publicKeys := structJSONKeys(reflect.TypeOf(settingsdto.PublicSetting{}))
	for _, key := range []string{"modelChannel", "auth", "site", "features"} {
		if !publicKeys[key] {
			t.Errorf("PublicSetting 缺少字段 %q", key)
		}
	}
	if publicKeys["storage"] {
		t.Fatal("PublicSetting 不得再投影 storage（公开存储配置唯一来源为 /api/storage/config）")
	}
	repositorySource := readRepoFile(t, "internal/modules/settings/repository/setting.go")
	for _, want := range []string{"GetSettingsLocked", `clause.Locking{Strength: "UPDATE"}`, "if err := json.Unmarshal(item.Value, &result.Private); err != nil", "解析设置"} {
		if !strings.Contains(repositorySource, want) {
			t.Errorf("settings 仓储缺少并发锁/严格解析实现片段 %q", want)
		}
	}
	applicationSource := readRepoFile(t, "internal/modules/settings/application/settings.go")
	for _, want := range []string{"GetSettingsLocked", "Transaction("} {
		if !strings.Contains(applicationSource, want) {
			t.Errorf("settings 应用层保存未在事务内锁定读取当前行（缺少 %q）", want)
		}
	}
	featureSource := readRepoFile(t, "internal/modules/settings/service/feature_availability.go")
	if strings.Contains(featureSource, "CustomChannel") {
		t.Fatal("功能开关仍包含已下线的自定义渠道字段")
	}
}

// TestErrorEnvelopeAndSSEContract 固化统一错误信封字段（retryable/reason）与 SSE 事件帧契约。
func TestErrorEnvelopeAndSSEContract(t *testing.T) {
	assertKeySets(t, "httpx.Response", structJSONKeys(reflect.TypeOf(httpx.Response{})), []string{"code", "reason", "data", "msg", "retryable"})
	responseSource := readRepoFile(t, "internal/platform/httpx/response.go")
	for _, want := range []string{"Retryable: appErr.Retryable", "Reason:", "内部错误"} {
		if !strings.Contains(responseSource, want) {
			t.Errorf("httpx 错误映射缺少约定实现片段 %q", want)
		}
	}
	clientSource := readRepoFile(t, "web/src/shared/api/client.ts")
	for _, want := range []string{"readonly reason?: string;", "readonly retryable: boolean;", "payload?.reason", "payload?.retryable"} {
		if !strings.Contains(clientSource, want) {
			t.Errorf("前端请求层错误契约缺少 %q", want)
		}
	}
	rateLimitSource := readRepoFile(t, "internal/modules/canvas/handler/canvas_rate_limit.go")
	if !strings.Contains(rateLimitSource, `Header().Set("Retry-After"`) {
		t.Fatal("画布限流 429 必须设置 Retry-After 响应头")
	}
	sseSource := readRepoFile(t, "internal/modules/generation/handler/task_text_events.go")
	for _, want := range []string{
		"text/event-stream; charset=utf-8",
		`fmt.Fprintf(w, "id: %d\n", idSeq)`,
		`fmt.Fprintf(w, "event: %s\n", event)`,
		`fmt.Fprintf(w, "data: %s\n\n", raw)`,
		`writeSSE("error"`,
		`writeSSE("done"`,
	} {
		if !strings.Contains(sseSource, want) {
			t.Errorf("SSE 文本事件流缺少标准事件帧/错误契约片段 %q", want)
		}
	}
}
