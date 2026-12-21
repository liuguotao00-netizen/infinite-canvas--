package config

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/caarlos0/env/v11"
	"github.com/joho/godotenv"
)

// 本地开发默认数据库连接串：仅非生产环境在未配置 DATABASE_DSN 时使用。
const devDefaultDatabaseDSN = "postgres://postgres:postgres@127.0.0.1:5432/infinite_canvas?sslmode=disable"

// Config 是进程启动时一次性解析完成的强类型配置。
// 所有公开地址、数据目录与密钥都从这里读取，业务模块禁止再直接读取环境变量。
type Config struct {
	Port          string `env:"PORT" envDefault:"8080"`
	AdminUsername string `env:"ADMIN_USERNAME" envDefault:"admin"`
	// AdminPassword 不再提供公开已知默认值；生产必须显式提供不少于 12 位且非 mfncanvas 的强密码。
	AdminPassword string `env:"ADMIN_PASSWORD"`
	// AdminPhone 不再默认真实手机号；按需显式配置，允许为空（管理员仅用账号密码登录）。
	AdminPhone         string `env:"ADMIN_PHONE"`
	JWTSecret          string `env:"JWT_SECRET"`
	AccessTokenMinutes int    `env:"ACCESS_TOKEN_MINUTES" envDefault:"120"`
	RefreshTokenDays   int    `env:"REFRESH_TOKEN_DAYS" envDefault:"30"`
	DataEncryptKey     string `env:"DATA_ENCRYPT_KEY"`
	StorageDriver      string `env:"STORAGE_DRIVER" envDefault:"postgres"`
	DatabaseDSN        string `env:"DATABASE_DSN"`
	RedisAddr          string `env:"REDIS_ADDR" envDefault:"127.0.0.1:6379"`
	RedisPassword      string `env:"REDIS_PASSWORD"`
	RedisDB            int    `env:"REDIS_DB" envDefault:"0"`
	RedisPrefix        string `env:"REDIS_PREFIX" envDefault:"mfncanvas"`

	// DataDir 是 SQLite 默认库、上传分片、临时文件与本地对象存储的统一根目录。
	DataDir string `env:"DATA_DIR" envDefault:"data"`
	// TrustedProxies 为逗号分隔的 IP/CIDR；为空时完全不信任转发头。
	TrustedProxies string `env:"TRUSTED_PROXIES"`
	// PublicBaseURL 是分享链接、签名 URL 与回调地址的唯一规范基址。
	PublicBaseURL string `env:"PUBLIC_BASE_URL"`
	// AllowedPrivateUpstreamHosts 是唯一允许访问私网/回环目标的主机白名单。
	AllowedPrivateUpstreamHosts string `env:"CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS"`
	// AllowedPrivateMCPHosts 是 MCP 专用的私网/回环主机白名单，与普通上游白名单互不影响。
	AllowedPrivateMCPHosts string `env:"MCP_ALLOWED_PRIVATE_HOSTS"`
	// PaymentPluginDevBuild 仅本地开发显式开启，允许支付插件缺失二进制时执行 go build；生产环境强制禁用。
	PaymentPluginDevBuild bool `env:"PAYMENT_PLUGIN_DEV_BUILD" envDefault:"false"`
	// EnableProviderPlugins 控制 provider 插件 enrichment 是否启用。
	EnableProviderPlugins bool `env:"ENABLE_PROVIDER_PLUGINS"`

	// 观测性与优雅关停配置；默认值保证不额外配置也能以 JSON 日志与 10 秒关停超时运行。
	LogLevel               string `env:"LOG_LEVEL" envDefault:"info"`
	LogFormat              string `env:"LOG_FORMAT" envDefault:"json"`
	ShutdownTimeoutSeconds int    `env:"SHUTDOWN_TIMEOUT_SECONDS" envDefault:"10"`
	MetricsToken           string `env:"METRICS_TOKEN"`

	// 运行期路径配置全部集中在配置层，业务模块禁止直接读取环境变量。
	WebDistDir               string `env:"WEB_DIST_DIR"`
	PluginRuntimeDataDir     string `env:"PLUGIN_RUNTIME_DATA_DIR"`
	PaymentPluginPackagesDir string `env:"PAYMENT_PLUGIN_PACKAGES_DIR"`
	CanvasOfficialPluginDir  string `env:"CANVAS_OFFICIAL_PLUGIN_DIR"`
	CanvasVideoFFmpegPath    string `env:"CANVAS_VIDEO_FFMPEG_PATH"`
	GinMode                  string `env:"GIN_MODE"`
}

