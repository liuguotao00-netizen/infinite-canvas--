package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizeSQLiteDSNFromDataDir(t *testing.T) {
	cfg := Config{StorageDriver: "sqlite", DatabaseDSN: "data/infinite-canvas.db?_pragma=busy_timeout(5000)", DataDir: "/var/lib/canvas"}
	if err := normalize(&cfg); err != nil {
		t.Fatalf("normalize error = %v", err)
	}
	want := filepath.Join("/var/lib/canvas", "infinite-canvas.db") + "?_pragma=busy_timeout(5000)"
	if cfg.DatabaseDSN != want {
		t.Fatalf("DatabaseDSN = %q, want %q", cfg.DatabaseDSN, want)
	}
}

func TestNormalizeDockerSQLiteDSNUsesMountedDataDir(t *testing.T) {
	root := t.TempDir()
	appDataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(appDataDir, 0755); err != nil {
		t.Fatal(err)
	}
	cfg := Config{StorageDriver: "sqlite", DatabaseDSN: "data/infinite-canvas.db?_pragma=busy_timeout(5000)", DataDir: "data"}
	normalizeDockerSQLiteDSN(appDataDir, &cfg)

	want := filepath.Join(root, "data", "infinite-canvas.db") + "?_pragma=busy_timeout(5000)"
	if cfg.DatabaseDSN != want {
		t.Fatalf("DatabaseDSN = %q, want %q", cfg.DatabaseDSN, want)
	}
}

func TestNormalizeDockerSQLiteDSNLeavesLocalPathWithoutMountedDataDir(t *testing.T) {
	cfg := Config{StorageDriver: "sqlite", DatabaseDSN: "data/infinite-canvas.db", DataDir: "data"}
	normalizeDockerSQLiteDSN(filepath.Join(t.TempDir(), "missing-data"), &cfg)
	if cfg.DatabaseDSN != "data/infinite-canvas.db" {
		t.Fatalf("DatabaseDSN = %q, want relative local path", cfg.DatabaseDSN)
	}
}

func TestLoadGeneratesEphemeralSecretsOutsideProduction(t *testing.T) {
	t.Setenv("STORAGE_DRIVER", "sqlite")
	t.Setenv("DATABASE_DSN", "file::memory:?cache=shared")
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
	if Cfg.DataDir != "data" || Cfg.ShutdownTimeoutSeconds != 10 {
		t.Fatalf("defaults = %+v", Cfg)
	}
}

func TestLoadRejectsMissingSecretsInProduction(t *testing.T) {
	t.Setenv("STORAGE_DRIVER", "sqlite")
	t.Setenv("DATABASE_DSN", "file::memory:?cache=shared")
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
		t.Setenv("STORAGE_DRIVER", "sqlite")
		t.Setenv("DATABASE_DSN", "file::memory:?cache=shared")
		t.Setenv("APP_ENV", "production")
		t.Setenv("JWT_SECRET", "0123456789abcdef0123456789abcdef")
		t.Setenv("DATA_ENCRYPT_KEY", "0123456789abcdef0123456789abcdef")
		t.Setenv("PUBLIC_BASE_URL", "https://canvas.example.com")
		t.Setenv("METRICS_TOKEN", "metrics-token-0123456789")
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
	t.Setenv("STORAGE_DRIVER", "sqlite")
	t.Setenv("DATABASE_DSN", "file::memory:?cache=shared")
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
	t.Setenv("STORAGE_DRIVER", "sqlite")
	t.Setenv("DATABASE_DSN", "file::memory:?cache=shared")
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
	t.Setenv("STORAGE_DRIVER", "sqlite")
	t.Setenv("DATABASE_DSN", "file::memory:?cache=shared")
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
		t.Setenv("STORAGE_DRIVER", "sqlite")
		t.Setenv("DATABASE_DSN", "file::memory:?cache=shared")
		t.Setenv("APP_ENV", "production")
		t.Setenv("JWT_SECRET", "0123456789abcdef0123456789abcdef")
		t.Setenv("DATA_ENCRYPT_KEY", "0123456789abcdef0123456789abcdef")
		t.Setenv("PUBLIC_BASE_URL", "")
		t.Setenv("ADMIN_PASSWORD", "StrongAdminPassword123")
		t.Setenv("ADMIN_PHONE", "")
		t.Setenv("METRICS_TOKEN", "metrics-token-0123456789")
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
}
