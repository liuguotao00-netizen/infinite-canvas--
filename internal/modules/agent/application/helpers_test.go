package application

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/shared/canvascap"
)

const testRunID = "run-test-1"

type fakeModelStep struct {
	mu         sync.Mutex
	calls      []agentdto.ModelStepInput
	execute    func(input agentdto.ModelStepInput, onDelta func(kind, delta string)) (agentdto.ModelStepResult, error)
	executeCtx func(ctx context.Context, input agentdto.ModelStepInput, onDelta func(kind, delta string)) (agentdto.ModelStepResult, error)
}

func (f *fakeModelStep) ExecuteTextStep(ctx context.Context, input agentdto.ModelStepInput, onDelta func(kind, delta string)) (agentdto.ModelStepResult, error) {
	f.mu.Lock()
	f.calls = append(f.calls, input)
	execCtx := f.executeCtx
	exec := f.execute
	f.mu.Unlock()
	if execCtx != nil {
		return execCtx(ctx, input, onDelta)
	}
	if exec != nil {
		return exec(input, onDelta)
	}
	return agentdto.ModelStepResult{Text: "ok", TaskID: "task-1"}, nil
}

func (f *fakeModelStep) snapshot() []agentdto.ModelStepInput {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]agentdto.ModelStepInput(nil), f.calls...)
}

// testFence 返回 insertActiveRun 默认租约（owner-1, epoch=1）对应的不可变 RunLeaseFence。
func testFence(runID string) agentdto.RunLeaseFence {
	return agentdto.RunLeaseFence{RunID: runID, LeaseOwner: "owner-1", LeaseEpoch: 1}
}

// runFenceFromRun 根据给定 AgentRun 的当前租约快照构造不可变 RunLeaseFence。
func runFenceFromRun(run *agentdto.AgentRun) agentdto.RunLeaseFence {
	if run == nil {
		return agentdto.RunLeaseFence{}
	}
	return agentdto.RunLeaseFence{RunID: run.ID, LeaseOwner: run.LeaseOwner, LeaseEpoch: run.LeaseEpoch}
}

type fakeCatalog struct {
	mu          sync.Mutex
	resolves    []agentdto.ModelSelection
	excludes    [][]string
	resolve     func(selection agentdto.ModelSelection, exclude []string) (agentdto.ResolvedModelInfo, error)
	listModels  func(mode string) ([]map[string]any, error)
	preflight   func(input map[string]any) (map[string]any, error)
	textModels  []agentdto.ResolvedModelInfo
	listTextErr error
	genConfig   map[string]any
}

func (f *fakeCatalog) ResolveTextModel(_ context.Context, _ string, selection agentdto.ModelSelection, excludeRouteIDs []string) (agentdto.ResolvedModelInfo, error) {
	f.mu.Lock()
	f.resolves = append(f.resolves, selection)
	f.excludes = append(f.excludes, append([]string(nil), excludeRouteIDs...))
	f.mu.Unlock()
	if f.resolve != nil {
		return f.resolve(selection, excludeRouteIDs)
	}
	return defaultResolvedModel(selection), nil
}

func (f *fakeCatalog) ListTextModels(_ context.Context, _ string) ([]agentdto.ResolvedModelInfo, error) {
	if f.listTextErr != nil {
		return nil, f.listTextErr
	}
	if f.textModels != nil {
		return append([]agentdto.ResolvedModelInfo(nil), f.textModels...), nil
	}
	return []agentdto.ResolvedModelInfo{defaultResolvedModel(agentdto.ModelSelection{LogicalModelID: "logical-1"})}, nil
}

func defaultResolvedModel(selection agentdto.ModelSelection) agentdto.ResolvedModelInfo {
	return agentdto.ResolvedModelInfo{
		RouteID: "route-1", LogicalModelID: selection.LogicalModelID, ChannelID: "ch-1", ModelKey: "text-model",
		DisplayName: "Text Model", Config: map[string]any{"channelId": "ch-1", "model": "text-model"},
		ThinkingLevels: []string{"off", "low", "medium", "high"}, ThinkingDefault: "low", SupportsThinking: true,
		SupportsNativeTools: true, ContextWindow: 128000, MaxTokens: 16384,
	}
}

