package archtest

import (
	"fmt"
	"regexp"
	"sort"
	"sync"
	"testing"

	"gorm.io/gorm/schema"

	adminmodel "mfncanvas/internal/modules/admin/model"
	agentmodel "mfncanvas/internal/modules/agent/model"
	authmodel "mfncanvas/internal/modules/auth/model"
	billingmodel "mfncanvas/internal/modules/billing/model"
	teammodel "mfncanvas/internal/modules/billing/team"
	bridgemodel "mfncanvas/internal/modules/bridge/model"
	canvasmodel "mfncanvas/internal/modules/canvas/model"
	channelsmodel "mfncanvas/internal/modules/channels/model"
	generationmodel "mfncanvas/internal/modules/generation/model"
	knowledgemodel "mfncanvas/internal/modules/knowledge/model"
	logsmodel "mfncanvas/internal/modules/logs/model"
	paymentmodel "mfncanvas/internal/modules/payment/model"
	poselibrarymodel "mfncanvas/internal/modules/poselibrary/model"
	settingsmodel "mfncanvas/internal/modules/settings/model"
	storagemodel "mfncanvas/internal/modules/storage/model"
	usersmodel "mfncanvas/internal/modules/users/model"
	workflowsmodel "mfncanvas/internal/modules/workflows/model"
	audit "mfncanvas/internal/platform/audit"
)

type tableNamer interface{ TableName() string }

