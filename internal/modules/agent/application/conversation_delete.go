package application

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/repository"
	"mfncanvas/internal/modules/agent/runtime"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
)

// PurgeProjectsInTx 在调用方事务内级联删除指定画布的全部 Agent 持久化数据。
// 调用方须在同事务内先通过 BusyProjectsInTx 确认无活跃/收尾 Run；存在未决收费尝试时拒绝删除以保留核对依据。
func PurgeProjectsInTx(ctx context.Context, unit any, userID string, projectIDs []string) error {
	tx, ok := unit.(*gorm.DB)
	if !ok || tx == nil {
		return errors.New("画布 Agent 清理必须在事务内")
	}
	if _, ok := tx.Statement.ConnPool.(gorm.TxCommitter); !ok {
		return errors.New("画布 Agent 清理必须在事务内")
	}
	unresolved, err := repository.HasUnresolvedPaymentTx(ctx, tx, userID, projectIDs, "")
	if err != nil {
		return err
	}
	if unresolved {
		return kernel.NewBusinessError(kernel.ReasonAgentPaymentUnresolved, "画布存在待核对的 Agent 收费结果，请等待任务与账单核对完成后再删除")
	}
	return repository.DeleteProjectsDataTx(ctx, tx, userID, projectIDs)
}

// PurgeUserInTx 在调用方事务内级联删除指定用户的全部 Agent 持久化数据（含长期记忆与偏好），
// 并返回删除前捕获的非终态 Run ID 供事务提交后通知停止运行进程。
func PurgeUserInTx(ctx context.Context, unit any, userID string) ([]string, error) {
	tx, ok := unit.(*gorm.DB)
	if !ok || tx == nil {
		return nil, errors.New("账号 Agent 清理必须在事务内")
	}
	if _, ok := tx.Statement.ConnPool.(gorm.TxCommitter); !ok {
		return nil, errors.New("账号 Agent 清理必须在事务内")
	}
	userID = strings.TrimSpace(userID)
	runs, err := repository.New(tx).ListOpenRunsByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	runIDs := make([]string, 0, len(runs))
	for i := range runs {
		runIDs = append(runIDs, runs[i].ID)
	}
	if err := repository.DeleteUserDataTx(ctx, tx, userID); err != nil {
		return nil, err
	}
	return runIDs, nil
}

// SuspendUserRunsInTx 在调用方事务内封闭指定用户的全部非终态 Run（取消并关闭等待/工具、写入终态事件），
// 返回需要提交后通知停止的 Run ID；不调用外部进程/任务端口、不广播、不取消在途生成任务。
func SuspendUserRunsInTx(ctx context.Context, unit any, userID string) ([]string, error) {
	tx, ok := unit.(*gorm.DB)
	if !ok || tx == nil {
		return nil, errors.New("账号 Agent 停用必须在事务内")
	}
	if _, ok := tx.Statement.ConnPool.(gorm.TxCommitter); !ok {
		return nil, errors.New("账号 Agent 停用必须在事务内")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, nil
	}
	store := repository.New(tx)
	runs, err := store.ListOpenRunsByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	runIDs := make([]string, 0, len(runs))
	now := time.Now().UTC()
	for i := range runs {
		runID := runs[i].ID
		runIDs = append(runIDs, runID)
		if _, err := cancelRunForDisabledAccountTx(ctx, store, runID, now); err != nil && !errors.Is(err, ErrRunClosed) && !errors.Is(err, ErrStaleLease) && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
	}
	return runIDs, nil
}

// StopAgentRunSessions 在账号变更事务提交后取消捕获的运行进程并唤醒事件订阅；不写数据库、不取消在途任务。
// 停止通知失败时，已取消/已删除的 Run 仍由心跳续租、入口状态复核与恢复 worker 兜底收敛。
func StopAgentRunSessions(_ context.Context, runner runtime.Runner, broker *EventBroker, _ string, runIDs []string) error {
	for _, raw := range runIDs {
		runID := strings.TrimSpace(raw)
		if runID == "" {
			continue
		}
		if runner != nil {
			if proc, exists := runner.ActiveSession(runID); exists && proc != nil {
				proc.Cancel()
				done := make(chan struct{})
				go func() {
					_ = proc.Wait()
					close(done)
				}()
				waitTimer := time.NewTimer(2 * time.Second)
				select {
				case <-done:
					waitTimer.Stop()
				case <-waitTimer.C:
				}
			} else if remote, ok := runner.(remoteRunCanceller); ok {
				remote.CancelRunRemote(runID)
			}
		}
		if broker != nil {
			broker.Publish(runID)
		}
	}
	return nil
}

