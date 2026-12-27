package archtest

import (
	"context"
	"database/sql"
	"mfncanvas/internal/testutil/testdb"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"mfncanvas/internal/platform/database"

	"gorm.io/gorm"
)

// expectedPhysicalSchema 是运行时模型解析出的物理表期望：列、数据类型族、NOT NULL、主键与全部索引（含部分索引 WHERE 谓词）。
type expectedPhysicalSchema struct {
	columns     map[string]bool
	columnTypes map[string]string
	notNull     map[string]bool
	primaryKeys []string
	indexes     map[string]expectedPhysicalIndex
}

type expectedPhysicalIndex struct {
	unique  bool
	columns []string
	where   string
}

func expectedPhysicalSchemas(t *testing.T, dialector gorm.Dialector) map[string]expectedPhysicalSchema {
	t.Helper()
	result := make(map[string]expectedPhysicalSchema)
	for _, model := range runtimeModelInstances() {
		namer, ok := model.(tableNamer)
		if !ok {
			continue
		}
		table := namer.TableName()
		parsed := parseSchema(t, model)
		item := expectedPhysicalSchema{
			columns:     map[string]bool{},
			columnTypes: map[string]string{},
			notNull:     map[string]bool{},
			indexes:     map[string]expectedPhysicalIndex{},
		}
		for _, field := range parsed.Fields {
			if field.DBName == "" || field.IgnoreMigration {
				continue
			}
			item.columns[field.DBName] = true
			item.columnTypes[field.DBName] = normalizePGTypeFamily(dialector.DataTypeOf(field))
			if field.NotNull {
				item.notNull[field.DBName] = true
			}
		}
		item.primaryKeys = primaryKeyColumns(parsed)
		for _, index := range parsed.ParseIndexes() {
			type part struct {
				priority int
				name     string
			}
			parts := make([]part, 0, len(index.Fields))
			for _, option := range index.Fields {
				name := ""
				if option.Field != nil {
					name = option.Field.DBName
				}
				if name == "" {
					name = option.Expression
				}
				parts = append(parts, part{priority: option.Priority, name: name})
			}
			sort.SliceStable(parts, func(i, j int) bool { return parts[i].priority < parts[j].priority })
			columns := make([]string, 0, len(parts))
			for _, p := range parts {
				columns = append(columns, p.name)
			}
			item.indexes[index.Name] = expectedPhysicalIndex{
				unique:  index.Class == "UNIQUE",
				columns: columns,
				where:   normalizeSQLPredicate(index.Where),
			}
		}
		result[table] = item
	}
	return result
}

var (
	predicateTypeCastRe = regexp.MustCompile(`::(?:character varying|[a-z_]+)`)
	predicateSpacesRe   = regexp.MustCompile(`\s+`)
	pgTypeParamRe       = regexp.MustCompile(`\([^)]*\)`)
)

// normalizePGTypeFamily 将 GORM Dialector.DataTypeOf 推导结果与 PostgreSQL format_type 物理类型
// 规范化到统一的 PostgreSQL 类型族（boolean / smallint / integer / bigint / numeric / text / timestamptz / bytea / jsonb），
// 同时保留 varchar(N) 与 text 长度约束核对，用于防止模型字段类型与 00001_init.sql 发生隐性漂移。
func normalizePGTypeFamily(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = predicateSpacesRe.ReplaceAllString(s, " ")
	if strings.HasPrefix(s, "varchar(") {
		return "character varying" + s[len("varchar"):]
	}
	if strings.HasPrefix(s, "character varying(") {
		return s
	}
	base := strings.TrimSpace(pgTypeParamRe.ReplaceAllString(s, ""))
	switch base {
	case "bool", "boolean":
		return "boolean"
	case "smallint", "smallserial", "int2":
		return "smallint"
	case "integer", "int", "int4", "serial":
		return "integer"
	case "bigint", "int8", "bigserial":
		return "bigint"
	case "decimal", "numeric", "real", "float4", "double precision", "float8":
		return "numeric"
	case "text", "varchar", "character varying":
		return "text"
	case "timestamptz", "timestamp with time zone":
		return "timestamptz"
	case "timestamp", "timestamp without time zone":
		return "timestamp"
	case "bytea":
		return "bytea"
	case "json", "jsonb":
		return base
	default:
		return s
	}
}

// normalizeSQLPredicate 归一化 PostgreSQL pg_get_expr 输出（剥离外层括号与 ::text 类型强转），便于与 GORM tag 中的 where 谓词稳定比对。
func normalizeSQLPredicate(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = predicateTypeCastRe.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "(", "")
	s = strings.ReplaceAll(s, ")", "")
	s = strings.ReplaceAll(s, "!=", "<>")
	s = predicateSpacesRe.ReplaceAllString(s, " ")
	return strings.ToLower(strings.TrimSpace(s))
}

func assertTableNames(t *testing.T, want map[string]expectedPhysicalSchema, got map[string]bool) {
	t.Helper()
	for table := range want {
		if !got[table] {
			t.Errorf("PostgreSQL 物理 schema 缺少表 %s", table)
		}
	}
	for table := range got {
		if _, ok := want[table]; !ok {
			t.Errorf("PostgreSQL 物理 schema 存在未登记的额外表 %s", table)
		}
	}
}

