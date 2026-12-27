package application

import (
	"context"
	"encoding/json"
	"fmt"
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"mfncanvas/internal/modules/canvas"
	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvassvc "mfncanvas/internal/modules/canvas/service"
)

// sqlCapture 记录 GORM 实际执行的 SQL，用于验证轻量查询与空更新消除。
type sqlCapture struct {
	mu         sync.Mutex
	statements []string
}

func (c *sqlCapture) LogMode(logger.LogLevel) logger.Interface { return c }
func (c *sqlCapture) Info(context.Context, string, ...any)     {}
func (c *sqlCapture) Warn(context.Context, string, ...any)     {}
func (c *sqlCapture) Error(context.Context, string, ...any)    {}
func (c *sqlCapture) Trace(_ context.Context, _ time.Time, fc func() (string, int64), err error) {
	if err != nil {
		return
	}
	sql, _ := fc()
	c.mu.Lock()
	c.statements = append(c.statements, sql)
	c.mu.Unlock()
}

func (c *sqlCapture) reset() {
	c.mu.Lock()
	c.statements = nil
	c.mu.Unlock()
}

func (c *sqlCapture) all() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.statements...)
}

func (c *sqlCapture) countContains(needle string) int {
	needle = strings.ToLower(needle)
	count := 0
	for _, statement := range c.all() {
		if strings.Contains(strings.ToLower(statement), needle) {
			count++
		}
	}
	return count
}

