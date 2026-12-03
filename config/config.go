package config

import (
	"crypto/rand"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"

	"github.com/caarlos0/env/v11"
	"github.com/joho/godotenv"
)

type Config struct {
	Port               string `env:"PORT" envDefault:"8080"`
	AdminUsername      string `env:"ADMIN_USERNAME" envDefault:"admin"`
	AdminPassword      string `env:"ADMIN_PASSWORD" envDefault:"mfncanvas"`
	AdminPhone         string `env:"ADMIN_PHONE" envDefault:"17622859000"`
	JWTSecret          string `env:"JWT_SECRET" envDefault:"mfncanvas"`
	AccessTokenMinutes int    `env:"ACCESS_TOKEN_MINUTES" envDefault:"120"`
	RefreshTokenDays   int    `env:"REFRESH_TOKEN_DAYS" envDefault:"30"`
	DataEncryptKey     string `env:"DATA_ENCRYPT_KEY"`
	StorageDriver      string `env:"STORAGE_DRIVER" envDefault:"sqlite"`
	DatabaseDSN        string `env:"DATABASE_DSN" envDefault:"data/infinite-canvas.db"`
	RedisAddr          string `env:"REDIS_ADDR" envDefault:"127.0.0.1:6379"`
	RedisPassword      string `env:"REDIS_PASSWORD"`
	RedisDB            int    `env:"REDIS_DB" envDefault:"0"`
	RedisPrefix        string `env:"REDIS_PREFIX" envDefault:"mfncanvas"`
	AILogDir           string `env:"AI_LOG_DIR" envDefault:"data/logs/ai-calls"`
	QwenEmbedMode      bool   `env:"QWEN_EMBED_MODE" envDefault:"false"`
	QwenOpenAppID      string `env:"QWEN_OPEN_APP_ID"`
	QwenOpenAppSecret  string `env:"QWEN_OPEN_APP_SECRET"`
	QwenOpenAPIOrigin  string `env:"QWEN_OPENAPI_ORIGIN" envDefault:"https://openapi.qwenwork.cn"`
}

var Cfg Config

func Load() error {
	_ = godotenv.Load()
	if err := env.Parse(&Cfg); err != nil {
		return err
	}
	normalizeDockerSQLiteDSN("/app/data")
	if strings.TrimSpace(Cfg.JWTSecret) == "" || Cfg.JWTSecret == "mfncanvas" {
		secret, err := randomSecret()
		if err != nil {
			return err
		}
		Cfg.JWTSecret = secret
	}
	if Cfg.AccessTokenMinutes <= 0 {
		Cfg.AccessTokenMinutes = 120
	}
	if Cfg.RefreshTokenDays <= 0 {
		Cfg.RefreshTokenDays = 30
	}
	if strings.TrimSpace(Cfg.RedisPrefix) == "" {
		Cfg.RedisPrefix = "mfncanvas"
	}
	if strings.TrimSpace(Cfg.QwenOpenAPIOrigin) == "" {
		Cfg.QwenOpenAPIOrigin = "https://openapi.qwenwork.cn"
	}
	Cfg.QwenOpenAPIOrigin = strings.TrimRight(strings.TrimSpace(Cfg.QwenOpenAPIOrigin), "/")
	return nil
}

func normalizeDockerSQLiteDSN(appDataDir string) {
	driver := strings.ToLower(strings.TrimSpace(Cfg.StorageDriver))
	if driver != "" && driver != "sqlite" {
		return
	}
	dsn := strings.TrimSpace(Cfg.DatabaseDSN)
	if dsn == "" || dsn == ":memory:" || strings.HasPrefix(dsn, "file:") {
		return
	}
	pathPart, suffix := dsn, ""
	if index := strings.Index(dsn, "?"); index >= 0 {
		pathPart = dsn[:index]
		suffix = dsn[index:]
	}
	if filepath.IsAbs(pathPart) {
		return
	}
	slashPath := filepath.ToSlash(pathPart)
	if slashPath != "data" && !strings.HasPrefix(slashPath, "data/") {
		return
	}
	if _, err := os.Stat(appDataDir); err != nil {
		return
	}
	Cfg.DatabaseDSN = filepath.Join(filepath.Dir(appDataDir), filepath.FromSlash(slashPath)) + suffix
}

func randomSecret() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