func (f *fakeCatalog) ListMediaModels(_ context.Context, _, mode, _, _ string, _ []string) ([]map[string]any, error) {
	if f.listModels != nil {
		return f.listModels(mode)
	}
	return []map[string]any{{
		"selection": map[string]any{"kind": "channel", "channelId": "ch-1", "modelKey": mode + "-model"},
		"model":     mode + "-model", "channelId": "ch-1", "label": mode + " model", "available": true,
	}}, nil
}

func (f *fakeCatalog) PreflightMedia(_ context.Context, _ string, input map[string]any) (map[string]any, error) {
	if f.preflight != nil {
		return f.preflight(input)
	}
	return realisticPreflightMediaResult(input), nil
}

// realisticPreflightMediaResult 复刻真实 channels/service.PreflightMediaCandidates 的 normalized 输出结构
// （恒定包含 size/quality/vquality 空串占位与 count: 1），防止假预检掩盖重报价参数校验回归。
func realisticPreflightMediaResult(input map[string]any) map[string]any {
	mode := stringValue(input["mode"])
	model := stringValue(input["modelKey"])
	if model == "" {
		model = mode + "-model"
	}
	channelID := stringValue(input["channelId"])
	if channelID == "" {
		channelID = "ch-1"
	}
	selection := map[string]any{"kind": "channel", "channelId": channelID, "modelKey": model}
	if logicalID := stringValue(input["logicalModelId"]); logicalID != "" {
		model = logicalID
		channelID = ""
		selection = map[string]any{"kind": "logical", "logicalModelId": logicalID}
	}
	normalized := map[string]any{
		"model":     model,
		"channelId": channelID,
		"selection": selection,
		"size":      stringValue(input["size"]),
		"quality":   stringValue(input["quality"]),
		"vquality":  stringValue(input["vquality"]),
		"count":     1,
	}
	if n, ok := testFloatNumber(input["count"]); ok {
		normalized["count"] = int(n)
	}
	for _, key := range []string{"generateAudio", "watermark", "imageParameters", "voice", "instructions", "audioFormat", "audioSpeed"} {
		if value, exists := input[key]; exists {
			normalized[key] = value
		}
	}
	if seconds, ok := testFloatNumber(input["seconds"]); ok {
		normalized["videoSeconds"] = int(seconds)
	}
	return map[string]any{
		"ok": true, "mode": mode, "model": model, "channelId": channelID,
		"selection": selection, "normalized": normalized,
	}
}

func (f *fakeCatalog) GenerationConfig(_ context.Context, _ string, _ agentdto.ModelSelection) (map[string]any, error) {
	if f.genConfig != nil {
		return f.genConfig, nil
	}
	return map[string]any{"models": map[string]any{"text": "text-model"}}, nil
}

type fakeCanvas struct {
	mu                    sync.Mutex
	project               agentdto.CanvasProjectSnapshot
	applies               [][]map[string]any
	mutations             []string
	baseRevisions         []int64
	receipts              map[string]agentdto.CanvasApplyResult
	snapshotReceipts      map[string]agentdto.CanvasSemanticSnapshotResult
	renameTo              string
	applyError            error
	undoError             error
	beforeSemanticOmitted bool
	getProjectCalls       int
}

func newFakeCanvas() *fakeCanvas {
	return &fakeCanvas{project: agentdto.CanvasProjectSnapshot{
		ID: "p1", Title: "测试画布", Revision: 1,
		Nodes: []map[string]any{
			{"id": "n1", "type": "text", "title": "源节点", "position": map[string]any{"x": 0, "y": 0}, "width": 340.0, "height": 240.0, "metadata": map[string]any{"content": "hello", "status": "success"}},
			{"id": "v1", "type": "video", "title": "视频", "position": map[string]any{"x": 400, "y": 0}, "width": 420.0, "height": 236.0, "metadata": map[string]any{"content": "/api/resources/r1/file", "storageKey": "sk-video", "status": "success"}},
		},
		Connections: []map[string]any{},
		Raw:         map[string]any{"viewport": map[string]any{"x": 0.0, "y": 0.0, "zoom": 1.0}, "autoTitlePending": true},
	}}
}

func (f *fakeCanvas) GetProject(_ context.Context, _ string, _ string) (agentdto.CanvasProjectSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.getProjectCalls++
	raw, err := json.Marshal(f.project)
	if err != nil {
		return agentdto.CanvasProjectSnapshot{}, err
	}
	var snapshot agentdto.CanvasProjectSnapshot
	err = json.Unmarshal(raw, &snapshot)
	return snapshot, err
}

