package payment

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
)

type stubPaymentStore struct {
	mu         sync.Mutex
	permission agentdto.SessionPermission
	runs       map[string]*agentdto.AgentRun
	budgets    map[string]*agentmodel.TurnBudget
	cards      map[string]agentdto.ActionCard
	observed   map[string]string
	deltaTasks int
	deltaSecs  int
	superseded bool
}

func newStubPaymentStore() *stubPaymentStore {
	return &stubPaymentStore{
		permission: agentdto.SessionPermission{Mode: "auto", Version: 1, MaxCreditsMicrocredits: 100_000_000},
		runs:       map[string]*agentdto.AgentRun{},
		budgets:    map[string]*agentmodel.TurnBudget{},
		cards:      map[string]agentdto.ActionCard{},
		observed:   map[string]string{},
	}
}

func (s *stubPaymentStore) Transaction(_ context.Context, fn func(tx Store) error) error {
	return fn(s)
}

func (s *stubPaymentStore) Permission(_ context.Context, _, _, _ string) (agentdto.SessionPermission, error) {
	return s.permission, nil
}

func (s *stubPaymentStore) GetRun(_ context.Context, runID string) (*agentdto.AgentRun, bool, error) {
	run, ok := s.runs[runID]
	if !ok {
		return nil, false, nil
	}
	copied := *run
	return &copied, true, nil
}

func (s *stubPaymentStore) GetTurnBudget(_ context.Context, scopeKey string) (*agentmodel.TurnBudget, bool, error) {
	b, ok := s.budgets[scopeKey]
	if !ok {
		return nil, false, nil
	}
	copied := *b
	return &copied, true, nil
}

func (s *stubPaymentStore) GetTurnBudgetForUpdate(ctx context.Context, scopeKey string) (*agentmodel.TurnBudget, bool, error) {
	return s.GetTurnBudget(ctx, scopeKey)
}

func (s *stubPaymentStore) CreateTurnBudgetIfAbsent(_ context.Context, budget *agentmodel.TurnBudget) (bool, error) {
	if _, ok := s.budgets[budget.ScopeKey]; ok {
		return false, nil
	}
	copied := *budget
	s.budgets[budget.ScopeKey] = &copied
	return true, nil
}

func (s *stubPaymentStore) UpdateTurnBudgetCAS(_ context.Context, scopeKey string, expectedVersion int64, updates map[string]any) (bool, error) {
	b, ok := s.budgets[scopeKey]
	if !ok || b.Version != expectedVersion {
		return false, nil
	}
	if v, ok := updates["version"].(int64); ok {
		b.Version = v
	}
	return true, nil
}

func (s *stubPaymentStore) ActionCards(_ context.Context, _, _, _, approvalID string) ([]agentdto.ActionCard, error) {
	card, ok := s.cards[approvalID]
	if !ok {
		return nil, nil
	}
	return []agentdto.ActionCard{card}, nil
}

func (s *stubPaymentStore) SupersedeAction(_ context.Context, _, next agentdto.ActionCard, _ string, _ time.Time) error {
	s.superseded = true
	s.cards[next.Approval.ID] = next
	return nil
}

func (s *stubPaymentStore) ConsumePayment(_ context.Context, _ any, _ agentdto.ActionCard) error {
	return nil
}

func (s *stubPaymentStore) FinishAction(_ context.Context, attemptID, state, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.observed[attemptID] = state
	return nil
}

func (s *stubPaymentStore) MarkObserved(_ context.Context, attemptID, state, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.observed[attemptID] = state
	return nil
}

func (s *stubPaymentStore) IncrementRunMediaCountTx(_ context.Context, _ string, deltaTasks, deltaVideoSecs int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deltaTasks += deltaTasks
	s.deltaSecs += deltaVideoSecs
	return nil
}

type stubCanvas struct {
	project agentdto.CanvasProjectSnapshot
}

