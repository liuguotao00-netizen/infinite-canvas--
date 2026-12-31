package config

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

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
	AdminPhone           string        `env:"ADMIN_PHONE"`
	JWTSecret            string        `env:"JWT_SECRET"`
	AccessTokenMinutes   int           `env:"ACCESS_TOKEN_MINUTES" envDefault:"120"`
	RefreshTokenDays     int           `env:"REFRESH_TOKEN_DAYS" envDefault:"30"`
	DataEncryptKey       string        `env:"DATA_ENCRYPT_KEY"`
	StorageDriver        string        `env:"STORAGE_DRIVER" envDefault:"postgres"`
	DatabaseDSN          string        `env:"DATABASE_DSN"`
	DBMaxOpenConns       int           `env:"DB_MAX_OPEN_CONNS" envDefault:"50"`
	DBMaxIdleConns       int           `env:"DB_MAX_IDLE_CONNS" envDefault:"20"`
	DBConnMaxLifetime    time.Duration `env:"DB_CONN_MAX_LIFETIME" envDefault:"30m"`
	DBConnMaxIdleTime    time.Duration `env:"DB_CONN_MAX_IDLE_TIME" envDefault:"10m"`
	DBStatementTimeoutMS int           `env:"DB_STATEMENT_TIMEOUT_MS" envDefault:"15000"`
	DBLockTimeoutMS      int           `env:"DB_LOCK_TIMEOUT_MS" envDefault:"5000"`
	DBIdleInTxTimeoutMS  int           `env:"DB_IDLE_IN_TX_TIMEOUT_MS" envDefault:"30000"`
	RedisAddr            string        `env:"REDIS_ADDR" envDefault:"127.0.0.1:6379"`
	RedisPassword        string        `env:"REDIS_PASSWORD"`
	RedisDB              int           `env:"REDIS_DB" envDefault:"0"`
	RedisPrefix          string        `env:"REDIS_PREFIX" envDefault:"mfncanvas"`
	RedisTLS             bool          `env:"REDIS_TLS" envDefault:"false"`

	// DataDir 是上传分片、临时文件、插件运行时与本地对象存储的统一根目录。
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

	// 观测性与优雅关停配置；默认值保证不额外配置也能以 JSON 日志与 35 秒关停预算运行（匹配容器 stop_grace_period: 45s）。
	LogLevel               string `env:"LOG_LEVEL" envDefault:"info"`
	LogFormat              string `env:"LOG_FORMAT" envDefault:"json"`
	ShutdownTimeoutSeconds int    `env:"SHUTDOWN_TIMEOUT_SECONDS" envDefault:"35"`
	MetricsToken           string `env:"METRICS_TOKEN"`

	// 运行期路径配置全部集中在配置层，业务模块禁止直接读取环境变量。
	WebDistDir               string `env:"WEB_DIST_DIR"`
	PluginRuntimeDataDir     string `env:"PLUGIN_RUNTIME_DATA_DIR"`
	PaymentPluginPackagesDir string `env:"PAYMENT_PLUGIN_PACKAGES_DIR"`
	CanvasOfficialPluginDir  string `env:"CANVAS_OFFICIAL_PLUGIN_DIR"`
	CanvasVideoFFmpegPath    string `env:"CANVAS_VIDEO_FFMPEG_PATH"`
	FFmpegPath               string `env:"FFMPEG_PATH"`
	FFprobePath              string `env:"FFPROBE_PATH"`
	GinMode                  string `env:"GIN_MODE"`

	// Agent 运行时与多实例租约配置（均由 bootstrap 注入 runtime/application）。
	// 生产环境必须配置 AGENT_RUNNER_URL / AGENT_RUNNER_TOKEN / AGENT_BRIDGE_HOST 对接独立 agent-runner 容器；
	// 本地开发未配置 AGENT_RUNNER_URL 时回退本机内嵌 Node 子进程。
	AgentRunnerURL               string `env:"AGENT_RUNNER_URL"`
	AgentRunnerToken             string `env:"AGENT_RUNNER_TOKEN"`
	AgentBridgeHost              string `env:"AGENT_BRIDGE_HOST"`
	AgentBridgeListenAddr        string `env:"AGENT_BRIDGE_LISTEN_ADDR"`
	AgentMaxProcesses            int    `env:"AGENT_MAX_PROCESSES" envDefault:"8"`
	AgentQueueTimeoutSeconds     int    `env:"AGENT_QUEUE_TIMEOUT_SECONDS" envDefault:"60"`
	AgentNodeMemoryMB            int    `env:"AGENT_NODE_MEMORY_MB" envDefault:"512"`
	AgentRuntimeDir              string `env:"AGENT_RUNTIME_DIR"`
	AgentNodeBin                 string `env:"AGENT_NODE_BIN" envDefault:"node"`
	AgentRunTempDir              string `env:"AGENT_RUN_TEMP_DIR"`
	AgentInstanceID              string `env:"AGENT_INSTANCE_ID"`
	AgentLeaseTTLSeconds         int    `env:"AGENT_LEASE_TTL_SECONDS" envDefault:"30"`
	AgentLeaseHeartbeatSeconds   int    `env:"AGENT_LEASE_HEARTBEAT_SECONDS" envDefault:"10"`
	AgentRecoveryIntervalSeconds int    `env:"AGENT_RECOVERY_INTERVAL_SECONDS" envDefault:"15"`
	AgentCleanupIntervalSeconds  int    `env:"AGENT_CLEANUP_INTERVAL_SECONDS" envDefault:"3600"`
	AgentRunRetentionDays        int    `env:"AGENT_RUN_RETENTION_DAYS" envDefault:"30"`
	AgentRunTimeoutSeconds       int    `env:"AGENT_RUN_TIMEOUT_SECONDS" envDefault:"1800"`

	// 本地桥接（mfn-bridge）客户端分发配置；统一由配置层解析，业务模块禁止直接读取环境变量。
	BridgeVersion         string `env:"CANVAS_BRIDGE_VERSION" envDefault:"2.1.0"`
	BridgeDownloadBaseURL string `env:"CANVAS_BRIDGE_DOWNLOAD_BASE_URL"`
	BridgeBinarySigned    bool   `env:"CANVAS_BRIDGE_SIGNED" envDefault:"false"`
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
	case "postgres":
	default:
		problems = append(problems, "STORAGE_DRIVER 仅支持 postgres")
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
	// 数据库连接池与 PostgreSQL 会话级超时默认回退及合法性校验。
	if cfg.DBMaxOpenConns < 0 {
		problems = append(problems, "DB_MAX_OPEN_CONNS 不能小于 0")
	} else if cfg.DBMaxOpenConns == 0 {
		cfg.DBMaxOpenConns = 50
	}
	if cfg.DBMaxIdleConns < 0 {
		problems = append(problems, "DB_MAX_IDLE_CONNS 不能小于 0")
	} else if cfg.DBMaxIdleConns == 0 {
		cfg.DBMaxIdleConns = 20
	}
	if cfg.DBMaxOpenConns > 0 && cfg.DBMaxIdleConns > cfg.DBMaxOpenConns {
		problems = append(problems, "DB_MAX_IDLE_CONNS 不能大于 DB_MAX_OPEN_CONNS")
	}
	if cfg.DBConnMaxLifetime < 0 {
		problems = append(problems, "DB_CONN_MAX_LIFETIME 不能为负数")
	} else if cfg.DBConnMaxLifetime == 0 {
		cfg.DBConnMaxLifetime = 30 * time.Minute
	}
	if cfg.DBConnMaxIdleTime < 0 {
		problems = append(problems, "DB_CONN_MAX_IDLE_TIME 不能为负数")
	} else if cfg.DBConnMaxIdleTime == 0 {
		cfg.DBConnMaxIdleTime = 10 * time.Minute
	}
	if cfg.DBConnMaxLifetime > 0 && cfg.DBConnMaxIdleTime > cfg.DBConnMaxLifetime {
		problems = append(problems, "DB_CONN_MAX_IDLE_TIME 不能大于 DB_CONN_MAX_LIFETIME")
	}
	if cfg.DBStatementTimeoutMS < 0 {
		problems = append(problems, "DB_STATEMENT_TIMEOUT_MS 不能为负数")
	} else if cfg.DBStatementTimeoutMS == 0 {
		cfg.DBStatementTimeoutMS = 15000
	}
	if cfg.DBLockTimeoutMS < 0 {
		problems = append(problems, "DB_LOCK_TIMEOUT_MS 不能为负数")
	} else if cfg.DBLockTimeoutMS == 0 {
		cfg.DBLockTimeoutMS = 5000
	}
	if cfg.DBIdleInTxTimeoutMS < 0 {
		problems = append(problems, "DB_IDLE_IN_TX_TIMEOUT_MS 不能为负数")
	} else if cfg.DBIdleInTxTimeoutMS == 0 {
		cfg.DBIdleInTxTimeoutMS = 30000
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
		cfg.ShutdownTimeoutSeconds = 35
	}
	if cfg.AgentMaxProcesses <= 0 {
		cfg.AgentMaxProcesses = 8
	}
	if cfg.AgentMaxProcesses > 64 {
		cfg.AgentMaxProcesses = 64
	}
	if cfg.AgentQueueTimeoutSeconds <= 0 {
		cfg.AgentQueueTimeoutSeconds = 60
	}
	if cfg.AgentQueueTimeoutSeconds > 3600 {
		cfg.AgentQueueTimeoutSeconds = 3600
	}
	if cfg.AgentNodeMemoryMB <= 0 {
		cfg.AgentNodeMemoryMB = 512
	}
	if cfg.AgentNodeMemoryMB < 64 {
		cfg.AgentNodeMemoryMB = 64
	}
	if cfg.AgentNodeMemoryMB > 4096 {
		cfg.AgentNodeMemoryMB = 4096
	}
	if cfg.AgentLeaseTTLSeconds <= 0 {
		cfg.AgentLeaseTTLSeconds = 30
	}
	if cfg.AgentLeaseTTLSeconds < 5 {
		cfg.AgentLeaseTTLSeconds = 5
	}
	if cfg.AgentLeaseHeartbeatSeconds <= 0 || cfg.AgentLeaseHeartbeatSeconds >= cfg.AgentLeaseTTLSeconds {
		cfg.AgentLeaseHeartbeatSeconds = cfg.AgentLeaseTTLSeconds / 3
		if cfg.AgentLeaseHeartbeatSeconds <= 0 {
			cfg.AgentLeaseHeartbeatSeconds = 1
		}
	}
	if cfg.AgentRecoveryIntervalSeconds <= 0 {
		cfg.AgentRecoveryIntervalSeconds = 15
	}
	if cfg.AgentCleanupIntervalSeconds <= 0 {
		cfg.AgentCleanupIntervalSeconds = 3600
	}
	if cfg.AgentRunRetentionDays <= 0 {
		cfg.AgentRunRetentionDays = 30
	}
	if cfg.AgentRunTimeoutSeconds <= 0 {
		cfg.AgentRunTimeoutSeconds = 1800
	}
	cfg.AgentNodeBin = strings.TrimSpace(cfg.AgentNodeBin)
	if cfg.AgentNodeBin == "" {
		cfg.AgentNodeBin = "node"
	}
	cfg.AgentRuntimeDir = strings.TrimSpace(cfg.AgentRuntimeDir)
	cfg.AgentRunnerURL = strings.TrimRight(strings.TrimSpace(cfg.AgentRunnerURL), "/")
	cfg.BridgeVersion = strings.TrimSpace(cfg.BridgeVersion)
	if cfg.BridgeVersion == "" {
		cfg.BridgeVersion = "0.1.0"
	}
	cfg.BridgeDownloadBaseURL = strings.TrimRight(strings.TrimSpace(cfg.BridgeDownloadBaseURL), "/")
	if cfg.BridgeDownloadBaseURL != "" {
		if err := validateBaseURL(cfg.BridgeDownloadBaseURL); err != nil {
			problems = append(problems, "CANVAS_BRIDGE_DOWNLOAD_BASE_URL "+err.Error())
		}
	}
	cfg.AgentRunnerToken = strings.TrimSpace(cfg.AgentRunnerToken)
	cfg.AgentBridgeHost = strings.TrimSpace(cfg.AgentBridgeHost)
	cfg.AgentBridgeListenAddr = strings.TrimSpace(cfg.AgentBridgeListenAddr)
	if cfg.AgentBridgeHost != "" {
		if err := validateBridgeHost(cfg.AgentBridgeHost); err != nil {
			problems = append(problems, "AGENT_BRIDGE_HOST "+err.Error())
		}
	}
	if cfg.AgentBridgeListenAddr != "" {
		if err := validateBridgeListenAddr(cfg.AgentBridgeListenAddr); err != nil {
			problems = append(problems, "AGENT_BRIDGE_LISTEN_ADDR "+err.Error())
		}
	}
	if cfg.AgentRunnerURL != "" {
		if err := validateBaseURL(cfg.AgentRunnerURL); err != nil {
			problems = append(problems, "AGENT_RUNNER_URL "+err.Error())
		}
		if len(cfg.AgentRunnerToken) < 32 {
			problems = append(problems, "AGENT_RUNNER_TOKEN 长度必须不少于 32 个字符")
		}
		if cfg.AgentBridgeHost == "" {
			if production {
				problems = append(problems, "AGENT_BRIDGE_HOST 生产环境必填")
			} else {
				cfg.AgentBridgeHost = "127.0.0.1"
			}
		}
		if cfg.AgentBridgeListenAddr == "" {
			if production {
				problems = append(problems, "AGENT_BRIDGE_LISTEN_ADDR 生产环境必填且禁止使用随机端口 :0")
			} else if cfg.AgentBridgeHost == "127.0.0.1" || cfg.AgentBridgeHost == "localhost" || cfg.AgentBridgeHost == "::1" {
				cfg.AgentBridgeListenAddr = "127.0.0.1:0"
			} else {
				cfg.AgentBridgeListenAddr = "0.0.0.0:0"
			}
		} else if production && isZeroPortListenAddr(cfg.AgentBridgeListenAddr) {
			problems = append(problems, "AGENT_BRIDGE_LISTEN_ADDR 生产环境禁止使用随机端口 :0")
		}
	} else if production {
		problems = append(problems, "AGENT_RUNNER_URL 生产环境必填")
		if len(cfg.AgentRunnerToken) < 32 {
			problems = append(problems, "AGENT_RUNNER_TOKEN 生产环境必填且长度不少于 32 个字符")
		}
		if cfg.AgentBridgeHost == "" {
			problems = append(problems, "AGENT_BRIDGE_HOST 生产环境必填")
		}
		if cfg.AgentBridgeListenAddr == "" {
			problems = append(problems, "AGENT_BRIDGE_LISTEN_ADDR 生产环境必填且禁止使用随机端口 :0")
		} else if isZeroPortListenAddr(cfg.AgentBridgeListenAddr) {
			problems = append(problems, "AGENT_BRIDGE_LISTEN_ADDR 生产环境禁止使用随机端口 :0")
		}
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
	// 打包/容器内的 FFmpeg/FFprobe 必须使用绝对且可执行的路径；配置错误在启动时直接拒绝，避免运行时才发现无法取帧或探测。
	cfg.CanvasVideoFFmpegPath = strings.TrimSpace(cfg.CanvasVideoFFmpegPath)
	cfg.FFmpegPath = strings.TrimSpace(cfg.FFmpegPath)
	cfg.FFprobePath = strings.TrimSpace(cfg.FFprobePath)
	for _, item := range []struct {
		envName string
		value   string
		label   string
	}{
		{envName: "CANVAS_VIDEO_FFMPEG_PATH", value: cfg.CanvasVideoFFmpegPath, label: "FFmpeg"},
		{envName: "FFMPEG_PATH", value: cfg.FFmpegPath, label: "FFmpeg"},
		{envName: "FFPROBE_PATH", value: cfg.FFprobePath, label: "FFprobe"},
	} {
		if item.value == "" {
			continue
		}
		if !filepath.IsAbs(item.value) {
			problems = append(problems, item.envName+" 必须是绝对路径")
		} else if info, err := os.Stat(item.value); err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
			problems = append(problems, item.envName+" 指向的 "+item.label+" 不存在或不可执行")
		}
	}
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