func (f *fakeCanvas) projectCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.getProjectCalls
}

func (f *fakeCanvas) NotifyCommitted(context.Context, string, string) {}
func (f *fakeCanvas) ApplyInUnit(ctx context.Context, _ any, u, p, key string, rev int64, ops []map[string]any) error {
	_, e := f.ApplyOperations(ctx, u, p, key, rev, ops)
	return e
}
func (f *fakeCanvas) snapshotDocLocked() map[string]any {
	doc := cloneAnyMap(f.project.Raw)
	if doc == nil {
		doc = map[string]any{}
	}
	if strings.TrimSpace(f.project.Title) != "" {
		doc["title"] = f.project.Title
	}
	if f.project.Nodes != nil {
		rawNodes, _ := json.Marshal(f.project.Nodes)
		var nodes []any
		_ = json.Unmarshal(rawNodes, &nodes)
		doc["nodes"] = nodes
	} else {
		doc["nodes"] = []any{}
	}
	if f.project.Connections != nil {
		rawConns, _ := json.Marshal(f.project.Connections)
		var conns []any
		_ = json.Unmarshal(rawConns, &conns)
		doc["connections"] = conns
	} else {
		doc["connections"] = []any{}
	}
	return doc
}

func (f *fakeCanvas) applyOperationsLocked(mutationID string, baseRevision int64, operations []map[string]any) (agentdto.CanvasSemanticSnapshotResult, error) {
	if f.applyError != nil {
		return agentdto.CanvasSemanticSnapshotResult{}, f.applyError
	}
	if f.snapshotReceipts != nil {
		if existing, ok := f.snapshotReceipts[mutationID]; ok {
			existing.Replayed = true
			return existing, nil
		}
	}
	if baseRevision > 0 && baseRevision != f.project.Revision {
		return agentdto.CanvasSemanticSnapshotResult{}, errors.New("canvas revision conflict")
	}
	beforeDoc := f.snapshotDocLocked()
	beforeHash := canvascap.SnapshotHash(beforeDoc)
	beforeSemanticRaw, err := canvascap.ExtractSemanticSnapshot(beforeDoc)
	if err != nil {
		return agentdto.CanvasSemanticSnapshotResult{}, err
	}
	f.applies = append(f.applies, operations)
	f.mutations = append(f.mutations, mutationID)
	f.baseRevisions = append(f.baseRevisions, baseRevision)
	for _, op := range operations {
		switch stringValue(op["type"]) {
		case "create_node":
			if node, ok := op["node"].(map[string]any); ok {
				f.project.Nodes = append(f.project.Nodes, cloneAnyMap(node))
			}
		case "create_connection":
			if conn, ok := op["connection"].(map[string]any); ok {
				f.project.Connections = append(f.project.Connections, cloneAnyMap(conn))
			}
		case "remove_connection":
			target := stringValue(op["id"])
			next := make([]map[string]any, 0, len(f.project.Connections))
			for _, conn := range f.project.Connections {
				if stringValue(conn["id"]) != target {
					next = append(next, conn)
				}
			}
			f.project.Connections = next
		case "patch_node":
			if node := testFindNode(f.project.Nodes, stringValue(op["id"])); node != nil {
				if patch, ok := op["patch"].(map[string]any); ok {
					for key, value := range patch {
						testSetPath(node, strings.Split(key, "."), value)
					}
				}
			}
		case "remove_node":
			target := stringValue(op["id"])
			next := make([]map[string]any, 0, len(f.project.Nodes))
			for _, node := range f.project.Nodes {
				if stringValue(node["id"]) != target {
					next = append(next, node)
				}
			}
			f.project.Nodes = next
		}
	}
	f.project.Revision++
	afterDoc := f.snapshotDocLocked()
	afterHash := canvascap.SnapshotHash(afterDoc)
	snap := agentdto.CanvasSemanticSnapshotResult{
		Revision:              f.project.Revision,
		MutationID:            mutationID,
		BeforeSnapshotHash:    beforeHash,
		AfterSnapshotHash:     afterHash,
		BeforeSemanticOmitted: f.beforeSemanticOmitted,
	}
	if !f.beforeSemanticOmitted {
		snap.BeforeSemanticJSON = string(beforeSemanticRaw)
	}
	if f.receipts == nil {
		f.receipts = map[string]agentdto.CanvasApplyResult{}
	}
	if f.snapshotReceipts == nil {
		f.snapshotReceipts = map[string]agentdto.CanvasSemanticSnapshotResult{}
	}
	f.receipts[mutationID] = agentdto.CanvasApplyResult{Revision: snap.Revision, MutationID: mutationID}
	f.snapshotReceipts[mutationID] = snap
	return snap, nil
}

