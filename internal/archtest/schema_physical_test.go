package archtest

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/database"
)

// expectedPhysicalSchema 是运行时模型解析出的物理表期望：列、主键、唯一与组合索引。
// 外键当前明确为空（迁移显式禁用 FK，模型不声明 GORM 关系）。
type expectedPhysicalSchema struct {
	columns     map[string]bool
	notNull     map[string]bool
	primaryKeys []string
	indexes     map[string]expectedPhysicalIndex
}

type expectedPhysicalIndex struct {
	unique  bool
	columns []string
}

func expectedPhysicalSchemas(t *testing.T) map[string]expectedPhysicalSchema {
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
			columns: map[string]bool{},
			notNull: map[string]bool{},
			indexes: map[string]expectedPhysicalIndex{},
		}
		for _, field := range parsed.Fields {
			if field.DBName == "" || field.IgnoreMigration {
				continue
			}
			item.columns[field.DBName] = true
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
			item.indexes[index.Name] = expectedPhysicalIndex{unique: index.Class == "UNIQUE", columns: columns}
		}
		result[table] = item
	}
	return result
}

func withTempDataDir(t *testing.T) {
	t.Helper()
	previous := config.Cfg.DataDir
	config.Cfg.DataDir = t.TempDir()
	t.Cleanup(func() { config.Cfg.DataDir = previous })
}

func assertTableNames(t *testing.T, dialect string, want map[string]expectedPhysicalSchema, got map[string]bool) {
	t.Helper()
	for table := range want {
		if !got[table] {
			t.Errorf("%s 物理 schema 缺少表 %s", dialect, table)
		}
	}
	for table := range got {
		if _, ok := want[table]; !ok {
			t.Errorf("%s 物理 schema 存在未登记的额外表 %s", dialect, table)
		}
	}
}

func assertColumnSet(t *testing.T, dialect, table string, want expectedPhysicalSchema, gotColumns map[string]bool) {
	t.Helper()
	for column := range want.columns {
		if !gotColumns[column] {
			t.Errorf("%s 表 %s 缺少列 %s", dialect, table, column)
		}
	}
	for column := range gotColumns {
		if !want.columns[column] {
			t.Errorf("%s 表 %s 存在未登记列 %s", dialect, table, column)
		}
	}
}

func assertIndexSet(t *testing.T, dialect, table string, want map[string]expectedPhysicalIndex, got map[string]expectedPhysicalIndex) {
	t.Helper()
	for name, expected := range want {
		actual, ok := got[name]
		if !ok {
			t.Errorf("%s 表 %s 缺少索引 %s（期望 %v unique=%v）", dialect, table, name, expected.columns, expected.unique)
			continue
		}
		if actual.unique != expected.unique {
			t.Errorf("%s 表 %s 索引 %s 唯一性漂移: 期望 unique=%v 实际 unique=%v", dialect, table, name, expected.unique, actual.unique)
		}
		if strings.Join(actual.columns, ",") != strings.Join(expected.columns, ",") {
			t.Errorf("%s 表 %s 索引 %s 列/优先级漂移: 期望 %v 实际 %v", dialect, table, name, expected.columns, actual.columns)
		}
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			t.Errorf("%s 表 %s 存在未登记索引 %s", dialect, table, name)
		}
	}
}

func assertPrimaryKey(t *testing.T, dialect, table string, want []string, got []string) {
	t.Helper()
	sort.Strings(got)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("%s 表 %s 主键漂移: 期望 %v 实际 %v", dialect, table, want, got)
	}
}

