package mediabatch

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/platform/kernel"
)

type stubBatchStore struct {
	mu      sync.Mutex
	batches map[string]*agentmodel.MediaBatch
	runs    map[string]*agentdto.AgentRun
}

func newStubBatchStore() *stubBatchStore {
	return &stubBatchStore{
		batches: map[string]*agentmodel.MediaBatch{},
		runs:    map[string]*agentdto.AgentRun{},
	}
}

func (s *stubBatchStore) CreateMediaBatchTx(_ context.Context, row *agentmodel.MediaBatch) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	copied := *row
	s.batches[row.ID] = &copied
	return nil
}

func (s *stubBatchStore) GetMediaBatch(_ context.Context, id string) (*agentmodel.MediaBatch, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.batches[id]
	if !ok {
		return nil, false, nil
	}
	copied := *row
	return &copied, true, nil
}

func (s *stubBatchStore) GetMediaBatchByApproval(_ context.Context, approvalID string) (*agentmodel.MediaBatch, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, row := range s.batches {
		if row.ApprovalID == approvalID {
			copied := *row
			return &copied, true, nil
		}
	}
	return nil, false, nil
}

func (s *stubBatchStore) LatestMediaBatchByRun(_ context.Context, runID string) (*agentmodel.MediaBatch, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var latest *agentmodel.MediaBatch
	for _, row := range s.batches {
		if row.RunID != runID {
			continue
		}
		if latest == nil || row.UpdatedAt.After(latest.UpdatedAt) {
			copied := *row
			latest = &copied
		}
	}
	return latest, latest != nil, nil
}

func (s *stubBatchStore) ListNonDoneMediaBatchesByRun(_ context.Context, runID string) ([]agentmodel.MediaBatch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]agentmodel.MediaBatch, 0)
	for _, row := range s.batches {
		if row.RunID == runID && row.Phase != agentdto.MediaBatchPhaseDone {
			out = append(out, *row)
		}
	}
	return out, nil
}