func (f *fakeCanvas) ApplyOperations(_ context.Context, _, _ string, mutationID string, baseRevision int64, operations []map[string]any) (agentdto.CanvasApplyResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	snap, err := f.applyOperationsLocked(mutationID, baseRevision, operations)
	if err != nil {
		return agentdto.CanvasApplyResult{}, err
	}
	return agentdto.CanvasApplyResult{Revision: snap.Revision, MutationID: snap.MutationID}, nil
}

func (f *fakeCanvas) ApplyOperationsWithSnapshot(_ context.Context, _, _ string, mutationID string, baseRevision int64, operations []map[string]any) (agentdto.CanvasSemanticSnapshotResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.applyOperationsLocked(mutationID, baseRevision, operations)
}

func (f *fakeCanvas) UndoSemanticSnapshot(_ context.Context, _, _ string, expectedHash, beforeHash, beforeSemanticJSON string, checkBusyTx func(unit any) error) (agentdto.CanvasSemanticUndoResult, error) {
	if checkBusyTx != nil {
		if err := checkBusyTx(nil); err != nil {
			return agentdto.CanvasSemanticUndoResult{}, err
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.undoError != nil {
		return agentdto.CanvasSemanticUndoResult{}, f.undoError
	}
	currentDoc := f.snapshotDocLocked()
	if canvascap.SnapshotHash(currentDoc) != expectedHash {
		return agentdto.CanvasSemanticUndoResult{}, canvasSnapshotConflictError("画布已有后续变更，无法撤销此步骤")
	}
	var beforeDoc map[string]any
	if err := json.Unmarshal([]byte(beforeSemanticJSON), &beforeDoc); err != nil || beforeDoc == nil || canvascap.SnapshotHash(beforeDoc) != beforeHash {
		return agentdto.CanvasSemanticUndoResult{}, errors.New("语义快照损坏")
	}
	if err := canvascap.MergeSemanticSnapshotIntoDoc(currentDoc, json.RawMessage(beforeSemanticJSON)); err != nil {
		return agentdto.CanvasSemanticUndoResult{}, err
	}
	f.project.Raw = currentDoc
	f.project.Title, _ = currentDoc["title"].(string)
	f.project.Nodes = mapsFromRawAny(currentDoc["nodes"])
	f.project.Connections = mapsFromRawAny(currentDoc["connections"])
	f.project.Revision++
	return agentdto.CanvasSemanticUndoResult{
		Revision:            f.project.Revision,
		CurrentSnapshotHash: canvascap.SnapshotHash(currentDoc),
	}, nil
}

func mapsFromRawAny(v any) []map[string]any {
	raw, _ := json.Marshal(v)
	var out []map[string]any
	_ = json.Unmarshal(raw, &out)
	if out == nil {
		return []map[string]any{}
	}
	return out
}

func testFindNode(nodes []map[string]any, id string) map[string]any {
	for _, node := range nodes {
		if stringValue(node["id"]) == id {
			return node
		}
	}
	return nil
}

func testSetPath(target map[string]any, parts []string, value any) {
	if len(parts) == 0 {
		return
	}
	current := target
	for _, part := range parts[:len(parts)-1] {
		next, ok := current[part].(map[string]any)
		if !ok {
			next = map[string]any{}
			current[part] = next
		}
		current = next
	}
	key := parts[len(parts)-1]
	if value == nil {
		delete(current, key)
		return
	}
	current[key] = value
}

func cloneAnyMap(input map[string]any) map[string]any {
	raw, _ := json.Marshal(input)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}

func (f *fakeCanvas) RenameProject(_ context.Context, _, _ string, title string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.renameTo = title
	f.project.Title = title
	return nil
}

func (f *fakeCanvas) applyCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.applies)
}

