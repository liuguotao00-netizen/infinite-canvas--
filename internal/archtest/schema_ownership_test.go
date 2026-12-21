package archtest

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"

	"gorm.io/gorm/schema"

	admindto "mfncanvas/internal/modules/admin/dto"
	authdto "mfncanvas/internal/modules/auth/dto"
	billingdto "mfncanvas/internal/modules/billing/dto"
	teammodel "mfncanvas/internal/modules/billing/team"
	canvasmodel "mfncanvas/internal/modules/canvas/model"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	generationdto "mfncanvas/internal/modules/generation/dto"
	logsdto "mfncanvas/internal/modules/logs/dto"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	storagedto "mfncanvas/internal/modules/storage/dto"
	usersdto "mfncanvas/internal/modules/users/dto"
	workflowsmodel "mfncanvas/internal/modules/workflows/model"
	audit "mfncanvas/internal/platform/audit"
	initschema "mfncanvas/internal/platform/database/migrations/initschema"
)

type tableNamer interface{ TableName() string }

// runtimeModelInstances 登记全部运行时持久化模型（含 payment_anomalies）。
// 每次新增/删除表必须同步本文档清单、00001 initschema 与 docs/backend/backend-database.md。
func runtimeModelInstances() []any {
	return []any{
		&admindto.PluginPlatformState{},
		&admindto.UserPluginState{},
		&admindto.Prompt{},
		&admindto.PromptCategory{},
		&admindto.Tool{},
		&admindto.ToolFavorite{},
		&authdto.LoginLog{},
		&authdto.RiskEvent{},
		&authdto.SmsSendRecord{},
		&authdto.UserSession{},
		&billingdto.BillingOrder{},
		&billingdto.CreditAccount{},
		&billingdto.MembershipPeriod{},
		&billingdto.RedeemBatch{},
		&billingdto.RedeemCode{},
		&billingdto.TopupProduct{},
		&canvasmodel.CanvasProject{},
		&canvasmodel.CanvasEditLease{},
		&canvasmodel.CanvasShare{},
		&canvasmodel.CanvasMutationReceipt{},
		&channelsdto.ChannelCatalogSnapshot{},
		&channelsdto.ChannelModel{},
		&channelsdto.ChannelModelPriceTier{},
		&channelsdto.ChannelProtocolSelection{},
		&channelsdto.LogicalModel{},
		&channelsdto.LogicalModelRevision{},
		&channelsdto.LogicalModelRoute{},
		&channelsdto.LogicalModelPriceSKU{},
		&channelsdto.ModelCapabilityTemplate{},
		&channelsdto.ModelChannel{},
		&generationdto.VideoGenerationLog{},
		&generationdto.ImageGenerationLog{},
		&generationdto.Task{},
		&generationdto.RouteAttempt{},
		&generationdto.TaskLog{},
		&generationdto.TaskTextDelta{},
		&logsdto.ApiCallLog{},
		&paymentdto.PaymentAnomaly{},
		&paymentdto.PaymentNotification{},
		&paymentdto.PaymentOrder{},
		&paymentdto.PaymentProviderConfig{},
		&paymentdto.PaymentReconciliationRun{},
		&paymentdto.PaymentReconciliationItem{},
		&settingsdto.BannerAnnouncement{},
		&settingsdto.Setting{},
		&storagedto.ResourceOffloadJob{},
		&storagedto.ResourceDeletionJob{},
		&storagedto.Resource{},
		&storagedto.StorageLocation{},
		&storagedto.StorageSetting{},
		&storagedto.UserStorageGrant{},
		&storagedto.UserStorageState{},
		&storagedto.UserDailyUploadUsage{},
		&storagedto.UploadReservation{},
		&usersdto.AgentSkill{},
		&usersdto.AgentSkillFile{},
		&usersdto.User{},
		&usersdto.UserConfig{},
		&usersdto.UserGroup{},
		&usersdto.UserGroupChannel{},
		&workflowsmodel.ComfyBridge{},
		&workflowsmodel.ComfyBridgeRequest{},
		&workflowsmodel.CreativeWorkflow{},
		&billingdto.CreditLedgerEntry{},
		&usersdto.Asset{},
		&usersdto.AssetFolder{},
		&usersdto.OfficialAsset{},
		&teammodel.Team{},
		&teammodel.TeamMembership{},
		&teammodel.CreditTransfer{},
		&audit.AdminAuditEvent{},
	}
}

