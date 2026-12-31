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

	HTTPRequestsTotal    *prometheus.CounterVec
	HTTPRequestDuration  *prometheus.HistogramVec
	HTTPInflight         prometheus.Gauge
	HTTPRateLimitedTotal *prometheus.CounterVec

	PaymentAnomaliesOpen    prometheus.Gauge
	BillingOrdersUncertain  prometheus.Gauge
	WSActiveConnections     prometheus.Gauge
	AgentRunnerUp           prometheus.Gauge
	StorageCapacityExceeded prometheus.Gauge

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
	GoroutinePanics        *prometheus.CounterVec

	TaskCreateResults    *prometheus.CounterVec
	BillingReviewActions *prometheus.CounterVec
	TaskCleanupResults   *prometheus.CounterVec
	WorkerPendingItems   *prometheus.GaugeVec

	ChannelCircuitTrips  *prometheus.CounterVec
	ChannelKeyEvents     *prometheus.CounterVec
	ChannelMonitorRuns   *prometheus.CounterVec
	GenerationModeration *prometheus.CounterVec

	AgentRuns             *prometheus.CounterVec
	AgentRunsActive       *prometheus.GaugeVec
	AgentRunTransitions   *prometheus.CounterVec
	AgentToolCalls        *prometheus.CounterVec
	AgentNodeStarts       *prometheus.CounterVec
	AgentRecoveryRuns     *prometheus.CounterVec
	AgentCleanup          *prometheus.CounterVec
	AgentLeaseTakeovers   *prometheus.CounterVec
	AgentBridgeRequests   *prometheus.HistogramVec
	AgentSSEConnections   prometheus.Gauge
	AgentBudgetRejections *prometheus.CounterVec

	AgentToolPolicyReadFailures *prometheus.CounterVec
	AgentToolPolicyRejections   *prometheus.CounterVec
	AgentToolPolicyConflicts    prometheus.Counter

	AgentMemoryActions *prometheus.CounterVec

	AgentToolOutcomes      *prometheus.CounterVec
	AgentToolErrorClasses  *prometheus.CounterVec
	AgentToolCorrections   *prometheus.CounterVec
	AgentToolReplays       *prometheus.CounterVec
	AgentWaitings          *prometheus.CounterVec
	AgentApprovalDecisions *prometheus.CounterVec
	AgentRecoveryConflicts *prometheus.CounterVec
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
		HTTPRateLimitedTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "mfncanvas_http_rate_limited_total",
			Help: "HTTP 429 限流拒绝计数，按限流规则名统计。",
		}, []string{"rule"}),
		PaymentAnomaliesOpen: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "mfncanvas_payment_anomalies_open",
			Help: "当前待人工处理的支付异常数量。",
		}),
		BillingOrdersUncertain: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "mfncanvas_billing_orders_uncertain",
			Help: "当前待人工核对的 uncertain 计费账单数量。",
		}),
		WSActiveConnections: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "mfncanvas_ws_active_connections",
			Help: "当前活跃的 WebSocket 实时连接数量。",
		}),
		AgentRunnerUp: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "mfncanvas_agent_runner_up",
			Help: "独立 Agent Runner 后台探活状态（1 可用，0 不可用）。",
		}),
		StorageCapacityExceeded: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "mfncanvas_storage_capacity_exceeded",
			Help: "启用中的对象存储是否存在容量超限告警（1 告警，0 正常）。",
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
		GoroutinePanics: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "mfncanvas_goroutine_panics_total",
			Help: "后台协程 panic 捕获计数（按白名单组件归一）。",
		}, []string{"component"}),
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
		ChannelCircuitTrips: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "mfncanvas_channel_circuit_trips_total",
			Help: "渠道与密钥熔断触发计数（按作用域与原因低基数统计）。",
		}, []string{"scope", "reason"}),
		ChannelKeyEvents: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "mfncanvas_channel_key_events_total",
			Help: "渠道多 Key 池生命周期与切线事件计数（按低基数事件类型统计）。",
		}, []string{"event"}),
		ChannelMonitorRuns: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "mfncanvas_channel_monitor_runs_total",
			Help: "渠道自动巡检与被动探活执行计数（按模式与结果统计）。",
		}, []string{"mode", "result"}),
		GenerationModeration: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "mfncanvas_generation_moderation_total",
			Help: "生成前置内容合规审核执行计数（按审核层级与结论统计）。",
		}, []string{"layer", "outcome"}),
		AgentRuns: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "agent_runs_total",
			Help: "Agent Run 进入各生命周期状态计数。",
		}, []string{"status"}),
		AgentRunsActive: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "agent_runs_active",
			Help: "当前非终态 Agent Run 数量（按 queued/running 状态，恢复扫描刷新）。",
		}, []string{"status"}),
		AgentRunTransitions: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "agent_run_transitions_total",
			Help: "Agent Run 状态迁移计数。",
		}, []string{"status"}),
		AgentToolCalls: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "agent_tool_calls_total",
			Help: "Agent 服务端工具调用计数。",
		}, []string{"tool", "result"}),
		AgentNodeStarts: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "agent_node_starts_total",
			Help: "Agent Node 子进程启动与退出计数。",
		}, []string{"result", "reason"}),
		AgentRecoveryRuns: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "agent_recovery_runs_total",
			Help: "Agent 恢复 worker 扫描与接管计数。",
		}, []string{"result"}),
		AgentCleanup: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "agent_cleanup_runs_total",
			Help: "Agent 数据保留清理计数。",
		}, []string{"result"}),
		AgentLeaseTakeovers: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "agent_lease_takeovers_total",
			Help: "Agent Run 租约抢占/接管计数。",
		}, []string{"result"}),
		AgentBridgeRequests: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "agent_bridge_request_duration_seconds",
			Help:    "Agent Bridge 内部 HTTP 请求耗时。",
			Buckets: prometheus.DefBuckets,
		}, []string{"endpoint", "result"}),
		AgentSSEConnections: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "agent_sse_connections",
			Help: "当前 Agent Run SSE 连接数。",
		}),
		AgentBudgetRejections: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "agent_budget_rejections_total",
			Help: "Agent 预算/步数拒绝计数。",
		}, []string{"kind"}),
		AgentToolPolicyReadFailures: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "agent_tool_policy_read_failures_total",
			Help: "Agent 工具策略读取失败计数。",
		}, []string{"boundary"}),
		AgentToolPolicyRejections: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "agent_tool_policy_rejections_total",
			Help: "Agent 因工具策略/运行条件被拒绝的调用计数。",
		}, []string{"tool", "reason"}),
		AgentToolPolicyConflicts: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "agent_tool_policy_conflicts_total",
			Help: "Agent 工具策略并发保存冲突计数。",
		}),
		AgentMemoryActions: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "agent_memory_actions_total",
			Help: "Agent 长期记忆写入/审批/撤销/快照读取动作计数（不含正文）。",
		}, []string{"action", "result"}),
		AgentToolOutcomes: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "agent_tool_outcomes_total",
			Help: "Agent 工具终态/待处理分类计数（pending/completed/failed/deferred）。",
		}, []string{"outcome"}),
		AgentToolErrorClasses: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "agent_tool_error_classes_total",
			Help: "Agent 工具真实失败的错误分类计数（低基数）。",
		}, []string{"class"}),
		AgentToolCorrections: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "agent_tool_corrections_total",
			Help: "Agent 有界自动纠正状态计数（correcting/resolved/exhausted）。",
		}, []string{"status"}),
		AgentToolReplays: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "agent_tool_replays_total",
			Help: "Agent 工具调用重放/冲突/中断计数。",
		}, []string{"result"}),
		AgentWaitings: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "agent_waitings_total",
			Help: "Agent 审批与表单等待创建/决定/过期/让位计数（不含高基数标签）。",
		}, []string{"kind", "result"}),
		AgentApprovalDecisions: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "agent_approval_decisions_total",
			Help: "Agent 审批决定计数（按自动/人工与决定类型）。",
		}, []string{"actor", "decision"}),
		AgentRecoveryConflicts: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "agent_recovery_conflicts_total",
			Help: "Agent 恢复冲突/历史不明确状态诊断计数。",
		}, []string{"reason"}),
	}
	registry.MustRegister(
		metrics.HTTPRequestsTotal,
		metrics.HTTPRequestDuration,
		metrics.HTTPInflight,
		metrics.HTTPRateLimitedTotal,
		metrics.PaymentAnomaliesOpen,
		metrics.BillingOrdersUncertain,
		metrics.WSActiveConnections,
		metrics.AgentRunnerUp,
		metrics.StorageCapacityExceeded,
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
		metrics.GoroutinePanics,
		metrics.TaskCreateResults,
		metrics.BillingReviewActions,
		metrics.TaskCleanupResults,
		metrics.WorkerPendingItems,
		metrics.ChannelCircuitTrips,
		metrics.ChannelKeyEvents,
		metrics.ChannelMonitorRuns,
		metrics.GenerationModeration,
		metrics.AgentRuns,
		metrics.AgentRunsActive,
		metrics.AgentRunTransitions,
		metrics.AgentToolCalls,
		metrics.AgentNodeStarts,
		metrics.AgentRecoveryRuns,
		metrics.AgentCleanup,
		metrics.AgentLeaseTakeovers,
		metrics.AgentBridgeRequests,
		metrics.AgentSSEConnections,
		metrics.AgentBudgetRejections,
		metrics.AgentToolPolicyReadFailures,
		metrics.AgentToolPolicyRejections,
		metrics.AgentToolPolicyConflicts,
		metrics.AgentMemoryActions,
		metrics.AgentToolOutcomes,
		metrics.AgentToolErrorClasses,
		metrics.AgentToolCorrections,
		metrics.AgentToolReplays,
		metrics.AgentWaitings,
		metrics.AgentApprovalDecisions,
		metrics.AgentRecoveryConflicts,
	)
	defaultMetrics.Store(metrics)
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