// archtest:immutable Cfg 是进程启动时 Load 写入、运行期只读的配置哨兵；业务模块只读访问，禁止在运行期改写。
// 测试需要覆盖配置时应使用 t.Cleanup 恢复，架构检查将其作为只读常量白名单处理。
var Cfg Config

// Load 加载 .env 与环境变量，聚合校验全部配置后再返回。
// 生产环境（APP_ENV=production 或 RENDER=true）缺失安全密钥会直接拒绝启动；
// 开发环境缺失时生成仅本次进程有效的临时密钥并打印警告，绝不使用固定默认值。
func Load() error {
	_ = godotenv.Load()
	var next Config
	if err := env.Parse(&next); err != nil {
		return err
	}
	if err := normalize(&next); err != nil {
		return err
	}
	Cfg = next
	return nil
}

func normalize(cfg *Config) error {
	var problems []string
	cfg.StorageDriver = strings.ToLower(strings.TrimSpace(cfg.StorageDriver))
	if cfg.StorageDriver == "" {
		cfg.StorageDriver = "postgres"
	}
	switch cfg.StorageDriver {
	case "postgres", "sqlite":
	default:
		problems = append(problems, "STORAGE_DRIVER 仅支持 postgres/sqlite")
	}
	cfg.DataDir = strings.TrimSpace(cfg.DataDir)
	if cfg.DataDir == "" {
		cfg.DataDir = "data"
	}
	production := isProduction()
	cfg.AdminPassword = strings.TrimSpace(cfg.AdminPassword)
	if !production && cfg.AdminPassword == "" {
		// 仅本地开发环境回落到显式默认密码并警告；生产环境禁止空值/默认值。
		cfg.AdminPassword = "mfncanvas"
	}
	if err := validateAdminPassword(cfg.AdminPassword, production); err != nil {
		problems = append(problems, err.Error())
	}
	if !production && cfg.AdminPassword == "mfncanvas" {
		slog.Warn("ADMIN_PASSWORD 正在使用开发默认值 mfncanvas，生产环境必须改为至少 12 位强密码", "module", "config")
	}
	// 生产要求显式 DATABASE_DSN；开发环境未配置时沿用本地默认连接串并警告。
	cfg.DatabaseDSN = strings.TrimSpace(cfg.DatabaseDSN)
	if cfg.DatabaseDSN == "" {
		if isProduction() {
			problems = append(problems, "DATABASE_DSN 生产环境必填")
		} else {
			cfg.DatabaseDSN = devDefaultDatabaseDSN
			slog.Warn("DATABASE_DSN 未配置，使用本地开发默认连接串", "module", "config")
		}
	}
	cfg.MetricsToken = strings.TrimSpace(cfg.MetricsToken)
	if isProduction() {
		if cfg.MetricsToken == "" {
			problems = append(problems, "METRICS_TOKEN 生产环境必填")
		} else if len(cfg.MetricsToken) < 16 {
			problems = append(problems, "METRICS_TOKEN 生产环境长度必须不少于 16 个字符")
		}
	}
	cfg.PublicBaseURL = strings.TrimRight(strings.TrimSpace(cfg.PublicBaseURL), "/")
	if cfg.PublicBaseURL != "" {
		if err := validateBaseURL(cfg.PublicBaseURL); err != nil {
			problems = append(problems, "PUBLIC_BASE_URL "+err.Error())
		}
	} else if isProduction() {
		problems = append(problems, "PUBLIC_BASE_URL 生产环境必填")
	}
	cfg.JWTSecret = strings.TrimSpace(cfg.JWTSecret)
	if cfg.JWTSecret == "" || cfg.JWTSecret == "mfncanvas" {
		if isProduction() {
			problems = append(problems, "JWT_SECRET 生产环境必填且不能使用默认值")
		} else {
			generated, err := randomSecretValue()
			if err != nil {
				return err
			}
			cfg.JWTSecret = generated
			slog.Warn("JWT_SECRET 未配置，已生成仅本次进程有效的临时密钥", "module", "config")
		}
	} else if isProduction() && len(cfg.JWTSecret) < 32 {
		problems = append(problems, "JWT_SECRET 生产环境长度必须不少于 32 个字符")
	}

	cfg.DataEncryptKey = strings.TrimSpace(cfg.DataEncryptKey)
	if cfg.DataEncryptKey == "" {
		if isProduction() {
			problems = append(problems, "DATA_ENCRYPT_KEY 生产环境必填")
		} else {
			generated, err := randomSecretValue()
			if err != nil {
				return err
			}
			cfg.DataEncryptKey = generated
			slog.Warn("DATA_ENCRYPT_KEY 未配置，已生成仅本次进程有效的临时密钥", "module", "config")
		}
	} else if isProduction() && len(cfg.DataEncryptKey) < 16 {
		problems = append(problems, "DATA_ENCRYPT_KEY 生产环境长度必须不少于 16 个字符")
	}

	if cfg.AccessTokenMinutes <= 0 {
		cfg.AccessTokenMinutes = 120
	}
	if cfg.RefreshTokenDays <= 0 {
		cfg.RefreshTokenDays = 30
	}
	if strings.TrimSpace(cfg.RedisPrefix) == "" {
		cfg.RedisPrefix = "mfncanvas"
	}
	if cfg.ShutdownTimeoutSeconds <= 0 {
		cfg.ShutdownTimeoutSeconds = 10
	}
	switch strings.ToLower(strings.TrimSpace(cfg.LogLevel)) {
	case "", "debug", "info", "warn", "error":
		if strings.TrimSpace(cfg.LogLevel) == "" {
			cfg.LogLevel = "info"
		}
	default:
		problems = append(problems, "LOG_LEVEL 仅支持 debug/info/warn/error")
	}
	switch strings.ToLower(strings.TrimSpace(cfg.LogFormat)) {
	case "", "json", "text":
		if strings.TrimSpace(cfg.LogFormat) == "" {
			cfg.LogFormat = "json"
		}
	default:
		problems = append(problems, "LOG_FORMAT 仅支持 json/text")
	}
	if raw := strings.TrimSpace(cfg.TrustedProxies); raw != "" {
		cleaned := make([]string, 0)
		for _, item := range strings.Split(raw, ",") {
			value := strings.TrimSpace(item)
			if value == "" {
				problems = append(problems, "TRUSTED_PROXIES 包含空项")
				break
			}
			// 仅接受合法 IP 或 CIDR，避免把任意字符串写进 Gin 可信代理列表。
			if strings.Contains(value, "/") {
				if _, err := netip.ParsePrefix(value); err != nil {
					problems = append(problems, "TRUSTED_PROXIES 包含非法 CIDR: "+value)
					continue
				}
			} else if _, err := netip.ParseAddr(value); err != nil {
				problems = append(problems, "TRUSTED_PROXIES 包含非法 IP: "+value)
				continue
			}
			cleaned = append(cleaned, value)
		}
		cfg.TrustedProxies = strings.Join(cleaned, ",")
	}
	// SQLite 相对路径从 DATA_DIR 派生，禁止再写死 data/upload-chunks 等相对路径。
	if cfg.StorageDriver == "sqlite" {
		dsn := strings.TrimSpace(cfg.DatabaseDSN)
		if dsn == "" || strings.HasPrefix(dsn, "file:") || strings.HasPrefix(dsn, ":memory:") {
			// 保持 memory/file 形式原样，由 database.Open 处理。
		} else {
			pathPart, suffix := dsn, ""
			if index := strings.Index(dsn, "?"); index >= 0 {
				pathPart = dsn[:index]
				suffix = dsn[index:]
			}
			slash := filepath.ToSlash(pathPart)
			if !filepath.IsAbs(pathPart) && (slash == "data" || strings.HasPrefix(slash, "data/")) {
				relative := strings.TrimPrefix(strings.TrimPrefix(slash, "data"), "/")
				normalized := cfg.DataDir
				if relative != "" {
					normalized = filepath.Join(cfg.DataDir, filepath.FromSlash(relative))
				}
				cfg.DatabaseDSN = normalized + suffix
			}
		}
	}
	normalizeDockerSQLiteDSN("/app/data", cfg)
	if len(problems) > 0 {
		return fmt.Errorf("配置校验失败: %s", strings.Join(problems, "; "))
	}
	return nil
}

