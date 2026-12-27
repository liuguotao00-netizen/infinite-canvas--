package main

import (
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"testing"
)

func setupMigrateTestEnv(t *testing.T) {
	t.Helper()
	tenantDSN, _ := testdb.CreateIsolatedTestSchema(t, testdb.TestPostgresBaseDSN(t))
	dir := t.TempDir()
	t.Setenv("APP_ENV", "development")
	t.Setenv("STORAGE_DRIVER", "postgres")
	t.Setenv("DATABASE_DSN", tenantDSN)
	t.Setenv("DATA_DIR", dir)
	t.Setenv("ADMIN_PASSWORD", "")
	t.Setenv("JWT_SECRET", "")
	t.Setenv("DATA_ENCRYPT_KEY", "")
	for _, key := range []string{"PUBLIC_BASE_URL", "TRUSTED_PROXIES", "METRICS_TOKEN", "LOG_LEVEL", "LOG_FORMAT", "MIGRATE_ALLOW_DESTRUCTIVE"} {
		t.Setenv(key, "")
	}
}

func TestMigrateRejectsInvalidArguments(t *testing.T) {
	for _, args := range [][]string{
		{},
		{"unknown"},
		{"up", "extra"},
		{"up", "-target=0"},
		{"up", "-target=-2"},
		{"down", "-target=-1"},
		{"status", "-target=1"},
		{"status", "--allow-destructive"},
	} {
		if err := run(args); err == nil {
			t.Fatalf("args %v should be rejected", args)
		}
	}
}

func TestMigrateDownRequiresAllowDestructive(t *testing.T) {
	setupMigrateTestEnv(t)
	if err := run([]string{"up"}); err != nil {
		t.Fatalf("up failed: %v", err)
	}
	err := run([]string{"down"})
	if err == nil || !strings.Contains(err.Error(), "allow-destructive") {
		t.Fatalf("first-version down should require destructive flag, got %v", err)
	}
	// 数据仍应完好（保护生效，未执行回滚）。
	if err := run([]string{"status"}); err != nil {
		t.Fatalf("status failed: %v", err)
	}
	if err := run([]string{"down", "-target=0"}); err == nil || !strings.Contains(err.Error(), "allow-destructive") {
		t.Fatalf("target=0 down should require destructive flag, got %v", err)
	}
	if err := run([]string{"down", "--allow-destructive"}); err != nil {
		t.Fatalf("explicit destructive down failed: %v", err)
	}
	// 回滚后需要重新 up 恢复。
	if err := run([]string{"up"}); err != nil {
		t.Fatalf("re-up failed: %v", err)
	}
}

func TestMigrateDownEnvDestructiveSwitch(t *testing.T) {
	setupMigrateTestEnv(t)
	if err := run([]string{"up"}); err != nil {
		t.Fatalf("up failed: %v", err)
	}
	t.Setenv("MIGRATE_ALLOW_DESTRUCTIVE", "1")
	if err := run([]string{"down", "-target=0"}); err != nil {
		t.Fatalf("env destructive switch should allow down: %v", err)
	}
}
