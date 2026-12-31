package observability

import (
	"fmt"
	"log/slog"
	"runtime/debug"
	"strings"
	"sync/atomic"
)

// archtest:immutable defaultMetrics 是进程启动期 NewMetrics() 绑定的指标哨兵指针，
// 供无 *Metrics 依赖的后台协程 RecoverGoroutine 递增 mfncanvas_goroutine_panics_total；
// 运行期只读不改，测试可通过独立的 Metrics 实例 + RecoverGoroutineWith 隔离断言。
var defaultMetrics atomic.Pointer[Metrics]

// NormalizePanicComponent 将组件名归一至固定低基数白名单，防止动态字符串污染 Prometheus 指标基数。
func NormalizePanicComponent(component string) string {
	switch strings.ToLower(strings.TrimSpace(component)) {
	case "health_readyz":
		return "health_readyz"
	case "lifecycle_worker":
		return "lifecycle_worker"
	case "lifecycle_task":
		return "lifecycle_task"
	case "generation_runtime":
		return "generation_runtime"
	case "generation_text_stream":
		return "generation_text_stream"
	case "canvas_realtime":
		return "canvas_realtime"
	case "canvas_realtime_reader":
		return "canvas_realtime_reader"
	case "payment_worker":
		return "payment_worker"
	case "sms_worker":
		return "sms_worker"
	case "agent_coordinator":
		return "agent_coordinator"
	case "agent_bridge":
		return "agent_bridge"
	case "agent_lease_heartbeat", "agent-lease-heartbeat":
		return "agent_lease_heartbeat"
	case "agent_event_pubsub":
		return "agent_event_pubsub"
	case "agent_media_waiter":
		return "agent_media_waiter"
	case "agent_mediabatch_runner":
		return "agent_mediabatch_runner"
	case "agent_runtime_drain":
		return "agent_runtime_drain"
	case "bridge_wss_reader":
		return "bridge_wss_reader"
	case "logs_cleanup":
		return "logs_cleanup"
	case "storage_worker":
		return "storage_worker"
	case "workflow_worker":
		return "workflow_worker"
	case "channel_monitor":
		return "channel_monitor"
	case "channel_key_probe":
		return "channel_key_probe"
	default:
		return "other"
	}
}

func normalizePanicComponent(component string) string {
	return NormalizePanicComponent(component)
}

// RecoverGoroutine 捕获后台协程未处理 panic，记录脱敏堆栈到 slog.Error、递增 Prometheus 指标并调用可选回调。
// 必须直接与 defer 搭配使用：defer observability.RecoverGoroutine("component", onPanic)。
func RecoverGoroutine(component string, onPanic func(recovered any)) {
	if recovered := recover(); recovered != nil {
		handleGoroutinePanic(slog.Default(), defaultMetrics.Load(), component, recovered, onPanic)
	}
}

// RecoverGoroutineWith 允许已持有独立 logger/metrics 实例的底层组件（如 Health、Lifecycle）
// 将 panic 日志与指标精准上报到自身实例，便于多实例与并行测试严格隔离。
// 必须直接与 defer 搭配使用。
func RecoverGoroutineWith(logger *slog.Logger, metrics *Metrics, component string, onPanic func(recovered any)) {
	if recovered := recover(); recovered != nil {
		handleGoroutinePanic(logger, metrics, component, recovered, onPanic)
	}
}

func handleGoroutinePanic(logger *slog.Logger, metrics *Metrics, component string, recovered any, onPanic func(recovered any)) {
	if logger == nil {
		logger = slog.Default()
	}
	if metrics == nil {
		metrics = defaultMetrics.Load()
	}
	normalized := normalizePanicComponent(component)
	metrics.IncGoroutinePanic(normalized)
	logger.Error("goroutine panic recovered",
		"component", normalized,
		"panic", RedactString(fmt.Sprint(recovered)),
		"stack", RedactString(string(debug.Stack())),
	)
	if onPanic != nil {
		onPanic(recovered)
	}
}