func assertColumnSet(t *testing.T, table string, want expectedPhysicalSchema, gotColumns map[string]bool) {
	t.Helper()
	for column := range want.columns {
		if !gotColumns[column] {
			t.Errorf("PostgreSQL 表 %s 缺少列 %s", table, column)
		}
	}
	for column := range gotColumns {
		if !want.columns[column] {
			t.Errorf("PostgreSQL 表 %s 存在未登记列 %s", table, column)
		}
	}
}

func assertIndexSet(t *testing.T, table string, want map[string]expectedPhysicalIndex, got map[string]expectedPhysicalIndex) {
	t.Helper()
	for name, expected := range want {
		actual, ok := got[name]
		if !ok {
			t.Errorf("PostgreSQL 表 %s 缺少索引 %s（期望 %v unique=%v where=%q）", table, name, expected.columns, expected.unique, expected.where)
			continue
		}
		if actual.unique != expected.unique {
			t.Errorf("PostgreSQL 表 %s 索引 %s 唯一性漂移: 期望 unique=%v 实际 unique=%v", table, name, expected.unique, actual.unique)
		}
		if strings.Join(actual.columns, ",") != strings.Join(expected.columns, ",") {
			t.Errorf("PostgreSQL 表 %s 索引 %s 列/优先级漂移: 期望 %v 实际 %v", table, name, expected.columns, actual.columns)
		}
		if actual.where != expected.where {
			t.Errorf("PostgreSQL 表 %s 索引 %s 部分索引 WHERE 谓词漂移: 期望 %q 实际 %q", table, name, expected.where, actual.where)
		}
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			t.Errorf("PostgreSQL 表 %s 存在未登记索引 %s", table, name)
		}
	}
}

func assertPrimaryKey(t *testing.T, table string, want []string, got []string) {
	t.Helper()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("PostgreSQL 表 %s 主键列/顺序漂移: 期望 %v 实际 %v", table, want, got)
	}
}

func queryStrings(t *testing.T, db *sql.DB, query string, args ...any) []string {
	t.Helper()
	rows, err := db.Query(query, args...)
	if err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	defer rows.Close()
	var result []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			t.Fatalf("scan %q: %v", query, err)
		}
		result = append(result, value)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows %q: %v", query, err)
	}
	return result
}