// validateAdminPassword 校验管理员初始密码：生产环境禁止空值、开发默认值 mfncanvas 与弱密码。
func validateAdminPassword(password string, production bool) error {
	if !production {
		if password == "" {
			// 开发模式允许显式默认值并已在调用处打印警告；空值同样回落到仅用于本地的默认密码。
			return nil
		}
		return nil
	}
	if password == "" {
		return errors.New("ADMIN_PASSWORD 生产环境必填")
	}
	if password == "mfncanvas" {
		return errors.New("ADMIN_PASSWORD 生产环境禁止使用默认密码 mfncanvas")
	}
	if len([]rune(password)) < 12 {
		return errors.New("ADMIN_PASSWORD 生产环境长度必须不少于 12 个字符")
	}
	return nil
}

func validateBaseURL(raw string) error {
	lower := strings.ToLower(raw)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return errors.New("必须以 http:// 或 https:// 开头")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.Hostname() == "" {
		return errors.New("必须包含合法的主机名")
	}
	if parsed.User != nil || strings.Contains(parsed.Host, "@") || strings.Contains(raw, "@") {
		return errors.New("不能包含认证信息、query 或 fragment")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" || parsed.ForceQuery {
		return errors.New("不能包含认证信息、query 或 fragment")
	}
	return nil
}

