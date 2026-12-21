package observability

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	dto "github.com/prometheus/client_model/go"
)

// Metrics 持有本进程独立的 Prometheus 注册表与核心指标集合。
// 使用实例注册表而不是 prometheus 全局默认注册表，避免测试或多实例互相污染。
type Metrics struct {
	Registry *prometheus.Registry

	HTTPRequestsTotal   *prometheus.CounterVec
	HTTPRequestDuration *prometheus.HistogramVec
	HTTPInflight        prometheus.Gauge

	WorkersActive          *prometheus.GaugeVec
	WorkerTasksTotal       *prometheus.CounterVec
	WorkerTaskDuration     *prometheus.HistogramVec
	TaskStateTransitions   *prometheus.CounterVec
	StorageOperations      *prometheus.CounterVec
	StorageJobBacklog      *prometheus.GaugeVec
	APILogDrops            *prometheus.CounterVec
	PluginReloads          *prometheus.CounterVec
	ReadinessCheckFailures *prometheus.CounterVec
	DBPingFailures         *prometheus.CounterVec

	TaskCreateResults    *prometheus.CounterVec
	BillingReviewActions *prometheus.CounterVec
	TaskCleanupResults   *prometheus.CounterVec
	WorkerPendingItems   *prometheus.GaugeVec
}

// NewMetrics 构造指标集合，并注册 Go 运行时与进程指标。
func NewMetrics() *Metrics {
	registry := prometheus.NewRegistry()
	registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)

	metrics := &Metrics{
		Registry: registry,
		HTTPRequestsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "HTTP 请求总数，按方法、路由模板与状态码统计。",
		}, []string{"method", "route", "status"}),
		HTTPRequestDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "HTTP 请求耗时分布。",
			Buckets: prometheus.DefBuckets,
		}, []string{"method", "route", "status"}),
		HTTPInflight: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "http_inflight_requests",
			Help: "当前处理中的 HTTP 请求数。",
		}),
		WorkersActive: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "worker_running",
			Help: "worker 当前是否运行（1 运行，0 退出）。",
		}, []string{"worker"}),
		WorkerTasksTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "worker_tasks_total",
			Help: "worker 处理任务计数。",
		}, []string{"worker", "result"}),
		WorkerTaskDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "worker_task_duration_seconds",
			Help:    "worker 单次处理耗时。",
			Buckets: prometheus.DefBuckets,
		}, []string{"worker"}),
		TaskStateTransitions: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "task_state_transitions_total",
			Help: "任务状态迁移计数。",
		}, []string{"type", "from", "to"}),
		StorageOperations: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "storage_operations_total",
			Help: "存储操作计数。",
		}, []string{"provider", "operation", "result"}),
		StorageJobBacklog: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "storage_job_backlog",
			Help: "存储后台任务积压数量。",
		}, []string{"kind", "status"}),
		APILogDrops: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "api_log_drops_total",
			Help: "API 请求日志丢弃计数。",
		}, []string{"reason"}),
		PluginReloads: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "plugin_reload_total",
			Help: "插件运行时重载计数。",
		}, []string{"result"}),
		ReadinessCheckFailures: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "readiness_check_failures_total",
			Help: "就绪检查失败计数。",
		}, []string{"check"}),
		DBPingFailures: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "db_ping_failures_total",
			Help: "数据库连通性检查失败计数。",
		}, []string{"database"}),
		TaskCreateResults: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "task_create_results_total",
			Help: "任务创建结果计数。",
		}, []string{"result"}),
		BillingReviewActions: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "billing_review_actions_total",
			Help: "账单人工核查与审核动作计数。",
		}, []string{"action", "outcome"}),
		TaskCleanupResults: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "task_cleanup_results_total",
			Help: "任务正文与资源清理结果计数。",
		}, []string{"kind", "result"}),
		WorkerPendingItems: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "worker_pending_items",
			Help: "worker 本轮已查询到的待处理候选数量。",
		}, []string{"queue"}),
	}
	registry.MustRegister(
		metrics.HTTPRequestsTotal,
		metrics.HTTPRequestDuration,
		metrics.HTTPInflight,
		metrics.WorkersActive,
		metrics.WorkerTasksTotal,
		metrics.WorkerTaskDuration,
		metrics.TaskStateTransitions,
		metrics.StorageOperations,
		metrics.StorageJobBacklog,
		metrics.APILogDrops,
		metrics.PluginReloads,
		metrics.ReadinessCheckFailures,
		metrics.DBPingFailures,
		metrics.TaskCreateResults,
		metrics.BillingReviewActions,
		metrics.TaskCleanupResults,
		metrics.WorkerPendingItems,
	)
	return metrics
}