// IncGoroutinePanic 记录后台协程 panic 次数（component 经白名单归一，防止高基数）；metrics 为空时忽略。
func (m *Metrics) IncGoroutinePanic(component string) {
	if m == nil || m.GoroutinePanics == nil {
		return
	}
	m.GoroutinePanics.WithLabelValues(normalizePanicComponent(component)).Inc()
}

// IncHTTPRateLimited 记录一次 HTTP 429 限流拒绝；metrics 为空时忽略。
func (m *Metrics) IncHTTPRateLimited(rule string) {
	if m == nil || m.HTTPRateLimitedTotal == nil {
		return
	}
	rule = strings.TrimSpace(rule)
	if rule == "" {
		rule = "unknown"
	}
	m.HTTPRateLimitedTotal.WithLabelValues(rule).Inc()
}

// SetAgentRunnerUp 更新独立 Agent Runner 的后台探活状态指标（1/0）。
func (m *Metrics) SetAgentRunnerUp(up bool) {
	if m == nil || m.AgentRunnerUp == nil {
		return
	}
	if up {
		m.AgentRunnerUp.Set(1)
		return
	}
	m.AgentRunnerUp.Set(0)
}

// SetStorageCapacityExceeded 更新对象存储容量超限告警状态指标（1/0）。
func (m *Metrics) SetStorageCapacityExceeded(exceeded bool) {
	if m == nil || m.StorageCapacityExceeded == nil {
		return
	}
	if exceeded {
		m.StorageCapacityExceeded.Set(1)
		return
	}
	m.StorageCapacityExceeded.Set(0)
}

