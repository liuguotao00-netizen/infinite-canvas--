package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"mfncanvas/internal/modules/canvas"
	canvasapp "mfncanvas/internal/modules/canvas/application"
	"mfncanvas/internal/modules/canvas/document"
	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvasrepository "mfncanvas/internal/modules/canvas/repository"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	usersmodel "mfncanvas/internal/modules/users/model"
)

// perfSQLCapture 记录 GORM 实际执行的 SQL，用于确定性统计事务内语句/写入/拉取次数与列投影。
type perfSQLCapture struct {
	mu         sync.Mutex
	statements []string
}

func (c *perfSQLCapture) LogMode(logger.LogLevel) logger.Interface { return c }
func (c *perfSQLCapture) Info(context.Context, string, ...any)     {}
func (c *perfSQLCapture) Warn(context.Context, string, ...any)     {}
func (c *perfSQLCapture) Error(context.Context, string, ...any)    {}
func (c *perfSQLCapture) Trace(_ context.Context, _ time.Time, fc func() (string, int64), err error) {
	if err != nil {
		return
	}
	sql, _ := fc()
	c.mu.Lock()
	c.statements = append(c.statements, sql)
	c.mu.Unlock()
}

func (c *perfSQLCapture) reset() {
	c.mu.Lock()
	c.statements = nil
	c.mu.Unlock()
}

func (c *perfSQLCapture) all() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.statements...)
}

func (c *perfSQLCapture) countContains(needle string) int {
	needle = strings.ToLower(needle)
	count := 0
	for _, statement := range c.all() {
		if strings.Contains(strings.ToLower(statement), needle) {
			count++
		}
	}
	return count
}

func (c *perfSQLCapture) countUpdateTable(table string) int {
	table = strings.ToLower(table)
	count := 0
	for _, statement := range c.all() {
		lower := strings.ToLower(strings.TrimSpace(statement))
		if strings.HasPrefix(lower, "update") && strings.Contains(lower, table) {
			count++
		}
	}
	return count
}

func (c *perfSQLCapture) countInsertTable(table string) int {
	table = strings.ToLower(table)
	count := 0
	for _, statement := range c.all() {
		lower := strings.ToLower(strings.TrimSpace(statement))
		if strings.HasPrefix(lower, "insert") && strings.Contains(lower, table) {
			count++
		}
	}
	return count
}

func percentileDuration(samples []time.Duration, p float64) time.Duration {
	if len(samples) == 0 {
		return 0
	}
	ordered := append([]time.Duration(nil), samples...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i] < ordered[j] })
	index := int(math.Ceil(p*float64(len(ordered)))) - 1
	if index < 0 {
		index = 0
	}
	if index >= len(ordered) {
		index = len(ordered) - 1
	}
	return ordered[index]
}

func latencySummary(samples []time.Duration) (p50, p95, max time.Duration) {
	max = 0
	for _, sample := range samples {
		if sample > max {
			max = sample
		}
	}
	return percentileDuration(samples, 0.50), percentileDuration(samples, 0.95), max
}

type lockWaitSampler struct {
	peak     atomic.Int64
	observed atomic.Int64
	samples  atomic.Int64
	stopCh   chan struct{}
	doneCh   chan struct{}
}

// startLockWaitSampler 通过真实 PostgreSQL pg_stat_activity 采样等待锁的连接数，作为真实锁等待证据（非合成数据）。
func startLockWaitSampler(store *gorm.DB) *lockWaitSampler {
	sampler := &lockWaitSampler{stopCh: make(chan struct{}), doneCh: make(chan struct{})}
	sqlDB, err := store.DB()
	if err != nil {
		close(sampler.doneCh)
		return sampler
	}
	go func() {
		defer close(sampler.doneCh)
		ticker := time.NewTicker(500 * time.Microsecond)
		defer ticker.Stop()
		for {
			select {
			case <-sampler.stopCh:
				return
			case <-ticker.C:
				var waiting int64
				if err := sqlDB.QueryRowContext(context.Background(),
					"SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'").Scan(&waiting); err != nil {
					continue
				}
				sampler.samples.Add(1)
				if waiting > 0 {
					sampler.observed.Add(waiting)
				}
				for {
					peak := sampler.peak.Load()
					if waiting <= peak || sampler.peak.CompareAndSwap(peak, waiting) {
						break
					}
				}
			}
		}
	}()
	return sampler
}