// IncTaskCreateResult 记录任务创建结果；metrics 为空时忽略。
func (m *Metrics) IncTaskCreateResult(result string) {
	if m == nil || m.TaskCreateResults == nil {
		return
	}
	m.TaskCreateResults.WithLabelValues(result).Inc()
}

// IncBillingReviewAction 记录账单人工动作结果；metrics 为空时忽略。
func (m *Metrics) IncBillingReviewAction(action, outcome string) {
	if m == nil || m.BillingReviewActions == nil {
		return
	}
	m.BillingReviewActions.WithLabelValues(action, outcome).Inc()
}

// IncTaskCleanupResult 记录任务正文或资源清理结果；metrics 为空时忽略。
func (m *Metrics) IncTaskCleanupResult(kind, result string) {
	if m == nil || m.TaskCleanupResults == nil {
		return
	}
	m.TaskCleanupResults.WithLabelValues(kind, result).Inc()
}

// SetWorkerPendingItems 记录 worker 本轮候选数量；metrics 为空时忽略。
func (m *Metrics) SetWorkerPendingItems(queue string, n int) {
	if m == nil || m.WorkerPendingItems == nil {
		return
	}
	m.WorkerPendingItems.WithLabelValues(queue).Set(float64(n))
}

// SampleValue 读取指定指标的样本值（counter/gauge），供测试与诊断断言真实采集结果。
func (m *Metrics) SampleValue(name string, labels map[string]string) float64 {
	if m == nil || m.Registry == nil {
		return 0
	}
	families, err := m.Registry.Gather()
	if err != nil {
		return 0
	}
	for _, family := range families {
		if family.GetName() != name {
			continue
		}
		for _, metric := range family.GetMetric() {
			if !metricLabelsMatch(metric, labels) {
				continue
			}
			switch family.GetType() {
			case dto.MetricType_COUNTER:
				return metric.GetCounter().GetValue()
			case dto.MetricType_GAUGE:
				return metric.GetGauge().GetValue()
			}
		}
	}
	return 0
}

func metricLabelsMatch(metric *dto.Metric, want map[string]string) bool {
	if len(want) == 0 {
		return len(metric.GetLabel()) == 0
	}
	matched := 0
	for _, pair := range metric.GetLabel() {
		value, ok := want[pair.GetName()]
		if !ok || value != pair.GetValue() {
			return false
		}
		matched++
	}
	return matched == len(want)
}

// MetricsHandler 返回 /metrics 处理函数；配置了 token 时要求 Bearer 鉴权。// 使用常量时间比较避免 token 被计时攻击逐字节猜测。
func MetricsHandler(metrics *Metrics, token string) gin.HandlerFunc {
	if metrics == nil || metrics.Registry == nil {
		return func(c *gin.Context) {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "metrics_unavailable"})
		}
	}
	handler := promhttp.HandlerFor(metrics.Registry, promhttp.HandlerOpts{})
	token = strings.TrimSpace(token)
	return func(c *gin.Context) {
		if token != "" {
			header := strings.TrimSpace(c.GetHeader("Authorization"))
			const prefix = "Bearer "
			if !strings.HasPrefix(header, prefix) ||
				subtle.ConstantTimeCompare([]byte(strings.TrimSpace(strings.TrimPrefix(header, prefix))), []byte(token)) != 1 {
				c.Header("WWW-Authenticate", `Bearer realm="metrics"`)
				c.AbortWithStatus(http.StatusUnauthorized)
				return
			}
		}
		handler.ServeHTTP(c.Writer, c.Request)
	}
}