func (f *fakeCanvas) allOps() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []map[string]any
	for _, batch := range f.applies {
		out = append(out, batch...)
	}
	return out
}

type fakeSkills struct {
	entries []agentdto.SkillCatalogEntry
	files   map[string]string
}

func (f *fakeSkills) ListAvailableSkills(_ context.Context, _ string) ([]agentdto.SkillCatalogEntry, error) {
	return append([]agentdto.SkillCatalogEntry(nil), f.entries...), nil
}

func (f *fakeSkills) ReadSkillFile(_ context.Context, _, skillID, filePath string) (string, error) {
	if f.files == nil {
		return "file-content", nil
	}
	if strings.TrimSpace(filePath) == "" {
		filePath = "SKILL.md"
	}
	if value, ok := f.files[skillID+":"+filePath]; ok {
		return value, nil
	}
	return "", context.Canceled
}

type fakeMedia struct {
	db               *gorm.DB
	mu               sync.Mutex
	requests         []agentdto.MediaTaskRequest
	result           agentdto.MediaTaskResult
	getResult        *agentdto.MediaTaskResult
	taskErr          error
	createErr        error
	onCreate         func(ctx context.Context, req agentdto.MediaTaskRequest) error
	quoteAmount      int64
	quoteReserved    int64
	quoteHoldLimit   int64
	quoteChargeLimit int64
	quoteErr         error
}

func (f *fakeMedia) requestCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

func (f *fakeMedia) QuoteMedia(context.Context, agentdto.MediaTaskRequest) (agentdto.MediaPrice, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.quoteErr != nil {
		return agentdto.MediaPrice{}, f.quoteErr
	}
	amount := f.quoteAmount
	if amount <= 0 {
		amount = 120000
	}
	return agentdto.MediaPrice{
		Amount: amount, ReservedAmount: f.quoteReserved, AuthorizedHoldLimit: f.quoteHoldLimit, ChargeLimit: f.quoteChargeLimit,
		Model: "demo", Channel: "ch-1", Tier: "tier", Version: 1,
	}, nil
}
func (f *fakeMedia) CreateAndWaitTask(ctx context.Context, req agentdto.MediaTaskRequest, onTask func(string)) (agentdto.MediaTaskResult, error) {
	f.mu.Lock()
	hook := f.onCreate
	if f.createErr != nil {
		err := f.createErr
		f.mu.Unlock()
		return agentdto.MediaTaskResult{}, err
	}
	if req.Consume != nil {
		if err := f.db.Transaction(func(tx *gorm.DB) error { return req.Consume(tx) }); err != nil {
			f.mu.Unlock()
			return agentdto.MediaTaskResult{}, err
		}
	}
	f.requests = append(f.requests, req)
	f.mu.Unlock()
	if hook != nil {
		if err := hook(ctx, req); err != nil {
			return agentdto.MediaTaskResult{}, err
		}
	}
	taskID := f.result.TaskID
	if taskID == "" {
		taskID = "task-media-1"
	}
	if onTask != nil {
		onTask(taskID)
	}
	if f.taskErr != nil {
		return agentdto.MediaTaskResult{TaskID: taskID}, f.taskErr
	}
	if f.result.TaskID == "" {
		return agentdto.MediaTaskResult{
			TaskID: taskID, Status: "succeeded",
			Result: map[string]any{"media": []any{map[string]any{
				"dataUrl": "/api/resources/r-media/file", "storageKey": "sk-media", "mimeType": "image/png",
				"width": 512, "height": 512, "bytes": 123,
			}}},
		}, nil
	}
	return f.result, nil
}

func (f *fakeMedia) AgentMediaTaskID(_ context.Context, userID, projectID, nodeID, attemptID string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, req := range f.requests {
		if req.UserID == userID && req.ProjectID == projectID && req.NodeID == nodeID && req.ClientTaskID == attemptID {
			return "task-media-1", nil
		}
	}
	return "", errors.New("未找到任务")
}
func (f *fakeMedia) GetTask(_ context.Context, _, taskID string) (agentdto.MediaTaskResult, error) {
	if f.getResult != nil {
		return *f.getResult, nil
	}
	return agentdto.MediaTaskResult{TaskID: taskID, Status: "succeeded", Result: map[string]any{"media": []any{map[string]any{"dataUrl": "/api/resources/r/file"}}}}, nil
}