func (c stubCanvas) GetProject(_ context.Context, _, _ string) (agentdto.CanvasProjectSnapshot, error) {
	return c.project, nil
}
func (c stubCanvas) ApplyOperations(_ context.Context, _, _, _ string, _ int64, _ []map[string]any) (agentdto.CanvasApplyResult, error) {
	return agentdto.CanvasApplyResult{}, nil
}
func (c stubCanvas) ApplyOperationsWithSnapshot(_ context.Context, _, _, _ string, _ int64, _ []map[string]any) (agentdto.CanvasSemanticSnapshotResult, error) {
	return agentdto.CanvasSemanticSnapshotResult{}, nil
}
func (c stubCanvas) UndoSemanticSnapshot(_ context.Context, _, _, _, _, _ string, _ func(any) error) (agentdto.CanvasSemanticUndoResult, error) {
	return agentdto.CanvasSemanticUndoResult{}, nil
}
func (c stubCanvas) RenameProject(_ context.Context, _, _, _ string) error { return nil }

type stubMediaPort struct {
	price agentdto.MediaPrice
}

func (m stubMediaPort) QuoteMedia(_ context.Context, _ agentdto.MediaTaskRequest) (agentdto.MediaPrice, error) {
	return m.price, nil
}
func (m stubMediaPort) AgentMediaTaskID(_ context.Context, _, _, _, _ string) (string, error) {
	return "", nil
}
func (m stubMediaPort) CreateAndWaitTask(_ context.Context, _ agentdto.MediaTaskRequest, _ func(string)) (agentdto.MediaTaskResult, error) {
	return agentdto.MediaTaskResult{}, nil
}
func (m stubMediaPort) GetTask(_ context.Context, _, _ string) (agentdto.MediaTaskResult, error) {
	return agentdto.MediaTaskResult{}, nil
}

type stubUsagePort struct {
	usage agentdto.TurnUsage
}

func (u stubUsagePort) TurnUsage(_ context.Context, _, _ string) (agentdto.TurnUsage, error) {
	return u.usage, nil
}

type stubExecutor struct {
	previewFn func(ctx context.Context, in MediaPreviewInput) (MediaPreviewOutput, error)
}

func (e stubExecutor) PreviewMedia(ctx context.Context, input MediaPreviewInput) (MediaPreviewOutput, error) {
	return e.previewFn(ctx, input)
}
func (e stubExecutor) SubmitApproved(_ context.Context, _ agentdto.ActionIntent, _ agentdto.MediaTaskRequest) (map[string]any, error) {
	return map[string]any{"ok": true}, nil
}

func TestDecideAuthorizationFreeAndNonFree(t *testing.T) {
	perm := agentdto.SessionPermission{Mode: "auto", Version: 1, MaxCreditsMicrocredits: 10_000_000}
	turn := Turn{
		TurnID: "turn-1", Trusted: true, UsageVerified: true,
		MaxCreditsMicrocredits: 10_000_000, HeldCreditsMicrocredits: 9_999_999,
	}

	// 免单模式：0 积分合法放行，即使已用接近上限也不触发预算不足。
	freePrice := agentdto.MediaPrice{Free: true, BillingMode: "free", Model: "free-img", Amount: 0}
	dec, err := DecideAuthorization(perm, turn, freePrice)
	if err != nil || !dec.AutoExecute || dec.Source != AuthorizationAuto {
		t.Fatalf("free price should auto-execute, got dec=%+v err=%v", dec, err)
	}

	// 非免单模式：三金额必须 > 0。
	zeroNonFree := agentdto.MediaPrice{Model: "paid-img", Amount: 0}
	if _, err := DecideAuthorization(perm, turn, zeroNonFree); err == nil {
		t.Fatal("non-free zero price must be rejected")
	}

	// 非免单模式：AuthorizedHoldLimit < ReservedAmount 必须报错。
	badHold := agentdto.MediaPrice{Model: "paid-img", Amount: 1_000_000, ReservedAmount: 2_000_000, ChargeLimit: 1_000_000, AuthorizedHoldLimit: 1_500_000}
	if _, err := DecideAuthorization(perm, turn, badHold); err == nil {
		t.Fatal("AuthorizedHoldLimit < ReservedAmount must fail")
	}

	// 非免单模式：正常付费但剩余预算不足，降级为人工审批。
	validPaid := agentdto.MediaPrice{Model: "paid-img", Amount: 2_000_000, ReservedAmount: 2_000_000, ChargeLimit: 2_000_000, AuthorizedHoldLimit: 2_000_000}
	dec, err = DecideAuthorization(perm, turn, validPaid)
	if err != nil || dec.AutoExecute || dec.Source != AuthorizationManual || dec.Reason != "budget_insufficient" {
		t.Fatalf("insufficient budget should fallback to manual, got dec=%+v err=%v", dec, err)
	}
}