// ObserveWSConnectionDelta 增减当前活跃 WebSocket 连接数指标；metrics 为空时忽略。
func (m *Metrics) ObserveWSConnectionDelta(delta int) {
	if m == nil || m.WSActiveConnections == nil || delta == 0 {
		return
	}
	m.WSActiveConnections.Add(float64(delta))
}

func normalizeMetricLabel(raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "unknown"
	}
	return v
}

// IncChannelCircuitTrip 记录一次渠道或密钥熔断触发事件（scope/reason 低基数）；metrics 为空时忽略。
func (m *Metrics) IncChannelCircuitTrip(scope, reason string) {
	if m == nil || m.ChannelCircuitTrips == nil {
		return
	}
	m.ChannelCircuitTrips.WithLabelValues(normalizeMetricLabel(scope), normalizeMetricLabel(reason)).Inc()
}

// IncChannelKeyEvent 记录一次渠道多 Key 池事件（如 failover/auto_disabled/recovered 等）；metrics 为空时忽略。
func (m *Metrics) IncChannelKeyEvent(event string) {
	if m == nil || m.ChannelKeyEvents == nil {
		return
	}
	m.ChannelKeyEvents.WithLabelValues(normalizeMetricLabel(event)).Inc()
}

// IncChannelMonitorRun 记录一次渠道自动巡检或被动探活执行结果；metrics 为空时忽略。
func (m *Metrics) IncChannelMonitorRun(mode, result string) {
	if m == nil || m.ChannelMonitorRuns == nil {
		return
	}
	m.ChannelMonitorRuns.WithLabelValues(normalizeMetricLabel(mode), normalizeMetricLabel(result)).Inc()
}

// IncGenerationModeration 记录一次生成前置内容合规审核执行结果；metrics 为空时忽略。
func (m *Metrics) IncGenerationModeration(layer, outcome string) {
	if m == nil || m.GenerationModeration == nil {
		return
	}
	m.GenerationModeration.WithLabelValues(normalizeMetricLabel(layer), normalizeMetricLabel(outcome)).Inc()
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