func IsProduction() bool {
	return isProduction()
}

func isProduction() bool {
	for _, key := range []string{"APP_ENV", "ENV"} {
		if strings.EqualFold(strings.TrimSpace(os.Getenv(key)), "production") {
			return true
		}
	}
	return strings.EqualFold(strings.TrimSpace(os.Getenv("RENDER")), "true")
}

func normalizeDockerSQLiteDSN(appDataDir string, cfg *Config) {
	driver := strings.ToLower(strings.TrimSpace(cfg.StorageDriver))
	if driver != "" && driver != "sqlite" {
		return
	}
	dsn := strings.TrimSpace(cfg.DatabaseDSN)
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
	cfg.DatabaseDSN = filepath.Join(filepath.Dir(appDataDir), filepath.FromSlash(slashPath)) + suffix
}

// DataPath 返回数据根目录下的绝对/相对路径；所有运行时落盘目录统一从 DATA_DIR 派生，
// 禁止在业务代码里再次写死相对 "data/..." 路径。
func DataPath(parts ...string) string {
	root := strings.TrimSpace(Cfg.DataDir)
	if root == "" {
		root = "data"
	}
	items := make([]string, 0, len(parts)+1)
	items = append(items, root)
	items = append(items, parts...)
	return filepath.Join(items...)
}

// TrustedProxyList 返回清洗后的可信代理列表，供 Gin 的 SetTrustedProxies 使用。
func TrustedProxyList() []string {
	var result []string
	for _, item := range strings.Split(Cfg.TrustedProxies, ",") {
		if value := strings.TrimSpace(item); value != "" {
			result = append(result, value)
		}
	}
	return result
}

func randomSecretValue() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