// validateBridgeHost 校验 AGENT_BRIDGE_HOST 必须是纯主机名或纯 IP（不含 scheme、端口、路径、凭据或空白），
// 避免运行期 net.JoinHostPort 拼出非法 Bridge 回调 URL。
func validateBridgeHost(raw string) error {
	if raw == "" {
		return errors.New("不能为空")
	}
	if strings.ContainsAny(raw, " \t\r\n/?#@") || strings.Contains(raw, "://") {
		return errors.New("必须是纯主机名或 IP，不能包含协议、路径或空白")
	}
	host := raw
	if strings.ContainsAny(host, "[]") {
		return errors.New("必须是纯主机名或纯 IP（IPv6 无需方括号）")
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return nil
	}
	if strings.Contains(host, ":") {
		return errors.New("不能包含端口号，请通过 AGENT_BRIDGE_LISTEN_ADDR 指定端口")
	}
	joined := net.JoinHostPort(host, "8080")
	parsed, err := url.Parse("http://" + joined)
	if err != nil || parsed.Hostname() != host {
		return errors.New("主机名格式无效")
	}
	return nil
}

// validateBridgeListenAddr 校验 AGENT_BRIDGE_LISTEN_ADDR 必须为合法 host:port（host 可省略，端口须在 0..65535）。
func validateBridgeListenAddr(raw string) error {
	if strings.ContainsAny(raw, " \t\r\n/?#@") || strings.Contains(raw, "://") {
		return errors.New("必须是合法的 host:port 地址，不能包含协议、路径或空白")
	}
	host, portText, err := net.SplitHostPort(raw)
	if err != nil {
		return errors.New("必须是合法的 host:port 地址")
	}
	if portText == "" {
		return errors.New("端口号不能为空")
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 0 || port > 65535 {
		return errors.New("端口号必须在 0 到 65535 之间")
	}
	if host != "" {
		if err := validateBridgeHost(host); err != nil {
			return fmt.Errorf("监听主机无效: %w", err)
		}
	}
	return nil
}

// isZeroPortListenAddr 判断合法的 host:port 监听地址是否使用了随机端口 0（例如 :0、0.0.0.0:0、[::]:0）。
func isZeroPortListenAddr(raw string) bool {
	_, portText, err := net.SplitHostPort(raw)
	if err != nil {
		return false
	}
	port, err := strconv.Atoi(portText)
	return err == nil && port == 0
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

// archtest:immutable processFallbackInstanceID 是进程启动期生成的一次性稳定回退实例标识，运行期只读。
var processFallbackInstanceID = generateProcessInstanceID()

const maxInstanceIDBytes = 128

func generateProcessInstanceID() string {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err == nil {
		return "inst-" + hex.EncodeToString(buf[:])
	}
	return fmt.Sprintf("inst-pid-%d", os.Getpid())
}

func clipInstanceID(raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) <= maxInstanceIDBytes {
		return raw
	}
	return raw[:maxInstanceIDBytes]
}

// InstanceID 返回当前进程在多实例集群中的稳定节点标识：
// 优先使用显式配置的 AGENT_INSTANCE_ID，其次回退 os.Hostname()，最终回退进程启动期一次性稳定 ID。
func InstanceID() string {
	if id := strings.TrimSpace(Cfg.AgentInstanceID); id != "" {
		return clipInstanceID(id)
	}
	if host, err := os.Hostname(); err == nil {
		if id := strings.TrimSpace(host); id != "" {
			return clipInstanceID(id)
		}
	}
	return processFallbackInstanceID
}

func randomSecretValue() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