func TestPrepareReturnsPreflightErrorWithCorrectionFields(t *testing.T) {
	store := newStubPaymentStore()
	future := time.Now().UTC().Add(time.Hour)
	store.runs["run-1"] = &agentdto.AgentRun{
		ID: "run-1", UserID: "u1", ProjectID: "p1", ConversationID: "c1",
		Status: agentdto.RunStatusRunning, AgentTurnID: "turn-1", MaxCredits: 50,
		LeaseOwner: "owner-1", LeaseEpoch: 1, LeaseExpiresAt: &future,
	}
	svc := New(Deps{
		Store:  store,
		Canvas: stubCanvas{project: agentdto.CanvasProjectSnapshot{ID: "p1", Revision: 3}},
		Media:  stubMediaPort{price: agentdto.MediaPrice{Model: "m1", Amount: 1_000_000}},
		Usage:  stubUsagePort{},
		Executor: stubExecutor{
			previewFn: func(_ context.Context, _ MediaPreviewInput) (MediaPreviewOutput, error) {
				return MediaPreviewOutput{
					Result: map[string]any{
						"ok":             false,
						"code":           "invalid_tool_arguments",
						"field":          "size",
						"issue":          "unsupported size",
						"expected":       "1024x1024",
						"requiredAction": "fix_arguments",
						"message":        "尺寸不支持",
					},
				}, nil
			},
		},
		Hooks: Hooks{
			FreezeStep: func(_ context.Context, parent agentdto.ActionIntent, _ time.Time) (agentdto.ActionCard, error) {
				return agentdto.ActionCard{Intent: parent}, nil
			},
		},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})

	_, _, err := svc.Prepare(context.Background(), agentdto.ActionIntent{
		UserID: "u1", ProjectID: "p1", ConversationID: "c1", Runtime: "api", RunID: "run-1",
		CallID: "call-1", Tool: "generate_image", Revision: 3,
	}, MediaProposal{Args: map[string]any{"nodeId": "n1", "size": "999x999"}}, &agentdto.RunLeaseFence{
		RunID: "run-1", LeaseOwner: "owner-1", LeaseEpoch: 1,
	})
	var pfErr *PreflightError
	if !errors.As(err, &pfErr) {
		t.Fatalf("expected *PreflightError, got %v", err)
	}
	if pfErr.Result["field"] != "size" || pfErr.Result["requiredAction"] != "fix_arguments" {
		t.Fatalf("preflight error lost correction fields: %+v", pfErr.Result)
	}
}

