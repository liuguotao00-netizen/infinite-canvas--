package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testPostgresDSN = "postgres://postgres:postgres@127.0.0.1:5432/infinite_canvas_test?sslmode=disable"

func TestNormalizeRejectsSQLiteAndUnsupportedDriver(t *testing.T) {
	for _, driver := range []string{"sqlite", "mysql", "unknown"} {
		cfg := Config{StorageDriver: driver, DatabaseDSN: testPostgresDSN}
		if err := normalize(&cfg); err == nil || !strings.Contains(err.Error(), "STORAGE_DRIVER") {
			t.Fatalf("driver %q should be rejected, got err=%v", driver, err)
		}
	}
	cfg := Config{StorageDriver: "", DatabaseDSN: testPostgresDSN}
	if err := normalize(&cfg); err != nil {
		t.Fatalf("empty driver should default to postgres, got err=%v", err)
	}
	if cfg.StorageDriver != "postgres" {
		t.Fatalf("StorageDriver = %q, want postgres", cfg.StorageDriver)
	}
}

func TestNormalizeCanvasVideoFFmpegPathRequiresAbsoluteExecutable(t *testing.T) {
	relative := Config{StorageDriver: "postgres", DatabaseDSN: testPostgresDSN, CanvasVideoFFmpegPath: "bin/ffmpeg"}
	if err := normalize(&relative); err == nil || !strings.Contains(err.Error(), "CANVAS_VIDEO_FFMPEG_PATH") {
		t.Fatalf("relative ffmpeg path should fail: %v", err)
	}
	missing := Config{StorageDriver: "postgres", DatabaseDSN: testPostgresDSN, CanvasVideoFFmpegPath: filepath.Join(t.TempDir(), "missing-ffmpeg")}
	if err := normalize(&missing); err == nil || !strings.Contains(err.Error(), "CANVAS_VIDEO_FFMPEG_PATH") {
		t.Fatalf("missing ffmpeg path should fail: %v", err)
	}
	nonExecutable := filepath.Join(t.TempDir(), "ffmpeg")
	if err := os.WriteFile(nonExecutable, []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	notExec := Config{StorageDriver: "postgres", DatabaseDSN: testPostgresDSN, CanvasVideoFFmpegPath: nonExecutable}
	if err := normalize(&notExec); err == nil || !strings.Contains(err.Error(), "CANVAS_VIDEO_FFMPEG_PATH") {
		t.Fatalf("non-executable ffmpeg path should fail: %v", err)
	}
	if err := os.Chmod(nonExecutable, 0o700); err != nil {
		t.Fatal(err)
	}
	executable := Config{StorageDriver: "postgres", DatabaseDSN: testPostgresDSN, CanvasVideoFFmpegPath: nonExecutable}
	if err := normalize(&executable); err != nil {
		t.Fatalf("valid ffmpeg path rejected: %v", err)
	}
}

func TestLoadGeneratesEphemeralSecretsOutsideProduction(t *testing.T) {
	t.Setenv("STORAGE_DRIVER", "postgres")
	t.Setenv("DATABASE_DSN", testPostgresDSN)
	t.Setenv("JWT_SECRET", "")
	t.Setenv("DATA_ENCRYPT_KEY", "")
	t.Setenv("APP_ENV", "development")
	for _, key := range []string{"PUBLIC_BASE_URL", "TRUSTED_PROXIES", "METRICS_TOKEN", "LOG_LEVEL", "LOG_FORMAT"} {
		t.Setenv(key, "")
	}
	if err := Load(); err != nil {
		t.Fatalf("Load error = %v", err)
	}
	if Cfg.JWTSecret == "" || Cfg.JWTSecret == "mfncanvas" {
		t.Fatalf("JWTSecret should be generated, got %q", Cfg.JWTSecret)
	}
	if Cfg.DataEncryptKey == "" {
		t.Fatal("DataEncryptKey should be generated in development")
	}
	if Cfg.DataDir != "data" || Cfg.ShutdownTimeoutSeconds != 35 || Cfg.RedisTLS {
		t.Fatalf("defaults = %+v", Cfg)
	}
}

func TestLoadRedisTLSAndFFmpegProbePaths(t *testing.T) {
	t.Setenv("APP_ENV", "development")
	t.Setenv("RENDER", "")
	t.Setenv("STORAGE_DRIVER", "postgres")
	t.Setenv("DATABASE_DSN", testPostgresDSN)
	t.Setenv("REDIS_TLS", "true")
	dir := t.TempDir()
	fakeFFmpeg := filepath.Join(dir, "ffmpeg")
	fakeFFprobe := filepath.Join(dir, "ffprobe")
	for _, bin := range []string{fakeFFmpeg, fakeFFprobe} {
		if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("FFMPEG_PATH", fakeFFmpeg)
	t.Setenv("FFPROBE_PATH", fakeFFprobe)
	if err := Load(); err != nil {
		t.Fatalf("Load with REDIS_TLS and FFMPEG_PATH/FFPROBE_PATH failed: %v", err)
	}
	if !Cfg.RedisTLS {
		t.Fatal("REDIS_TLS=true should set Cfg.RedisTLS=true")
	}
	if Cfg.FFmpegPath != fakeFFmpeg || Cfg.FFprobePath != fakeFFprobe {
		t.Fatalf("unexpected ffmpeg/ffprobe paths: %q / %q", Cfg.FFmpegPath, Cfg.FFprobePath)
	}
	invalid := Config{StorageDriver: "postgres", DatabaseDSN: testPostgresDSN, FFmpegPath: "relative/ffmpeg", FFprobePath: "relative/ffprobe"}
	if err := normalize(&invalid); err == nil || !strings.Contains(err.Error(), "FFMPEG_PATH") || !strings.Contains(err.Error(), "FFPROBE_PATH") {
		t.Fatalf("relative FFMPEG_PATH/FFPROBE_PATH should fail: %v", err)
	}
}

func TestLoadRejectsMissingSecretsInProduction(t *testing.T) {
	t.Setenv("STORAGE_DRIVER", "postgres")
	t.Setenv("DATABASE_DSN", testPostgresDSN)
	t.Setenv("JWT_SECRET", "short")
	t.Setenv("DATA_ENCRYPT_KEY", "")
	t.Setenv("ADMIN_PASSWORD", "StrongAdminPassword123")
	t.Setenv("METRICS_TOKEN", "metrics-token-0123456789")
	t.Setenv("APP_ENV", "production")
	if err := Load(); err == nil {
		t.Fatal("expected production secret validation error")
	}
}

func TestLoadRejectsWeakAdminPasswordInProduction(t *testing.T) {
	setProduction := func() {
		t.Setenv("STORAGE_DRIVER", "postgres")
		t.Setenv("DATABASE_DSN", testPostgresDSN)
		t.Setenv("APP_ENV", "production")
		t.Setenv("JWT_SECRET", "0123456789abcdef0123456789abcdef")
		t.Setenv("DATA_ENCRYPT_KEY", "0123456789abcdef0123456789abcdef")
		t.Setenv("PUBLIC_BASE_URL", "https://canvas.example.com")
		t.Setenv("METRICS_TOKEN", "metrics-token-0123456789")
		t.Setenv("AGENT_RUNNER_URL", "http://agent-runner:8081")
		t.Setenv("AGENT_RUNNER_TOKEN", "0123456789abcdef0123456789abcdef")
		t.Setenv("AGENT_BRIDGE_HOST", "app")
	}
	for name, password := range map[string]string{
		"empty":    "",
		"default":  "mfncanvas",
		"tooShort": "short12345",
	} {
		t.Run(name, func(t *testing.T) {
			setProduction()
			t.Setenv("ADMIN_PASSWORD", password)
			if err := Load(); err == nil || !strings.Contains(err.Error(), "ADMIN_PASSWORD") {
				t.Fatalf("weak ADMIN_PASSWORD should fail: %v", err)
			}
		})
	}
}

func TestLoadRejectsMissingMetricsTokenInProduction(t *testing.T) {
	t.Setenv("STORAGE_DRIVER", "postgres")
	t.Setenv("DATABASE_DSN", testPostgresDSN)
	t.Setenv("APP_ENV", "production")
	t.Setenv("JWT_SECRET", "0123456789abcdef0123456789abcdef")
	t.Setenv("DATA_ENCRYPT_KEY", "0123456789abcdef0123456789abcdef")
	t.Setenv("PUBLIC_BASE_URL", "https://canvas.example.com")
	t.Setenv("ADMIN_PASSWORD", "StrongAdminPassword123")
	t.Setenv("METRICS_TOKEN", "")
	if err := Load(); err == nil || !strings.Contains(err.Error(), "METRICS_TOKEN") {
		t.Fatalf("missing METRICS_TOKEN should fail: %v", err)
	}
}

func TestLoadDoesNotDefaultAdminPhone(t *testing.T) {
	t.Setenv("STORAGE_DRIVER", "postgres")
	t.Setenv("DATABASE_DSN", testPostgresDSN)
	t.Setenv("APP_ENV", "development")
	t.Setenv("ADMIN_PHONE", "")
	t.Setenv("ADMIN_PASSWORD", "")
	t.Setenv("JWT_SECRET", "")
	t.Setenv("DATA_ENCRYPT_KEY", "")
	for _, key := range []string{"PUBLIC_BASE_URL", "TRUSTED_PROXIES", "METRICS_TOKEN", "LOG_LEVEL", "LOG_FORMAT"} {
		t.Setenv(key, "")
	}
	if err := Load(); err != nil {
		t.Fatalf("Load error = %v", err)
	}
	if Cfg.AdminPhone != "" {
		t.Fatalf("ADMIN_PHONE must not default to a real phone number, got %q", Cfg.AdminPhone)
	}
	if Cfg.AdminPassword != "mfncanvas" {
		t.Fatalf("development default admin password = %q", Cfg.AdminPassword)
	}
}

func TestPublicBaseURLOldVariableIsIgnored(t *testing.T) {
	t.Setenv("STORAGE_DRIVER", "postgres")
	t.Setenv("DATABASE_DSN", testPostgresDSN)
	t.Setenv("APP_ENV", "development")
	t.Setenv("PUBLIC_BASE_URL", "")
	t.Setenv("CANVAS_PUBLIC_BASE_URL", "https://legacy.example.com")
	if err := Load(); err != nil {
		t.Fatalf("Load error = %v", err)
	}
	if Cfg.PublicBaseURL != "" {
		t.Fatalf("legacy env variable must not be read, got %q", Cfg.PublicBaseURL)
	}
}

func TestLoadProductionRequiresPublicBaseURLAndValidatesProxies(t *testing.T) {
	setEnv := func() {
		t.Setenv("STORAGE_DRIVER", "postgres")
		t.Setenv("DATABASE_DSN", testPostgresDSN)
		t.Setenv("APP_ENV", "production")
		t.Setenv("JWT_SECRET", "0123456789abcdef0123456789abcdef")
		t.Setenv("DATA_ENCRYPT_KEY", "0123456789abcdef0123456789abcdef")
		t.Setenv("PUBLIC_BASE_URL", "")
		t.Setenv("ADMIN_PASSWORD", "StrongAdminPassword123")
		t.Setenv("ADMIN_PHONE", "")
		t.Setenv("METRICS_TOKEN", "metrics-token-0123456789")
		t.Setenv("AGENT_RUNNER_URL", "http://agent-runner:8081")
		t.Setenv("AGENT_RUNNER_TOKEN", "0123456789abcdef0123456789abcdef")
		t.Setenv("AGENT_BRIDGE_HOST", "app")
		t.Setenv("AGENT_BRIDGE_LISTEN_ADDR", "0.0.0.0:18081")
		t.Setenv("TRUSTED_PROXIES", "")
		t.Setenv("LOG_LEVEL", "info")
		t.Setenv("LOG_FORMAT", "json")
	}
	setEnv()
	if err := Load(); err == nil || !strings.Contains(err.Error(), "PUBLIC_BASE_URL") {
		t.Fatalf("production without PUBLIC_BASE_URL should fail: %v", err)
	}

	setEnv()
	t.Setenv("PUBLIC_BASE_URL", "https://canvas.example.com")
	t.Setenv("TRUSTED_PROXIES", "not-an-ip")
	if err := Load(); err == nil || !strings.Contains(err.Error(), "TRUSTED_PROXIES") {
		t.Fatalf("invalid TRUSTED_PROXIES should fail: %v", err)
	}

	setEnv()
	t.Setenv("PUBLIC_BASE_URL", "https://canvas.example.com")
	t.Setenv("TRUSTED_PROXIES", "127.0.0.1,10.0.0.0/8")
	if err := Load(); err != nil {
		t.Fatalf("valid production config rejected: %v", err)
	}
	if got := TrustedProxyList(); len(got) != 2 {
		t.Fatalf("trusted proxies = %v", got)
	}

	setEnv()
	t.Setenv("PUBLIC_BASE_URL", "https://canvas.example.com")
	t.Setenv("LOG_LEVEL", "verbose")
	if err := Load(); err == nil || !strings.Contains(err.Error(), "LOG_LEVEL") {
		t.Fatalf("invalid LOG_LEVEL should fail: %v", err)
	}

	for _, invalid := range []string{
		"https://user:pass@canvas.example.com",
		"https://canvas.example.com/path?x=1",
		"https://canvas.example.com/#frag",
		"https://",
	} {
		setEnv()
		t.Setenv("PUBLIC_BASE_URL", invalid)
		if err := Load(); err == nil || !strings.Contains(err.Error(), "PUBLIC_BASE_URL") {
			t.Fatalf("invalid PUBLIC_BASE_URL %q should fail: %v", invalid, err)
		}
	}

	setEnv()
	t.Setenv("PUBLIC_BASE_URL", "https://canvas.example.com")
	t.Setenv("AGENT_RUNNER_URL", "")
	if err := Load(); err == nil || !strings.Contains(err.Error(), "AGENT_RUNNER_URL") {
		t.Fatalf("production without AGENT_RUNNER_URL should fail: %v", err)
	}

	setEnv()
	t.Setenv("PUBLIC_BASE_URL", "https://canvas.example.com")
	t.Setenv("AGENT_RUNNER_TOKEN", "too-short")
	if err := Load(); err == nil || !strings.Contains(err.Error(), "AGENT_RUNNER_TOKEN") {
		t.Fatalf("production with short AGENT_RUNNER_TOKEN should fail: %v", err)
	}

	setEnv()
	t.Setenv("PUBLIC_BASE_URL", "https://canvas.example.com")
	t.Setenv("AGENT_RUNNER_TOKEN", "")
	if err := Load(); err == nil || !strings.Contains(err.Error(), "AGENT_RUNNER_TOKEN") {
		t.Fatalf("production with empty AGENT_RUNNER_TOKEN should fail: %v", err)
	}

	setEnv()
	t.Setenv("PUBLIC_BASE_URL", "https://canvas.example.com")
	t.Setenv("AGENT_RUNNER_URL", "agent-runner:8081")
	if err := Load(); err == nil || !strings.Contains(err.Error(), "AGENT_RUNNER_URL") {
		t.Fatalf("production with invalid AGENT_RUNNER_URL should fail: %v", err)
	}

	setEnv()
	t.Setenv("PUBLIC_BASE_URL", "https://canvas.example.com")
	t.Setenv("AGENT_BRIDGE_HOST", "")
	if err := Load(); err == nil || !strings.Contains(err.Error(), "AGENT_BRIDGE_HOST") {
		t.Fatalf("production without AGENT_BRIDGE_HOST should fail: %v", err)
	}
}

// TestLoadValidatesAgentBridgeHostAndListenAddr 验证生产配置校验 AGENT_BRIDGE_HOST（纯主机名/IP，
// 禁 scheme/port/空白）与 AGENT_BRIDGE_LISTEN_ADDR（生产必填固定 host:port 且禁止随机端口 :0；非生产允许回落 :0）。
func TestLoadValidatesAgentBridgeHostAndListenAddr(t *testing.T) {
	setValidProd := func() {
		t.Setenv("STORAGE_DRIVER", "postgres")
		t.Setenv("DATABASE_DSN", testPostgresDSN)
		t.Setenv("APP_ENV", "production")
		t.Setenv("JWT_SECRET", "0123456789abcdef0123456789abcdef")
		t.Setenv("DATA_ENCRYPT_KEY", "0123456789abcdef0123456789abcdef")
		t.Setenv("PUBLIC_BASE_URL", "https://canvas.example.com")
		t.Setenv("ADMIN_PASSWORD", "StrongAdminPassword123")
		t.Setenv("METRICS_TOKEN", "metrics-token-0123456789")
		t.Setenv("AGENT_RUNNER_URL", "http://agent-runner:8081")
		t.Setenv("AGENT_RUNNER_TOKEN", "0123456789abcdef0123456789abcdef")
		t.Setenv("AGENT_BRIDGE_HOST", "app")
		t.Setenv("AGENT_BRIDGE_LISTEN_ADDR", "0.0.0.0:18081")
	}

	for _, validHost := range []string{"app", "app.internal.local", "127.0.0.1", "::1"} {
		setValidProd()
		t.Setenv("AGENT_BRIDGE_HOST", validHost)
		if err := Load(); err != nil {
			t.Fatalf("valid AGENT_BRIDGE_HOST %q rejected: %v", validHost, err)
		}
	}
	for _, invalidHost := range []string{
		"http://app", "https://app", "app:8080", "127.0.0.1:8080", "[::1]", "app/path", "bad host", "user@app",
	} {
		setValidProd()
		t.Setenv("AGENT_BRIDGE_HOST", invalidHost)
		if err := Load(); err == nil || !strings.Contains(err.Error(), "AGENT_BRIDGE_HOST") {
			t.Fatalf("invalid AGENT_BRIDGE_HOST %q should fail, got %v", invalidHost, err)
		}
	}

	for _, validAddr := range []string{"0.0.0.0:18081", "127.0.0.1:18081", ":18081", "[::1]:18081"} {
		setValidProd()
		t.Setenv("AGENT_BRIDGE_LISTEN_ADDR", validAddr)
		if err := Load(); err != nil {
			t.Fatalf("valid AGENT_BRIDGE_LISTEN_ADDR %q rejected: %v", validAddr, err)
		}
	}
	for _, invalidAddr := range []string{
		"", ":0", "0.0.0.0:0", "127.0.0.1:0", "[::]:0",
		"http://0.0.0.0:18081", "0.0.0.0", "0.0.0.0:70000", "0.0.0.0:-1", "0.0.0.0:abc", "bad host:18081",
	} {
		setValidProd()
		t.Setenv("AGENT_BRIDGE_LISTEN_ADDR", invalidAddr)
		if err := Load(); err == nil || !strings.Contains(err.Error(), "AGENT_BRIDGE_LISTEN_ADDR") {
			t.Fatalf("invalid production AGENT_BRIDGE_LISTEN_ADDR %q should fail, got %v", invalidAddr, err)
		}
	}

	// RENDER=true 同等视为生产模式，禁止空地址或 :0 随机端口。
	setValidProd()
	t.Setenv("APP_ENV", "")
	t.Setenv("RENDER", "true")
	t.Setenv("AGENT_BRIDGE_LISTEN_ADDR", "0.0.0.0:0")
	if err := Load(); err == nil || !strings.Contains(err.Error(), "AGENT_BRIDGE_LISTEN_ADDR") {
		t.Fatalf("RENDER=true with :0 bridge listen addr should fail, got %v", err)
	}

	// 非生产环境配置了 AGENT_RUNNER_URL 时允许缺省自动回落随机端口。
	t.Setenv("APP_ENV", "development")
	t.Setenv("RENDER", "")
	t.Setenv("STORAGE_DRIVER", "postgres")
	t.Setenv("DATABASE_DSN", testPostgresDSN)
	t.Setenv("AGENT_RUNNER_URL", "http://127.0.0.1:8081")
	t.Setenv("AGENT_RUNNER_TOKEN", "0123456789abcdef0123456789abcdef")
	t.Setenv("AGENT_BRIDGE_HOST", "127.0.0.1")
	t.Setenv("AGENT_BRIDGE_LISTEN_ADDR", "")
	if err := Load(); err != nil {
		t.Fatalf("dev AGENT_RUNNER_URL with empty listen addr should succeed: %v", err)
	}
	if Cfg.AgentBridgeListenAddr != "127.0.0.1:0" {
		t.Fatalf("dev default AGENT_BRIDGE_LISTEN_ADDR = %q, want 127.0.0.1:0", Cfg.AgentBridgeListenAddr)
	}
}

func TestLoadDatabasePoolAndSessionTimeoutConfig(t *testing.T) {
	t.Setenv("APP_ENV", "development")
	t.Setenv("RENDER", "")
	t.Setenv("STORAGE_DRIVER", "postgres")
	t.Setenv("DATABASE_DSN", testPostgresDSN)
	for _, key := range []string{
		"DB_MAX_OPEN_CONNS", "DB_MAX_IDLE_CONNS", "DB_CONN_MAX_LIFETIME", "DB_CONN_MAX_IDLE_TIME",
		"DB_STATEMENT_TIMEOUT_MS", "DB_LOCK_TIMEOUT_MS", "DB_IDLE_IN_TX_TIMEOUT_MS",
		"AGENT_RUNNER_URL", "AGENT_RUNNER_TOKEN", "AGENT_BRIDGE_HOST", "AGENT_BRIDGE_LISTEN_ADDR",
	} {
		t.Setenv(key, "")
	}
	if err := Load(); err != nil {
		t.Fatalf("Load default db pool config failed: %v", err)
	}
	if Cfg.DBMaxOpenConns != 50 || Cfg.DBMaxIdleConns != 20 ||
		Cfg.DBConnMaxLifetime != 30*time.Minute || Cfg.DBConnMaxIdleTime != 10*time.Minute ||
		Cfg.DBStatementTimeoutMS != 15000 || Cfg.DBLockTimeoutMS != 5000 || Cfg.DBIdleInTxTimeoutMS != 30000 {
		t.Fatalf("unexpected default db pool config: %+v", Cfg)
	}

	// 验证 env 覆盖。
	t.Setenv("DB_MAX_OPEN_CONNS", "80")
	t.Setenv("DB_MAX_IDLE_CONNS", "30")
	t.Setenv("DB_CONN_MAX_LIFETIME", "45m")
	t.Setenv("DB_CONN_MAX_IDLE_TIME", "15m")
	t.Setenv("DB_STATEMENT_TIMEOUT_MS", "20000")
	t.Setenv("DB_LOCK_TIMEOUT_MS", "8000")
	t.Setenv("DB_IDLE_IN_TX_TIMEOUT_MS", "45000")
	if err := Load(); err != nil {
		t.Fatalf("Load custom db pool config failed: %v", err)
	}
	if Cfg.DBMaxOpenConns != 80 || Cfg.DBMaxIdleConns != 30 ||
		Cfg.DBConnMaxLifetime != 45*time.Minute || Cfg.DBConnMaxIdleTime != 15*time.Minute ||
		Cfg.DBStatementTimeoutMS != 20000 || Cfg.DBLockTimeoutMS != 8000 || Cfg.DBIdleInTxTimeoutMS != 45000 {
		t.Fatalf("unexpected custom db pool config: %+v", Cfg)
	}

	// 聚合校验非法参数。
	invalidCases := []struct {
		name    string
		mutate  func(*Config)
		wantErr string
	}{
		{"negativeMaxOpen", func(c *Config) { c.DBMaxOpenConns = -1 }, "DB_MAX_OPEN_CONNS"},
		{"negativeMaxIdle", func(c *Config) { c.DBMaxIdleConns = -1 }, "DB_MAX_IDLE_CONNS"},
		{"idleExceedsOpen", func(c *Config) { c.DBMaxOpenConns = 10; c.DBMaxIdleConns = 15 }, "DB_MAX_IDLE_CONNS"},
		{"negativeLifetime", func(c *Config) { c.DBConnMaxLifetime = -time.Second }, "DB_CONN_MAX_LIFETIME"},
		{"negativeIdleTime", func(c *Config) { c.DBConnMaxIdleTime = -time.Second }, "DB_CONN_MAX_IDLE_TIME"},
		{"idleTimeExceedsLifetime", func(c *Config) { c.DBConnMaxLifetime = 5 * time.Minute; c.DBConnMaxIdleTime = 10 * time.Minute }, "DB_CONN_MAX_IDLE_TIME"},
		{"negativeStatementTimeout", func(c *Config) { c.DBStatementTimeoutMS = -10 }, "DB_STATEMENT_TIMEOUT_MS"},
		{"negativeLockTimeout", func(c *Config) { c.DBLockTimeoutMS = -10 }, "DB_LOCK_TIMEOUT_MS"},
		{"negativeIdleInTxTimeout", func(c *Config) { c.DBIdleInTxTimeoutMS = -10 }, "DB_IDLE_IN_TX_TIMEOUT_MS"},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Config{StorageDriver: "postgres", DatabaseDSN: testPostgresDSN}
			tc.mutate(&cfg)
			if err := normalize(&cfg); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("case %s expected error containing %q, got %v", tc.name, tc.wantErr, err)
			}
		})
	}
}
