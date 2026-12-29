package application

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/agent/application/payment"
	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/repository"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
)

// NodeSupersedeScope 是用户手动提交同节点生成时用于关闭 Agent 未决媒体审批的范围。
type NodeSupersedeScope struct {
	UserID     string
	ProjectID  string
	NodeID     string
	TaskID     string
	TaskType   string
	TaskSource string
	// TaskStatusInTx 在共同事务内只读核对 attempt 绑定的既有任务状态（由 generation 域提供，遵守表归属边界）。
	// 当 unconfirmed 尝试绑定的任务已进入终态时，可在事务内直接收敛并放行用户手动重试。
	TaskStatusInTx func(ctx context.Context, tx *gorm.DB, userID, taskID string) (status string, found bool, err error)
}

// SupersedeMediaForNodeInTx 在共同业务准入事务内检查同节点 Agent 媒体审批占用：
//   - pending（或已批准但尚未认领执行）的媒体审批关闭为 superseded_by_node，并由恢复链路写非错误 deferred 与 userTaskId；
//   - 已被 Agent 认领/结果待核对的尝试属于正在提交的业务占用，返回 node_agent_busy 阻止重复付费建单。
//
// 返回值是需要在事务提交后唤醒投影的等待调用 ID；通知失败不影响用户任务，恢复扫描会按原事实补写。
func SupersedeMediaForNodeInTx(ctx context.Context, unit any, scope NodeSupersedeScope) ([]string, error) {
	txDB, ok := unit.(*gorm.DB)
	if !ok || txDB == nil {
		return nil, errors.New("节点占用校验必须在事务内")
	}
	if _, ok := txDB.Statement.ConnPool.(gorm.TxCommitter); !ok {
		return nil, errors.New("节点占用校验必须在事务内")
	}
	userID, projectID, nodeID, taskID := strings.TrimSpace(scope.UserID), strings.TrimSpace(scope.ProjectID), strings.TrimSpace(scope.NodeID), strings.TrimSpace(scope.TaskID)
	if userID == "" || projectID == "" || nodeID == "" || taskID == "" {
		return nil, nil
	}
	tx := repository.New(txDB)
	cards, err := tx.MediaApprovalCardsForScope(ctx, userID, projectID, []string{"pending", "approved"})
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	reason := "用户已手动提交同节点生成任务，Agent 待审批已让位"
	waitingIDs := make([]string, 0, 1)
	for _, card := range cards {
		var cmd payment.Command
		if json.Unmarshal([]byte(card.Intent.Command), &cmd) != nil {
			continue
		}
		if strings.TrimSpace(cmd.Request.NodeID) != nodeID {
			continue
		}
		var fromStates []string
		switch card.Approval.State {
		case "pending":
			fromStates = []string{"pending"}
		case "approved":
			switch card.Attempt.State {
			case "waiting", "ready":
				fromStates = []string{"approved"}
			case "claimed":
				return nil, kernel.NewBusinessError("node_agent_busy", "该节点有 Agent 正在提交或核对生成任务，请等待原任务结果，勿重复提交")
			case "unconfirmed", agentdto.AttemptStateRunning:
				if settledState, ok := resolveTerminalAttemptStateInTx(ctx, txDB, userID, card.Attempt.Receipt, scope.TaskStatusInTx); ok {
					if markErr := tx.MarkObserved(ctx, card.Attempt.ID, settledState, card.Attempt.Receipt); markErr != nil {
						return nil, markErr
					}
					continue
				}
				return nil, kernel.NewBusinessError("node_agent_busy", "该节点有 Agent 正在提交或核对生成任务，请等待原任务结果，勿重复提交")
			default:
				continue
			}
		default:
			continue
		}
		changed, supersedeErr := tx.SupersedeApprovalByNodeInTx(ctx, card.Approval.ID, card.Intent.ID, fromStates, reason, now)
		if supersedeErr != nil {
			return nil, supersedeErr
		}
		if !changed {
			continue
		}
		waiting, found, waitErr := tx.GetWaitingCallByApproval(ctx, card.Approval.ID)
		if waitErr != nil {
			return nil, waitErr
		}
		if !found || waiting == nil || waiting.Status != agentdto.WaitingCallStatusWaiting {
			continue
		}
		approvalPayload := &agentdto.ApprovalResumePayload{
			ApprovalID: card.Approval.ID, IntentID: card.Intent.ID, Tool: card.Intent.Tool, Stage: card.Intent.Stage,
			Decision: agentdto.ToolDeferredSupersededByNode, Executed: false, Outcome: agentdto.ToolDeferredSupersededByNode,
			Reason: reason, NodeID: nodeID, UserTaskID: taskID,
			Result: map[string]any{
				"ok": false, "code": agentdto.ToolDeferredSupersededByNode, "deferred": true,
				"message": reason, "reason": reason, "userTaskId": taskID, "nodeId": nodeID,
				"requiredAction": agentdto.RequiredActionResend,
			},
		}
		payload := agentdto.WorkResumePayload{
			WaitingCallID: waiting.ID, CallID: waiting.CallID, Tool: waiting.ToolName, Kind: "approval",
			FormID: waiting.FormID, FormVersion: waiting.FormVersion,
			Rejected: true, Reason: reason, Approval: approvalPayload,
		}
		raw, marshalErr := json.Marshal(payload)
		if marshalErr != nil {
			return nil, marshalErr
		}
		ready, readyErr := tx.MarkWaitingCallReady(ctx, waiting.ID, waiting.FormID, waiting.FormVersion, string(raw), now)
		if readyErr != nil {
			return nil, readyErr
		}
		if ready && waiting.Runtime == "api" {
			waitingIDs = append(waitingIDs, waiting.ID)
		}
	}
	return waitingIDs, nil
}

