package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/agent/application/prompting"
	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/platform/database"
)

func perfAgentPercentile(samples []time.Duration, p float64) time.Duration {
	if len(samples) == 0 {
		return 0
	}
	ordered := append([]time.Duration(nil), samples...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i] < ordered[j] })
	index := int(float64(len(ordered))*p+0.999999) - 1
	if index < 0 {
		index = 0
	}
	if index >= len(ordered) {
		index = len(ordered) - 1
	}
	return ordered[index]
}

func perfAgentLatency(samples []time.Duration) (p50, p95, max time.Duration) {
	for _, sample := range samples {
		if sample > max {
			max = sample
		}
	}
	return perfAgentPercentile(samples, 0.50), perfAgentPercentile(samples, 0.95), max
}

type perfAgentExplainMetrics struct {
	ExecutionMs float64
	PlanningMs  float64
	RootRows    float64
	RowsRemoved float64
	SharedHit   float64
	SharedRead  float64
	NodeTypes   []string
	IndexNames  []string
}

func explainAnalyzePerfAgent(t *testing.T, db *gorm.DB, sqlText string, args ...any) perfAgentExplainMetrics {
	t.Helper()
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("perf explain db handle: %v", err)
	}
	rows, err := sqlDB.QueryContext(context.Background(), "EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) "+sqlText, args...)
	if err != nil {
		t.Fatalf("perf explain analyze: %v", err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatal("perf explain analyze returned no rows")
	}
	var raw []byte
	if err := rows.Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	var entries []map[string]any
	if err := json.Unmarshal(raw, &entries); err != nil || len(entries) == 0 {
		t.Fatalf("parse perf explain json: %v raw=%s", err, string(raw))
	}
	entry := entries[0]
	out := perfAgentExplainMetrics{}
	out.ExecutionMs, _ = entry["Execution Time"].(float64)
	out.PlanningMs, _ = entry["Planning Time"].(float64)
	plan, _ := entry["Plan"].(map[string]any)
	number := func(node map[string]any, key string) float64 {
		value, _ := node[key].(float64)
		return value
	}
	out.RootRows = number(plan, "Actual Rows")
	out.SharedHit = number(plan, "Shared Hit Blocks")
	out.SharedRead = number(plan, "Shared Read Blocks")
	var walk func(node map[string]any)
	walk = func(node map[string]any) {
		if node == nil {
			return
		}
		if nodeType, _ := node["Node Type"].(string); nodeType != "" {
			out.NodeTypes = append(out.NodeTypes, nodeType)
			if indexName, _ := node["Index Name"].(string); indexName != "" {
				out.IndexNames = append(out.IndexNames, indexName)
			}
		}
		out.RowsRemoved += number(node, "Rows Removed by Filter")
		if children, ok := node["Plans"].([]any); ok {
			for _, child := range children {
				if childNode, ok := child.(map[string]any); ok {
					walk(childNode)
				}
			}
		}
	}
	walk(plan)
	return out
}

func perfAgentMem() runtime.MemStats {
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return stats
}