// runtimeModelInstances 自动汇总 17 个业务模块 model.Models() + billing/team + platform/audit（共 113 张业务表）。
// 每次新增/删除表必须同步对应模块的 model/Models()、internal/platform/database/migrations/postgres/00001_init.sql 与 docs/backend/backend-database.md。
func runtimeModelInstances() []any {
	groups := [][]any{
		adminmodel.Models(),
		agentmodel.Models(),
		authmodel.Models(),
		billingmodel.Models(),
		bridgemodel.Models(),
		canvasmodel.Models(),
		channelsmodel.Models(),
		generationmodel.Models(),
		knowledgemodel.Models(),
		logsmodel.Models(),
		paymentmodel.Models(),
		poselibrarymodel.Models(),
		settingsmodel.Models(),
		storagemodel.Models(),
		usersmodel.Models(),
		workflowsmodel.Models(),
		{
			&teammodel.Team{},
			&teammodel.TeamMembership{},
			&teammodel.CreditTransfer{},
			&audit.AdminAuditEvent{},
		},
	}
	var all []any
	for _, group := range groups {
		all = append(all, group...)
	}
	return all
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
// 同一张表只归属唯一模块，且与 PostgreSQL 00001_init.sql 的建表清单完全双向对齐。
func TestTableOwnershipExplicitAndUnique(t *testing.T) {
	sqlSource := readRepoFile(t, "internal/platform/database/migrations/postgres/00001_init.sql")
	sqlTablePattern := regexp.MustCompile(`(?m)^CREATE TABLE\s+([a-z0-9_]+)\s*\(`)
	sqlTables := map[string]bool{}
	for _, match := range sqlTablePattern.FindAllStringSubmatch(sqlSource, -1) {
		name := match[1]
		if name == "schema_meta" {
			continue
		}
		if sqlTables[name] {
			t.Errorf("00001_init.sql 重复建表: %s", name)
		}
		sqlTables[name] = true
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
		if !sqlTables[table] {
			t.Errorf("运行时模型 %T 声明的表 %s 不存在于 00001_init.sql", model, table)
		}
	}
	for table := range sqlTables {
		if _, ok := owners[table]; !ok {
			t.Errorf("00001_init.sql 中的表 %s 缺少运行时模型登记", table)
		}
	}
}

// TestMigrationDisablesForeignKeyConstraints 当前 schema 明确无数据库外键约束（列间仅逻辑引用）。
func TestMigrationDisablesForeignKeyConstraints(t *testing.T) {
	sqlSource := readRepoFile(t, "internal/platform/database/migrations/postgres/00001_init.sql")
	fkPattern := regexp.MustCompile(`(?i)\b(FOREIGN\s+KEY|REFERENCES)\b`)
	if loc := fkPattern.FindString(sqlSource); loc != "" {
		t.Fatalf("00001_init.sql 包含外键约束关键字 %q（当前 schema 约定无 FK）", loc)
	}
	for _, model := range runtimeModelInstances() {
		parsed := parseSchema(t, model)
		if len(parsed.Relationships.Relations) > 0 {
			t.Errorf("模型 %T (%s) 声明了 GORM 关系/外键，当前 schema 约定无 FK：%v", model, parsed.Table, relationNames(parsed))
		}
	}
}

func primaryKeyColumns(parsed *schema.Schema) []string {
	columns := make([]string, 0, len(parsed.PrimaryFields))
	for _, field := range parsed.PrimaryFields {
		columns = append(columns, field.DBName)
	}
	return columns
}

func relationNames(parsed *schema.Schema) []string {
	names := make([]string, 0, len(parsed.Relationships.Relations))
	for name := range parsed.Relationships.Relations {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// TestBillingOrderAndAnchorCardSchemaMetadata 验证 P1-9（billing_orders 性能聚合部分索引）
// 与 P1-11（character_cards/product_cards 的 timestamptz 时间戳列）在 GORM schema 解析层与 00001_init.sql 完全一致。
func TestBillingOrderAndAnchorCardSchemaMetadata(t *testing.T) {
	billingSchema := parseSchema(t, &billingmodel.BillingOrder{})
	var perfIdx *schema.Index
	for _, idx := range billingSchema.ParseIndexes() {
		if idx.Name == "idx_billing_orders_settled_perf" {
			perfIdx = idx
			break
		}
	}
	if perfIdx == nil {
		t.Fatal("billing_orders 缺少部分索引 idx_billing_orders_settled_perf")
	}
	if perfIdx.Class != "" {
		t.Fatalf("idx_billing_orders_settled_perf 应为普通部分索引，实际 class=%q", perfIdx.Class)
	}
	type colPart struct {
		priority int
		name     string
	}
	parts := make([]colPart, 0, len(perfIdx.Fields))
	for _, f := range perfIdx.Fields {
		parts = append(parts, colPart{priority: f.Priority, name: f.Field.DBName})
	}
	sort.SliceStable(parts, func(i, j int) bool { return parts[i].priority < parts[j].priority })
	gotCols := make([]string, 0, len(parts))
	for _, p := range parts {
		gotCols = append(gotCols, p.name)
	}
	if got := fmt.Sprintf("%v", gotCols); got != "[settled_at channel_id model_key]" {
		t.Fatalf("idx_billing_orders_settled_perf 列顺序漂移: got=%v", gotCols)
	}
	if gotWhere := normalizeSQLPredicate(perfIdx.Where); gotWhere != "status = 'settled'" {
		t.Fatalf("idx_billing_orders_settled_perf WHERE 谓词漂移: got=%q", gotWhere)
	}

	for _, cardModel := range []any{&usersmodel.CharacterCard{}, &usersmodel.ProductCard{}} {
		cardSchema := parseSchema(t, cardModel)
		for _, col := range []string{"created_at", "updated_at"} {
			field := cardSchema.LookUpField(col)
			if field == nil {
				t.Fatalf("%s 缺少列 %s", cardSchema.Table, col)
			}
			if !field.NotNull {
				t.Errorf("%s.%s 必须声明 NOT NULL", cardSchema.Table, col)
			}
			if gotType := normalizePGTypeFamily(string(field.DataType)); gotType != "timestamptz" {
				t.Errorf("%s.%s 期望 timestamptz，实际 DataType=%q (normalized=%q)", cardSchema.Table, col, field.DataType, gotType)
			}
		}
	}
}