const (
	cleanupCancelAttempts   = 5
	cleanupCancelRetryDelay = 5 * time.Millisecond
	cleanupProcessWait      = 5 * time.Second
)

// conversationDeletedError 返回统一 409 错误，拒绝复用已进入删除或已删除墓碑的 conversation_id。
func conversationDeletedError() error {
	return kernel.NewBusinessErrorWithCause(kernel.ReasonConflict, "该会话已删除或正在删除，禁止复用原会话 ID，请新建会话", repository.ErrConversationDeleted)
}

// checkProjectAccess 优先通过轻量 CanvasAccessPort.CheckProjectAccess 校验用户对画布的归属权限，
// 避免仅校验归属时全量装载画布正文；测试桩未实现该可选接口时回退 GetProject。
func (s *Service) checkProjectAccess(ctx context.Context, userID, projectID string) error {
	if s.ports.Workspace.Canvas == nil {
		return nil
	}
	if access, ok := s.ports.Workspace.Canvas.(dto.CanvasAccessPort); ok {
		return access.CheckProjectAccess(ctx, userID, projectID)
	}
	snap, err := s.ports.Workspace.Canvas.GetProject(ctx, userID, projectID)
	if err != nil {
		return err
	}
	if snap.ID != projectID {
		return kernel.BadRequest("画布不匹配")
	}
	return nil
}

// DeleteConversation 校验登录账号与画布归属后，事务内校验无未决支付并落 deleting 墓碑，
// 取消并等待活跃 Run 退出后物理清理会话数据并将墓碑置为 deleted（永久保留防复用）；
// 幂等，不影响其他用户/画布/会话；存在未决收费尝试时返回 409 且不落墓碑、不取消活跃 Run、不删数据；
// 一旦进入取消活跃 Run 阶段，后续失败不再撤销 deleting 墓碑，避免复活半状态会话。
func (s *Service) DeleteConversation(ctx context.Context, userID, projectID, conversationID string) (int64, error) {
	userID = strings.TrimSpace(userID)
	projectID = strings.TrimSpace(projectID)
	conversationID = strings.TrimSpace(conversationID)
	if userID == "" {
		return 0, kernel.Unauthorized("未登录或权限不足")
	}
	if projectID == "" {
		return 0, kernel.BadRequest("projectId 不能为空")
	}
	if conversationID == "" {
		return 0, kernel.BadRequest("conversationId 不能为空")
	}
	if err := s.requireActiveAccount(ctx, userID); err != nil {
		return 0, err
	}
	if err := s.checkProjectAccess(ctx, userID, projectID); err != nil {
		return 0, err
	}
	alreadyDeleted, err := s.store.ClaimConversationDeletion(ctx, userID, projectID, conversationID)
	if errors.Is(err, repository.ErrConversationDeletionInProgress) {
		return 0, kernel.NewBusinessError(kernel.ReasonConflict, "该会话正在删除，请稍后重试")
	}
	if errors.Is(err, repository.ErrPaymentUnresolved) {
		return 0, kernel.NewBusinessError(kernel.ReasonAgentPaymentUnresolved, "该会话存在待核对的 Agent 收费结果，请等待任务与账单核对完成后再删除")
	}
	if err != nil {
		return 0, err
	}
	if alreadyDeleted {
		return 0, nil
	}
	releaseClaim := func() {
		cleanupCtx := context.WithoutCancel(ctx)
		if releaseErr := s.store.ReleaseConversationDeletionClaim(cleanupCtx, userID, projectID, conversationID); releaseErr != nil {
			s.logger.Warn("release conversation deletion claim failed", "user_id", userID, "project_id", projectID, "conversation_id", conversationID, "err", releaseErr)
		}
	}
	active, err := s.store.ListActiveRunsByUserScope(ctx, userID, projectID, conversationID)
	if err != nil {
		releaseClaim()
		return 0, err
	}
	cancelledAny := false
	for i := range active {
		runID := active[i].ID
		cancelledAny = true
		if err := s.cancelRunForCleanup(ctx, userID, runID); err != nil {
			// 一旦开始取消活跃 Run，绝不撤销 deleting 墓碑，防止半状态会话被继续写入复活。
			return 0, err
		}
		// 先 CAS 取消并落 run_cancelled，再等本地 Node 退出，最后物理清理并将墓碑置 deleted。
		s.waitForRunProcessStop(runID, cleanupProcessWait)
	}
	deleted, err := s.store.FinalizeConversationDeletion(ctx, userID, projectID, conversationID)
	if errors.Is(err, repository.ErrPaymentUnresolved) {
		return 0, kernel.NewBusinessError(kernel.ReasonAgentPaymentUnresolved, "该会话存在待核对的 Agent 收费结果，请等待任务与账单核对完成后再删除")
	}
	if err != nil {
		if !cancelledAny {
			releaseClaim()
		}
		return 0, err
	}
	return deleted, nil
}