func initSchemaInstances() []any {
	return []any{
		&initschema.User{},
		&initschema.UserSession{},
		&initschema.SmsSendRecord{},
		&initschema.RiskEvent{},
		&initschema.LoginLog{},
		&initschema.CreditLedgerEntry{},
		&initschema.CreditAccount{},
		&initschema.ModelChannel{},
		&initschema.ChannelCatalogSnapshot{},
		&initschema.ChannelModel{},
		&initschema.ChannelModelPriceTier{},
		&initschema.ModelCapabilityTemplate{},
		&initschema.ChannelProtocolSelection{},
		&initschema.Task{},
		&initschema.RouteAttempt{},
		&initschema.LogicalModel{},
		&initschema.LogicalModelRevision{},
		&initschema.LogicalModelRoute{},
		&initschema.LogicalModelPriceSKU{},
		&initschema.TaskLog{},
		&initschema.BillingOrder{},
		&initschema.PaymentNotification{},
		&initschema.PaymentAnomaly{},
		&initschema.PaymentProviderConfig{},
		&initschema.PaymentReconciliationRun{},
		&initschema.PaymentReconciliationItem{},
		&initschema.Team{},
		&initschema.TeamMembership{},
		&initschema.CreditTransfer{},
		&initschema.TopupProduct{},
		&initschema.PaymentOrder{},
		&initschema.PromptCategory{},
		&initschema.Prompt{},
		&initschema.AgentSkill{},
		&initschema.AgentSkillFile{},
		&initschema.OfficialAsset{},
		&initschema.Asset{},
		&initschema.AssetFolder{},
		&initschema.Setting{},
		&initschema.BannerAnnouncement{},
		&initschema.CreativeWorkflow{},
		&initschema.UserConfig{},
		&initschema.ApiCallLog{},
		&initschema.Resource{},
		&initschema.StorageLocation{},
		&initschema.StorageSetting{},
		&initschema.UserStorageGrant{},
		&initschema.UserStorageState{},
		&initschema.UserDailyUploadUsage{},
		&initschema.UploadReservation{},
		&initschema.ResourceOffloadJob{},
		&initschema.ResourceDeletionJob{},
		&initschema.UserGroup{},
		&initschema.UserGroupChannel{},
		&initschema.MembershipPeriod{},
		&initschema.RedeemBatch{},
		&initschema.RedeemCode{},
		&initschema.AdminAuditEvent{},
		&initschema.VideoGenerationLog{},
		&initschema.ImageGenerationLog{},
		&initschema.TaskTextDelta{},
		&initschema.CanvasProject{},
		&initschema.CanvasEditLease{},
		&initschema.CanvasMutationReceipt{},
		&initschema.CanvasShare{},
		&initschema.ComfyBridge{},
		&initschema.ComfyBridgeRequest{},
		&initschema.PluginPlatformState{},
		&initschema.UserPluginState{},
		&initschema.Tool{},
		&initschema.ToolFavorite{},
	}
}

func parseSchema(t *testing.T, model any) *schema.Schema {
	t.Helper()
	parsed, err := schema.Parse(model, &sync.Map{}, schema.NamingStrategy{})
	if err != nil {
		t.Fatalf("parse model %T: %v", model, err)
	}
	return parsed
}

// TestTableOwnershipExplicitAndUnique 验证每个运行时持久化模型显式声明 TableName，
// 且同一张表只归属唯一模块（不与 initschema/其他模块重复定义）。
func TestTableOwnershipExplicitAndUnique(t *testing.T) {
	initTables := map[string]bool{}
	for _, model := range initSchemaInstances() {
		parsed := parseSchema(t, model)
		if _, ok := model.(tableNamer); !ok {
			t.Errorf("initschema 模型缺少显式 TableName(): %s", parsed.Table)
		}
		if initTables[parsed.Table] {
			t.Errorf("initschema 表重复定义: %s", parsed.Table)
		}
		initTables[parsed.Table] = true
	}
	owners := map[string]string{}
	for _, model := range runtimeModelInstances() {
		namer, ok := model.(tableNamer)
		if !ok {
			t.Errorf("运行时模型缺少显式 TableName(): %T", model)
			continue
		}
		table := namer.TableName()
		if table == "" {
			t.Errorf("模型 %T TableName 为空", model)
			continue
		}
		if owner, exists := owners[table]; exists {
			t.Errorf("表 %s 被多个模型重复声明: %s 与 %T", table, owner, model)
		}
		owners[table] = fmt.Sprintf("%T", model)
		if !initTables[table] {
			t.Errorf("运行时模型 %T 声明的表 %s 不存在于 00001 initschema", model, table)
		}
	}
	for table := range initTables {
		if _, ok := owners[table]; !ok {
			t.Errorf("initschema 表 %s 缺少运行时模型登记", table)
		}
	}
}