func (c *sqlCapture) countUpdateTable(table string) int {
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

func (c *sqlCapture) countSelectStarTable(table string) int {
	table = strings.ToLower(table)
	count := 0
	for _, statement := range c.all() {
		lower := strings.ToLower(statement)
		if strings.Contains(lower, "select *") && strings.Contains(lower, "from `"+table+"`") {
			count++
		}
	}
	return count
}

func (c *sqlCapture) countSelectTable(table string) int {
	table = strings.ToLower(table)
	count := 0
	for _, statement := range c.all() {
		lower := strings.ToLower(strings.TrimSpace(statement))
		if strings.HasPrefix(lower, "select") && strings.Contains(lower, table) {
			count++
		}
	}
	return count
}

func capturedStore(store *gorm.DB, capture *sqlCapture) *gorm.DB {
	return store.Session(&gorm.Session{Logger: capture})
}

func newPerfRealtimeHub(t testing.TB) (*canvas.RealtimeHub, func()) {
	t.Helper()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	hub, err := canvas.NewRealtimeHub(client)
	if err != nil {
		t.Fatal(err)
	}
	return hub, func() {
		hub.Close()
		_ = client.Close()
	}
}

func drainRealtimeEvents(session *canvas.RealtimeSession) []canvas.RealtimeEvent {
	events := make([]canvas.RealtimeEvent, 0)
	for {
		select {
		case event := <-session.Events:
			events = append(events, event)
		default:
			return events
		}
	}
}

func hasInvalidate(events []canvas.RealtimeEvent) bool {
	for _, event := range events {
		if event.Type == "invalidate" {
			return true
		}
	}
	return false
}

func waitInvalidate(t *testing.T, session *canvas.RealtimeSession) bool {
	t.Helper()
	deadline := time.After(time.Second)
	for {
		select {
		case event := <-session.Events:
			if event.Type == "invalidate" {
				return true
			}
		case <-deadline:
			return false
		}
	}
}

func seedPerfCanvas(t testing.TB, store *gorm.DB, ownerKey, canvasID string, projectData string) {
	t.Helper()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if projectData == "" {
		projectData = `{"id":"` + canvasID + `","title":"性能测试","nodes":[],"connections":[]}`
	}
	project := canvasmodel.CanvasProject{
		OwnerKey: ownerKey, ID: canvasID, Revision: 1, CreatedAt: now, UpdatedAt: now, ProjectData: projectData,
	}
	if err := store.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
}

func largeCanvasJSON(canvasID string, nodes int) string {
	type media struct {
		AssetID    string `json:"assetId"`
		StorageKey string `json:"storageKey"`
		Content    string `json:"content"`
		Prompt     string `json:"prompt"`
	}
	type node struct {
		ID       string `json:"id"`
		Type     string `json:"type"`
		Title    string `json:"title"`
		Metadata media  `json:"metadata"`
	}
	list := make([]node, 0, nodes)
	for i := 0; i < nodes; i++ {
		// 每个画布使用自身前缀的素材/资源 ID，避免基准中被测账号的多个画布共享同一引用。
		list = append(list, node{
			ID: fmt.Sprintf("node-%03d", i), Type: "image", Title: "节点",
			Metadata: media{
				AssetID:    fmt.Sprintf("asset-%s-%03d", canvasID, i),
				StorageKey: fmt.Sprintf("resource:res-%s-%03d", canvasID, i),
				Content:    fmt.Sprintf("/api/resources/res-%s-%03d/file", canvasID, i),
				Prompt:     strings.Repeat("提示词", 120),
			},
		})
	}
	raw, _ := json.Marshal(map[string]any{"id": canvasID, "title": "大画布", "nodes": list, "connections": []any{}})
	return string(raw)
}

func TestCanvasLightAccessQueriesAvoidProjectData(t *testing.T) {
	store := testdb.OpenTestDB(t)
	capture := &sqlCapture{}
	scoped := capturedStore(store, capture)
	projects := newCanvasSyncTestProjects(scoped)
	ctx := canvasSyncTestContext("user-light-access")
	const canvasID = "canvas-light-access"
	seedPerfCanvas(t, store, "user-light-access", canvasID, largeCanvasJSON(canvasID, 40))

	capture.reset()
	if err := projects.CurrentUserCanvasProjectAccess(ctx, canvasID); err != nil {
		t.Fatal(err)
	}
	if capture.countContains("project_data") != 0 || capture.countSelectStarTable("canvas_projects") != 0 {
		t.Fatalf("CurrentUserCanvasProjectAccess must select explicit light columns: %v", capture.all())
	}

	capture.reset()
	if _, err := projects.CanvasSyncStatus(ctx, canvasID); err != nil {
		t.Fatal(err)
	}
	if capture.countContains("project_data") != 0 || capture.countSelectStarTable("canvas_projects") != 0 {
		t.Fatalf("CanvasSyncStatus must select explicit light columns: %v", capture.all())
	}

	capture.reset()
	if err := canvassvc.CanvasProjectExists(scoped, "user-light-access", canvasID); err != nil {
		t.Fatal(err)
	}
	if capture.countContains("project_data") != 0 || capture.countSelectStarTable("canvas_projects") != 0 {
		t.Fatalf("CanvasProjectExists must select explicit light columns: %v", capture.all())
	}
}

func TestCanvasLeaseRenewDoesNotBroadcastOrUpdateProjectRow(t *testing.T) {
	store := testdb.OpenTestDB(t)
	capture := &sqlCapture{}
	scoped := capturedStore(store, capture)
	hub, cleanup := newPerfRealtimeHub(t)
	defer cleanup()
	projects := newCanvasSyncTestProjects(scoped)
	projects.Realtime = hub
	ctx := canvasSyncTestContext("user-lease-broadcast")
	const canvasID = "canvas-lease-broadcast"
	seedPerfCanvas(t, store, "user-lease-broadcast", canvasID, "")

	observer, _, err := hub.Open(context.Background(), "user-lease-broadcast", canvasID)
	if err != nil {
		t.Fatal(err)
	}
	defer observer.Close()
	// Open 同步投递入会 peer 事件，清空后开始断言租约通知。
	drainRealtimeEvents(observer)

	acquired, err := projects.ChangeCanvasEditLease(ctx, canvasID, canvassvc.CanvasEditLeaseRequest{NodeID: "n1", SessionID: "sess-a", Action: "acquire"})
	if err != nil || acquired.Token == "" {
		t.Fatalf("acquire: %+v err=%v", acquired, err)
	}
	if !waitInvalidate(t, observer) {
		t.Fatal("acquire must broadcast invalidate")
	}
	drainRealtimeEvents(observer)

	capture.reset()
	for i := 0; i < 5; i++ {
		renewed, renewErr := projects.ChangeCanvasEditLease(ctx, canvasID, canvassvc.CanvasEditLeaseRequest{
			NodeID: "n1", SessionID: "sess-a", Token: acquired.Token, Action: "renew",
		})
		if renewErr != nil || renewed.Lease == nil {
			t.Fatalf("renew #%d: %+v err=%v", i, renewed, renewErr)
		}
	}
	// 同一持有者再次 acquire 只是延长有效期，同样不广播（acquire 刚广播过，仍处于 15 秒合并窗口内）。
	if _, err := projects.ChangeCanvasEditLease(ctx, canvasID, canvassvc.CanvasEditLeaseRequest{
		NodeID: "n1", SessionID: "sess-a", Token: acquired.Token, Action: "acquire",
	}); err != nil {
		t.Fatalf("extend acquire: %v", err)
	}
	if hasInvalidate(drainRealtimeEvents(observer)) {
		t.Fatal("renew/extension inside renew coalesce window must not broadcast invalidate")
	}
	if got := capture.countUpdateTable("canvas_projects"); got != 0 {
		t.Fatalf("lease renew must not execute empty canvas_projects UPDATE, got %d statements: %v", got, capture.all())
	}
	if got := capture.countContains("project_data"); got != 0 {
		t.Fatalf("lease renew must not select project_data, got %d statements: %v", got, capture.all())
	}
	if got := capture.countUpdateTable("canvas_edit_leases"); got == 0 {
		t.Fatalf("renew must still persist expires_at: %v", capture.all())
	}

	if _, err := projects.ChangeCanvasEditLease(ctx, canvasID, canvassvc.CanvasEditLeaseRequest{
		NodeID: "n1", SessionID: "sess-a", Token: acquired.Token, Action: "release",
	}); err != nil {
		t.Fatalf("release: %v", err)
	}
	if !waitInvalidate(t, observer) {
		t.Fatal("release must broadcast invalidate")
	}
}

func TestCanvasLeaseRenewMultiCanvasFixedConcurrencyCounts(t *testing.T) {
	store := testdb.OpenTestDB(t)
	capture := &sqlCapture{}
	scoped := capturedStore(store, capture)
	projects := newCanvasSyncTestProjects(scoped)
	const (
		ownerKey   = "user-lease-concurrent"
		canvases   = 4
		renews     = 3
		workers    = 4
		totalRenew = workers * renews
	)
	tokens := make([]string, canvases)
	for i := 0; i < canvases; i++ {
		canvasID := fmt.Sprintf("concurrent-canvas-%d", i)
		seedPerfCanvas(t, store, ownerKey, canvasID, "")
		acquired, err := projects.ChangeCanvasEditLease(canvasSyncTestContext(ownerKey), canvasID, canvassvc.CanvasEditLeaseRequest{
			NodeID: "n1", SessionID: "sess-concurrent", Action: "acquire",
		})
		if err != nil || acquired.Token == "" {
			t.Fatalf("acquire canvas %d: %+v err=%v", i, acquired, err)
		}
		tokens[i] = acquired.Token
	}
	capture.reset()
	errs := make(chan error, totalRenew)
	var wg sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		worker := worker
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx := canvasSyncTestContext(ownerKey)
			canvasID := fmt.Sprintf("concurrent-canvas-%d", worker)
			for attempt := 0; attempt < renews; attempt++ {
				if _, err := projects.ChangeCanvasEditLease(ctx, canvasID, canvassvc.CanvasEditLeaseRequest{
					NodeID: "n1", SessionID: "sess-concurrent", Token: tokens[worker], Action: "renew",
				}); err != nil {
					errs <- err
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent renew failed: %v", err)
	}
	// 确定性计数：固定 4 并发 × 4 画布 × 3 次续期，只更新租约行，不产生 canvas_projects 空更新。
	if got := capture.countUpdateTable("canvas_projects"); got != 0 {
		t.Fatalf("fixed concurrent renews must not update canvas_projects, got %d: %v", got, capture.all())
	}
	if got := capture.countUpdateTable("canvas_edit_leases"); got != totalRenew {
		t.Fatalf("lease renew updates = %d, want %d: %v", got, totalRenew, capture.all())
	}
}

func TestCheckCanvasAssetUsageFixedMultiCanvasQueryCount(t *testing.T) {
	store := testdb.OpenTestDB(t)
	capture := &sqlCapture{}
	scoped := capturedStore(store, capture)
	const (
		ownerKey = "owner-asset-guard-count"
		canvases = 24
		checks   = 8
	)
	for i := 0; i < canvases; i++ {
		canvasID := fmt.Sprintf("guard-canvas-%02d", i)
		seedPerfCanvas(t, store, ownerKey, canvasID, largeCanvasJSON(canvasID, 6))
	}
	usageChecks := make([]CanvasAssetUsageCheck, 0, checks)
	// 仅首个检查命中 canvas 00 的首个节点，其余为未命中的保守快速路径检查。
	for i := 0; i < checks; i++ {
		if i == 0 {
			usageChecks = append(usageChecks, CanvasAssetUsageCheck{
				AssetID:      "asset-guard-canvas-00-000",
				ResourceIDs:  []string{"res-guard-canvas-00-000"},
				CheckHistory: true,
			})
			continue
		}
		usageChecks = append(usageChecks, CanvasAssetUsageCheck{
			AssetID:      fmt.Sprintf("asset-guard-missing-%03d", i),
			ResourceIDs:  []string{fmt.Sprintf("res-guard-missing-%03d", i)},
			CheckHistory: true,
		})
	}
	var conflicts []CanvasAssetUsageConflict
	capture.reset()
	err := scoped.Transaction(func(tx *gorm.DB) error {
		if err := LockCanvasOwnerTx(tx, ownerKey); err != nil {
			return err
		}
		found, checkErr := CheckCanvasAssetUsageTx(tx, ownerKey, usageChecks)
		if checkErr != nil {
			return checkErr
		}
		conflicts = found
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := capture.countSelectTable("canvas_projects"); got != 1 {
		t.Fatalf("asset guard must prefetch canvases once per transaction, got %d selects: %v", got, capture.all())
	}
	if got := capture.countSelectStarTable("canvas_projects"); got != 0 {
		t.Fatalf("asset guard must not select project_data via SELECT *: %v", capture.all())
	}
	if len(conflicts) != 1 || conflicts[0].AssetID != "asset-guard-canvas-00-000" {
		t.Fatalf("unexpected conflicts: %+v", conflicts)
	}
	if len(conflicts[0].CanvasIDs) != 1 || conflicts[0].CanvasIDs[0] != "guard-canvas-00" {
		t.Fatalf("unexpected conflict canvases: %+v", conflicts[0])
	}
}

func BenchmarkCanvasLeaseRenewSQLite(b *testing.B) {
	for _, canvases := range []int{1, 100} {
		for _, withRealtime := range []bool{false, true} {
			name := fmt.Sprintf("canvases=%d/realtime=%v", canvases, withRealtime)
			b.Run(name, func(b *testing.B) {
				store := testdb.OpenTestDB(b)
				ownerKey := fmt.Sprintf("bench-owner-%d", canvases)
				canvasID := "bench-canvas-0"
				for i := 0; i < canvases; i++ {
					id := fmt.Sprintf("bench-canvas-%d", i)
					seedPerfCanvas(b, store, ownerKey, id, "")
					_ = canvasID
				}
				projects := newCanvasSyncTestProjects(store)
				var cleanup func()
				if withRealtime {
					var hub *canvas.RealtimeHub
					hub, cleanup = newPerfRealtimeHub(b)
					projects.Realtime = hub
				}
				b.Cleanup(func() {
					if cleanup != nil {
						cleanup()
					}
				})
				ctx := canvasSyncTestContext(ownerKey)
				lease, err := projects.ChangeCanvasEditLease(ctx, "bench-canvas-0", canvassvc.CanvasEditLeaseRequest{NodeID: "n1", SessionID: "sess-bench", Action: "acquire"})
				if err != nil {
					b.Fatal(err)
				}
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if _, err := projects.ChangeCanvasEditLease(ctx, "bench-canvas-0", canvassvc.CanvasEditLeaseRequest{
						NodeID: "n1", SessionID: "sess-bench", Token: lease.Token, Action: "renew",
					}); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func BenchmarkCanvasLightAccessSQLite(b *testing.B) {
	store := testdb.OpenTestDB(b)
	ownerKey := "bench-access-owner"
	canvasID := "bench-access-canvas"
	seedPerfCanvas(b, store, ownerKey, canvasID, largeCanvasJSON(canvasID, 400))
	projects := newCanvasSyncTestProjects(store)
	ctx := canvasSyncTestContext(ownerKey)

	b.Run("CurrentUserCanvasProjectAccess", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if err := projects.CurrentUserCanvasProjectAccess(ctx, canvasID); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("CanvasSyncStatus", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if _, err := projects.CanvasSyncStatus(ctx, canvasID); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("CurrentUserCanvasProjectFull", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if _, _, err := projects.CurrentUserCanvasProject(ctx, canvasID); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkCheckCanvasAssetUsageSQLite(b *testing.B) {
	variants := []struct {
		name       string
		checkCount int
		fullParse  bool
	}{
		{name: "checks=1/prefilter", checkCount: 1},
		{name: "checks=10/prefilter", checkCount: 10},
		{name: "checks=1/full-parse-control", checkCount: 1, fullParse: true},
	}
	for _, variant := range variants {
		b.Run(variant.name, func(b *testing.B) {
			store := testdb.OpenTestDB(b)
			ownerKey := "bench-guard-owner"
			for i := 0; i < 100; i++ {
				canvasID := fmt.Sprintf("bench-guard-canvas-%03d", i)
				data := largeCanvasJSON(canvasID, 8)
				seedPerfCanvas(b, store, ownerKey, canvasID, data)
			}
			checks := make([]CanvasAssetUsageCheck, 0, variant.checkCount)
			for i := 0; i < variant.checkCount; i++ {
				// 仅 canvas-000 被引用，其余 99 个画布走“无目标令牌”快速路径。
				const canvasID = "bench-guard-canvas-000"
				check := CanvasAssetUsageCheck{
					AssetID:      fmt.Sprintf("asset-%s-%03d", canvasID, i%8),
					ResourceIDs:  []string{fmt.Sprintf("res-%s-%03d", canvasID, i%8)},
					CheckHistory: true,
				}
				if variant.fullParse {
					// 含 "/" 的 ID 会禁用快速路径，作为全量解析对照。
					check = CanvasAssetUsageCheck{AssetID: "unsafe/id-not-present", CheckHistory: true}
				}
				checks = append(checks, check)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				err := store.Transaction(func(tx *gorm.DB) error {
					if err := LockCanvasOwnerTx(tx, ownerKey); err != nil {
						return err
					}
					if _, err := CheckCanvasAssetUsageTx(tx, ownerKey, checks); err != nil {
						return err
					}
					return nil
				})
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
