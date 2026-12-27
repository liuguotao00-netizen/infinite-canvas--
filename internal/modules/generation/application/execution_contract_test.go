package application

import (
	"context"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/shared/protocol"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// createRunningTaskForExecutionTest 创建一条已被 worker 领取的运行中任务，供终态/竞态用例复用。
func createRunningTaskForExecutionTest(t *testing.T, store *gorm.DB, task *generationdto.Task) {
	t.Helper()
	if task.LeaseOwner == "" {
		task.LeaseOwner = "worker-exec"
	}
	if task.LeaseExpiresAt == nil {
		expires := time.Now().Add(time.Minute)
		task.LeaseExpiresAt = &expires
	}
	if task.Status == "" {
		task.Status = taskstate.TaskStatusRunning
	}
	if err := generationrepository.NewStore(store).CreateTask(task); err != nil {
		t.Fatal(err)
	}
}

// TestSucceededMediaTaskWithoutMediaSettlesOnceAndReportsNotAvailable 校验媒体任务完成但没有媒体时的契约：
// 任务保留成功终态并完成一次计费结算，公开读模型明确给出 NOT_AVAILABLE，重复完成不会二次结算或覆盖结果。
func TestSucceededMediaTaskWithoutMediaSettlesOnceAndReportsNotAvailable(t *testing.T) {
	store := testdb.OpenTestDB(t)
	order := &generationdto.BillingOrderView{
		ID: "order-no-media", UserID: "u1", TaskID: "task-no-media", Capability: "image",
		BillingMode: "fixed", Status: "running",
		ReservedAmountMicrocredits: 100, ActualAmountMicrocredits: 80,
	}
	settleCalls := 0
	uncertainCalls := 0
	refundCalls := 0
	svc := New(store, Deps{
		Billing: BillingDeps{
			GetBillingOrder: func(_ *gorm.DB, orderID string) (*generationdto.BillingOrderView, error) {
				if orderID != order.ID {
					return nil, nil
				}
				copyOrder := *order
				return &copyOrder, nil
			},
			FinalizeTaskOutcomeInTx: func(_ *gorm.DB, orderID string, outcome billingdto.TaskSettlementOutcome) error {
				if orderID != order.ID {
					t.Fatalf("finalize orderID=%q want %q", orderID, order.ID)
				}
				switch outcome.Status {
				case billingdto.TaskOutcomeSucceeded:
					settleCalls++
					order.Status = "settled"
					order.ActualAmountMicrocredits = 80
				case billingdto.TaskOutcomeFailed, billingdto.TaskOutcomeCancelled:
					if outcome.Review {
						uncertainCalls++
					} else {
						refundCalls++
					}
				}
				return nil
			},
		},
	})
	task := &generationdto.Task{
		ID: "task-no-media", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusRunning,
		BillingOrderID: order.ID, ProviderRequestID: "up-empty", RouteRun: 1,
	}
	createRunningTaskForExecutionTest(t, store, task)

	// 上游返回图片模式但没有 media/url；旧 service 仍会落成功并结算，读模型不伪造素材。
	firstResult := map[string]any{"mode": "image", "media": []any{}}
	if err := svc.succeedUnifiedTask(context.Background(), task, "worker-exec", firstResult, 100); err != nil {
		t.Fatalf("succeedUnifiedTask: %v", err)
	}
	stored, err := generationrepository.NewStore(store).GetTask(task.ID)
	if err != nil || stored == nil {
		t.Fatalf("get task: %v", err)
	}
	if stored.Status != taskstate.TaskStatusSucceeded {
		t.Fatalf("status=%s want succeeded", stored.Status)
	}
	if strings.TrimSpace(stored.ResultJSON) == "" || !strings.Contains(stored.ResultJSON, `"media":[]`) {
		t.Fatalf("resultJson=%q want empty media array", stored.ResultJSON)
	}
	if settleCalls != 1 || uncertainCalls != 0 || refundCalls != 0 {
		t.Fatalf("billing calls settle=%d uncertain=%d refund=%d want 1/0/0", settleCalls, uncertainCalls, refundCalls)
	}
	summary := svc.TaskSummaryForOutput(stored)
	if summary.ResultState != "NOT_AVAILABLE" {
		t.Fatalf("resultState=%q want NOT_AVAILABLE", summary.ResultState)
	}
	if len(summary.Outputs) != 0 {
		t.Fatalf("outputs=%+v want empty", summary.Outputs)
	}
	if summary.Billing == nil || summary.Billing.Status != "settled" || summary.Billing.ChargedMicrocredits == nil || *summary.Billing.ChargedMicrocredits != 80 {
		t.Fatalf("billing=%+v want settled charged=80", summary.Billing)
	}

	// 重复完成：CAS 冲突，不改写结果，也不重复结算。
	second := svc.succeedUnifiedTask(context.Background(), stored, "worker-exec", map[string]any{"mode": "image", "text": "should-not-overwrite"}, 100)
	if !errors.Is(second, generationrepository.ErrTaskStateConflict) {
		t.Fatalf("second succeed err=%v want ErrTaskStateConflict", second)
	}
	after, _ := generationrepository.NewStore(store).GetTask(task.ID)
	if after.ResultJSON != stored.ResultJSON {
		t.Fatalf("result overwritten: before=%s after=%s", stored.ResultJSON, after.ResultJSON)
	}
	if settleCalls != 1 {
		t.Fatalf("duplicate success settled %d times", settleCalls)
	}
}

// TestSucceededTextTaskWithoutMediaSettlesAndRecordsUsageOnce 校验无媒体的文本任务定稿路径：
// completeUnifiedTextTask 落文本结果、只结算一次并只记录一次 token 用量。
func TestSucceededTextTaskWithoutMediaSettlesAndRecordsUsageOnce(t *testing.T) {
	store := testdb.OpenTestDB(t)
	order := &generationdto.BillingOrderView{
		ID: "order-text", UserID: "u1", TaskID: "task-text", Capability: "text",
		BillingMode: "token", Status: "running", ReservedAmountMicrocredits: 50,
	}
	settleCalls := 0
	usageBodies := []string{}
	svc := New(store, Deps{
		Billing: BillingDeps{
			GetBillingOrder: func(_ *gorm.DB, orderID string) (*generationdto.BillingOrderView, error) {
				if orderID != order.ID {
					return nil, nil
				}
				copyOrder := *order
				return &copyOrder, nil
			},
			ParseTokenUsage: func(body []byte, capability string) (billingdto.TokenUsage, error) {
				usageBodies = append(usageBodies, string(body))
				return billingdto.TokenUsage{InputTokens: 3, OutputTokens: 5, Available: true}, nil
			},
			FinalizeTaskOutcomeInTx: func(_ *gorm.DB, orderID string, outcome billingdto.TaskSettlementOutcome) error {
				if orderID != order.ID {
					t.Fatalf("finalize orderID=%q want %q", orderID, order.ID)
				}
				if outcome.Status != billingdto.TaskOutcomeSucceeded || outcome.Evidence.TokenUsage == nil || !outcome.Evidence.TokenUsage.Available || outcome.Evidence.TokenUsage.InputTokens != 3 || outcome.Evidence.TokenUsage.OutputTokens != 5 {
					t.Fatalf("outcome=%+v", outcome)
				}
				settleCalls++
				order.Status = "settled"
				return nil
			},
		},
	})
	task := &generationdto.Task{
		ID: "task-text", UserID: "u1", Type: "canvas_text", Status: taskstate.TaskStatusRunning,
		BillingOrderID: order.ID, ProviderRequestID: "up-text", RouteRun: 1,
	}
	createRunningTaskForExecutionTest(t, store, task)
	out := map[string]interface{}{
		"mode": "text", "text": "最终回答",
		"usage": map[string]any{"prompt_tokens": 3, "completion_tokens": 5},
	}
	if err := svc.completeUnifiedTextTask(context.Background(), task, "worker-exec", out, nil); err != nil {
		t.Fatalf("completeUnifiedTextTask: %v", err)
	}
	stored, _ := generationrepository.NewStore(store).GetTask(task.ID)
	if stored.Status != taskstate.TaskStatusSucceeded {
		t.Fatalf("status=%s want succeeded", stored.Status)
	}
	if strings.Contains(stored.ResultJSON, `"media"`) || !strings.Contains(stored.ResultJSON, "最终回答") {
		t.Fatalf("resultJson=%q", stored.ResultJSON)
	}
	if settleCalls != 1 {
		t.Fatalf("settle calls=%d want 1", settleCalls)
	}
	if len(usageBodies) != 1 || !strings.Contains(usageBodies[0], `"usage"`) {
		t.Fatalf("usage records=%v want single usage body", usageBodies)
	}
	summary := svc.TaskSummaryForOutput(stored)
	if summary.ResultState != generationsvc.TaskResultReady || summary.Text != "最终回答" {
		t.Fatalf("summary=%+v", summary)
	}
}

// TestPollResultRaceWithUserCancelBecomesUncertain 校验回查与用户取消竞态：
// 上游结果到达时任务已被用户取消，结果必须被丢弃、任务保持 cancelled、账单转待核对，不能结算或退款。
func TestPollResultRaceWithUserCancelBecomesUncertain(t *testing.T) {
	store := testdb.OpenTestDB(t)
	uncertain := []string{}
	settleCalls := 0
	refundCalls := 0
	svc := New(store, Deps{
		Billing: BillingDeps{
			GetBillingOrder: func(_ *gorm.DB, orderID string) (*generationdto.BillingOrderView, error) {
				if orderID == "order-race" {
					return &generationdto.BillingOrderView{ID: orderID, UserID: "u1", Status: "running", Capability: "image"}, nil
				}
				return nil, nil
			},
			FinalizeTaskOutcomeInTx: func(_ *gorm.DB, orderID string, outcome billingdto.TaskSettlementOutcome) error {
				switch outcome.Status {
				case billingdto.TaskOutcomeCancelled:
					if outcome.Review {
						uncertain = append(uncertain, orderID+":"+outcome.Reason)
					} else {
						refundCalls++
					}
				case billingdto.TaskOutcomeSucceeded:
					settleCalls++
				}
				return nil
			},
		},
	})
	task := &generationdto.Task{
		ID: "task-race", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusRunning,
		BillingOrderID: "order-race", ProviderRequestID: "up-race", RouteRun: 1,
	}
	createRunningTaskForExecutionTest(t, store, task)

	// 用户在回查期间取消任务（取消接口已清租约并落 cancelled）。
	cancelled, _, changed, err := generationrepository.NewStore(store).CancelTaskForUser("u1", task.ID, "u1")
	if err != nil || !changed || cancelled == nil || cancelled.Status != taskstate.TaskStatusCancelled {
		t.Fatalf("cancel task: task=%+v changed=%v err=%v", cancelled, changed, err)
	}

	result := map[string]any{
		"mode": "image",
		"media": []any{map[string]any{
			"mediaType": "image", "dataUrl": "https://cdn.example/race.png", "storageKey": "resource:race",
		}},
	}
	if err := svc.succeedUnifiedTask(context.Background(), task, "worker-exec", result, 100); err != nil {
		t.Fatalf("succeed after cancel: %v", err)
	}
	stored, _ := generationrepository.NewStore(store).GetTask(task.ID)
	if stored.Status != taskstate.TaskStatusCancelled {
		t.Fatalf("status=%s want cancelled", stored.Status)
	}
	if strings.TrimSpace(stored.ResultJSON) != "" {
		t.Fatalf("cancelled task overwrote resultJson=%q", stored.ResultJSON)
	}
	if len(uncertain) != 1 || uncertain[0] != "order-race:上游已返回结果，但任务被取消" {
		t.Fatalf("uncertain=%v", uncertain)
	}
	if settleCalls != 0 || refundCalls != 0 {
		t.Fatalf("billing calls settle=%d refund=%d want 0/0", settleCalls, refundCalls)
	}

	// 已终态任务再取消：幂等返回且不退款、不改状态。
	if err := svc.CancelTask(Actor{ID: "u1"}, task.ID); err != nil {
		t.Fatalf("cancel terminal task: %v", err)
	}
	if refundCalls != 0 || settleCalls != 0 {
		t.Fatalf("terminal cancel billing calls settle=%d refund=%d", settleCalls, refundCalls)
	}
}

// TestLateFailureAfterSuccessKeepsTerminalStateAndBilling 校验重复终态/迟到失败的一致性：
// 已成功任务再收到失败回调不能改写为 failed、不能覆盖结果或触发退款；已结算账单不会二次结算。
func TestLateFailureAfterSuccessKeepsTerminalStateAndBilling(t *testing.T) {
	store := testdb.OpenTestDB(t)
	order := &generationdto.BillingOrderView{
		ID: "order-late", UserID: "u1", TaskID: "task-late", Capability: "image",
		BillingMode: "fixed", Status: "running",
	}
	settleCalls := 0
	refundCalls := 0
	uncertainCalls := 0
	failedLogs := 0
	svc := New(store, Deps{
		Billing: BillingDeps{
			GetBillingOrder: func(_ *gorm.DB, orderID string) (*generationdto.BillingOrderView, error) {
				if orderID != order.ID {
					return nil, nil
				}
				copyOrder := *order
				return &copyOrder, nil
			},
			FinalizeTaskOutcomeInTx: func(_ *gorm.DB, _ string, outcome billingdto.TaskSettlementOutcome) error {
				switch outcome.Status {
				case billingdto.TaskOutcomeSucceeded:
					settleCalls++
					order.Status = "settled"
				case billingdto.TaskOutcomeFailed, billingdto.TaskOutcomeCancelled:
					if outcome.Review {
						uncertainCalls++
					} else {
						refundCalls++
					}
				}
				return nil
			},
			BillingFailureRequiresReview: func(_ *gorm.DB, _, _ string, _ error) bool { return false },
		},
		Logs: LogDeps{
			EnsureFailedAttemptLogged: func(_ *gorm.DB, _ context.Context, _ generationdto.TaskLogSnapshot, _ error) {
				failedLogs++
			},
		},
		Storage: StorageDeps{
			StoreGeneratedResource: func(_ context.Context, _ *gorm.DB, _, mime string, data []byte, _, _ int, _ int64) (generationdto.StoredResource, error) {
				return generationdto.StoredResource{
					ID: "res-late", URL: "https://cdn.example/late.png", StorageKey: "resource:res-late",
					Bytes: int64(len(data)), MimeType: mime,
				}, nil
			},
		},
	})
	task := &generationdto.Task{
		ID: "task-late", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusRunning,
		BillingOrderID: order.ID, ProviderRequestID: "up-late", RouteRun: 1,
	}
	createRunningTaskForExecutionTest(t, store, task)
	result := map[string]any{
		"mode": "image",
		"media": []any{map[string]any{
			"mediaType": "image", "dataUrl": "data:image/png;base64,AQID",
		}},
	}
	if err := svc.succeedUnifiedTask(context.Background(), task, "worker-exec", result, 100); err != nil {
		t.Fatalf("succeed: %v", err)
	}
	stored, _ := generationrepository.NewStore(store).GetTask(task.ID)
	if stored.Status != taskstate.TaskStatusSucceeded || settleCalls != 1 {
		t.Fatalf("after success status=%s settle=%d", stored.Status, settleCalls)
	}

	// 重复终态写入：成功任务再次收到 failUnifiedTask 应冲突失败，且不改写任务或计费。
	lateErr := svc.failUnifiedTask(context.Background(), task, "worker-exec", errors.New("late upstream failure"))
	if lateErr == nil || !errors.Is(lateErr, generationrepository.ErrTaskStateConflict) {
		t.Fatalf("late fail err=%v want ErrTaskStateConflict", lateErr)
	}
	afterFail, _ := generationrepository.NewStore(store).GetTask(task.ID)
	if afterFail.Status != taskstate.TaskStatusSucceeded || afterFail.ResultJSON != stored.ResultJSON || afterFail.Error != "" {
		t.Fatalf("late failure mutated task: %+v", afterFail)
	}
	if refundCalls != 0 || uncertainCalls != 0 || settleCalls != 1 || failedLogs == 0 {
		t.Fatalf("billing/log calls settle=%d refund=%d uncertain=%d logs=%d", settleCalls, refundCalls, uncertainCalls, failedLogs)
	}
}

// TestMediaRecoveryFailureRequiresLiveLease 校验媒体恢复失败处理的一致性：
// 租约已丢失（例如任务被取消或已换 worker）时不得写检查点、失败状态或账单状态。
func TestMediaRecoveryFailureRequiresLiveLease(t *testing.T) {
	store := testdb.OpenTestDB(t)
	prevKey := config.Cfg.DataEncryptKey
	config.Cfg.DataEncryptKey = "execution-contract-media-secret"
	t.Cleanup(func() { config.Cfg.DataEncryptKey = prevKey })
	uncertainCalls := 0
	svc := New(store, Deps{
		Billing: BillingDeps{
			FinalizeTaskOutcomeInTx: func(_ *gorm.DB, _ string, _ billingdto.TaskSettlementOutcome) error {
				uncertainCalls++
				return nil
			},
		},
	})
	task := &generationdto.Task{
		ID: "task-recovery-lease", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusRunning,
		BillingOrderID: "order-recovery", ProviderRequestID: "up-recovery", RouteRun: 1,
	}
	createRunningTaskForExecutionTest(t, store, task)
	refs := []protocol.MediaReference{{URL: "https://cdn.example/recovery.png", MIMEType: "image/png"}}
	if err := generationsvc.SaveDeclarativeMediaCheckpoint(store, task, "image", refs); err != nil {
		t.Fatal(err)
	}
	// 租约失效：任务改为 cancelled，原 worker 的后续媒体恢复失败回调必须被拒绝。
	if _, _, changed, err := generationrepository.NewStore(store).CancelTaskForUser("u1", task.ID, "u1"); err != nil || !changed {
		t.Fatalf("cancel task changed=%v err=%v", changed, err)
	}
	cause := &generationsvc.MediaRecoveryError{Stage: "download", Retryable: true, Cause: errors.New("connection reset")}
	if err := svc.handleMediaRecoveryFailure(store, task, "worker-exec", cause); !errors.Is(err, generationrepository.ErrTaskStateConflict) {
		t.Fatalf("handleMediaRecoveryFailure err=%v want ErrTaskStateConflict", err)
	}
	stored, _ := generationrepository.NewStore(store).GetTask(task.ID)
	if stored.Status != taskstate.TaskStatusCancelled || stored.MediaRecoveryJSON != task.MediaRecoveryJSON {
		t.Fatalf("stored task mutated: status=%s checkpoint=%q", stored.Status, stored.MediaRecoveryJSON)
	}
	if uncertainCalls != 0 {
		t.Fatalf("billing marked uncertain %d times", uncertainCalls)
	}
}

// TestCompleteRecoveredTaskRevertsOnBillingFailureAndIsIdempotent 校验人工恢复失败的计费一致性：
// 结算失败时任务回滚为 failed 并转待核对；失败修复后的首次恢复成功；并发/重复恢复返回既有成功且不重复结算。
func TestCompleteRecoveredTaskRevertsOnBillingFailureAndIsIdempotent(t *testing.T) {
	store := testdb.OpenTestDB(t)
	order := &generationdto.BillingOrderView{
		ID: "order-recovered", UserID: "u1", TaskID: "task-recovered", Capability: "image",
		BillingMode: "fixed", Status: "running", ReservedAmountMicrocredits: 100,
	}
	settleCalls := 0
	settleErr := errors.New("billing down")
	svc := New(store, Deps{
		Billing: BillingDeps{
			GetBillingOrder: func(_ *gorm.DB, orderID string) (*generationdto.BillingOrderView, error) {
				if orderID != order.ID {
					return nil, nil
				}
				copyOrder := *order
				return &copyOrder, nil
			},
			FinalizeTaskOutcomeInTx: func(_ *gorm.DB, orderID string, outcome billingdto.TaskSettlementOutcome) error {
				if orderID != order.ID || outcome.Status != billingdto.TaskOutcomeSucceeded {
					t.Fatalf("finalize order=%s outcome=%+v", orderID, outcome)
				}
				settleCalls++
				if settleErr != nil {
					return settleErr
				}
				order.Status = "settled"
				return nil
			},
		},
		Storage: StorageDeps{
			StoreGeneratedResource: func(_ context.Context, _ *gorm.DB, _, mime string, data []byte, _, _ int, _ int64) (generationdto.StoredResource, error) {
				return generationdto.StoredResource{
					ID: "res-recovered", URL: "https://cdn.example/recovered.png", StorageKey: "resource:res-recovered",
					Bytes: int64(len(data)), MimeType: mime,
				}, nil
			},
		},
	})
	expires := time.Now().Add(time.Minute)
	task := &generationdto.Task{
		ID: "task-recovered", UserID: "u1", Type: "canvas_image", Status: taskstate.TaskStatusRunning,
		LeaseOwner: "worker-failed", LeaseExpiresAt: &expires, BillingOrderID: order.ID, ProviderRequestID: "up-recovered", RouteRun: 1,
	}
	createRunningTaskForExecutionTest(t, store, task)
	if err := generationrepository.NewStore(store).MarkTaskFailedWithEvidence(task.ID, "worker-failed", "上游超时", "", ""); err != nil {
		t.Fatal(err)
	}
	failedTask, _ := generationrepository.NewStore(store).GetTask(task.ID)
	if failedTask == nil || failedTask.Status != taskstate.TaskStatusFailed {
		t.Fatalf("failed task=%+v", failedTask)
	}
	result := map[string]any{
		"mode": "image",
		"media": []any{map[string]any{
			"mediaType": "image", "dataUrl": "data:image/png;base64,AQID",
		}},
	}

	// 第一次恢复：终态事务遇到基础设施错误 -> 整笔事务回滚，任务保持 failed 且不误写结果。
	if _, err := svc.completeRecoveredTask(context.Background(), Actor{ID: "admin-recover", Role: "admin"}, failedTask, result, false); !errors.Is(err, settleErr) {
		t.Fatalf("recover with billing failure err=%v want %v", err, settleErr)
	}
	reverted, _ := generationrepository.NewStore(store).GetTask(task.ID)
	if reverted.Status != taskstate.TaskStatusFailed {
		t.Fatalf("status after billing failure=%s want failed", reverted.Status)
	}
	if reverted.CompletedAt != nil && strings.Contains(reverted.Error, "人工恢复结算失败") || reverted.ResultJSON != "" {
		t.Fatalf("failed task committed partial result: completedAt=%v result=%q error=%q", reverted.CompletedAt, reverted.ResultJSON, reverted.Error)
	}
	if settleCalls != 1 {
		t.Fatalf("finalize calls=%d want 1", settleCalls)
	}

	// 故障修复后恢复成功；并发重复恢复按最新成功终态幂等返回，不重复结算。
	settleErr = nil
	stale := *reverted
	if settled, err := svc.completeRecoveredTask(context.Background(), Actor{ID: "admin-recover", Role: "admin"}, reverted, result, false); err != nil || !settled {
		t.Fatalf("recover retry settled=%v err=%v", settled, err)
	}
	recovered, _ := generationrepository.NewStore(store).GetTask(task.ID)
	if recovered.Status != taskstate.TaskStatusSucceeded || recovered.Error != "" || recovered.CompletedAt == nil {
		t.Fatalf("recovered task=%+v", recovered)
	}
	if settleCalls != 2 {
		t.Fatalf("settle calls=%d want 2 (1 failed + 1 success)", settleCalls)
	}

	// 重复/并发恢复：CAS 失败后按最新成功终态幂等返回，不重复结算、不覆盖结果。
	settled, err := svc.completeRecoveredTask(context.Background(), Actor{ID: "admin-recover", Role: "admin"}, &stale, map[string]any{"mode": "image", "media": []any{}}, false)
	if err != nil || !settled {
		t.Fatalf("duplicate recovery settled=%v err=%v", settled, err)
	}
	afterDuplicate, _ := generationrepository.NewStore(store).GetTask(task.ID)
	if afterDuplicate.ResultJSON != recovered.ResultJSON || settleCalls != 2 {
		t.Fatalf("duplicate recovery mutated task=%q settleCalls=%d", afterDuplicate.ResultJSON, settleCalls)
	}
}