func newTestService(t *testing.T, ports Ports) (*gorm.DB, *Service) {
	t.Helper()
	db := testdb.OpenTestDB(t)
	if media, ok := ports.Media.Media.(*fakeMedia); ok {
		media.db = db
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := NewService(db, ports, Config{
		InstanceID: "test-instance", LeaseTTL: 5 * time.Second, LeaseHeartbeat: time.Second,
		RecoveryInterval: time.Second, CleanupInterval: time.Second, RunRetention: 24 * time.Hour, RunTimeout: 30 * time.Second,
	}, logger, nil)
	t.Cleanup(func() { svc.Close(time.Second) })
	return db, svc
}

func testStateJSON(t *testing.T, state *runState) string {
	t.Helper()
	raw, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func insertActiveRun(t *testing.T, svc *Service, mutate func(*agentdto.AgentRun)) *agentdto.AgentRun {
	t.Helper()
	now := time.Now().UTC()
	expires := now.Add(time.Minute)
	state := &runState{
		Prompt: "请读取画布", SelectedNodeIDs: []string{"n1"}, AgentState: initialAgentState(),
		ThinkingLevel: "high", UserThinkingLevel: "high",
		Model: defaultResolvedModel(agentdto.ModelSelection{LogicalModelID: "logical-1"}), RouteID: "route-1",
	}
	run := &agentdto.AgentRun{
		ID: testRunID, UserID: "u1", ProjectID: "p1", ConversationID: "c1", Status: agentdto.RunStatusRunning,
		IdempotencyKey: "idem-test", RequestHash: "hash", ModelSelectionJSON: `{"logicalModelId":"logical-1"}`,
		ThinkingLevel: "high", AgentTurnID: "turn-1", MaxCredits: 200, MaxSteps: 10,
		StateJSON: testStateJSON(t, state), Revision: 1, LeaseOwner: "owner-1", LeaseEpoch: 1,
		LeaseExpiresAt: &expires, CreatedAt: now, UpdatedAt: now,
	}
	if mutate != nil {
		mutate(run)
	}
	if err := svc.store.CreateRun(context.Background(), run); err != nil {
		t.Fatal(err)
	}
	return run
}

func waitFor(t *testing.T, timeout time.Duration, condition func() bool, message string) {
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

func eventsForRun(t *testing.T, svc *Service, runID string) []agentdto.AgentRunEvent {
	t.Helper()
	events, err := svc.store.ListEventsAfter(context.Background(), runID, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	return events
}

type fakeTurnUsage struct {
	mu    sync.Mutex
	usage agentdto.TurnUsage
	err   error
}

func (f *fakeTurnUsage) TurnUsage(context.Context, string, string) (agentdto.TurnUsage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.usage, f.err
}

func (f *fakeTurnUsage) set(usage agentdto.TurnUsage) {
	f.mu.Lock()
	f.usage = usage
	f.mu.Unlock()
}

// fakeVideoAnalysis 是 Agent 应用测试使用的最小视频会话端口；详细取帧行为在 video_analysis_test.go 中按场景注入。
type fakeVideoAnalysis struct {
	mu        sync.Mutex
	starts    []agentdto.VideoAnalysisSource
	ended     []string
	duration  int64
	sessionID string
}

func (f *fakeVideoAnalysis) Start(_ context.Context, _ string, source agentdto.VideoAnalysisSource) (agentdto.VideoAnalysisSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.starts = append(f.starts, source)
	duration := f.duration
	if duration <= 0 {
		duration = 5000
	}
	id := f.sessionID
	if id == "" {
		id = "video-session-1"
	}
	return agentdto.VideoAnalysisSession{ID: id, DurationMs: duration}, nil
}

func (f *fakeVideoAnalysis) Frames(_ context.Context, _ string, _ string, window agentdto.VideoFrameWindow) (agentdto.VideoFrameBatch, error) {
	frames := []agentdto.VideoFrame{}
	if window.StartMs < window.EndMs {
		frames = append(frames, agentdto.VideoFrame{
			TimestampMs: window.StartMs, JPEG: []byte{0xff, 0xd8, 0xff, 0xd9}, Digest: "frame-1",
		})
	}
	return agentdto.VideoFrameBatch{Frames: frames}, nil
}

func (f *fakeVideoAnalysis) End(_ string, sessionID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ended = append(f.ended, sessionID)
}
