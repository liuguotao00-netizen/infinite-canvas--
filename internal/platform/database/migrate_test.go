package database_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"testing"

	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/database"
	"mfncanvas/internal/platform/database/migrations"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
)

func TestMigrationVersionsAreContinuous(t *testing.T) {
	list := migrations.ForDialect("sqlite")
	if len(list) == 0 {
		t.Fatal("expected at least one migration")
	}
	versions := make([]int64, 0, len(list))
	for _, item := range list {
		versions = append(versions, item.Version)
	}
	sort.Slice(versions, func(i, j int) bool { return versions[i] < versions[j] })
	for i, version := range versions {
		want := int64(i + 1)
		if version != want {
			t.Fatalf("migration version gap: got %d want %d (versions=%v)", version, want, versions)
		}
	}
	latest, err := database.LatestVersion()
	if err != nil {
		t.Fatal(err)
	}
	if latest != versions[len(versions)-1] {
		t.Fatalf("LatestVersion=%d, last migration=%d", latest, versions[len(versions)-1])
	}
}

func TestMigrationUpStatusDownUp(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open("sqlite", filepath.Join(t.TempDir(), "migrate.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close(db)

	if err := database.EnsureUpToDate(ctx, db); !errors.Is(err, database.ErrMigrationPending) {
		t.Fatalf("empty db should be pending, got %v", err)
	}
	if current, err := database.CurrentVersion(ctx, db); err != nil || current != 0 {
		t.Fatalf("current=%d err=%v", current, err)
	}
	if db.Migrator().HasTable(goose.DefaultTablename) {
		t.Fatal("CurrentVersion must not create goose_db_version on read-only check")
	}

	if err := database.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := database.EnsureUpToDate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if !db.Migrator().HasTable(goose.DefaultTablename) {
		t.Fatal("missing goose_db_version table")
	}
	if db.Migrator().HasTable("schema_migrations") {
		t.Fatal("unexpected self-made schema_migrations table")
	}
	for _, table := range []string{
		"users", "api_call_logs", "resources", "storage_locations", "upload_reservations",
		"resource_offload_jobs", "resource_deletion_jobs", "canvas_projects", "canvas_edit_leases",
		"canvas_mutation_receipts", "canvas_shares",
		// 团队扩展骨架表保留在建表集合中（不挂路由/前端/bootstrap）。
		"teams", "team_memberships", "credit_transfers",
	} {
		if !db.Migrator().HasTable(table) {
			t.Fatalf("missing table %s after up", table)
		}
	}
	// 00001 最终 schema 直接以 owner_key 定义画布域归属列：不允许残留旧 user_id。
	for _, table := range []string{"canvas_projects", "canvas_edit_leases", "canvas_shares", "canvas_mutation_receipts"} {
		var ownerCount, userCount int64
		if err := db.Raw("SELECT count(*) FROM pragma_table_info(?) WHERE name = ?", table, "owner_key").Scan(&ownerCount).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Raw("SELECT count(*) FROM pragma_table_info(?) WHERE name = ?", table, "user_id").Scan(&userCount).Error; err != nil {
			t.Fatal(err)
		}
		if ownerCount != 1 || userCount != 0 {
			t.Fatalf("%s ownership columns invalid: owner_key=%d user_id=%d", table, ownerCount, userCount)
		}
	}
	for _, index := range []string{
		"idx_api_logs_user_created", "idx_api_logs_created_epoch", "idx_resource_offload_jobs_due",
		"idx_team_member", "idx_team_transfer_key", "idx_canvas_projects_owner_deleted_updated",
		"ux_billing_user_idempotency",
	} {
		var count int64
		if err := db.Raw("SELECT count(*) FROM sqlite_master WHERE type='index' AND name=?", index).Scan(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("missing index %s", index)
		}
	}
	for _, column := range []struct{ table, name string }{
		{"tasks", "settlement_evidence_json"}, {"tasks", "workflow_plan_json"}, {"billing_orders", "request_hash"},
	} {
		var count int64
		if err := db.Raw("SELECT count(*) FROM pragma_table_info(?) WHERE name = ?", column.table, column.name).Scan(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("missing column %s.%s", column.table, column.name)
		}
	}

	status, err := database.Status(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(status) != 1 {
		t.Fatalf("unexpected status length: %+v", status)
	}
	if status[0].Version != 1 || status[0].State != string(goose.StateApplied) {
		t.Fatalf("unexpected status: %+v", status)
	}

	// 回滚唯一迁移 00001：完整清空最终基线 schema。
	if err := database.Down(ctx, db); err != nil {
		t.Fatal(err)
	}
	if current, err := database.CurrentVersion(ctx, db); err != nil || current != 0 {
		t.Fatalf("after down current=%d err=%v", current, err)
	}
	if db.Migrator().HasTable("users") {
		t.Fatal("users table should be dropped after down")
	}
	if err := database.DownTo(ctx, db, -1); err == nil {
		t.Fatal("expected error for invalid target version")
	}
	if err := database.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	if current, err := database.CurrentVersion(ctx, db); err != nil || current != 1 {
		t.Fatalf("after re-up current=%d err=%v", current, err)
	}
}

func TestOpenTestDBMigratesAndCleansUp(t *testing.T) {
	db := database.OpenTestDB(t)
	if err := database.EnsureUpToDate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if !db.Migrator().HasTable("users") {
		t.Fatal("OpenTestDB did not run migrations")
	}
}

func TestConcurrentSQLiteMigrationOnlyRunsOnce(t *testing.T) {
	dir := t.TempDir()
	previous := config.Cfg
	config.Cfg.DataDir = dir
	t.Cleanup(func() { config.Cfg = previous })

	dsn := filepath.Join(dir, "concurrent.db")
	db1, err := database.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close(db1)
	db2, err := database.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close(db2)

	ctx := context.Background()
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for index, db := range []*gorm.DB{db1, db2} {
		index, db := index, db
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[index] = database.Up(ctx, db)
		}()
	}
	wg.Wait()
	for index, err := range errs {
		if err != nil {
			t.Fatalf("concurrent up[%d] failed: %v", index, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".migrate.lock")); err != nil {
		t.Fatalf("expected sqlite migration lock file: %v", err)
	}
	current, err := database.CurrentVersion(ctx, db1)
	if err != nil || current == 0 {
		t.Fatalf("current=%d err=%v", current, err)
	}
}
