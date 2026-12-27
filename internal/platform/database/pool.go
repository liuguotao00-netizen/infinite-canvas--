package database

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"gorm.io/gorm"

	"mfncanvas/internal/platform/config"
)

const (
	defaultMaxOpenConns       = 50
	defaultMaxIdleConns       = 20
	defaultConnMaxLifetime    = 30 * time.Minute
	defaultConnMaxIdleTime    = 10 * time.Minute
	defaultStatementTimeoutMS = 15000
	defaultLockTimeoutMS      = 5000
	defaultIdleInTxTimeoutMS  = 30000
)

// PoolConfig 定义数据库连接池上限与 PostgreSQL 会话级超时保护参数。
// 任一字段 <= 0 时自动回退到稳健默认值，避免裸开连接池导致连接泄漏或长事务拖死数据库。
type PoolConfig struct {
	MaxOpenConns       int
	MaxIdleConns       int
	ConnMaxLifetime    time.Duration
	ConnMaxIdleTime    time.Duration
	StatementTimeoutMS int
	LockTimeoutMS      int
	IdleInTxTimeoutMS  int
}

// resolvePoolConfig 优先读取已加载的全局配置，其次读取环境变量，最终回退到保守默认值。
func resolvePoolConfig() PoolConfig {
	cfg := config.Cfg
	return normalizePoolConfig(PoolConfig{
		MaxOpenConns:       firstPositiveInt(cfg.DBMaxOpenConns, envInt("DB_MAX_OPEN_CONNS"), defaultMaxOpenConns),
		MaxIdleConns:       firstPositiveInt(cfg.DBMaxIdleConns, envInt("DB_MAX_IDLE_CONNS"), defaultMaxIdleConns),
		ConnMaxLifetime:    firstPositiveDuration(cfg.DBConnMaxLifetime, envDuration("DB_CONN_MAX_LIFETIME"), defaultConnMaxLifetime),
		ConnMaxIdleTime:    firstPositiveDuration(cfg.DBConnMaxIdleTime, envDuration("DB_CONN_MAX_IDLE_TIME"), defaultConnMaxIdleTime),
		StatementTimeoutMS: firstPositiveInt(cfg.DBStatementTimeoutMS, envInt("DB_STATEMENT_TIMEOUT_MS"), defaultStatementTimeoutMS),
		LockTimeoutMS:      firstPositiveInt(cfg.DBLockTimeoutMS, envInt("DB_LOCK_TIMEOUT_MS"), defaultLockTimeoutMS),
		IdleInTxTimeoutMS:  firstPositiveInt(cfg.DBIdleInTxTimeoutMS, envInt("DB_IDLE_IN_TX_TIMEOUT_MS"), defaultIdleInTxTimeoutMS),
	})
}

func normalizePoolConfig(in PoolConfig) PoolConfig {
	out := in
	if out.MaxOpenConns <= 0 {
		out.MaxOpenConns = defaultMaxOpenConns
	}
	if out.MaxIdleConns <= 0 {
		out.MaxIdleConns = defaultMaxIdleConns
	}
	if out.MaxIdleConns > out.MaxOpenConns {
		out.MaxIdleConns = out.MaxOpenConns
	}
	if out.ConnMaxLifetime <= 0 {
		out.ConnMaxLifetime = defaultConnMaxLifetime
	}
	if out.ConnMaxIdleTime <= 0 {
		out.ConnMaxIdleTime = defaultConnMaxIdleTime
	}
	if out.ConnMaxIdleTime > out.ConnMaxLifetime {
		out.ConnMaxIdleTime = out.ConnMaxLifetime
	}
	if out.StatementTimeoutMS <= 0 {
		out.StatementTimeoutMS = defaultStatementTimeoutMS
	}
	if out.LockTimeoutMS <= 0 {
		out.LockTimeoutMS = defaultLockTimeoutMS
	}
	if out.IdleInTxTimeoutMS <= 0 {
		out.IdleInTxTimeoutMS = defaultIdleInTxTimeoutMS
	}
	return out
}