// TestInitModelsMatchesInitschemaInstances 校验 00001_init.go 的 initModels() 与测试清单双向对齐。
func TestInitModelsMatchesInitschemaInstances(t *testing.T) {
	source := readRepoFile(t, "internal/platform/database/migrations/00001_init.go")
	start := strings.Index(source, "func initModels() []any {")
	if start < 0 {
		t.Fatal("00001_init.go 缺少 initModels()")
	}
	body := source[start:]
	if end := strings.Index(body, "\nfunc "); end > 0 {
		body = body[:end]
	}
	modelPattern := regexp.MustCompile(`&initschema\.([A-Za-z0-9_]+)\{\}`)
	migrationModels := map[string]bool{}
	for _, match := range modelPattern.FindAllStringSubmatch(body, -1) {
		migrationModels[match[1]] = true
	}
	handList := map[string]bool{}
	for _, model := range initSchemaInstances() {
		name := reflectTypeName(model)
		if handList[name] {
			t.Errorf("手工清单重复登记 initschema 模型: %s", name)
		}
		handList[name] = true
	}
	for name := range migrationModels {
		if !handList[name] {
			t.Errorf("initModels() 中的 %s 未登记到 schema_ownership 手工清单", name)
		}
	}
	for name := range handList {
		if !migrationModels[name] {
			t.Errorf("手工清单中的 %s 未出现在 00001 initModels()", name)
		}
	}
}

func reflectTypeName(model any) string {
	typ := fmt.Sprintf("%T", model)
	if idx := strings.LastIndex(typ, "."); idx >= 0 {
		typ = typ[idx+1:]
	}
	return strings.TrimPrefix(typ, "*")
}

// TestMigrationDisablesForeignKeyConstraints 当前 schema 明确无数据库外键约束（列间仅逻辑引用）。
func TestMigrationDisablesForeignKeyConstraints(t *testing.T) {
	source := readRepoFile(t, "internal/platform/database/migrations/00001_init.go")
	if !strings.Contains(source, "DisableForeignKeyConstraintWhenMigrating: true") {
		t.Fatal("00001_init.go 必须显式禁用外键约束（schema 无 FK 声明）")
	}
	for _, model := range append(append([]any{}, runtimeModelInstances()...), initSchemaInstances()...) {
		parsed := parseSchema(t, model)
		if len(parsed.Relationships.Relations) > 0 {
			t.Errorf("模型 %T (%s) 声明了 GORM 关系/外键，当前 schema 约定无 FK：%v", model, parsed.Table, relationNames(parsed))
		}
	}
}

func columnSignatures(parsed *schema.Schema) map[string]string {
	result := map[string]string{}
	for _, field := range parsed.Fields {
		if field.DBName == "" {
			continue
		}
		result[field.DBName] = fmt.Sprintf("%s:%d:notnull=%v:default=%s:pk=%v",
			field.DataType, field.Size, field.NotNull, field.DefaultValue, field.PrimaryKey)
	}
	return result
}

func primaryKeyColumns(parsed *schema.Schema) []string {
	columns := make([]string, 0, len(parsed.PrimaryFields))
	for _, field := range parsed.PrimaryFields {
		columns = append(columns, field.DBName)
	}
	sort.Strings(columns)
	return columns
}