func TestReviseUpdatesRevisionClearsOldModelPrefsAndDelegatesBatch(t *testing.T) {
	store := newStubPaymentStore()
	future := time.Now().UTC().Add(time.Hour)
	store.runs["run-1"] = &agentdto.AgentRun{
		ID: "run-1", UserID: "u1", ProjectID: "p1", ConversationID: "c1",
		Status: agentdto.RunStatusWaitingApproval, AgentTurnID: "turn-1", MaxCredits: 50,
		BudgetExpiresAt: &future, BudgetPermissionVersion: 1,
	}
	frozenCmd := Command{
		Operations: []map[string]any{{"op": "update_node", "nodeId": "n1"}},
		Request: agentdto.MediaTaskRequest{
			UserID: "u1", ProjectID: "p1", RunID: "run-1", NodeID: "n1", Prompt: "画一只猫",
			Selection: agentdto.ModelSelection{
				LogicalModelID: "model-old",
				Media: map[string]agentdto.MediaPreference{
					"image": {Size: "1024x1024", Quality: "hd"},
				},
			},
			Options: map[string]any{"size": "1024x1024", "quality": "hd"},
		},
		Price: agentdto.MediaPrice{Model: "model-old", Amount: 1_000_000},
		Args:  map[string]any{"nodeId": "n1", "prompt": "画一只猫", "logicalModelId": "model-old", "size": "1024x1024"},
	}
	rawCmd, _ := json.Marshal(frozenCmd)
	store.cards["apv-1"] = agentdto.ActionCard{
		Intent: agentdto.ActionIntent{
			ID: "int-1", UserID: "u1", ProjectID: "p1", ConversationID: "c1", Runtime: "api", RunID: "run-1",
			CallID: "call-1", Tool: "generate_image", Stage: "media", Version: 1, Revision: 2, // 旧画布版本 2
			PermissionVersion: 1, PolicyRevision: 1, Command: string(rawCmd), Digest: "d1",
		},
		Approval: agentdto.Approval{ID: "apv-1", IntentID: "int-1", State: "pending"},
		Attempt:  agentdto.ExecutionAttempt{ID: "att-1", IntentID: "int-1", State: agentdto.AttemptStateWaiting},
	}

	var capturedPreview MediaPreviewInput
	var batchDelegated bool
	svc := New(Deps{
		Store:  store,
		Canvas: stubCanvas{project: agentdto.CanvasProjectSnapshot{ID: "p1", Revision: 7}}, // 画布已推进到版本 7
		Media:  stubMediaPort{price: agentdto.MediaPrice{Model: "model-new", Amount: 2_000_000}},
		Usage:  stubUsagePort{},
		Executor: stubExecutor{
			previewFn: func(_ context.Context, in MediaPreviewInput) (MediaPreviewOutput, error) {
				capturedPreview = in
				return MediaPreviewOutput{
					Revision:   7,
					Operations: []map[string]any{{"op": "update_node", "nodeId": "n1"}},
					Request:    agentdto.MediaTaskRequest{UserID: "u1", ProjectID: "p1", RunID: "run-1", NodeID: "n1", Selection: in.Selection},
				}, nil
			},
		},
		Hooks: Hooks{
			LoadToolPolicy: func(_ context.Context, _, _, _ string) (agentdto.ToolPolicy, error) {
				return agentdto.ToolPolicy{Revision: 1}, nil
			},
			FreezeStep: func(_ context.Context, parent agentdto.ActionIntent, _ time.Time) (agentdto.ActionCard, error) {
				return agentdto.ActionCard{
					Intent:   parent,
					Approval: agentdto.Approval{ID: "apv-2", State: "pending"},
				}, nil
			},
			ReviseBatch: func(_ context.Context, _ agentdto.ActionCard, parent agentdto.ActionIntent, _ agentdto.ActionEditRequest, _ agentdto.CanvasProjectSnapshot) (agentdto.ActionCard, error) {
				batchDelegated = true
				return agentdto.ActionCard{Intent: parent, Approval: agentdto.Approval{ID: "apv-batch-2", State: "pending"}}, nil
			},
		},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})

	next, err := svc.Revise(context.Background(), "u1", agentdto.ActionEditRequest{
		ApprovalID: "apv-1", ProjectID: "p1", ConversationID: "c1", Version: 1, Digest: "d1",
		Args: map[string]any{"logicalModelId": "model-new"},
	})
	if err != nil {
		t.Fatalf("Revise failed despite unrelated canvas revision bump: %v", err)
	}
	if next.Intent.Revision != 7 {
		t.Fatalf("expected parent.Revision updated to 7, got %d", next.Intent.Revision)
	}
	// 切换模型后旧扩展偏好 quality/size 应自动清空。
	if capturedPreview.Selection.Media["image"].Quality != "" || capturedPreview.Selection.Media["image"].Size != "" {
		t.Fatalf("old model preferences must be cleared on model switch: %+v", capturedPreview.Selection.Media["image"])
	}
	if _, hasSize := capturedPreview.Args["size"]; hasSize {
		t.Fatalf("old size arg must be cleared on model switch: %+v", capturedPreview.Args)
	}

	// 验证 generate_media_batch 走 ReviseBatch 委托回调。
	store.cards["apv-batch-1"] = agentdto.ActionCard{
		Intent: agentdto.ActionIntent{
			ID: "int-b1", UserID: "u1", ProjectID: "p1", ConversationID: "c1", Runtime: "api", RunID: "run-1",
			CallID: "call-b1", Tool: "generate_media_batch", Stage: "media", Version: 1, Revision: 2,
			PermissionVersion: 1, PolicyRevision: 1, Command: "{}", Digest: "db1",
		},
		Approval: agentdto.Approval{ID: "apv-batch-1", IntentID: "int-b1", State: "pending"},
		Attempt:  agentdto.ExecutionAttempt{ID: "att-b1", IntentID: "int-b1", State: agentdto.AttemptStateWaiting},
	}
	if _, err := svc.Revise(context.Background(), "u1", agentdto.ActionEditRequest{
		ApprovalID: "apv-batch-1", ProjectID: "p1", ConversationID: "c1", Version: 1, Digest: "db1",
		Args: map[string]any{"logicalModelId": "model-new"},
	}); err != nil || !batchDelegated {
		t.Fatalf("expected ReviseBatch delegation, err=%v delegated=%v", err, batchDelegated)
	}
}