// TestPostgresLongSessionMultiImagePerformanceEvidence 是 G1 对长会话事件拉取与多图输入的 PostgreSQL 证据测试：
// 固定事件量/会话长度/图片数量与重复次数，记录 P50/P95、真实 EXPLAIN ANALYZE 扫描量、查询次数、内存分配与取消后释放。
// 需要 TEST_DATABASE_DSN（隔离 schema，未设置时 skip）。
func TestPostgresLongSessionMultiImagePerformanceEvidence(t *testing.T) {
	dsn := openAgentPostgresTestDSN(t)
	db := openAgentPostgresTestHandle(t, dsn)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	if err := database.Up(ctx, db); err != nil {
		t.Fatalf("migrate postgres schema: %v", err)
	}
	svc := newAgentPostgresTestService(t, db, "pg-perf-agent-instance", Ports{})
	insertActiveRun(t, svc, nil)

	const (
		eventCount      = 3000
		otherRunCount   = 3
		otherRunEvents  = 3000
		pullLimit       = 200
		pullRepeats     = 30
		estimateRepeats = 30
	)
	base := time.Now().UTC()
	seedRunEvents := func(runID string, count int) {
		events := make([]agentdto.AgentRunEvent, 0, count)
		for i := 1; i <= count; i++ {
			events = append(events, agentdto.AgentRunEvent{
				RunID: runID, Sequence: int64(i), Kind: agentdto.EventMessageDelta,
				PayloadJSON: `{"messageId":"m1","delta":"长会话事件"}`, CreatedAt: base.Add(time.Duration(i) * time.Millisecond),
			})
		}
		if err := db.CreateInBatches(&events, 500).Error; err != nil {
			t.Fatalf("seed events for %s: %v", runID, err)
		}
	}
	seedRunEvents(testRunID, eventCount)
	for i := 0; i < otherRunCount; i++ {
		seedRunEvents(fmt.Sprintf("perf-other-run-%02d", i), otherRunEvents)
	}

	var queryCount atomic.Int64
	const queryCallback = "perf_agent_count_events_queries"
	if err := db.Callback().Query().After("gorm:query").Register(queryCallback, func(tx *gorm.DB) {
		if tx.Statement != nil && tx.Statement.Table == "agent_run_events" {
			queryCount.Add(1)
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Callback().Query().Remove(queryCallback) })

	// 阶段 1：长会话事件分页拉取（固定 limit=200）。
	pullMemBefore := perfAgentMem()
	queryCount.Store(0)
	pullDurations := make([]time.Duration, 0, pullRepeats)
	for i := 0; i < pullRepeats; i++ {
		start := time.Now()
		batch, err := svc.store.ListEventsAfter(context.Background(), testRunID, 0, pullLimit)
		elapsed := time.Since(start)
		if err != nil {
			t.Fatalf("pull events: %v", err)
		}
		if len(batch) != pullLimit || batch[0].Sequence != 1 || batch[len(batch)-1].Sequence != pullLimit {
			t.Fatalf("拉取结果异常: len=%d first=%d last=%d", len(batch), batch[0].Sequence, batch[len(batch)-1].Sequence)
		}
		pullDurations = append(pullDurations, elapsed)
	}
	pullQueries := queryCount.Load()
	if pullQueries != pullRepeats {
		t.Fatalf("每次事件拉取应只有 1 次查询: got=%d want=%d", pullQueries, pullRepeats)
	}
	pullMemory := perfAgentMem()
	pullP50, pullP95, pullMax := perfAgentLatency(pullDurations)
	explainPull := explainAnalyzePerfAgent(t, db,
		`SELECT * FROM "agent_run_events" WHERE run_id = $1 AND sequence > $2 ORDER BY sequence ASC LIMIT $3`,
		testRunID, 0, pullLimit)
	if explainPull.RootRows != pullLimit {
		t.Fatalf("事件拉取计划输出行数异常: %+v", explainPull)
	}

	// 阶段 2：长会话 + 多图输入（70 消息/40 图/3 工具定义）的模型输入用量估算。
	sections, messages, tools, responseFormat, expectedCalls, expectedImages := longSessionMultiImageFixture(t)
	counter := &countingTokenCounter{}
	estimateMemBefore := perfAgentMem()
	estimateDurations := make([]time.Duration, 0, estimateRepeats)
	var baselineTokens int64 = -1
	for i := 0; i < estimateRepeats; i++ {
		callsBefore, _ := counter.snapshot()
		start := time.Now()
		estimate := prompting.EstimateModelInputUsage(sections, messages, nil, tools, "auto", responseFormat, counter)
		elapsed := time.Since(start)
		if !estimate.Available {
			t.Fatal("长会话多图输入估算不可用")
		}
		if baselineTokens < 0 {
			baselineTokens = estimate.Tokens
		} else if estimate.Tokens != baselineTokens {
			t.Fatalf("重复估算结果不稳定: got=%d want=%d", estimate.Tokens, baselineTokens)
		}
		callsAfter, _ := counter.snapshot()
		if callsAfter-callsBefore != expectedCalls {
			t.Fatalf("每次估算文本计数调用次数异常: got=%d want=%d", callsAfter-callsBefore, expectedCalls)
		}
		estimateDurations = append(estimateDurations, elapsed)
	}
	estimateMemory := perfAgentMem()
	estimateP50, estimateP95, estimateMax := perfAgentLatency(estimateDurations)
	estimateAllocPerOp := float64(estimateMemory.TotalAlloc-estimateMemBefore.TotalAlloc) / float64(estimateRepeats)
	if estimateAllocPerOp > 32*1024*1024 {
		t.Fatalf("多图输入估算内存分配异常: %.0f bytes/op", estimateAllocPerOp)
	}

	// 阶段 3：取消进行中的事件拉取后释放连接与 goroutine，后续查询与拉取仍可用。
	const cancelCallback = "perf_agent_cancel_events_query"
	var cancelArmed atomic.Bool
	cancelArmed.Store(true)
	entered := make(chan struct{})
	var cancelOnce sync.Once
	if err := db.Callback().Query().After("gorm:query").Register(cancelCallback, func(tx *gorm.DB) {
		if !cancelArmed.Load() || tx.Statement == nil || tx.Statement.Table != "agent_run_events" || tx.Statement.Context == nil {
			return
		}
		cancelOnce.Do(func() {
			close(entered)
			<-tx.Statement.Context.Done()
			_ = tx.AddError(tx.Statement.Context.Err())
		})
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Callback().Query().Remove(cancelCallback) })
	goroutinesBefore := runtime.NumGoroutine()
	cancelCtx, cancelQuery := context.WithCancel(context.Background())
	cancelDone := make(chan error, 1)
	go func() {
		_, err := svc.store.ListEventsAfter(cancelCtx, testRunID, 0, 50)
		cancelDone <- err
	}()
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("取消用例未进入事件查询")
	}
	cancelQuery()
	select {
	case cancelErr := <-cancelDone:
		if cancelErr == nil || (!errors.Is(cancelErr, context.Canceled) && !strings.Contains(strings.ToLower(cancelErr.Error()), "context canceled")) {
			t.Fatalf("取消后查询应返回 context canceled: %v", cancelErr)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("取消后查询未返回")
	}
	cancelArmed.Store(false)
	probe, err := svc.store.ListEventsAfter(context.Background(), testRunID, 0, 10)
	if err != nil || len(probe) != 10 {
		t.Fatalf("取消后后续查询应可用: len=%d err=%v", len(probe), err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && runtime.NumGoroutine() > goroutinesBefore+2 {
		time.Sleep(20 * time.Millisecond)
	}
	if after := runtime.NumGoroutine(); after > goroutinesBefore+2 {
		t.Fatalf("取消后 goroutine 未释放: before=%d after=%d", goroutinesBefore, after)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	var idleInTx int64
	for deadline = time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		_ = sqlDB.QueryRowContext(context.Background(),
			"SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND state = 'idle in transaction'").Scan(&idleInTx)
		if idleInTx == 0 {
			break
		}
	}
	if idleInTx != 0 {
		t.Fatalf("取消后仍存在 idle in transaction: %d", idleInTx)
	}

	t.Logf("G1 PostgreSQL agent evidence:")
	t.Logf("  fixed workload: target_events=%d other_runs=%d other_events/run=%d pull_limit=%d pull_repeats=%d estimate_repeats=%d messages=%d images=%d text_sections=%d",
		eventCount, otherRunCount, otherRunEvents, pullLimit, pullRepeats, estimateRepeats, len(messages), expectedImages, expectedCalls)
	t.Logf("  event pull: n=%d p50=%s p95=%s max=%s queries=%d rows_per_pull=%d alloc_per_pull=%.0f bytes",
		pullRepeats, pullP50, pullP95, pullMax, pullQueries, pullLimit, float64(pullMemory.TotalAlloc-pullMemBefore.TotalAlloc)/float64(pullRepeats))
	t.Logf("  explain event pull: exec=%.3fms plan=%.3fms rows=%.0f removed=%.0f hit=%.0f read=%.0f nodes=%v indexes=%v",
		explainPull.ExecutionMs, explainPull.PlanningMs, explainPull.RootRows, explainPull.RowsRemoved, explainPull.SharedHit, explainPull.SharedRead, explainPull.NodeTypes, explainPull.IndexNames)
	t.Logf("  long-session multi-image estimate: n=%d p50=%s p95=%s max=%s tokens=%d alloc_per_op=%.0f bytes",
		estimateRepeats, estimateP50, estimateP95, estimateMax, baselineTokens, estimateAllocPerOp)
	t.Logf("  cancel release: query_err_canceled=true subsequent_pull_len=%d idle_in_tx=%d goroutines_before=%d after=%d",
		len(probe), idleInTx, goroutinesBefore, runtime.NumGoroutine())
}
