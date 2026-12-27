package observability

import (
	"database/sql"

	"github.com/prometheus/client_golang/prometheus"
)

// RedisPoolStats 是 Redis 连接池观测指标的纯数据结构，避免 observability 耦合具体 Redis 管理器实现。
type RedisPoolStats struct {
	Hits       uint32
	Misses     uint32
	Timeouts   uint32
	TotalConns uint32
	IdleConns  uint32
}

type dbStatsCollector struct {
	statsFn      func() sql.DBStats
	openDesc     *prometheus.Desc
	inUseDesc    *prometheus.Desc
	idleDesc     *prometheus.Desc
	waitCount    *prometheus.Desc
	waitDuration *prometheus.Desc
}

func (c *dbStatsCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.openDesc
	ch <- c.inUseDesc
	ch <- c.idleDesc
	ch <- c.waitCount
	ch <- c.waitDuration
}

func (c *dbStatsCollector) Collect(ch chan<- prometheus.Metric) {
	if c == nil || c.statsFn == nil {
		return
	}
	stats := c.statsFn()
	ch <- prometheus.MustNewConstMetric(c.openDesc, prometheus.GaugeValue, float64(stats.OpenConnections))
	ch <- prometheus.MustNewConstMetric(c.inUseDesc, prometheus.GaugeValue, float64(stats.InUse))
	ch <- prometheus.MustNewConstMetric(c.idleDesc, prometheus.GaugeValue, float64(stats.Idle))
	ch <- prometheus.MustNewConstMetric(c.waitCount, prometheus.CounterValue, float64(stats.WaitCount))
	ch <- prometheus.MustNewConstMetric(c.waitDuration, prometheus.CounterValue, stats.WaitDuration.Seconds())
}

// RegisterDBStatsCollector 向当前指标注册表注册 PostgreSQL sql.DB 连接池实时采样采集器。
func (m *Metrics) RegisterDBStatsCollector(db *sql.DB) error {
	if m == nil || m.Registry == nil || db == nil {
		return nil
	}
	return m.RegisterDBStatsFunc(db.Stats)
}

// RegisterDBStatsFunc 允许通过回调注册数据库连接池采样采集器（便于生产与单元测试复用）。
func (m *Metrics) RegisterDBStatsFunc(statsFn func() sql.DBStats) error {
	if m == nil || m.Registry == nil || statsFn == nil {
		return nil
	}
	return m.Registry.Register(&dbStatsCollector{
		statsFn:      statsFn,
		openDesc:     prometheus.NewDesc("mfncanvas_db_pool_open_connections", "数据库连接池当前已打开连接数。", nil, nil),
		inUseDesc:    prometheus.NewDesc("mfncanvas_db_pool_in_use_connections", "数据库连接池当前使用中连接数。", nil, nil),
		idleDesc:     prometheus.NewDesc("mfncanvas_db_pool_idle_connections", "数据库连接池当前空闲连接数。", nil, nil),
		waitCount:    prometheus.NewDesc("mfncanvas_db_pool_wait_count_total", "数据库连接池累计等待获取连接次数。", nil, nil),
		waitDuration: prometheus.NewDesc("mfncanvas_db_pool_wait_duration_seconds_total", "数据库连接池累计等待获取连接耗时（秒）。", nil, nil),
	})
}

type redisPoolStatsCollector struct {
	statsFn    func() *RedisPoolStats
	hitsDesc   *prometheus.Desc
	missesDesc *prometheus.Desc
	timeouts   *prometheus.Desc
	totalConns *prometheus.Desc
	idleConns  *prometheus.Desc
}

func (c *redisPoolStatsCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.hitsDesc
	ch <- c.missesDesc
	ch <- c.timeouts
	ch <- c.totalConns
	ch <- c.idleConns
}

func (c *redisPoolStatsCollector) Collect(ch chan<- prometheus.Metric) {
	if c == nil || c.statsFn == nil {
		return
	}
	stats := c.statsFn()
	if stats == nil {
		return
	}
	ch <- prometheus.MustNewConstMetric(c.hitsDesc, prometheus.CounterValue, float64(stats.Hits))
	ch <- prometheus.MustNewConstMetric(c.missesDesc, prometheus.CounterValue, float64(stats.Misses))
	ch <- prometheus.MustNewConstMetric(c.timeouts, prometheus.CounterValue, float64(stats.Timeouts))
	ch <- prometheus.MustNewConstMetric(c.totalConns, prometheus.GaugeValue, float64(stats.TotalConns))
	ch <- prometheus.MustNewConstMetric(c.idleConns, prometheus.GaugeValue, float64(stats.IdleConns))
}

// RegisterRedisPoolStatsCollector 向当前指标注册表注册 Redis 连接池实时采样采集器。
func (m *Metrics) RegisterRedisPoolStatsCollector(statsFn func() *RedisPoolStats) error {
	if m == nil || m.Registry == nil || statsFn == nil {
		return nil
	}
	return m.Registry.Register(&redisPoolStatsCollector{
		statsFn:    statsFn,
		hitsDesc:   prometheus.NewDesc("mfncanvas_redis_pool_hits_total", "Redis 连接池命中空闲连接累计次数。", nil, nil),
		missesDesc: prometheus.NewDesc("mfncanvas_redis_pool_misses_total", "Redis 连接池未命中空闲连接累计次数。", nil, nil),
		timeouts:   prometheus.NewDesc("mfncanvas_redis_pool_timeouts_total", "Redis 连接池等待连接超时累计次数。", nil, nil),
		totalConns: prometheus.NewDesc("mfncanvas_redis_pool_total_conns", "Redis 连接池当前总连接数。", nil, nil),
		idleConns:  prometheus.NewDesc("mfncanvas_redis_pool_idle_conns", "Redis 连接池当前空闲连接数。", nil, nil),
	})
}