func (s *stubBatchStore) ListActiveMediaBatches(_ context.Context, limit int) ([]agentmodel.MediaBatch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]agentmodel.MediaBatch, 0)
	for _, row := range s.batches {
		if row.Phase == agentdto.MediaBatchPhaseCanary || row.Phase == agentdto.MediaBatchPhaseRunning {
			out = append(out, *row)
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (s *stubBatchStore) UpdateMediaBatchCAS(_ context.Context, id string, expectedRevision int64, updates map[string]any) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.batches[id]
	if !ok || row.Revision != expectedRevision {
		return false, nil
	}
	if v, ok := updates["phase"].(string); ok {
		row.Phase = v
	}
	if v, ok := updates["model_name"].(string); ok {
		row.ModelName = v
	}
	if v, ok := updates["cap_microcredits"].(int64); ok {
		row.CapMicrocredits = v
	}
	if v, ok := updates["items_json"].(string); ok {
		row.ItemsJSON = v
	}
	if v, ok := updates["approval_id"].(string); ok {
		row.ApprovalID = v
	}
	if v, ok := updates["updated_at"].(time.Time); ok {
		row.UpdatedAt = v
	}
	row.Revision = expectedRevision + 1
	return true, nil
}

func (s *stubBatchStore) ClaimMediaBatchLease(_ context.Context, batchID, owner string, ttl time.Duration, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.batches[batchID]
	if !ok {
		return false, nil
	}
	if row.LeaseOwner != "" && row.LeaseOwner != owner && row.LeaseExpiresAt != nil && row.LeaseExpiresAt.After(now) {
		return false, nil
	}
	exp := now.Add(ttl)
	row.LeaseOwner = owner
	row.LeaseExpiresAt = &exp
	return true, nil
}

func (s *stubBatchStore) RenewMediaBatchLease(_ context.Context, batchID, owner string, ttl time.Duration, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.batches[batchID]
	if !ok || row.LeaseOwner != owner || row.LeaseExpiresAt == nil || !row.LeaseExpiresAt.After(now) {
		return false, nil
	}
	exp := now.Add(ttl)
	row.LeaseExpiresAt = &exp
	return true, nil
}

func (s *stubBatchStore) GetRun(_ context.Context, runID string) (*agentdto.AgentRun, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	run, ok := s.runs[runID]
	if !ok {
		return nil, false, nil
	}
	copied := *run
	return &copied, true, nil
}

func (s *stubBatchStore) ActionCards(_ context.Context, _, _, _, _ string) ([]agentdto.ActionCard, error) {
	return nil, nil
}

func (s *stubBatchStore) ClaimAction(_ context.Context, _ agentdto.ActionCard, _ time.Time) (bool, error) {
	return true, nil
}

func (s *stubBatchStore) FinishAction(_ context.Context, _, _, _ string) error {
	return nil
}

type stubCanvasPort struct {
	mu        sync.Mutex
	project   agentdto.CanvasProjectSnapshot
	appliedOp [][]map[string]any
}

func (c *stubCanvasPort) GetProject(_ context.Context, _, _ string) (agentdto.CanvasProjectSnapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.project, nil
}
func (c *stubCanvasPort) ApplyOperations(_ context.Context, _, _, _ string, baseRev int64, ops []map[string]any) (agentdto.CanvasApplyResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.appliedOp = append(c.appliedOp, ops)
	c.project.Revision = baseRev + 1
	return agentdto.CanvasApplyResult{Revision: c.project.Revision}, nil
}
func (c *stubCanvasPort) ApplyOperationsWithSnapshot(_ context.Context, _, _, _ string, _ int64, _ []map[string]any) (agentdto.CanvasSemanticSnapshotResult, error) {
	return agentdto.CanvasSemanticSnapshotResult{}, nil
}
func (c *stubCanvasPort) UndoSemanticSnapshot(_ context.Context, _, _, _, _, _ string, _ func(any) error) (agentdto.CanvasSemanticUndoResult, error) {
	return agentdto.CanvasSemanticUndoResult{}, nil
}
func (c *stubCanvasPort) RenameProject(_ context.Context, _, _, _ string) error { return nil }

type stubMediaQuote struct {
	priceFn func(req agentdto.MediaTaskRequest) agentdto.MediaPrice
}

func (m stubMediaQuote) QuoteMedia(_ context.Context, req agentdto.MediaTaskRequest) (agentdto.MediaPrice, error) {
	if strings.TrimSpace(req.IdempotencyKey) == "" {
		return agentdto.MediaPrice{}, kernel.BadRequest("缺少 idempotencyKey")
	}
	if req.TaskType != "canvas_"+req.Mode {
		return agentdto.MediaPrice{}, kernel.BadRequest("非法 taskType: " + req.TaskType)
	}
	return m.priceFn(req), nil
}
func (m stubMediaQuote) AgentMediaTaskID(_ context.Context, _, _, _, _ string) (string, error) {
	return "", nil
}
func (m stubMediaQuote) CreateAndWaitTask(_ context.Context, _ agentdto.MediaTaskRequest, _ func(string)) (agentdto.MediaTaskResult, error) {
	return agentdto.MediaTaskResult{}, nil
}
func (m stubMediaQuote) GetTask(_ context.Context, _, _ string) (agentdto.MediaTaskResult, error) {
	return agentdto.MediaTaskResult{}, nil
}

type stubActiveBudget struct {
	count atomic.Int64
	limit int
}

func (b *stubActiveBudget) ActiveTaskCount(_ context.Context, _ string) (int64, error) {
	return b.count.Load(), nil
}
func (b *stubActiveBudget) ActiveTaskLimit(_ context.Context) (int, error) {
	return b.limit, nil
}

func TestPrepareAndReviseBatch(t *testing.T) {
	store := newStubBatchStore()
	canvas := &stubCanvasPort{
		project: agentdto.CanvasProjectSnapshot{
			ID:       "p1",
			Revision: 3,
			Nodes: []map[string]any{
				{"id": "ref-1", "type": "image", "position": map[string]any{"x": 0.0, "y": 0.0}, "metadata": map[string]any{"storageKey": "k-ref-1", "mimeType": "image/png"}},
				{"id": "img-1", "type": "image", "title": "镜头1", "position": map[string]any{"x": 400.0, "y": 0.0}, "metadata": map[string]any{"prompt": "海边日落", "status": "idle"}},
				{"id": "img-2", "type": "image", "title": "镜头2", "position": map[string]any{"x": 800.0, "y": 0.0}, "metadata": map[string]any{"prompt": "雨夜街头", "status": "idle"}},
				{"id": "img-locked", "type": "image", "position": map[string]any{"x": 1200.0, "y": 0.0}, "metadata": map[string]any{"prompt": "锁定", "locked": true}},
			},
			Connections: []map[string]any{
				{"id": "c1", "fromNodeId": "ref-1", "toNodeId": "img-1", "role": "style"},
			},
		},
	}
	svc := New(Deps{
		Store:  store,
		Canvas: canvas,
		Media: stubMediaQuote{
			priceFn: func(req agentdto.MediaTaskRequest) agentdto.MediaPrice {
				if req.Selection.LogicalModelID == "model-v2" {
					return agentdto.MediaPrice{Model: "model-v2", Amount: 3_000_000}
				}
				return agentdto.MediaPrice{Model: "model-v1", Amount: 2_000_000}
			},
		},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	defer svc.Runner().Close()

	// 校验锁定节点被拒绝。
	if _, err := svc.Prepare(context.Background(), PrepareInput{
		UserID: "u1", ProjectID: "p1", Mode: "image",
		Items: []PrepareItemInput{{NodeID: "img-locked"}},
	}); err == nil {
		t.Fatal("locked node must be rejected")
	}

	// 校验重复 nodeId 被拒绝。
	if _, err := svc.Prepare(context.Background(), PrepareInput{
		UserID: "u1", ProjectID: "p1", Mode: "image",
		Items: []PrepareItemInput{{NodeID: "img-1"}, {NodeID: "img-1"}},
	}); err == nil {
		t.Fatal("duplicate nodeId must be rejected")
	}

	// 正常准备：2 条 * 2_000_000 * (1 + defaultMaxRetries=1) = 8_000_000。
	res, err := svc.Prepare(context.Background(), PrepareInput{
		UserID: "u1", ProjectID: "p1", ConversationID: "c1", RunID: "run-1", CallID: "call-1",
		ApprovalID: "apv-batch-1", Mode: "image",
		Items:                  []PrepareItemInput{{NodeID: "img-1"}, {NodeID: "img-2"}},
		Selection:              agentdto.ModelSelection{LogicalModelID: "model-v1"},
		Options:                map[string]any{"size": "1024x1024", "quality": "hd"},
		MaxCreditsMicrocredits: 20_000_000,
	})
	if err != nil {
		t.Fatalf("Prepare failed: %v", err)
	}
	if res.Batch.Phase != agentdto.MediaBatchPhaseApproval || res.CapMicrocredits != 8_000_000 || res.Batch.Concurrency != DefaultConcurrency {
		t.Fatalf("unexpected prepare result: batch=%+v cap=%d", res.Batch, res.CapMicrocredits)
	}
	if len(res.Items[0].ReferenceImages) != 1 || res.Items[0].ReferenceImages[0].StorageKey != "k-ref-1" {
		t.Fatalf("incoming reference image not extracted: %+v", res.Items[0].ReferenceImages)
	}
	if res.Items[0].ResolvedHash == "" || res.Items[0].SpecHash == "" {
		t.Fatalf("hashes must be computed: %+v", res.Items[0])
	}

	// ReviseBatch 改模至 model-v2：封顶变为 2 * 3_000_000 * 2 = 12_000_000，且旧 quality 被清空。
	revised, items, err := svc.ReviseBatch(context.Background(), ReviseBatchInput{
		ApprovalID:             "apv-batch-1",
		Patch:                  map[string]any{"logicalModelId": "model-v2"},
		MaxCreditsMicrocredits: 20_000_000,
	})
	if err != nil {
		t.Fatalf("ReviseBatch failed: %v", err)
	}
	if revised.CapMicrocredits != 12_000_000 || revised.ModelName != "model-v2" {
		t.Fatalf("unexpected revised batch: %+v", revised)
	}
	if _, hasQuality := items[0].Options["quality"]; hasQuality {
		t.Fatalf("old quality option should be cleared on model switch: %+v", items[0].Options)
	}
}

func TestRunnerCanaryContinueZeroPollingAndCloseAfterStop(t *testing.T) {
	store := newStubBatchStore()
	store.runs["run-1"] = &agentdto.AgentRun{ID: "run-1", UserID: "u1", Status: agentdto.RunStatusWaitingMedia}

	var mu sync.Mutex
	taskStates := map[string]string{}
	wakeCh := make(chan string, 4)
	budget := &stubActiveBudget{limit: 2}
	var seq atomic.Int32

	svc := New(Deps{
		Store:            store,
		ActiveTaskBudget: budget,
		Hooks: Hooks{
			SubmitItem: func(_ context.Context, _ *agentmodel.MediaBatch, item *BatchItem) (string, error) {
				id := fmt.Sprintf("task-%d", seq.Add(1))
				mu.Lock()
				taskStates[id] = "running"
				mu.Unlock()
				budget.count.Add(1)
				return id, nil
			},
			ObserveItem: func(_ context.Context, _ *agentmodel.MediaBatch, item *BatchItem) (string, string, bool, error) {
				mu.Lock()
				st := taskStates[item.TaskID]
				mu.Unlock()
				if st == "succeeded" {
					budget.count.Add(-1)
					return agentdto.MediaBatchItemSucceeded, "", true, nil
				}
				return "", "", false, nil
			},
			WakeRun: func(_ context.Context, _ *agentmodel.MediaBatch, reason string) {
				wakeCh <- reason
			},
		},
		FastInterval: 10 * time.Second,
		SlowInterval: 20 * time.Second,
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	defer svc.Runner().Close()

	items := []BatchItem{
		{Index: 0, NodeID: "n1", Prompt: "p1", Status: agentdto.MediaBatchItemPending},
		{Index: 1, NodeID: "n2", Prompt: "p2", Status: agentdto.MediaBatchItemPending},
		{Index: 2, NodeID: "n3", Prompt: "p3", Status: agentdto.MediaBatchItemPending},
	}
	rawItems, _ := EncodeItems(items)
	batch := &agentmodel.MediaBatch{
		ID: "mb-1", UserID: "u1", ProjectID: "p1", RunID: "run-1", Mode: "image",
		Phase: agentdto.MediaBatchPhaseApproval, Concurrency: 3, Canary: true, MaxRetries: 1,
		TotalItems: 3, ItemsJSON: rawItems, Revision: 1, UpdatedAt: time.Now().UTC(),
	}
	_ = store.CreateMediaBatchTx(context.Background(), batch)

	// 启动 canary，仅提交第 1 条。
	svc.Runner().Start("mb-1")
	waitUntil(t, func() bool {
		b, _, _ := store.GetMediaBatch(context.Background(), "mb-1")
		its, _ := DecodeItems(b.ItemsJSON)
		return b.Phase == agentdto.MediaBatchPhaseCanary && its[0].Status == agentdto.MediaBatchItemSubmitted && its[1].Status == agentdto.MediaBatchItemPending
	})

	// 零轮询通知第 1 条完成 -> 停 canary_done 并唤醒 Pi。
	mu.Lock()
	taskStates["task-1"] = "succeeded"
	mu.Unlock()
	if !svc.Runner().NotifyTaskDone("task-1") {
		t.Fatal("NotifyTaskDone should locate task-1")
	}
	select {
	case reason := <-wakeCh:
		if reason != agentdto.MediaBatchPhaseCanaryDone {
			t.Fatalf("expected canary_done wake, got %s", reason)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for canary_done wake")
	}

	// Control(continue) 纯状态推进并返回 ShouldStartRunner=true，由调用方在建完 WaitingCall 后显式启动 Runner。
	ctrlRes, err := svc.Control(context.Background(), ControlInput{UserID: "u1", ProjectID: "p1", RunID: "run-1", Action: "continue"})
	if err != nil {
		t.Fatalf("continue failed: %v", err)
	}
	if !ctrlRes.ShouldStartRunner {
		t.Fatalf("expected continue to return ShouldStartRunner=true")
	}
	svc.Runner().Start(ctrlRes.BatchID)
	waitUntil(t, func() bool {
		b, _, _ := store.GetMediaBatch(context.Background(), "mb-1")
		its, _ := DecodeItems(b.ItemsJSON)
		return its[1].Status == agentdto.MediaBatchItemSubmitted && its[2].Status == agentdto.MediaBatchItemSubmitted
	})

	// 模拟用户取消 Run 后调用 CloseAfterStop：保留在途静默回写，落 done 后绝不唤醒已取消 Run。
	store.mu.Lock()
	store.runs["run-1"].Status = agentdto.RunStatusCancelled
	store.mu.Unlock()
	if err := svc.Runner().CloseAfterStop(context.Background(), "run-1"); err != nil {
		t.Fatalf("CloseAfterStop failed: %v", err)
	}
	mu.Lock()
	taskStates["task-2"] = "succeeded"
	taskStates["task-3"] = "succeeded"
	mu.Unlock()
	svc.Runner().NotifyTaskDone("task-2")
	svc.Runner().NotifyTaskDone("task-3")

	waitUntil(t, func() bool {
		b, _, _ := store.GetMediaBatch(context.Background(), "mb-1")
		return b.Phase == agentdto.MediaBatchPhaseDone
	})
	select {
	case unexpected := <-wakeCh:
		t.Fatalf("cancelled run must never be woken, got %s", unexpected)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestControlRetryInPlaceForFailedAndCloneForSucceeded(t *testing.T) {
	store := newStubBatchStore()
	canvas := &stubCanvasPort{
		project: agentdto.CanvasProjectSnapshot{
			ID:       "p1",
			Revision: 5,
			Nodes: []map[string]any{
				{"id": "ref-1", "type": "image", "storageKey": "k-ref", "x": 0.0, "y": 0.0, "width": 200.0, "height": 200.0},
				{"id": "n-fail", "type": "image", "title": "失败镜头", "prompt": "旧词", "status": "failed", "x": 300.0, "y": 0.0, "width": 300.0, "height": 300.0},
				{"id": "n-ok", "type": "image", "title": "成功镜头", "prompt": "旧词2", "status": "succeeded", "storageKey": "k-art", "x": 300.0, "y": 400.0, "width": 300.0, "height": 300.0},
			},
			Connections: []map[string]any{
				{"id": "conn-1", "fromNodeId": "ref-1", "toNodeId": "n-ok", "role": "style"},
			},
		},
	}
	svc := New(Deps{
		Store:  store,
		Canvas: canvas,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	defer svc.Runner().Close()

	items := []BatchItem{
		{Index: 0, NodeID: "n-fail", Title: "失败镜头", Prompt: "旧词", Status: agentdto.MediaBatchItemFailed},
		{Index: 1, NodeID: "n-ok", Title: "成功镜头", Prompt: "旧词2", Status: agentdto.MediaBatchItemSucceeded},
	}
	rawItems, _ := EncodeItems(items)
	_ = store.CreateMediaBatchTx(context.Background(), &agentmodel.MediaBatch{
		ID: "mb-retry", UserID: "u1", ProjectID: "p1", RunID: "run-r", Mode: "image",
		Phase: agentdto.MediaBatchPhaseDone, Concurrency: 2, MaxRetries: 1, TotalItems: 2,
		ItemsJSON: rawItems, Revision: 1, UpdatedAt: time.Now().UTC(),
	})

	idx0, idx1 := 0, 1
	res, err := svc.Control(context.Background(), ControlInput{
		UserID: "u1", ProjectID: "p1", RunID: "run-r", Action: "retry",
		Items: []ControlItemInput{
			{Index: &idx0, Prompt: "新词失败重跑"},
			{Index: &idx1, Prompt: "新词成功另起节点"},
		},
	})
	if err != nil {
		t.Fatalf("Control retry failed: %v", err)
	}
	if len(res.CreatedNodes) != 1 {
		t.Fatalf("expected 1 cloned node for succeeded item, got %+v", res.CreatedNodes)
	}
	if len(canvas.appliedOp) != 1 {
		t.Fatalf("expected 1 ApplyOperations batch, got %d", len(canvas.appliedOp))
	}
	ops := canvas.appliedOp[0]
	var hasPatchFailed, hasCreateNode, hasCopiedConn bool
	for _, op := range ops {
		switch op["type"] {
		case "patch_node":
			patch, _ := op["patch"].(map[string]any)
			before, _ := op["before"].(map[string]any)
			if op["id"] == "n-fail" && patch["metadata.status"] == "idle" && patch["metadata.prompt"] == "新词失败重跑" && len(before) == len(patch) {
				hasPatchFailed = true
			}
		case "create_node":
			node, _ := op["node"].(map[string]any)
			pos, _ := node["position"].(map[string]any)
			meta, _ := node["metadata"].(map[string]any)
			if pos != nil && meta != nil && meta["status"] == "idle" && meta["prompt"] == "新词成功另起节点" {
				hasCreateNode = true
			}
		case "create_connection":
			conn := op["connection"].(map[string]any)
			if conn["fromNodeId"] == "ref-1" && conn["toNodeId"] == res.CreatedNodes[0] {
				hasCopiedConn = true
			}
		}
	}
	if !hasPatchFailed || !hasCreateNode || !hasCopiedConn {
		t.Fatalf("retry canvas ops incomplete: patch=%v create=%v conn=%v ops=%+v", hasPatchFailed, hasCreateNode, hasCopiedConn, ops)
	}
}

func TestPrepareAndControlWithNestedCanvasMetadataAndPosition(t *testing.T) {
	store := newStubBatchStore()
	canvas := &stubCanvasPort{
		project: agentdto.CanvasProjectSnapshot{
			ID:       "p-real",
			Revision: 7,
			Nodes: []map[string]any{
				{
					"id": "ref-real", "type": "image",
					"position": map[string]any{"x": 10.0, "y": 20.0},
					"metadata": map[string]any{"storageKey": "k-real-ref", "mimeType": "image/webp", "status": "success"},
				},
				{
					"id": "img-real-1", "type": "image", "title": "真实占位1",
					"position": map[string]any{"x": 320.0, "y": 100.0}, "width": 320.0, "height": 240.0,
					"metadata": map[string]any{"prompt": "雪山星空", "status": "idle", "locked": false},
				},
				{
					"id": "img-real-locked", "type": "image", "title": "锁定占位",
					"position": map[string]any{"x": 320.0, "y": 400.0},
					"metadata": map[string]any{"prompt": "锁定提示词", "status": "idle", "locked": true},
				},
			},
			Connections: []map[string]any{
				{"id": "c-real", "fromNodeId": "ref-real", "toNodeId": "img-real-1", "role": "reference"},
			},
		},
	}
	svc := New(Deps{
		Store:  store,
		Canvas: canvas,
		Media: stubMediaQuote{
			priceFn: func(_ agentdto.MediaTaskRequest) agentdto.MediaPrice {
				return agentdto.MediaPrice{Model: "img-v1", Amount: 1_000_000}
			},
		},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	defer svc.Runner().Close()

	if _, err := svc.Prepare(context.Background(), PrepareInput{
		UserID: "u1", ProjectID: "p-real", Mode: "image",
		Items: []PrepareItemInput{{NodeID: "img-real-locked"}},
	}); err == nil {
		t.Fatal("metadata.locked=true node must be rejected")
	}

	res, err := svc.Prepare(context.Background(), PrepareInput{
		UserID: "u1", ProjectID: "p-real", ConversationID: "c1", RunID: "run-real", CallID: "call-real",
		ApprovalID: "apv-real", Mode: "image",
		Items:                  []PrepareItemInput{{NodeID: "img-real-1"}},
		Options:                map[string]any{"mode": "image", "items": []any{}, "concurrency": 3, "size": "1024x1024"},
		MaxCreditsMicrocredits: 10_000_000,
	})
	if err != nil {
		t.Fatalf("Prepare with real metadata structure failed: %v", err)
	}
	if res.Items[0].Prompt != "雪山星空" || len(res.Items[0].ReferenceImages) != 1 || res.Items[0].ReferenceImages[0].StorageKey != "k-real-ref" {
		t.Fatalf("unexpected extracted real item: %+v", res.Items[0])
	}
	if _, hasMode := res.Items[0].Options["mode"]; hasMode {
		t.Fatalf("batch control keys must be stripped from item options: %+v", res.Items[0].Options)
	}
	if _, hasItems := res.Items[0].Options["items"]; hasItems {
		t.Fatalf("batch items key must be stripped from item options: %+v", res.Items[0].Options)
	}
}

func waitUntil(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

// TestMediaBatchSubmittingCASAndMultiInstanceLease 验证：
//  1. 单条提交严格先 CAS 落盘 pending→submitting + ClientTaskID，再调用 SubmitItem；
//  2. 多实例（不同 LeaseOwner）同时调度同一批次，仅租约赢家推进，绝不双发；
//  3. 进程崩溃遗留 submitting 条目重启恢复先走 ReconcileSubmittingItem 幂等查单对账，物理根绝孤儿与重发。
func TestMediaBatchSubmittingCASAndMultiInstanceLease(t *testing.T) {
	store := newStubBatchStore()
	store.runs["run-lease"] = &agentdto.AgentRun{ID: "run-lease", Status: agentdto.RunStatusWaitingMedia}

	var submitCountA, submitCountB atomic.Int32
	var seenSubmittingBeforeCall atomic.Bool
	blockSubmit := make(chan struct{})
	submitEntered := make(chan struct{}, 1)

	items := []BatchItem{
		{Index: 0, NodeID: "n0", Prompt: "p0", Status: agentdto.MediaBatchItemPending},
		{Index: 1, NodeID: "n1", Prompt: "p1", Status: agentdto.MediaBatchItemPending},
	}
	rawItems, _ := EncodeItems(items)
	_ = store.CreateMediaBatchTx(context.Background(), &agentmodel.MediaBatch{
		ID: "mb-lease", UserID: "u1", ProjectID: "p1", RunID: "run-lease", Mode: "image",
		Phase: agentdto.MediaBatchPhaseRunning, Concurrency: 1, MaxRetries: 1,
		TotalItems: 2, ItemsJSON: rawItems, Revision: 1, UpdatedAt: time.Now().UTC(),
	})

	runnerA := NewRunner(RunnerDeps{
		Store:        store,
		LeaseOwner:   "inst-A",
		LeaseTTL:     30 * time.Second,
		FastInterval: 10 * time.Second,
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		Hooks: Hooks{
			SubmitItem: func(ctx context.Context, b *agentmodel.MediaBatch, item *BatchItem) (string, error) {
				// 此时 DB 中该条目必须已经先落盘为 submitting 且持有相同 ClientTaskID！
				dbBatch, _, _ := store.GetMediaBatch(ctx, b.ID)
				dbItems, _ := DecodeItems(dbBatch.ItemsJSON)
				if dbItems[item.Index].Status == agentdto.MediaBatchItemSubmitting && dbItems[item.Index].ClientTaskID == item.ClientTaskID && item.ClientTaskID != "" {
					seenSubmittingBeforeCall.Store(true)
				}
				submitCountA.Add(1)
				select {
				case submitEntered <- struct{}{}:
				default:
				}
				<-blockSubmit
				return "task-a-0", nil
			},
		},
	})
	defer runnerA.Close()

	runnerB := NewRunner(RunnerDeps{
		Store:        store,
		LeaseOwner:   "inst-B",
		LeaseTTL:     30 * time.Second,
		FastInterval: 10 * time.Second,
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		Hooks: Hooks{
			SubmitItem: func(_ context.Context, _ *agentmodel.MediaBatch, _ *BatchItem) (string, error) {
				submitCountB.Add(1)
				return "task-b-dup", nil
			},
		},
	})
	defer runnerB.Close()

	// 1) 实例 A 先启动并卡在 SubmitItem（此时租约归 inst-A，且第 0 条已落盘 submitting）。
	runnerA.Start("mb-lease")
	select {
	case <-submitEntered:
	case <-time.After(time.Second):
		t.Fatal("runnerA did not enter SubmitItem")
	}
	if !seenSubmittingBeforeCall.Load() {
		t.Fatal("item must be persisted as submitting with ClientTaskID BEFORE SubmitItem is invoked")
	}

	// 2) 实例 B 并发尝试调度同一批次：因租约未过期必须退让，0 次 SubmitItem 调用！
	runnerB.stepBatch(context.Background(), "mb-lease")
	if submitCountB.Load() != 0 {
		t.Fatalf("runnerB must not submit while runnerA holds lease, got %d", submitCountB.Load())
	}

	// 3) 提交期间并发 CloseAfterStop：仅取消 pending(n1)，保留 submitting(n0) 为 inFlight，
	// 放行 SubmitItem 后 n0 回写为 submitted 且绝不覆盖 n1 的 cancelled 状态！
	if err := runnerA.CloseAfterStop(context.Background(), "run-lease"); err != nil {
		t.Fatalf("CloseAfterStop failed: %v", err)
	}
	close(blockSubmit)
	waitUntil(t, func() bool {
		b, _, _ := store.GetMediaBatch(context.Background(), "mb-lease")
		its, _ := DecodeItems(b.ItemsJSON)
		return its[0].Status == agentdto.MediaBatchItemSubmitted && its[0].TaskID == "task-a-0" && its[1].Status == agentdto.MediaBatchItemCancelled
	})
	if submitCountA.Load() != 1 || submitCountB.Load() != 0 {
		t.Fatalf("expected exactly 1 submit across cluster, got A=%d B=%d", submitCountA.Load(), submitCountB.Load())
	}

	// 4) 模拟崩溃重启恢复遇到 submitting 过渡态条目：走 ReconcileSubmittingItem 幂等查单对账，绝不重发。
	crashItems := []BatchItem{
		{Index: 0, NodeID: "nc0", Prompt: "p0", Status: agentdto.MediaBatchItemSubmitting, ClientTaskID: "batch:mb-crash:0:1", Attempts: 1},
		{Index: 1, NodeID: "nc1", Prompt: "p1", Status: agentdto.MediaBatchItemSubmitting, ClientTaskID: "batch:mb-crash:1:1", Attempts: 1},
	}
	rawCrash, _ := EncodeItems(crashItems)
	_ = store.CreateMediaBatchTx(context.Background(), &agentmodel.MediaBatch{
		ID: "mb-crash", UserID: "u1", ProjectID: "p1", RunID: "run-lease", Mode: "image",
		Phase: agentdto.MediaBatchPhaseRunning, Concurrency: 2, MaxRetries: 1,
		TotalItems: 2, ItemsJSON: rawCrash, Revision: 1, UpdatedAt: time.Now().UTC(),
	})
	var crashSubmitCalls atomic.Int32
	runnerC := NewRunner(RunnerDeps{
		Store:      store,
		LeaseOwner: "inst-C",
		LeaseTTL:   30 * time.Second,
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		Hooks: Hooks{
			SubmitItem: func(_ context.Context, _ *agentmodel.MediaBatch, _ *BatchItem) (string, error) {
				crashSubmitCalls.Add(1)
				return "should-not-happen", nil
			},
			ReconcileSubmittingItem: func(_ context.Context, _ *agentmodel.MediaBatch, item *BatchItem) (string, string, string, bool, bool, error) {
				if item.ClientTaskID == "batch:mb-crash:0:1" {
					// 第 0 条查到上游已建单成功且在途 -> 直接恢复 submitted + taskID。
					return "task-recovered-0", "", "", false, true, nil
				}
				// 第 1 条确认上游从未建单 -> 收敛 failed，绝不静默重发。
				return "", "", "提交中断，上游未创建任务", false, false, nil
			},
		},
	})
	defer runnerC.Close()

	runnerC.stepBatch(context.Background(), "mb-crash")
	bCrash, _, _ := store.GetMediaBatch(context.Background(), "mb-crash")
	itsCrash, _ := DecodeItems(bCrash.ItemsJSON)
	if itsCrash[0].Status != agentdto.MediaBatchItemSubmitted || itsCrash[0].TaskID != "task-recovered-0" {
		t.Fatalf("expected item 0 recovered as submitted+taskID, got %+v", itsCrash[0])
	}
	if itsCrash[1].Status != agentdto.MediaBatchItemFailed {
		t.Fatalf("expected item 1 converged as failed when not found upstream, got %+v", itsCrash[1])
	}
	if crashSubmitCalls.Load() != 0 {
		t.Fatalf("reconciling submitting items must never re-invoke SubmitItem, got %d", crashSubmitCalls.Load())
	}
}

func TestReviseBatchClearKeysAndAudioSpeed(t *testing.T) {
	store := newStubBatchStore()
	canvas := &stubCanvasPort{
		project: agentdto.CanvasProjectSnapshot{
			ID: "p1", Revision: 1,
			Nodes: []map[string]any{
				{"id": "aud-1", "type": "audio", "title": "配音1", "metadata": map[string]any{"prompt": "欢迎来到画布", "status": "idle"}},
			},
		},
	}
	svc := New(Deps{
		Store:  store,
		Canvas: canvas,
		Media: stubMediaQuote{
			priceFn: func(_ agentdto.MediaTaskRequest) agentdto.MediaPrice {
				return agentdto.MediaPrice{Model: "tts-v1", Amount: 100_000, ReservedAmount: 100_000, ChargeLimit: 100_000}
			},
		},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	defer svc.Runner().Close()

	prep, err := svc.Prepare(context.Background(), PrepareInput{
		UserID: "u1", ProjectID: "p1", ConversationID: "c1", RunID: "r1", CallID: "call1", ApprovalID: "apv-aud",
		Mode: "audio", Items: []PrepareItemInput{{NodeID: "aud-1"}},
		Options:                map[string]any{"audioFormat": "mp3", "audioSpeed": 1.0, "voice": "alloy"},
		MaxCreditsMicrocredits: 5_000_000,
	})
	if err != nil {
		t.Fatalf("Prepare audio batch failed: %v", err)
	}

	// 1) 非法 audioSpeed 越界必须 400 拒绝。
	if _, _, err := svc.ReviseBatch(context.Background(), ReviseBatchInput{
		BatchID: prep.Batch.ID, ApprovalID: "apv-aud", NextApprovalID: "apv-aud-bad",
		UserID: "u1", ProjectID: "p1",
		Patch: map[string]any{"audioSpeed": 5.5},
	}); err == nil {
		t.Fatal("expected out-of-range audioSpeed=5.5 to fail")
	}

	// 2) 合法 clearKeys + 合法 float64 audioSpeed=1.25 生效。
	_, revisedItems, err := svc.ReviseBatch(context.Background(), ReviseBatchInput{
		BatchID: prep.Batch.ID, ApprovalID: "apv-aud", NextApprovalID: "apv-aud-2",
		UserID: "u1", ProjectID: "p1",
		Patch: map[string]any{
			"clearKeys":  []string{"audioFormat", "voice"},
			"audioSpeed": "1.25",
		},
	})
	if err != nil {
		t.Fatalf("ReviseBatch clearKeys + audioSpeed failed: %v", err)
	}
	opts := revisedItems[0].Options
	if _, hasFmt := opts["audioFormat"]; hasFmt {
		t.Fatalf("clearKeys failed to clear audioFormat: %+v", opts)
	}
	if _, hasVoice := opts["voice"]; hasVoice {
		t.Fatalf("clearKeys failed to clear voice: %+v", opts)
	}
	if speed, ok := opts["audioSpeed"].(float64); !ok || speed != 1.25 {
		t.Fatalf("expected float64 audioSpeed=1.25, got %T %v", opts["audioSpeed"], opts["audioSpeed"])
	}
}

func TestExtractIncomingReferencesExpandsAnchorCards(t *testing.T) {
	nodeByID := map[string]map[string]any{
		"char-1": {
			"id": "char-1", "type": "character", "title": "林晚",
			"metadata": map[string]any{
				"characterCard": map[string]any{
					"name":                   "林晚",
					"selectedOutfitId":       "outfit-1",
					"voiceSampleResourceKey": "resource:voice-1",
					"outfits": []any{
						map[string]any{"id": "outfit-1", "label": "日常", "storageKey": "resource:char-img-1"},
					},
				},
			},
		},
		"prod-1": {
			"id": "prod-1", "type": "product", "title": "保温杯",
			"metadata": map[string]any{
				"productCard": map[string]any{
					"name":           "保温杯",
					"activeImageIds": []any{"img-1", "img-2"},
					"images": []any{
						map[string]any{"id": "img-1", "angle": "cutout", "storageKey": "resource:prod-img-1"},
						map[string]any{"id": "img-2", "angle": "front", "storageKey": "resource:prod-img-2"},
					},
				},
			},
		},
	}
	conns := []map[string]any{
		{"fromNodeId": "char-1", "toNodeId": "target-1", "role": "reference"},
		{"fromNodeId": "prod-1", "toNodeId": "target-1", "role": "reference"},
	}

	// 视频模式：角色造型图 + 角色声音样本 + 商品 2 张图 + 锚点锁定提示词
	_, expV := extractIncomingReferences("target-1", "video", nodeByID, conns)
	if len(expV.ImageRefs) != 3 {
		t.Fatalf("video mode expected 3 expanded images, got %+v", expV.ImageRefs)
	}
	if len(expV.AudioRefs) != 1 || expV.AudioRefs[0].StorageKey != "resource:voice-1" {
		t.Fatalf("video mode expected 1 character voice audio, got %+v", expV.AudioRefs)
	}
	if strings.TrimSpace(expV.AnchorPromptBlock) == "" {
		t.Fatalf("expected non-empty anchor prompt block")
	}

	// 图片模式：仅展开 3 张参考图，不注入声音样本
	_, expI := extractIncomingReferences("target-1", "image", nodeByID, conns)
	if len(expI.ImageRefs) != 3 || len(expI.AudioRefs) != 0 {
		t.Fatalf("image mode expected 3 images and 0 audio, got imgs=%+v auds=%+v", expI.ImageRefs, expI.AudioRefs)
	}
}

func TestDirectCreateMaterializeAndSubmitRetrySafety(t *testing.T) {
	store := newStubBatchStore()
	store.runs["run-1"] = &agentdto.AgentRun{ID: "run-1", Status: agentdto.RunStatusWaitingMedia}
	canvas := &stubCanvasPort{
		project: agentdto.CanvasProjectSnapshot{
			ID:       "p1",
			Revision: 1,
			Nodes: []map[string]any{
				{"id": "src-1", "type": "image", "position": map[string]any{"x": 0.0, "y": 0.0}, "width": 320.0, "height": 240.0, "metadata": map[string]any{"storageKey": "resource:src-1", "status": "success"}},
			},
		},
	}

	var mu sync.Mutex
	attemptsByIdx := map[int]int{}
	wokeCh := make(chan string, 1)

	svc := New(Deps{
		Store:            store,
		Canvas:           canvas,
		RetryBackoffBase: 40 * time.Millisecond,
		FastInterval:     5 * time.Second,
		Media: stubMediaQuote{
			priceFn: func(_ agentdto.MediaTaskRequest) agentdto.MediaPrice {
				return agentdto.MediaPrice{Model: "m1", Amount: 100_000, ReservedAmount: 100_000, ChargeLimit: 100_000}
			},
		},
		Hooks: Hooks{
			SubmitItem: func(_ context.Context, _ *agentmodel.MediaBatch, item *BatchItem) (string, error) {
				mu.Lock()
				attemptsByIdx[item.Index]++
				cur := attemptsByIdx[item.Index]
				mu.Unlock()
				if item.Index == 0 && cur == 1 {
					return "", &RetryableSubmitError{Message: "429 Too Many Requests"}
				}
				if item.Index == 1 && cur == 1 {
					// 模拟未知账单 uncertain，即使含 429 字样也绝不允许自动重提！
					item.ForbidAutoRetry = true
					return "", fmt.Errorf("429 upstream uncertain billing")
				}
				return fmt.Sprintf("task-%d-%d", item.Index, cur), nil
			},
			ObserveItem: func(_ context.Context, _ *agentmodel.MediaBatch, _ *BatchItem) (string, string, bool, error) {
				return agentdto.MediaBatchItemSucceeded, "", true, nil
			},
			WakeRun: func(_ context.Context, _ *agentmodel.MediaBatch, reason string) {
				select {
				case wokeCh <- reason:
				default:
				}
			},
		},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	defer svc.Runner().Close()

	prepared, err := svc.Prepare(context.Background(), PrepareInput{
		UserID: "u1", ProjectID: "p1", ConversationID: "c1", RunID: "run-1", CallID: "call-1", ApprovalID: "apv-1",
		Mode:       "image",
		GroupTitle: "自动编组测试",
		Items: []PrepareItemInput{
			{Title: "图1", Prompt: "p1", SourceNodeIDs: []string{"src-1"}, Size: "1:1"},
			{Title: "图2", Prompt: "p2", SourceNodeIDs: []string{"src-1"}, Size: "3:4"},
		},
	})
	if err != nil {
		t.Fatalf("Prepare direct items failed: %v", err)
	}
	if len(canvas.appliedOp) != 0 {
		t.Fatalf("Prepare must not touch canvas before activation, got %d ops", len(canvas.appliedOp))
	}
	changed, err := svc.MaterializeOnActivate(context.Background(), prepared.Batch)
	if err != nil || changed == nil || len(canvas.appliedOp) != 1 {
		t.Fatalf("MaterializeOnActivate failed: changed=%+v ops=%d err=%v", changed, len(canvas.appliedOp), err)
	}

	svc.Runner().Start(prepared.Batch.ID)
	select {
	case reason := <-wokeCh:
		if reason != agentdto.MediaBatchPhaseDone {
			t.Fatalf("expected phase done, got %s", reason)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for batch runner")
	}

	finalBatch, _, _ := store.GetMediaBatch(context.Background(), prepared.Batch.ID)
	finalItems, _ := DecodeItems(finalBatch.ItemsJSON)
	if finalItems[0].Status != agentdto.MediaBatchItemSucceeded || finalItems[0].Attempts != 2 {
		t.Fatalf("item 0 expected auto-retried and succeeded on attempt 2, got %+v", finalItems[0])
	}
	if finalItems[1].Status != agentdto.MediaBatchItemFailed || finalItems[1].Attempts != 1 {
		t.Fatalf("item 1 with ForbidAutoRetry/uncertain must NOT auto-retry, got %+v", finalItems[1])
	}
}

func TestIsSafeAutoRetryFailureRejectsContextErrors(t *testing.T) {
	batch := &agentmodel.MediaBatch{ID: "mb-ctx", MaxRetries: 2}
	item := &BatchItem{Index: 0, Attempts: 1, RetryCount: 0, CanAutoRetry: true}
	if IsSafeAutoRetryFailure(batch, item, "429 rate limit", context.Canceled) {
		t.Fatal("context.Canceled 即使带 429/CanAutoRetry 也不得自动重试")
	}
	if IsSafeAutoRetryFailure(batch, item, "429 rate limit", context.DeadlineExceeded) {
		t.Fatal("context.DeadlineExceeded 即使带 429/CanAutoRetry 也不得自动重试")
	}
}

func TestCloseAfterStopTraversesAllNonDoneBatchesAndWakesIdleBackoffWorker(t *testing.T) {
	store := newStubBatchStore()
	now := time.Now().UTC()
	futureRetry := now.Add(10 * time.Minute)

	items1, _ := EncodeItems([]BatchItem{
		{Index: 0, NodeID: "n1", Status: agentdto.MediaBatchItemPending, NextRetryAt: &futureRetry},
	})
	items2, _ := EncodeItems([]BatchItem{
		{Index: 0, NodeID: "n2", Status: agentdto.MediaBatchItemPending},
	})
	_ = store.CreateMediaBatchTx(context.Background(), &agentmodel.MediaBatch{
		ID: "mb-stop-1", UserID: "u1", ProjectID: "p1", ConversationID: "c1", RunID: "run-multi-stop",
		Mode: "image", Phase: agentdto.MediaBatchPhaseRunning, TotalItems: 1, Concurrency: 1,
		ItemsJSON: items1, Revision: 1, CreatedAt: now, UpdatedAt: now,
	})
	_ = store.CreateMediaBatchTx(context.Background(), &agentmodel.MediaBatch{
		ID: "mb-stop-2", UserID: "u1", ProjectID: "p1", ConversationID: "c1", RunID: "run-multi-stop",
		Mode: "image", Phase: agentdto.MediaBatchPhaseApproval, TotalItems: 1, Concurrency: 1,
		ItemsJSON: items2, Revision: 1, CreatedAt: now.Add(time.Second), UpdatedAt: now.Add(time.Second),
	})

	runner := NewRunner(RunnerDeps{
		Store:        store,
		FastInterval: 30 * time.Second,
		SlowInterval: 60 * time.Second,
		Hooks: Hooks{
			SubmitItem: func(_ context.Context, _ *agentmodel.MediaBatch, _ *BatchItem) (string, error) {
				t.Fatal("处于退避冷却期且立即被 CloseAfterStop 取消的批次不应再提交")
				return "", nil
			},
		},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	defer runner.Close()

	// 启动第一个批次的 worker，它会进入长达 30s 的退避/兜底 sleep timer。
	if !runner.Start("mb-stop-1") {
		t.Fatal("expected runner.Start to succeed")
	}
	// 等待 worker 挂载进入 active
	deadline := time.Now().Add(time.Second)
	for runner.ActiveCount() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}

	if err := runner.CloseAfterStop(context.Background(), "run-multi-stop"); err != nil {
		t.Fatalf("CloseAfterStop failed: %v", err)
	}

	// 验证同 runID 下两个非 done 批次全部收敛为 done 且 pending 置为 cancelled。
	for _, id := range []string{"mb-stop-1", "mb-stop-2"} {
		b, found, _ := store.GetMediaBatch(context.Background(), id)
		if !found || b.Phase != agentdto.MediaBatchPhaseDone {
			t.Fatalf("batch %s expected phase=done, got %+v", id, b)
		}
		its, _ := DecodeItems(b.ItemsJSON)
		if len(its) != 1 || its[0].Status != agentdto.MediaBatchItemCancelled {
			t.Fatalf("batch %s expected item cancelled, got %+v", id, its)
		}
	}

	// 验证 inFlight==0 时 CloseAfterStop 无条件调用 signalWake，worker 在 1s 内立即退出（无需等待 30s sleep timer）。
	exitDeadline := time.Now().Add(1 * time.Second)
	for runner.ActiveCount() > 0 && time.Now().Before(exitDeadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if runner.ActiveCount() != 0 {
		t.Fatalf("expected worker to wake immediately and exit, still active=%d", runner.ActiveCount())
	}
}