// indexSignatures 解析 GORM index/uniqueIndex 标签，输出按索引名索引的签名：
// class|field:priority:length:sort;...（字段按 priority 排序）。
func indexSignatures(parsed *schema.Schema) map[string]string {
	result := map[string]string{}
	indexes := parsed.ParseIndexes()
	for _, index := range indexes {
		type part struct {
			priority int
			text     string
		}
		parts := make([]part, 0, len(index.Fields))
		for _, option := range index.Fields {
			dbName := ""
			if option.Field != nil {
				dbName = option.Field.DBName
			}
			if dbName == "" {
				dbName = option.Expression
			}
			parts = append(parts, part{
				priority: option.Priority,
				text:     fmt.Sprintf("%s:%d:%d:%s", dbName, option.Priority, option.Length, option.Sort),
			})
		}
		sort.SliceStable(parts, func(i, j int) bool { return parts[i].priority < parts[j].priority })
		texts := make([]string, 0, len(parts))
		for _, item := range parts {
			texts = append(texts, item.text)
		}
		result[index.Name] = fmt.Sprintf("class=%s|where=%s|fields=%s", index.Class, index.Where, strings.Join(texts, ","))
	}
	return result
}

func relationNames(parsed *schema.Schema) []string {
	names := make([]string, 0, len(parsed.Relationships.Relations))
	for name := range parsed.Relationships.Relations {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// TestInitschemaMatchesRuntimeModels 验证 initschema 与各模块运行时模型在列、主键、
// 普通/组合/唯一索引（含优先级）与外键上完全一致；遍历每张表的全部运行时模型而不是只比对第一个。
func TestInitschemaMatchesRuntimeModels(t *testing.T) {
	initByTable := map[string]*schema.Schema{}
	initModelByTable := map[string]any{}
	for _, model := range initSchemaInstances() {
		parsed := parseSchema(t, model)
		initByTable[parsed.Table] = parsed
		initModelByTable[parsed.Table] = model
	}
	for _, model := range runtimeModelInstances() {
		namer, ok := model.(tableNamer)
		if !ok {
			continue
		}
		table := namer.TableName()
		initSchema, exists := initByTable[table]
		if !exists {
			t.Errorf("表 %s 的运行时模型 %T 在 00001 initschema 中不存在", table, model)
			continue
		}
		parsed := parseSchema(t, model)

		runtimeColumns := columnSignatures(parsed)
		initColumns := columnSignatures(initSchema)
		for name, want := range initColumns {
			got, present := runtimeColumns[name]
			if !present {
				t.Errorf("表 %s 列 %s 在运行时模型 %T 缺失", table, name, model)
				continue
			}
			if got != want {
				t.Errorf("表 %s 列 %s 定义漂移: initschema=%s runtime=%s (%T)", table, name, want, got, model)
			}
		}
		for name := range runtimeColumns {
			if _, present := initColumns[name]; !present {
				t.Errorf("表 %s 运行时列 %s 未写入 00001 initschema (%T)", table, name, model)
			}
		}

		if got, want := strings.Join(primaryKeyColumns(parsed), ","), strings.Join(primaryKeyColumns(initSchema), ","); got != want {
			t.Errorf("表 %s 主键漂移: initschema=%q runtime=%q (%T)", table, want, got, model)
		}

		runtimeIndexes := indexSignatures(parsed)
		initIndexes := indexSignatures(initSchema)
		for name, want := range initIndexes {
			got, present := runtimeIndexes[name]
			if !present {
				t.Errorf("表 %s 索引 %s 在运行时模型 %T 缺失", table, name, model)
				continue
			}
			if got != want {
				t.Errorf("表 %s 索引 %s 定义漂移: initschema=%s runtime=%s (%T)", table, name, want, got, model)
			}
		}
		for name := range runtimeIndexes {
			if _, present := initIndexes[name]; !present {
				t.Errorf("表 %s 运行时索引 %s 未写入 00001 initschema (%T)", table, name, model)
			}
		}

		if got, want := strings.Join(relationNames(parsed), ","), strings.Join(relationNames(initSchema), ","); got != want {
			t.Errorf("表 %s 外键/关系漂移: initschema=%q runtime=%q (%T)", table, want, got, model)
		}
	}
	for table, model := range initModelByTable {
		if _, ok := initByTable[table]; !ok {
			t.Errorf("initschema 表 %s (%T) 未登记", table, model)
		}
	}
}