func TestAttemptStateForResultAndPersistDelivery(t *testing.T) {
	if got := AttemptStateForResult(map[string]any{"inProgress": true, "taskId": "task-1"}); got != agentdto.AttemptStateRunning {
		t.Fatalf("expected running, got %s", got)
	}
	if got := AttemptStateForResult(map[string]any{"inProgress": true}); got != agentdto.AttemptStateUnconfirmed {
		t.Fatalf("expected unconfirmed without taskId, got %s", got)
	}
	if got := AttemptStateForResult(map[string]any{"ok": true}); got != agentdto.AttemptStateCompleted {
		t.Fatalf("expected completed, got %s", got)
	}
	if got := AttemptStateForResult(map[string]any{"code": "generation_failed"}); got != agentdto.AttemptStateFailed {
		t.Fatalf("expected failed, got %s", got)
	}

	store := newStubPaymentStore()
	svc := New(Deps{Store: store, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	card := agentdto.ActionCard{
		Intent:  agentdto.ActionIntent{Runtime: "api", RunID: "run-1", Tool: "generate_video", UserID: "u1", ProjectID: "p1", ConversationID: "c1"},
		Attempt: agentdto.ExecutionAttempt{ID: "att-1"},
	}
	err := svc.PersistDelivery(context.Background(), card, map[string]any{
		"inProgress": true, "submitted": true, "taskId": "task-vid-1", "seconds": 8,
	}, Command{})
	if err != nil {
		t.Fatalf("PersistDelivery failed: %v", err)
	}
	if store.observed["att-1"] != agentdto.AttemptStateRunning {
		t.Fatalf("expected attempt running, got %s", store.observed["att-1"])
	}
	if store.deltaTasks != 1 || store.deltaSecs != 8 {
		t.Fatalf("expected atomic media count increment (1, 8), got (%d, %d)", store.deltaTasks, store.deltaSecs)
	}
}

func TestMergeExternalLimits(t *testing.T) {
	if lim, changed, confirm := mergeExternalCreditsLimit(50, 100, 80); lim != 50 || changed || !confirm {
		t.Fatalf("收紧后抬高请求(50->80)必须保持50且要求确认: lim=%d changed=%v confirm=%v", lim, changed, confirm)
	}
	if lim, changed, confirm := mergeExternalCreditsLimit(100, 100, 150); lim != 100 || changed || !confirm {
		t.Fatalf("正预算超 confirmedMicro(100->150)必须保持100且要求确认: lim=%d changed=%v confirm=%v", lim, changed, confirm)
	}
	if lim, changed, confirm := mergeExternalCreditsLimit(100, 100, 50); lim != 50 || !changed || !confirm {
		t.Fatalf("收紧(100->50)必须降到50且要求确认: lim=%d changed=%v confirm=%v", lim, changed, confirm)
	}
	if lim, changed, confirm := mergeExternalCreditsLimit(50, 100, 0); lim != 50 || changed || confirm {
		t.Fatalf("请求0必须保留已有收紧上限50且不触发额外确认: lim=%d changed=%v confirm=%v", lim, changed, confirm)
	}
	if lim, changed, confirm := mergeExternalOptionalLimit(0, 0, 0); lim != 0 || changed || confirm {
		t.Fatalf("可选上限 0+0+0 必须保持不限制且不强拦: lim=%d changed=%v confirm=%v", lim, changed, confirm)
	}
	if lim, changed, confirm := mergeExternalOptionalLimit(0, 0, 5); lim != 5 || !changed || confirm {
		t.Fatalf("用户不限制时外部主动收紧(0->5)应记录 5 且不强拦: lim=%d changed=%v confirm=%v", lim, changed, confirm)
	}
	if lim, changed, confirm := mergeExternalOptionalLimit(5, 0, 8); lim != 5 || changed || !confirm {
		t.Fatalf("已收紧可选上限(5->8)不得回升且需确认: lim=%d changed=%v confirm=%v", lim, changed, confirm)
	}
	if lim, changed, confirm := mergeExternalOptionalLimit(5, 0, 0); lim != 5 || changed || confirm {
		t.Fatalf("已收紧可选上限遇请求0应保持5且不额外拦截: lim=%d changed=%v confirm=%v", lim, changed, confirm)
	}
}

func TestMediaArgsFromFrozenPreservesCleanPromptAndVideoExtendedOptionsOnModelSwitch(t *testing.T) {
	anchorBlock := "【角色锚点】黑发少女"
	cleanPrompt := "站在雨夜霓虹街头回眸"
	cmd := Command{
		Args: map[string]any{
			"nodeId":          "v-1",
			"prompt":          cleanPrompt,
			"promptExtend":    true,
			"outputFormat":    "mov",
			"cameraFixed":     true,
			"returnLastFrame": true,
		},
		Request: agentdto.MediaTaskRequest{
			NodeID: "v-1",
			Prompt: anchorBlock + "\n\n" + cleanPrompt,
			Selection: agentdto.ModelSelection{
				LogicalModelID: "lm-video-old",
			},
			Options: map[string]any{
				"promptExtend":    true,
				"outputFormat":    "mov",
				"cameraFixed":     true,
				"returnLastFrame": true,
			},
		},
	}
	args := MediaArgsFromFrozen("generate_video", cmd, agentdto.CanvasProjectSnapshot{ID: "p1"})
	if got := stringValue(args["prompt"]); got != cleanPrompt {
		t.Fatalf("MediaArgsFromFrozen 不应把拼接了锚点锁词的 Request.Prompt 覆盖干净原文: got=%q want=%q", got, cleanPrompt)
	}

	// 验证模型切换时清空未显式指定的 4 项视频扩展偏好，且 cloneMediaPreference / isZeroMediaPreference 正确处理这 4 项。
	tBool := true
	basePref := agentdto.MediaPreference{
		LogicalModelID:  "lm-video-old",
		PromptExtend:    &tBool,
		OutputFormat:    "mov",
		CameraFixed:     &tBool,
		ReturnLastFrame: &tBool,
	}
	cloned := cloneMediaPreference(basePref)
	*cloned.PromptExtend = false
	*cloned.CameraFixed = false
	*cloned.ReturnLastFrame = false
	if !*basePref.PromptExtend || !*basePref.CameraFixed || !*basePref.ReturnLastFrame {
		t.Fatal("cloneMediaPreference 必须深拷贝 PromptExtend/CameraFixed/ReturnLastFrame 指针")
	}
	if isZeroMediaPreference(agentdto.MediaPreference{PromptExtend: &tBool}) ||
		isZeroMediaPreference(agentdto.MediaPreference{OutputFormat: "mp4"}) ||
		isZeroMediaPreference(agentdto.MediaPreference{CameraFixed: &tBool}) ||
		isZeroMediaPreference(agentdto.MediaPreference{ReturnLastFrame: &tBool}) {
		t.Fatal("isZeroMediaPreference 必须将 4 项视频扩展参数视为非零偏好")
	}

	allowed := mediaToolAllowedProperties("generate_video")
	nextSel := ApplyMediaRevision(
		"generate_video",
		allowed,
		args,
		map[string]any{"logicalModelId": "lm-video-new"},
		nil,
		agentdto.ModelSelection{LogicalModelID: "lm-video-old", Media: map[string]agentdto.MediaPreference{"video": basePref}},
		cmd.Request.Options,
		"v-1",
	)
	nextPref := nextSel.Media["video"]
	if nextPref.PromptExtend != nil || nextPref.OutputFormat != "" || nextPref.CameraFixed != nil || nextPref.ReturnLastFrame != nil {
		t.Fatalf("切换视频模型后应清理未显式覆盖的旧模型 4 项扩展偏好: %+v", nextPref)
	}
	for _, key := range []string{"promptExtend", "outputFormat", "cameraFixed", "returnLastFrame"} {
		if _, exists := args[key]; exists {
			t.Fatalf("切换视频模型后应清理 args[%s]: %+v", key, args)
		}
	}
}