// DeleteConversationData 供用户删除画布/账号时级联清理：先校验未决收费并取消匹配范围内的活跃 Run，再物理删除持久化数据。
func (s *Service) DeleteConversationData(ctx context.Context, userID, projectID, conversationID string) error {
	userID = strings.TrimSpace(userID)
	projectID = strings.TrimSpace(projectID)
	conversationID = strings.TrimSpace(conversationID)
	if userID == "" {
		return kernel.Unauthorized("未登录或权限不足")
	}
	if projectID == "" && conversationID == "" {
		return kernel.BadRequest("清理范围不能为空")
	}
	var scopeProjects []string
	if projectID != "" {
		scopeProjects = []string{projectID}
	}
	unresolved, err := s.store.HasUnresolvedPayment(ctx, userID, scopeProjects, conversationID)
	if err != nil {
		return err
	}
	if unresolved {
		return kernel.NewBusinessError(kernel.ReasonAgentPaymentUnresolved, "该会话存在待核对的 Agent 收费结果，请等待任务与账单核对完成后再删除")
	}
	active, err := s.store.ListActiveRunsByUserScope(ctx, userID, projectID, conversationID)
	if err != nil {
		return err
	}
	for i := range active {
		runID := active[i].ID
		if err := s.cancelRunForCleanup(ctx, userID, runID); err != nil {
			return err
		}
		s.waitForRunProcessStop(runID, cleanupProcessWait)
	}
	_, err = s.store.DeleteConversationData(ctx, userID, projectID, conversationID)
	if errors.Is(err, repository.ErrPaymentUnresolved) {
		return kernel.NewBusinessError(kernel.ReasonAgentPaymentUnresolved, "该会话存在待核对的 Agent 收费结果，请等待任务与账单核对完成后再删除")
	}
	return err
}

// cancelRunForCleanup 复用 CancelRun 的 CAS 取消 + run_cancelled 事件 + 运行进程/媒体任务取消规则；
// revision 并发冲突时有限重试，Run 已终态或已不存在视为幂等成功。
func (s *Service) cancelRunForCleanup(ctx context.Context, userID, runID string) error {
	var lastErr error
	retryTimer := time.NewTimer(cleanupCancelRetryDelay)
	retryTimer.Stop()
	defer retryTimer.Stop()
	for attempt := 0; attempt < cleanupCancelAttempts; attempt++ {
		_, err := s.CancelRun(ctx, userID, runID)
		if err == nil {
			return nil
		}
		if errors.Is(err, ErrStaleLease) || errors.Is(err, ErrRunClosed) || errors.Is(err, gorm.ErrRecordNotFound) {
			lastErr = err
			retryTimer.Reset(cleanupCancelRetryDelay)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-retryTimer.C:
			}
			continue
		}
		var appErr *kernel.AppError
		if errors.As(err, &appErr) && appErr.Status == 404 {
			return nil
		}
		return err
	}
	run, found, err := s.store.GetRunForUser(ctx, userID, runID)
	if err != nil {
		return err
	}
	if !found || run == nil || agentservice.IsTerminalStatus(run.Status) {
		return nil
	}
	if lastErr != nil {
		return lastErr
	}
	return nil
}

// waitForRunProcessStop 等待本实例上的 Node 子进程退出，避免旧进程继续执行或在删除后迟到写入；
// 若目标 Run 位于集群其他实例，通过跨实例取消通道立即广播并请求远端终止。
func (s *Service) waitForRunProcessStop(runID string, timeout time.Duration) {
	if s.ports.Runtime.Processes == nil {
		return
	}
	proc, exists := s.ports.Runtime.Processes.ActiveSession(runID)
	if !exists || proc == nil {
		if remote, ok := s.ports.Runtime.Processes.(remoteRunCanceller); ok {
			remote.CancelRunRemote(runID)
		}
		return
	}
	proc.Cancel()
	done := make(chan struct{})
	go func() {
		_ = proc.Wait()
		close(done)
	}()
	waitTimer := time.NewTimer(timeout)
	defer waitTimer.Stop()
	select {
	case <-done:
	case <-waitTimer.C:
		s.logger.Warn("wait agent node process stop timed out", "run_id", runID, "pid", proc.PID())
	}
}