// TestPhysicalSchemaPostgres 在真实 PostgreSQL 隔离 schema 上执行 00001_init.sql 迁移，
// 用 information_schema / pg_index / pg_constraint 逐表校验表名、列集合、NOT NULL、复合主键列顺序、
// 全部唯一/普通/部分索引（含 WHERE 谓词）与零外键约束。
func TestPhysicalSchemaPostgres(t *testing.T) {
	baseDSN := testdb.TestPostgresBaseDSN(t)
	tenantDSN, schemaName := testdb.CreateIsolatedTestSchema(t, baseDSN)
	db, err := database.Open("postgres", tenantDSN)
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := database.Up(ctx, db); err != nil {
		t.Fatalf("migrate postgres: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	want := expectedPhysicalSchemas(t, db.Dialector)

	gotTables := map[string]bool{}
	for _, name := range queryStrings(t, sqlDB, `
		SELECT table_name
		FROM information_schema.tables
		WHERE table_schema = $1 AND table_type = 'BASE TABLE'
		  AND table_name NOT IN ('goose_db_version', 'schema_meta')`, schemaName) {
		gotTables[name] = true
	}
	assertTableNames(t, want, gotTables)

	for table, expected := range want {
		if !gotTables[table] {
			continue
		}
		gotColumns := map[string]bool{}
		gotNullable := map[string]bool{}
		gotTypes := map[string]string{}
		rows, err := sqlDB.Query(`
			SELECT a.attname,
			       NOT a.attnotnull,
			       format_type(a.atttypid, a.atttypmod)
			FROM pg_attribute a
			JOIN pg_class c ON c.oid = a.attrelid
			JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = $1 AND c.relname = $2
			  AND a.attnum > 0 AND NOT a.attisdropped`, schemaName, table)
		if err != nil {
			t.Fatalf("pg columns %s: %v", table, err)
		}
		for rows.Next() {
			var name, formattedType string
			var nullable bool
			if err := rows.Scan(&name, &nullable, &formattedType); err != nil {
				t.Fatalf("scan pg column %s: %v", table, err)
			}
			gotColumns[name] = true
			gotNullable[name] = nullable
			gotTypes[name] = normalizePGTypeFamily(formattedType)
		}
		_ = rows.Close()
		assertColumnSet(t, table, expected, gotColumns)
		for column, wantType := range expected.columnTypes {
			gotType, ok := gotTypes[column]
			if !ok {
				continue
			}
			if gotType != wantType {
				t.Errorf("PostgreSQL 表 %s 列 %s 数据类型漂移: 期望 %q 实际 %q", table, column, wantType, gotType)
			}
		}
		primaryKeySet := map[string]bool{}
		for _, column := range expected.primaryKeys {
			primaryKeySet[column] = true
		}
		for column := range expected.notNull {
			if gotNullable[column] {
				t.Errorf("PostgreSQL 表 %s 列 %s 期望 NOT NULL 但物理列可空", table, column)
			}
		}
		for column := range primaryKeySet {
			if gotNullable[column] {
				t.Errorf("PostgreSQL 表 %s 主键列 %s 物理上允许 NULL", table, column)
			}
		}

		// 主键列按 indkey 物理顺序排列，与运行时模型声明顺序 100% 校验。
		primaryKeys := queryStrings(t, sqlDB, `
			SELECT a.attname
			FROM pg_index i
			JOIN pg_class t ON t.oid = i.indrelid
			JOIN pg_namespace n ON n.oid = t.relnamespace
			JOIN LATERAL unnest(i.indkey) WITH ORDINALITY AS k(attnum, ord) ON true
			JOIN pg_attribute a ON a.attrelid = t.oid AND a.attnum = k.attnum
			WHERE i.indisprimary AND n.nspname = $1 AND t.relname = $2
			ORDER BY k.ord`, schemaName, table)
		assertPrimaryKey(t, table, expected.primaryKeys, primaryKeys)

		type indexRow struct {
			name    string
			unique  bool
			primary bool
			columns string
			where   string
		}
		rows, err = sqlDB.Query(`
			SELECT c.relname, i.indisunique, i.indisprimary,
			       string_agg(a.attname, ',' ORDER BY k.ord),
			       COALESCE(pg_get_expr(i.indpred, i.indrelid), '')
			FROM pg_index i
			JOIN pg_class c ON c.oid = i.indexrelid
			JOIN pg_class t ON t.oid = i.indrelid
			JOIN pg_namespace n ON n.oid = t.relnamespace
			JOIN LATERAL unnest(i.indkey) WITH ORDINALITY AS k(attnum, ord) ON true
			JOIN pg_attribute a ON a.attrelid = t.oid AND a.attnum = k.attnum
			WHERE n.nspname = $1 AND t.relname = $2
			GROUP BY c.relname, i.indisunique, i.indisprimary, i.indpred, i.indrelid`, schemaName, table)
		if err != nil {
			t.Fatalf("pg index query %s: %v", table, err)
		}
		var indexRows []indexRow
		for rows.Next() {
			var row indexRow
			if err := rows.Scan(&row.name, &row.unique, &row.primary, &row.columns, &row.where); err != nil {
				t.Fatalf("scan pg index %s: %v", table, err)
			}
			indexRows = append(indexRows, row)
		}
		_ = rows.Close()
		gotIndexes := map[string]expectedPhysicalIndex{}
		for _, row := range indexRows {
			if row.primary {
				continue
			}
			gotIndexes[row.name] = expectedPhysicalIndex{
				unique:  row.unique,
				columns: strings.Split(row.columns, ","),
				where:   normalizeSQLPredicate(row.where),
			}
		}
		assertIndexSet(t, table, expected.indexes, gotIndexes)
	}

	foreignKeys := queryStrings(t, sqlDB, `
		SELECT conname FROM pg_constraint
		WHERE contype = 'f' AND connamespace = (SELECT oid FROM pg_namespace WHERE nspname = $1)`, schemaName)
	if len(foreignKeys) > 0 {
		t.Errorf("PostgreSQL schema 存在未登记外键约束（schema 约定无 FK）：%v", foreignKeys)
	}
}

// TestNormalizePGTypeFamilyGuardsDrift 验证 PG 列类型族归一化可精准匹配兼容类型并拒绝跨族或长度漂移。
func TestNormalizePGTypeFamilyGuardsDrift(t *testing.T) {
	same := [][2]string{
		{"varchar(64)", "character varying(64)"},
		{"text", "text"},
		{"bigserial", "bigint"},
		{"serial", "integer"},
		{"smallserial", "smallint"},
		{"boolean", "bool"},
		{"decimal", "numeric"},
		{"decimal", "double precision"},
		{"timestamptz", "timestamp with time zone"},
		{"timestamptz(6)", "timestamp(6) with time zone"},
		{"bytea", "bytea"},
	}
	for _, pair := range same {
		if gotA, gotB := normalizePGTypeFamily(pair[0]), normalizePGTypeFamily(pair[1]); gotA != gotB {
			t.Errorf("expected %q (%q) == %q (%q)", pair[0], gotA, pair[1], gotB)
		}
	}
	different := [][2]string{
		{"varchar(64)", "character varying(128)"},
		{"varchar(64)", "text"},
		{"bigint", "integer"},
		{"bigint", "text"},
		{"timestamptz", "text"},
		{"timestamptz", "timestamp without time zone"},
		{"boolean", "integer"},
		{"bytea", "text"},
	}
	for _, pair := range different {
		if gotA, gotB := normalizePGTypeFamily(pair[0]), normalizePGTypeFamily(pair[1]); gotA == gotB {
			t.Errorf("expected drift between %q and %q, both normalized to %q", pair[0], pair[1], gotA)
		}
	}
}