// ConfigurePool 将连接池上限与生命周期策略应用到已打开的 GORM 实例底层 *sql.DB。
func ConfigurePool(db *gorm.DB, poolCfg PoolConfig) error {
	if db == nil {
		return fmt.Errorf("数据库连接不能为空")
	}
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	cfg := normalizePoolConfig(poolCfg)
	sqlDB.SetMaxOpenConns(cfg.MaxOpenConns)
	sqlDB.SetMaxIdleConns(cfg.MaxIdleConns)
	sqlDB.SetConnMaxLifetime(cfg.ConnMaxLifetime)
	sqlDB.SetConnMaxIdleTime(cfg.ConnMaxIdleTime)
	return nil
}

// injectPostgresSessionTimeouts 为 PostgreSQL DSN 补齐默认会话级超时运行参数。
// 若调用方已在 DSN（含 query/kv 参数或 options=-c）中显式声明对应参数，则保持调用方值不被覆盖。
func injectPostgresSessionTimeouts(dsn string, poolCfg PoolConfig) (string, error) {
	cfg := normalizePoolConfig(poolCfg)
	parsed, err := pgx.ParseConfig(dsn)
	if err != nil {
		return "", err
	}

	defaults := []struct {
		key string
		val string
	}{
		{key: "statement_timeout", val: strconv.Itoa(cfg.StatementTimeoutMS)},
		{key: "lock_timeout", val: strconv.Itoa(cfg.LockTimeoutMS)},
		{key: "idle_in_transaction_session_timeout", val: strconv.Itoa(cfg.IdleInTxTimeoutMS)},
	}

	var missing []string
	for _, item := range defaults {
		if hasRuntimeParam(parsed.RuntimeParams, item.key) {
			continue
		}
		missing = append(missing, item.key+"="+item.val)
	}
	if len(missing) == 0 {
		return dsn, nil
	}

	lower := strings.ToLower(strings.TrimSpace(dsn))
	if strings.HasPrefix(lower, "postgres://") || strings.HasPrefix(lower, "postgresql://") {
		return appendURIQueryParams(dsn, missing), nil
	}
	return strings.TrimSpace(dsn) + " " + strings.Join(missing, " "), nil
}

// hasRuntimeParam 检查 pgx 解析出的 RuntimeParams（以及 options 中的 -c/-- 声明）是否已显式指定目标参数。
func hasRuntimeParam(params map[string]string, target string) bool {
	if len(params) == 0 {
		return false
	}
	lowerTarget := strings.ToLower(target)
	for k, v := range params {
		if strings.EqualFold(strings.TrimSpace(k), lowerTarget) && strings.TrimSpace(v) != "" {
			return true
		}
	}
	for k, v := range params {
		if !strings.EqualFold(strings.TrimSpace(k), "options") {
			continue
		}
		lowerOpts := strings.ToLower(v)
		if strings.Contains(lowerOpts, lowerTarget+"=") || strings.Contains(lowerOpts, lowerTarget+" ") {
			return true
		}
	}
	return false
}

// appendURIQueryParams 在不重写原有 userinfo/path/query 编码的前提下，安全向 URI 格式 DSN 追加纯 ASCII 参数。
func appendURIQueryParams(dsn string, pairs []string) string {
	joined := strings.Join(pairs, "&")
	base := dsn
	fragment := ""
	if idx := strings.IndexByte(dsn, '#'); idx >= 0 {
		base = dsn[:idx]
		fragment = dsn[idx:]
	}
	sep := "?"
	if strings.Contains(base, "?") {
		if strings.HasSuffix(base, "?") || strings.HasSuffix(base, "&") {
			sep = ""
		} else {
			sep = "&"
		}
	}
	return base + sep + joined + fragment
}

func firstPositiveInt(values ...int) int {
	for _, v := range values {
		if v > 0 {
			return v
		}
	}
	return 0
}

func firstPositiveDuration(values ...time.Duration) time.Duration {
	for _, v := range values {
		if v > 0 {
			return v
		}
	}
	return 0
}

func envInt(name string) int {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return 0
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		return 0
	}
	return value
}

func envDuration(name string) time.Duration {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return 0
	}
	value, err := time.ParseDuration(raw)
	if err != nil || value <= 0 {
		return 0
	}
	return value
}