// resolveTerminalAttemptStateInTx 核对 unconfirmed 尝试回执中记录的既有任务是否已进入终态；
// 仅在明确确认任务已终态（succeeded/failed/cancelled）时返回对应收敛态，避免原任务失败后永久锁死节点。
func resolveTerminalAttemptStateInTx(
	ctx context.Context,
	tx *gorm.DB,
	userID string,
	receipt string,
	lookup func(ctx context.Context, tx *gorm.DB, userID, taskID string) (string, bool, error),
) (string, bool) {
	if lookup == nil || strings.TrimSpace(receipt) == "" {
		return "", false
	}
	var payload struct {
		TaskID string `json:"taskId"`
	}
	if json.Unmarshal([]byte(receipt), &payload) != nil || strings.TrimSpace(payload.TaskID) == "" {
		return "", false
	}
	status, found, err := lookup(ctx, tx, userID, strings.TrimSpace(payload.TaskID))
	if err != nil || !found {
		return "", false
	}
	switch strings.TrimSpace(status) {
	case "succeeded":
		return "completed", true
	case "failed", "cancelled":
		return "failed", true
	default:
		return "", false
	}
}

// SupersedeMediaForNodeInTx 保持服务方法入口，供应用用例与测试调用同一事务实现。
func (s *Service) SupersedeMediaForNodeInTx(ctx context.Context, unit any, scope NodeSupersedeScope) ([]string, error) {
	return SupersedeMediaForNodeInTx(ctx, unit, scope)
}

// ProjectSupersededWaiting 是手动任务提交后的可选通知：把已 ready 的等待补投影为终态 deferred 并唤醒原 Run。
// 重复调用幂等；通知失败由恢复扫描按持久状态补偿，不影响已提交的用户任务。
func (s *Service) ProjectSupersededWaiting(ctx context.Context, waitingIDs []string) {
	if len(waitingIDs) == 0 {
		return
	}
	byID, err := s.store.GetWaitingCallsByIDs(ctx, waitingIDs)
	if err != nil || len(byID) == 0 {
		return
	}
	now := time.Now().UTC()
	for _, id := range waitingIDs {
		w := byID[strings.TrimSpace(id)]
		if w == nil || w.Runtime != "api" || w.Status != agentdto.WaitingCallStatusReady {
			continue
		}
		s.projectReadyWaitingCore(ctx, w, now, true)
	}
}

// NodeSupersede 是手动生成让位 Agent 审批的轻量协作者：
// 只依赖本模块 store 与共享 EventBroker，可先于 Service 构造并注入 generation，
// 提交后通过同一 EventBroker 即时唤醒 SSE，避免新建临时 broker 丢通知。
type NodeSupersede struct {
	store   *repository.Store
	broker  *EventBroker
	metrics *observability.Metrics
	logger  *slog.Logger
}

func NewNodeSupersede(db *gorm.DB, broker *EventBroker, metrics *observability.Metrics, logger *slog.Logger) *NodeSupersede {
	if broker == nil {
		broker = NewEventBroker()
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &NodeSupersede{store: repository.New(db), broker: broker, metrics: metrics, logger: logger}
}

func (n *NodeSupersede) SupersedeInTx(ctx context.Context, unit any, scope NodeSupersedeScope) ([]string, error) {
	return SupersedeMediaForNodeInTx(ctx, unit, scope)
}

func (n *NodeSupersede) ProjectWaitingReady(ctx context.Context, waitingIDs []string) {
	if n == nil || n.store == nil || len(waitingIDs) == 0 {
		return
	}
	byID, err := n.store.GetWaitingCallsByIDs(ctx, waitingIDs)
	if err != nil || len(byID) == 0 {
		return
	}
	svc := &Service{store: n.store, metrics: n.metrics, cfg: normalizeConfig(Config{}), logger: n.logger, broker: n.broker}
	now := time.Now().UTC()
	for _, id := range waitingIDs {
		w := byID[strings.TrimSpace(id)]
		if w == nil || w.Runtime != "api" || w.Status != agentdto.WaitingCallStatusReady {
			continue
		}
		svc.projectReadyWaitingCore(ctx, w, now, false)
	}
}