func (s *lockWaitSampler) stop() (peak, observed, samples int64) {
	close(s.stopCh)
	<-s.doneCh
	return s.peak.Load(), s.observed.Load(), s.samples.Load()
}

type pgExplainMetrics struct {
	ExecutionMs float64
	PlanningMs  float64
	RootRows    float64
	RowsRemoved float64
	SharedHit   float64
	SharedRead  float64
	NodeTypes   []string
	IndexNames  []string
}

func (m pgExplainMetrics) String() string {
	return fmt.Sprintf("exec=%.3fms plan=%.3fms rows=%.0f removed=%.0f hit=%.0f read=%.0f nodes=%v indexes=%v",
		m.ExecutionMs, m.PlanningMs, m.RootRows, m.RowsRemoved, m.SharedHit, m.SharedRead, m.NodeTypes, m.IndexNames)
}

// explainAnalyzePostgres 执行真实 EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON)，收集查询计划耗时/扫描行数/块访问。
func explainAnalyzePostgres(t *testing.T, store *gorm.DB, sqlText string, args ...any) pgExplainMetrics {
	t.Helper()
	sqlDB, err := store.DB()
	if err != nil {
		t.Fatalf("explain analyze db handle: %v", err)
	}
	rows, err := sqlDB.QueryContext(context.Background(), "EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) "+sqlText, args...)
	if err != nil {
		t.Fatalf("explain analyze: %v", err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatal("explain analyze returned no rows")
	}
	var raw []byte
	if err := rows.Scan(&raw); err != nil {
		t.Fatalf("scan explain json: %v", err)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	var entries []map[string]any
	if err := json.Unmarshal(raw, &entries); err != nil || len(entries) == 0 {
		t.Fatalf("parse explain json: %v raw=%s", err, string(raw))
	}
	entry := entries[0]
	out := pgExplainMetrics{}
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

func seedBootstrapPerfCanvas(t *testing.T, store *gorm.DB, ownerKey, canvasID, projectData string) {
	t.Helper()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	project := canvasmodel.CanvasProject{
		OwnerKey: ownerKey, ID: canvasID, Revision: 1, CreatedAt: now, UpdatedAt: now, ProjectData: projectData,
	}
	if err := store.Create(&project).Error; err != nil {
		t.Fatalf("seed canvas %s: %v", canvasID, err)
	}
}

func perfCanvasJSON(canvasID string, nodes int) string {
	list := make([]map[string]any, 0, nodes)
	for i := 0; i < nodes; i++ {
		list = append(list, map[string]any{
			"id": fmt.Sprintf("node-%03d", i), "type": "image", "title": "性能节点",
			"position": map[string]any{"x": i * 10, "y": 0}, "width": 320, "height": 240,
			"metadata": map[string]any{
				"assetId": fmt.Sprintf("asset-%s-%03d", canvasID, i),
				"content": fmt.Sprintf("https://cdn.example/%s/%03d.png", canvasID, i),
				"prompt":  strings.Repeat("性能提示词", 60),
			},
		})
	}
	raw, _ := json.Marshal(map[string]any{"id": canvasID, "title": "性能画布", "nodes": list, "connections": []any{}})
	return string(raw)
}

func perfGuardCanvasJSON(canvasID string, nodes int) string {
	list := make([]map[string]any, 0, nodes)
	for i := 0; i < nodes; i++ {
		list = append(list, map[string]any{
			"id": fmt.Sprintf("node-%03d", i), "type": "image", "title": "素材节点",
			"metadata": map[string]any{
				"assetId": fmt.Sprintf("asset-%s-%03d", canvasID, i),
				"content": fmt.Sprintf("https://cdn.example/%s/%03d.png", canvasID, i),
			},
		})
	}
	raw, _ := json.Marshal(map[string]any{"id": canvasID, "title": "素材守卫画布", "nodes": list, "connections": []any{}})
	return string(raw)
}

func perfReadMemStats() runtime.MemStats {
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return stats
}

// TestPostgresCanvasAndAssetPerformanceEvidence 是 G1 的可重复 PostgreSQL 性能/确定性计数证据测试：
// 固定数据量、并发度与重复采样，记录同账号多画布保存与续租、素材引用守卫的 P50/P95、实际 PostgreSQL 查询计划扫描量、
// 锁等待采样（pg_stat_activity）、事务内 SQL/写入/广播/拉取次数、内存分配与取消后锁/事务/连接释放。
// 需要 TEST_DATABASE_DSN（隔离 schema，未设置时 skip）。
func TestPostgresCanvasAndAssetPerformanceEvidence(t *testing.T) {
	if strings.TrimSpace(os.Getenv("TEST_DATABASE_DSN")) == "" {
		if os.Getenv("CI") == "true" {
			t.Fatalf("CI 环境下 TEST_DATABASE_DSN 未设置，禁止跳过 PostgreSQL 性能证据测试")
		}
		t.Skip("TEST_DATABASE_DSN 未设置，跳过 PostgreSQL 性能证据测试")
	}
	store := openLockOrderPostgresStore(t)
	const (
		userID            = "u-perf-evidence"
		canvasCount       = 4
		nodesPerCanvas    = 40
		workers           = 4
		savesPerWorker    = 6
		renewsPerWorker   = 12
		pullsPerCanvas    = 5
		assetGuardCanvas  = 40
		assetGuardNodes   = 8
		assetGuardChecks  = 8
		assetGuardRepeats = 10
	)
	now := time.Now().UTC().Format(time.RFC3339)
	user := usersmodel.User{ID: userID, Username: userID, Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive, CreatedAt: now, UpdatedAt: now}
	if err := store.Where("id = ?", userID).FirstOrCreate(&user).Error; err != nil {
		t.Fatalf("create perf user: %v", err)
	}
	env := newBootstrapTestEnv(t, store)
	hub := newLockOrderHub(t)
	capture := &perfSQLCapture{}
	scoped := store.Session(&gorm.Session{Logger: capture})
	projects := testProjectsForEnv(env)
	projects.Store = scoped
	projects.Realtime = hub
	ctx := canvasTestContext(userID)

	canvasIDs := make([]string, canvasCount)
	sessions := make([]*canvas.RealtimeSession, 0, canvasCount)
	drainAll := func() int {
		total := 0
		for _, session := range sessions {
			total += drainLockOrderInvalidates(session)
		}
		return total
	}
	for i := range canvasCount {
		canvasID := fmt.Sprintf("perf-canvas-%02d", i)
		canvasIDs[i] = canvasID
		seedBootstrapPerfCanvas(t, store, userID, canvasID, perfCanvasJSON(canvasID, nodesPerCanvas))
		session, _, err := hub.Open(ctx, userID, canvasID)
		if err != nil {
			t.Fatalf("open session %s: %v", canvasID, err)
		}
		t.Cleanup(func() { session.Close() })
		sessions = append(sessions, session)
	}
	drainAll()
	memBeforeProcessing := perfReadMemStats()

	// 续期阶段前先获取租约（不计入续期样本），并清空广播。
	tokens := make([]string, canvasCount)
	for i, canvasID := range canvasIDs {
		acquired, err := projects.ChangeCanvasEditLease(ctx, canvasID, canvassvc.CanvasEditLeaseRequest{
			NodeID: "node-000", SessionID: "perf-session", Action: "acquire",
		})
		if err != nil || acquired.Token == "" {
			t.Fatalf("acquire lease %d: %+v err=%v", i, acquired, err)
		}
		tokens[i] = acquired.Token
	}
	drainAll()

	// 阶段 1：同账号多画布并发保存（每个保存 1 个事务，提交后 1 次 invalidate 广播）。
	capture.reset()
	saveDurations := make([]time.Duration, 0, workers*savesPerWorker)
	var saveMu sync.Mutex
	saveSampler := startLockWaitSampler(store)
	var saveWG sync.WaitGroup
	saveErrs := make(chan error, workers*savesPerWorker)
	for w := 0; w < workers; w++ {
		w := w
		saveWG.Add(1)
		go func() {
			defer saveWG.Done()
			baseRevision := int64(1)
			title := "性能画布"
			for attempt := 0; attempt < savesPerWorker; attempt++ {
				nextTitle := fmt.Sprintf("性能画布-%d-%d", w, attempt)
				value, _ := json.Marshal(nextTitle)
				beforeValue, _ := json.Marshal(title)
				start := time.Now()
				result, err := projects.ApplyCanvasOperations(ctx, canvasIDs[w], canvassvc.CanvasOperationsRequest{
					MutationID: fmt.Sprintf("perf-save-%d-%d", w, attempt), BaseRevision: baseRevision,
					Operations: []document.Operation{{Type: "set_field", Field: "title", Value: value, BeforeValue: beforeValue}},
				})
				elapsed := time.Since(start)
				if err != nil {
					saveErrs <- fmt.Errorf("save worker=%d attempt=%d: %w", w, attempt, err)
					return
				}
				if result.Revision != baseRevision+1 {
					saveErrs <- fmt.Errorf("save revision worker=%d attempt=%d got=%d want=%d", w, attempt, result.Revision, baseRevision+1)
					return
				}
				baseRevision = result.Revision
				title = nextTitle
				saveMu.Lock()
				saveDurations = append(saveDurations, elapsed)
				saveMu.Unlock()
			}
		}()
	}
	saveWG.Wait()
	close(saveErrs)
	for err := range saveErrs {
		t.Fatalf("并发保存失败: %v", err)
	}
	saveLockPeak, saveLockObserved, saveLockSamples := saveSampler.stop()
	totalSaves := workers * savesPerWorker
	saveBroadcasts := drainAll()
	if saveBroadcasts != totalSaves {
		t.Fatalf("每次画布保存提交后应恰好广播一次 invalidate: got=%d want=%d", saveBroadcasts, totalSaves)
	}
	saveStatements := capture.all()
	saveUpdates := capture.countUpdateTable("canvas_projects")
	saveRowLocks := capture.countContains(`"revision"=revision`)
	saveDataUpdates := capture.countContains(`"project_data"=`)
	saveReceiptInserts := capture.countInsertTable("canvas_mutation_receipts")
	saveQueries := capture.countContains("select ")
	// PostgreSQL 每次保存固定 2 条 canvas_projects UPDATE：LockCanvasMutation 行锁（revision=revision）+ 参数化保存。
	if saveRowLocks != totalSaves || saveDataUpdates != totalSaves || saveUpdates != 2*totalSaves || saveReceiptInserts != totalSaves {
		t.Fatalf("保存确定性写入计数异常: update_canvas_projects=%d row_locks=%d data_updates=%d insert_receipts=%d want_saves=%d",
			saveUpdates, saveRowLocks, saveDataUpdates, saveReceiptInserts, totalSaves)
	}
	saveP50, saveP95, saveMax := latencySummary(saveDurations)
	if saveP95 > 5*time.Second {
		t.Fatalf("画布保存 P95 异常偏高（可能锁等待/死锁）: %s", saveP95)
	}

	// 阶段 2：续期只更新租约行，不更新 canvas_projects、不产生广播（合并窗口内）。
	capture.reset()
	renewDurations := make([]time.Duration, 0, workers*renewsPerWorker)
	renewSampler := startLockWaitSampler(store)
	var renewWG sync.WaitGroup
	renewErrs := make(chan error, workers*renewsPerWorker)
	renewMu := sync.Mutex{}
	for w := 0; w < workers; w++ {
		w := w
		renewWG.Add(1)
		go func() {
			defer renewWG.Done()
			for attempt := 0; attempt < renewsPerWorker; attempt++ {
				start := time.Now()
				renewed, err := projects.ChangeCanvasEditLease(ctx, canvasIDs[w], canvassvc.CanvasEditLeaseRequest{
					NodeID: "node-000", SessionID: "perf-session", Token: tokens[w], Action: "renew",
				})
				elapsed := time.Since(start)
				if err != nil || renewed.Lease == nil {
					renewErrs <- fmt.Errorf("renew worker=%d attempt=%d: %+v err=%v", w, attempt, renewed, err)
					return
				}
				renewMu.Lock()
				renewDurations = append(renewDurations, elapsed)
				renewMu.Unlock()
			}
		}()
	}
	renewWG.Wait()
	close(renewErrs)
	for err := range renewErrs {
		t.Fatalf("并发续期失败: %v", err)
	}
	renewLockPeak, renewLockObserved, renewLockSamples := renewSampler.stop()
	totalRenews := workers * renewsPerWorker
	renewBroadcasts := drainAll()
	if renewBroadcasts != 0 {
		t.Fatalf("合并窗口内续期不得广播 invalidate: got=%d", renewBroadcasts)
	}
	if got := capture.countUpdateTable("canvas_projects"); got != 0 {
		t.Fatalf("续期不得更新 canvas_projects: got=%d", got)
	}
	renewLeaseUpdates := capture.countUpdateTable("canvas_edit_leases")
	if renewLeaseUpdates != totalRenews {
		t.Fatalf("续期租约行更新次数异常: got=%d want=%d", renewLeaseUpdates, totalRenews)
	}
	renewP50, renewP95, renewMax := latencySummary(renewDurations)
	if renewP95 > 5*time.Second {
		t.Fatalf("续期 P95 异常偏高: %s", renewP95)
	}

	// 阶段 3：轻量拉取（同步状态），不读取 project_data，也不触发广播。
	capture.reset()
	pullDurations := make([]time.Duration, 0, canvasCount*pullsPerCanvas)
	for _, canvasID := range canvasIDs {
		for range pullsPerCanvas {
			start := time.Now()
			status, err := projects.CanvasSyncStatus(ctx, canvasID)
			elapsed := time.Since(start)
			if err != nil || status.Revision < 2 {
				t.Fatalf("sync status pull: status=%+v err=%v", status, err)
			}
			pullDurations = append(pullDurations, elapsed)
		}
	}
	totalPulls := canvasCount * pullsPerCanvas
	pullStatements := len(capture.all())
	if got := capture.countContains("project_data"); got != 0 {
		t.Fatalf("轻量拉取不得读取 project_data: got=%d", got)
	}
	if pullBroadcasts := drainAll(); pullBroadcasts != 0 {
		t.Fatalf("轻量拉取不得广播: got=%d", pullBroadcasts)
	}
	pullP50, pullP95, _ := latencySummary(pullDurations)
	pullQueriesPerCall := float64(pullStatements) / float64(totalPulls)

	// 阶段 4：同账号大量画布下的素材引用守卫（一次预取全部画布，不逐素材全表扫描）。
	for i := 0; i < assetGuardCanvas; i++ {
		canvasID := fmt.Sprintf("perf-guard-canvas-%02d", i)
		seedBootstrapPerfCanvas(t, store, userID, canvasID, perfGuardCanvasJSON(canvasID, assetGuardNodes))
	}
	checks := make([]canvasapp.CanvasAssetUsageCheck, 0, assetGuardChecks)
	checks = append(checks, canvasapp.CanvasAssetUsageCheck{
		AssetID:      "asset-perf-guard-canvas-00-000",
		ResourceIDs:  []string{"res-perf-guard-absent"},
		CheckHistory: true,
	})
	for i := 1; i < assetGuardChecks; i++ {
		checks = append(checks, canvasapp.CanvasAssetUsageCheck{
			AssetID:      fmt.Sprintf("asset-perf-guard-absent-%02d", i),
			ResourceIDs:  []string{fmt.Sprintf("res-perf-guard-absent-%02d", i)},
			CheckHistory: true,
		})
	}
	capture.reset()
	guardDurations := make([]time.Duration, 0, assetGuardRepeats)
	for range assetGuardRepeats {
		start := time.Now()
		var conflicts []canvasapp.CanvasAssetUsageConflict
		err := scoped.Transaction(func(tx *gorm.DB) error {
			if err := canvasapp.LockCanvasOwnerTx(tx, userID); err != nil {
				return err
			}
			found, err := canvasapp.CheckCanvasAssetUsageTx(tx, userID, checks)
			if err != nil {
				return err
			}
			conflicts = found
			return nil
		})
		elapsed := time.Since(start)
		if err != nil {
			t.Fatalf("asset guard check failed: %v", err)
		}
		if len(conflicts) != 1 || conflicts[0].AssetID != "asset-perf-guard-canvas-00-000" ||
			len(conflicts[0].CanvasIDs) != 1 || conflicts[0].CanvasIDs[0] != "perf-guard-canvas-00" {
			t.Fatalf("素材引用守卫冲突结果异常: %+v", conflicts)
		}
		guardDurations = append(guardDurations, elapsed)
	}
	guardPrefetchSelects := capture.countContains(`from "canvas_projects"`)
	if guardPrefetchSelects != assetGuardRepeats {
		t.Fatalf("素材守卫每个检查只允许预取一次 canvas_projects: got=%d want=%d", guardPrefetchSelects, assetGuardRepeats)
	}
	guardP50, guardP95, guardMax := latencySummary(guardDurations)
	totalGuardRows := assetGuardCanvas + canvasCount

	// 真实 PostgreSQL 查询计划扫描量（EXPLAIN ANALYZE, BUFFERS），不合成数据。
	explainMeta := explainAnalyzePostgres(t, store,
		"SELECT owner_key, id, revision, created_at, updated_at FROM canvas_projects WHERE owner_key = $1 AND id = $2 ORDER BY id LIMIT 1",
		userID, canvasIDs[0])
	explainGuard := explainAnalyzePostgres(t, store,
		"SELECT id, project_data FROM canvas_projects WHERE owner_key = $1 ORDER BY id ASC FOR UPDATE",
		userID)
	if explainGuard.RootRows > float64(totalGuardRows) || explainGuard.RootRows < 1 {
		t.Fatalf("素材守卫预取扫描行数异常: %s (expected <= %d)", explainGuard, totalGuardRows)
	}
	// 阶段 5：内存与总耗时证据。
	memAfterProcessing := perfReadMemStats()
	totalAllocPerOp := float64(memAfterProcessing.TotalAlloc-memBeforeProcessing.TotalAlloc) / float64(totalSaves+totalRenews+totalPulls+assetGuardRepeats)
	if totalAllocPerOp > 32*1024*1024 {
		t.Fatalf("单位操作内存分配异常偏高: %.0f bytes/op", totalAllocPerOp)
	}

	// 阶段 6：取消持有事务后释放 advisory 锁、连接、内存与 goroutine；不留下半提交或广播。
	const cancelUser = "u-perf-cancel"
	cancelNow := time.Now().UTC().Format(time.RFC3339)
	cancelUserRow := usersmodel.User{ID: cancelUser, Username: cancelUser, Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive, CreatedAt: cancelNow, UpdatedAt: cancelNow}
	if err := store.Where("id = ?", cancelUser).FirstOrCreate(&cancelUserRow).Error; err != nil {
		t.Fatal(err)
	}
	const cancelCanvas = "perf-cancel-canvas"
	seedBootstrapPerfCanvas(t, store, cancelUser, cancelCanvas, perfCanvasJSON(cancelCanvas, 4))
	cancelSession, _, err := hub.Open(ctx, cancelUser, cancelCanvas)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancelSession.Close() })
	drainLockOrderInvalidates(cancelSession)
	cancelProjects := projects
	cancelProjects.Store = store
	cancelCtx, cancel := context.WithCancel(canvasTestContext(cancelUser))
	var cancelArmed atomic.Bool
	cancelArmed.Store(true)
	entered := make(chan struct{})
	var cancelOnce sync.Once
	const cancelCallback = "test_perf_cancel_hold_transaction"
	if err := store.Callback().Query().After("gorm:query").Register(cancelCallback, func(tx *gorm.DB) {
		if !cancelArmed.Load() || tx.Statement == nil || tx.Statement.Table != "canvas_projects" || tx.Statement.Context == nil {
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
	t.Cleanup(func() { _ = store.Callback().Query().Remove(cancelCallback) })
	goroutinesBeforeCancel := runtime.NumGoroutine()
	cancelDone := make(chan error, 1)
	go func() {
		titleValue, _ := json.Marshal("取消画布")
		beforeValue, _ := json.Marshal("性能画布")
		_, err := cancelProjects.ApplyCanvasOperations(cancelCtx, cancelCanvas, canvassvc.CanvasOperationsRequest{
			MutationID: "perf-cancel-mutation", BaseRevision: 1,
			Operations: []document.Operation{{Type: "set_field", Field: "title", Value: titleValue, BeforeValue: beforeValue}},
		})
		cancelDone <- err
	}()
	waitTestSignal(t, entered, "取消用例未进入持有事务的查询")
	probeDone := make(chan error, 1)
	go func() {
		probeDone <- store.Transaction(func(tx *gorm.DB) error {
			return canvasrepository.LockCanvasOwnerTx(tx, cancelUser)
		})
	}()
	select {
	case err := <-probeDone:
		t.Fatalf("取消前探针不应获得 owner 锁: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	cancel()
	cancelErr := awaitTestError(t, cancelDone, "取消事务未返回")
	if cancelErr == nil || (!errors.Is(cancelErr, context.Canceled) && !strings.Contains(strings.ToLower(cancelErr.Error()), "context canceled")) {
		t.Fatalf("取消后写事务应返回 context canceled: %v", cancelErr)
	}
	if err := awaitTestError(t, probeDone, "取消后 owner 锁未释放"); err != nil {
		t.Fatalf("取消后探针获取 owner 锁失败: %v", err)
	}
	cancelArmed.Store(false)
	meta, found, err := canvasrepository.NewStore(store).FindUserCanvasProjectMeta(cancelUser, cancelCanvas)
	if err != nil || !found || meta.Revision != 1 {
		t.Fatalf("取消事务不得留下部分提交: meta=%+v found=%v err=%v", meta, found, err)
	}
	var cancelReceipts int64
	if err := store.Model(&canvasmodel.CanvasMutationReceipt{}).Where("mutation_id = ?", "perf-cancel-mutation").Count(&cancelReceipts).Error; err != nil || cancelReceipts != 0 {
		t.Fatalf("取消事务不得留下画布回执: receipts=%d err=%v", cancelReceipts, err)
	}
	if got := drainLockOrderInvalidates(cancelSession); got != 0 {
		t.Fatalf("取消事务不得广播: %d", got)
	}
	waitPerfForCondition(t, 2*time.Second, func() bool {
		return runtime.NumGoroutine() <= goroutinesBeforeCancel+4
	}, "取消后 goroutine 未及时释放")
	sqlDB, err := store.DB()
	if err != nil {
		t.Fatal(err)
	}
	var idleInTx int64
	waitPerfForCondition(t, 2*time.Second, func() bool {
		_ = sqlDB.QueryRowContext(context.Background(),
			"SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND state = 'idle in transaction'").Scan(&idleInTx)
		return idleInTx == 0
	}, "取消后仍存在 idle in transaction 连接")

	t.Logf("G1 PostgreSQL evidence (db=%s, wait sampling via pg_stat_activity on isolated schema):", store.Migrator().CurrentDatabase())
	t.Logf("  fixed workload: canvases=%d nodes/canvas=%d workers=%d saves/worker=%d renews/worker=%d pulls/canvas=%d guard_canvases=%d guard_nodes=%d guard_checks=%d guard_repeats=%d",
		canvasCount, nodesPerCanvas, workers, savesPerWorker, renewsPerWorker, pullsPerCanvas, assetGuardCanvas, assetGuardNodes, assetGuardChecks, assetGuardRepeats)
	t.Logf("  canvas save: n=%d p50=%s p95=%s max=%s stmts=%d queries=%d update_canvas_projects=%d row_locks=%d data_updates=%d insert_receipts=%d broadcasts=%d lock_wait_peak=%d lock_wait_observed=%d lock_samples=%d",
		len(saveDurations), saveP50, saveP95, saveMax, len(saveStatements), saveQueries, saveUpdates, saveRowLocks, saveDataUpdates, saveReceiptInserts, saveBroadcasts, saveLockPeak, saveLockObserved, saveLockSamples)
	t.Logf("  lease renew: n=%d p50=%s p95=%s max=%s update_canvas_projects=0 update_lease_rows=%d broadcasts=0 lock_wait_peak=%d lock_wait_observed=%d lock_samples=%d",
		len(renewDurations), renewP50, renewP95, renewMax, renewLeaseUpdates, renewLockPeak, renewLockObserved, renewLockSamples)
	t.Logf("  light pull: n=%d p50=%s p95=%s stmts=%d queries_per_call=%.2f project_data_reads=0 broadcasts=0",
		totalPulls, pullP50, pullP95, pullStatements, pullQueriesPerCall)
	t.Logf("  asset guard: n=%d p50=%s p95=%s max=%s prefetch_selects=%d conflicts=1 canvases_scanned=%d",
		assetGuardRepeats, guardP50, guardP95, guardMax, guardPrefetchSelects, totalGuardRows)
	t.Logf("  explain light meta: %s", explainMeta)
	t.Logf("  explain asset guard (FOR UPDATE): %s", explainGuard)
	t.Logf("  memory: total_alloc_delta=%d bytes alloc_per_op=%.0f bytes heap_alloc_after=%d",
		memAfterProcessing.TotalAlloc-memBeforeProcessing.TotalAlloc, totalAllocPerOp, memAfterProcessing.HeapAlloc)
	t.Logf("  cancel release: err=%v revision_after=%d receipts=0 broadcasts=0 idle_in_tx=%d goroutines_before=%d after=%d",
		cancelErr, meta.Revision, idleInTx, goroutinesBeforeCancel, runtime.NumGoroutine())
}

func waitPerfForCondition(t *testing.T, timeout time.Duration, condition func() bool, message string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal(message)
}