func queryStrings(t *testing.T, db *sql.DB, query string, args ...any) []string {
	t.Helper()
	rows, err := db.Query(query, args...)
	if err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	defer rows.Close()
	result := []string{}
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

// TestPhysicalSchemaSQLite 在真实迁移后的 SQLite 库上用 PRAGMA 校验表、列、主键、唯一/组合索引与无外键。
func TestPhysicalSchemaSQLite(t *testing.T) {
	withTempDataDir(t)
	dsn := filepath.Join(t.TempDir(), "physical-schema.db")
	db, err := database.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := database.Up(ctx, db); err != nil {
		t.Fatalf("migrate sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	want := expectedPhysicalSchemas(t)

	gotTables := map[string]bool{}
	for _, name := range queryStrings(t, sqlDB, `SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' AND name <> 'goose_db_version'`) {
		gotTables[name] = true
	}
	assertTableNames(t, "SQLite", want, gotTables)

	for table, expected := range want {
		if !gotTables[table] {
			continue
		}
		quoted := `"` + strings.ReplaceAll(table, `"`, `""`) + `"`
		// PRAGMA table_info: cid, name, type, notnull, dflt_value, pk。
		rows, err := sqlDB.Query(`PRAGMA table_info(` + quoted + `)`)
		if err != nil {
			t.Fatalf("table_info %s: %v", table, err)
		}
		gotColumns := map[string]bool{}
		gotNotNull := map[string]bool{}
		primaryKeys := []string{}
		for rows.Next() {
			var cid, notNull, pk int
			var name, columnType string
			var defaultValue sql.NullString
			if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &pk); err != nil {
				t.Fatalf("scan table_info %s: %v", table, err)
			}
			gotColumns[name] = true
			gotNotNull[name] = notNull == 1
			if pk > 0 {
				primaryKeys = append(primaryKeys, name)
			}
		}
		_ = rows.Close()
		assertColumnSet(t, "SQLite", table, expected, gotColumns)
		assertPrimaryKey(t, "SQLite", table, expected.primaryKeys, primaryKeys)
		for column := range expected.notNull {
			if !gotNotNull[column] {
				t.Errorf("SQLite 表 %s 列 %s 期望 NOT NULL 但物理列可空", table, column)
			}
		}

		indexRows, err := sqlDB.Query(`PRAGMA index_list(` + quoted + `)`)
		if err != nil {
			t.Fatalf("index_list %s: %v", table, err)
		}
		gotIndexes := map[string]expectedPhysicalIndex{}
		for indexRows.Next() {
			var seq, unique, partial int
			var indexName, origin string
			if err := indexRows.Scan(&seq, &indexName, &unique, &origin, &partial); err != nil {
				t.Fatalf("scan index_list %s: %v", table, err)
			}
			if origin == "pk" || strings.HasPrefix(indexName, "sqlite_autoindex_") {
				continue
			}
			infoRows, infoErr := sqlDB.Query(`PRAGMA index_info("` + strings.ReplaceAll(indexName, `"`, `""`) + `")`)
			if infoErr != nil {
				t.Fatalf("index_info %s: %v", indexName, infoErr)
			}
			type colPart struct {
				seq  int
				name string
			}
			parts := []colPart{}
			for infoRows.Next() {
				var seqno, cid int
				var columnName sql.NullString
				if err := infoRows.Scan(&seqno, &cid, &columnName); err != nil {
					t.Fatalf("scan index_info %s: %v", indexName, err)
				}
				parts = append(parts, colPart{seq: seqno, name: columnName.String})
			}
			_ = infoRows.Close()
			sort.SliceStable(parts, func(i, j int) bool { return parts[i].seq < parts[j].seq })
			columns := make([]string, 0, len(parts))
			for _, p := range parts {
				columns = append(columns, p.name)
			}
			gotIndexes[indexName] = expectedPhysicalIndex{unique: unique == 1, columns: columns}
		}
		_ = indexRows.Close()
		assertIndexSet(t, "SQLite", table, expected.indexes, gotIndexes)

		foreignKeys := queryStrings(t, sqlDB, `SELECT "table" FROM pragma_foreign_key_list(?)`, table)
		if len(foreignKeys) > 0 {
			t.Errorf("SQLite 表 %s 存在未登记外键约束（schema 约定无 FK）：%v", table, foreignKeys)
		}
	}
}

// TestPhysicalSchemaPostgres 在 TEST_DATABASE_DSN 指定的 PostgreSQL 测试库的隔离 schema 上执行真实迁移，
// 并用 information_schema / pg_indexes / pg_constraint 校验物理 schema。未设置 TEST_DATABASE_DSN 时跳过。
func TestPhysicalSchemaPostgres(t *testing.T) {
	baseDSN := strings.TrimSpace(os.Getenv("TEST_DATABASE_DSN"))
	if baseDSN == "" {
		t.Skip("TEST_DATABASE_DSN 未设置，跳过 PostgreSQL 物理 schema 断言")
	}
	withTempDataDir(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	adminConn, err := pgx.Connect(ctx, baseDSN)
	if err != nil {
		t.Fatalf("connect postgres admin: %v", err)
	}
	schemaName := "schema_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := adminConn.Exec(ctx, `CREATE SCHEMA "`+schemaName+`"`); err != nil {
		_ = adminConn.Close(ctx)
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		_, _ = adminConn.Exec(cleanupCtx, `DROP SCHEMA IF EXISTS "`+schemaName+`" CASCADE`)
		_ = adminConn.Close(cleanupCtx)
	})

	tenantDSN, err := dsnWithSearchPath(baseDSN, schemaName)
	if err != nil {
		t.Fatalf("build tenant dsn: %v", err)
	}
	db, err := database.Open("postgres", tenantDSN)
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	if err := database.Up(ctx, db); err != nil {
		t.Fatalf("migrate postgres: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	want := expectedPhysicalSchemas(t)

	gotTables := map[string]bool{}
	for _, name := range queryStrings(t, sqlDB, `SELECT table_name FROM information_schema.tables WHERE table_schema = $1 AND table_type = 'BASE TABLE' AND table_name <> 'goose_db_version'`, schemaName) {
		gotTables[name] = true
	}
	assertTableNames(t, "PostgreSQL", want, gotTables)

	for table, expected := range want {
		if !gotTables[table] {
			continue
		}
		gotColumns := map[string]bool{}
		gotNullable := map[string]bool{}
		rows, err := sqlDB.Query(`SELECT column_name, is_nullable FROM information_schema.columns WHERE table_schema = $1 AND table_name = $2`, schemaName, table)
		if err != nil {
			t.Fatalf("pg columns %s: %v", table, err)
		}
		for rows.Next() {
			var name, nullable string
			if err := rows.Scan(&name, &nullable); err != nil {
				t.Fatalf("scan pg column %s: %v", table, err)
			}
			gotColumns[name] = true
			gotNullable[name] = nullable == "YES"
		}
		_ = rows.Close()
		assertColumnSet(t, "PostgreSQL", table, expected, gotColumns)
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

		// 主键列按 indkey 顺序排列。
		primaryKeys := queryStrings(t, sqlDB, `
			SELECT a.attname
			FROM pg_index i
			JOIN pg_class t ON t.oid = i.indrelid
			JOIN pg_namespace n ON n.oid = t.relnamespace
			JOIN LATERAL unnest(i.indkey) WITH ORDINALITY AS k(attnum, ord) ON true
			JOIN pg_attribute a ON a.attrelid = t.oid AND a.attnum = k.attnum
			WHERE i.indisprimary AND n.nspname = $1 AND t.relname = $2
			ORDER BY k.ord`, schemaName, table)
		assertPrimaryKey(t, "PostgreSQL", table, expected.primaryKeys, primaryKeys)

		type indexRow struct {
			name    string
			unique  bool
			primary bool
			columns string
		}
		rows, err = sqlDB.Query(`
			SELECT c.relname, i.indisunique, i.indisprimary,
			       string_agg(a.attname, ',' ORDER BY k.ord)
			FROM pg_index i
			JOIN pg_class c ON c.oid = i.indexrelid
			JOIN pg_class t ON t.oid = i.indrelid
			JOIN pg_namespace n ON n.oid = t.relnamespace
			JOIN LATERAL unnest(i.indkey) WITH ORDINALITY AS k(attnum, ord) ON true
			JOIN pg_attribute a ON a.attrelid = t.oid AND a.attnum = k.attnum
			WHERE n.nspname = $1 AND t.relname = $2
			GROUP BY c.relname, i.indisunique, i.indisprimary`, schemaName, table)
		if err != nil {
			t.Fatalf("pg index query %s: %v", table, err)
		}
		var indexRows []indexRow
		for rows.Next() {
			var row indexRow
			if err := rows.Scan(&row.name, &row.unique, &row.primary, &row.columns); err != nil {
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
			gotIndexes[row.name] = expectedPhysicalIndex{unique: row.unique, columns: strings.Split(row.columns, ",")}
		}
		assertIndexSet(t, "PostgreSQL", table, expected.indexes, gotIndexes)

		foreignKeys := queryStrings(t, sqlDB, `
			SELECT conname FROM pg_constraint
			WHERE contype = 'f' AND connamespace = (SELECT oid FROM pg_namespace WHERE nspname = $1)`, schemaName)
		if len(foreignKeys) > 0 {
			t.Errorf("PostgreSQL schema 存在未登记外键约束（schema 约定无 FK）：%v", foreignKeys)
		}
	}
}

// dsnWithSearchPath 为 PostgreSQL DSN 追加 search_path 运行参数，使测试迁移完全落在隔离 schema。
func dsnWithSearchPath(dsn, schemaName string) (string, error) {
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		parsed, err := url.Parse(dsn)
		if err != nil {
			return "", err
		}
		query := parsed.Query()
		query.Set("search_path", schemaName)
		parsed.RawQuery = query.Encode()
		return parsed.String(), nil
	}
	return fmt.Sprintf("%s search_path=%s", dsn, schemaName), nil
}
