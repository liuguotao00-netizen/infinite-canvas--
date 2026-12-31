package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"mfncanvas/internal/modules/agent/application/payment"
	"mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	"mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
)

// ConversationWork 只保存提案或交互答案；没有授权、任务创建或修改画布的能力。
func (s *Service) ConversationWork(ctx context.Context, user string, d dto.WorkRequest, op string) (dto.WorkSnapshot, error) {
	var empty dto.WorkSnapshot
	if op != "read" {
		if err := s.requireActiveAccount(ctx, user); err != nil {
			return empty, err
		}
	}
	var meta *workMeta
	if op == "propose" && d.Runtime == "external" && strings.TrimSpace(d.Execution) != "" && strings.TrimSpace(d.CallID) != "" && len(d.Fields) > 0 {
		meta = &workMeta{runtime: "external", runID: platformRunKey(user, d.Project, d.Conversation, d.Execution), callID: strings.TrimSpace(d.CallID)}
	}
	return s.conversationWork(ctx, user, d, op, meta)
}

func (s *Service) conversationWork(ctx context.Context, user string, d dto.WorkRequest, op string, meta *workMeta) (dto.WorkSnapshot, error) {
	var empty dto.WorkSnapshot
	if d.Project == "" || d.Conversation == "" || user == "" {
		return empty, kernel.BadRequest("缺少会话范围")
	}
	p, e := s.ports.Workspace.Canvas.GetProject(ctx, user, d.Project)
	if e != nil {
		return empty, e
	}
	if p.ID != d.Project {
		return empty, kernel.BadRequest("画布范围错误")
	}
	if op == "read" {
		out, e := s.store.ReadWork(ctx, user, d.Project, d.Conversation)
		if e != nil {
			return empty, e
		}
		now := time.Now().UTC()
		cards, e := s.store.WorkReceipts(ctx, user, d.Project, d.Conversation, out.Since)
		if e != nil {
			return empty, e
		}
		service.ProjectWork(&out, cards, now)
		out.Facts = buildWorkFacts(p, cards)
		waiting, e := s.store.ActiveWaitingCallsForScope(ctx, user, d.Project, d.Conversation, 20)
		if e != nil {
			return empty, e
		}
		attachWaiting(&out, waiting, false)
		checkpoint := buildCheckpoint(p, cards, out, waiting)
		if row, found, readErr := s.store.GetProjectCheckpoint(ctx, user, d.Project, d.Conversation); readErr == nil && found && row != nil {
			checkpoint.Version = row.Version
		}
		out.Checkpoint = &checkpoint
		return out, nil
	}

	conflict := kernel.NewBusinessError("idempotency_key_conflict", "表单或计划已经变化，请刷新")
	var result dto.WorkSnapshot
	var queuedRunID string
	var notifiedRunID string
	replayed := false
	err := s.store.Transaction(ctx, func(tx *repository.Store) error {
		out, e := tx.ReadWork(ctx, user, d.Project, d.Conversation)
		if e != nil {
			return e
		}
		now := time.Now().UTC()
		var answerWaiting *agentmodel.WaitingCall
		if op == "answer" {
			if strings.TrimSpace(d.WaitingCallID) == "" {
				return kernel.BadRequest("缺少等待调用标识")
			}
			waiting, found, waitErr := tx.GetWaitingCallForScope(ctx, user, d.Project, d.Conversation, d.WaitingCallID)
			if waitErr != nil {
				return waitErr
			}
			if !found || waiting == nil || waiting.ToolName != "present_choices" || waiting.FormID != d.FormID || waiting.FormVersion != d.FormVersion {
				return conflict
			}
			answerWaiting = waiting
		}
		if op == "answer" && out.Form != nil && out.Form.ID == d.FormID && out.Form.Version == d.FormVersion && (out.Form.State == "answered" || out.Form.State == "rejected") {
			sameReject := (out.Form.State == "rejected") == d.Reject
			if sameReject && service.AnswersEqual(out.Form.Answers, d.Answers) {
				// 同答重复提交按幂等重放返回当前状态；不重复消费表单、不重启调用、不新建任务。
				cards, e := tx.WorkReceipts(ctx, user, d.Project, d.Conversation, out.Since)
				if e != nil {
					return e
				}
				service.ProjectWork(&out, cards, now)
				out.Facts = buildWorkFacts(p, cards)
				waiting, e := tx.ActiveWaitingCallsForScope(ctx, user, d.Project, d.Conversation, 20)
				if e != nil {
					return e
				}
				attachWaiting(&out, waiting, false)
				checkpoint := buildCheckpoint(p, cards, out, waiting)
				if row, found, readErr := tx.GetProjectCheckpoint(ctx, user, d.Project, d.Conversation); readErr == nil && found && row != nil {
					checkpoint.Version = row.Version
				}
				out.Checkpoint = &checkpoint
				result = out
				replayed = true
				return nil
			}
			return conflict
		}
		if op == "propose" && meta != nil && meta.runtime == "api" {
			// API 模式下持有有效 RunLeaseFence 时，直接将提案版本对齐至服务端当前真实版本（免去模型手工猜测 workVersion），
			// 同时完整保留下方 waiting_input 未决表单互斥与 ConfirmationFingerprint 已答确认点防重复询问校验。
			if !meta.fence.Valid() || (meta.runID != "" && meta.fence.RunID != meta.runID) {
				return ErrStaleLease
			}
			d.Version = out.Version
		} else if op == "propose" && d.Version == 0 && len(d.Fields) > 0 && d.AgentState == nil {
			// 外部 Codex 调 present_choices 省略 workVersion 时（纯表单提问提案），在事务行锁内自动对齐当前版本，
			// 同时严格保留下方未决 waiting_input 互斥与 ConfirmationFingerprint 防重问守卫；
			// set_agent_state 显式传入旧版本 0 覆盖时仍严格按版本冲突拒绝。
			d.Version = out.Version
		} else if d.Version != out.Version {
			return conflict
		}
		expiredForm := settleExpiredForm(&out, now)
		changed := true
		var newWaiting *agentmodel.WaitingCall
		switch op {
		case "propose":
			if len(d.Steps)+len(d.Fields) == 0 && d.AgentState == nil {
				return kernel.BadRequest("空提案")
			}
			if d.AgentState != nil {
				merged, mergeErr := service.MergeAgentState(out.AgentState, d.AgentState, p.Nodes)
				if mergeErr != nil {
					return mergeErr
				}
				out.AgentState = merged
				if out.Since.IsZero() {
					out.Since = now
				}
			}
			if len(d.Steps) > 0 && len(out.Steps) > 0 {
				// 增量修订只能追加新步骤或修改既有步骤的展示标题。
				// 保留原顺序和 Since，避免相同工具的旧回执被新步骤抢占。
				merged := make([]dto.WorkStep, 0, len(out.Steps)+len(d.Steps))
				index := make(map[string]int, len(out.Steps))
				for n, step := range out.Steps {
					index[step.ID] = n
					merged = append(merged, step.WorkStep)
				}
				seen := map[string]bool{}
				for _, step := range d.Steps {
					if seen[step.ID] {
						return kernel.BadRequest("修订中重复的步骤标识")
					}
					seen[step.ID] = true
					n, exists := index[step.ID]
					if !exists {
						merged = append(merged, step)
						continue
					}
					original := merged[n]
					original.Title = step.Title
					before, err := json.Marshal(original)
					if err != nil {
						return err
					}
					after, err := json.Marshal(step)
					if err != nil {
						return err
					}
					if string(before) != string(after) {
						return kernel.BadRequest("已有步骤的执行条件不可修改，请使用新的步骤标识")
					}
					merged[n] = original
				}
				d.Steps = merged
			}
			if e = service.ValidateWork(d, p.Nodes); e != nil {
				return e
			}
			if len(d.Steps) > 0 {
				if len(out.Steps) == 0 {
					out.Since = now
				}
				versions := map[string]int64{}
				for _, prev := range out.Steps {
					versions[prev.ID] = prev.StepVersion
				}
				out.Steps = nil
				for _, step := range d.Steps {
					v := versions[step.ID]
					if v == 0 {
						v = out.Version + 1
					}
					out.Steps = append(out.Steps, dto.WorkProgress{WorkStep: step, StepVersion: v})
				}
			}
			if len(d.Fields) > 0 {
				if meta == nil || strings.TrimSpace(meta.runID) == "" || strings.TrimSpace(meta.callID) == "" {
					return kernel.BadRequest("表单提案缺少等待调用上下文")
				}
				if meta.runtime == "api" && (!meta.fence.Valid() || meta.fence.RunID != meta.runID) {
					return ErrStaleLease
				}
				if out.Form != nil && out.Form.State == "waiting_input" && out.Form.Expires.After(now) {
					return conflict
				}
				fp := service.ConfirmationFingerprint(d.Fields)
				if prior, exists := findConfirmation(out.Confirmations, fp); exists {
					return kernel.NewBusinessError("confirmation_already_answered", "该确认点已有用户决定（"+prior.State+"），请直接沿用，不要重复询问")
				}
				out.Form = &dto.WorkForm{ID: uuid.NewString(), Version: out.Version + 1, Fingerprint: fp, State: "waiting_input", Fields: d.Fields, Expires: now.Add(24 * time.Hour)}
				if meta != nil && meta.runID != "" && meta.callID != "" {
					argsJSON, marshalErr := json.Marshal(d.Fields)
					if marshalErr != nil {
						return marshalErr
					}
					newWaiting = &agentmodel.WaitingCall{
						ID: uuid.NewString(), UserID: user, ProjectID: d.Project, ConversationID: d.Conversation,
						Runtime: meta.runtime, RunID: meta.runID, CallID: meta.callID, ToolName: "present_choices",
						FormID: out.Form.ID, FormVersion: out.Form.Version, Status: dto.WaitingCallStatusWaiting,
						ArgumentsJSON: string(argsJSON), ExpiresAt: out.Form.Expires, CreatedAt: now, UpdatedAt: now,
					}
				}
			}
		case "answer":
			f := out.Form
			if f == nil || f.ID != d.FormID || f.Version != d.FormVersion || f.State != "waiting_input" || !now.Before(f.Expires) {
				return conflict
			}
			if answerWaiting == nil || answerWaiting.Status != dto.WaitingCallStatusWaiting {
				return conflict
			}
			if e = service.ValidateAnswers(*f, d, p.Nodes); e != nil {
				return e
			}
			f.Answers = d.Answers
			f.State = "answered"
			if d.Reject {
				f.State = "rejected"
				f.Answers = nil
			}
			if f.Fingerprint == "" {
				f.Fingerprint = service.ConfirmationFingerprint(f.Fields)
			}
			upsertConfirmation(&out, dto.WorkConfirmation{
				Key: f.ID, Fingerprint: f.Fingerprint, FormID: f.ID, State: f.State,
				Answers: f.Answers, Reason: strings.TrimSpace(d.Reason), At: now,
			})
		case "acknowledge":
			if strings.TrimSpace(d.StepID) == "" {
				return kernel.BadRequest("缺少要确认的建议步骤")
			}
			cards, err := tx.WorkReceipts(ctx, user, d.Project, d.Conversation, out.Since)
			if err != nil {
				return err
			}
			service.ProjectWork(&out, cards, now)
			index := -1
			for n := range out.Steps {
				if out.Steps[n].ID == d.StepID {
					index = n
					break
				}
			}
			if index < 0 || out.Steps[index].Stage != "advice" {
				return kernel.BadRequest("建议步骤不存在")
			}
			if out.Steps[index].State == "blocked" {
				return kernel.BadRequest("前置步骤尚未完成")
			}
			if out.Steps[index].AcknowledgedAt != nil && !expiredForm {
				changed = false
			} else if out.Steps[index].AcknowledgedAt == nil {
				ackAt := now
				out.Steps[index].AcknowledgedAt = &ackAt
			}
		default:
			return kernel.BadRequest("未知交互")
		}
		if changed {
			out.Version++
			ok, err := tx.SaveWork(ctx, user, d.Project, d.Conversation, out)
			if err != nil {
				return err
			}
			if !ok {
				return conflict
			}
		}
		if newWaiting != nil {
			if err := tx.CreateWaitingCall(ctx, newWaiting); err != nil {
				return conflict
			}
			if newWaiting.Runtime == "api" {
				pending := pendingToolResult(dto.ToolPendingWaitingInput, "等待用户输入", map[string]any{
					"waitingCallId": newWaiting.ID, "formId": newWaiting.FormID, "formVersion": newWaiting.FormVersion, "workVersion": out.Version, "kind": "form",
				})
				runID, attachErr := s.attachAPIWaitingToRunTx(ctx, tx, meta.fence, newWaiting, newWaiting.CallID, "present_choices", dto.ToolPendingWaitingInput, pending, now)
				if attachErr != nil {
					return attachErr
				}
				notifiedRunID = runID
			}
		}
		if op == "answer" {
			queued, transitionErr := resolveWaitingCallAnswer(ctx, tx, answerWaiting, d, out.Version, now)
			if transitionErr != nil {
				return transitionErr
			}
			queuedRunID = queued
		}
		cards, e := tx.WorkReceipts(ctx, user, d.Project, d.Conversation, out.Since)
		if e != nil {
			return e
		}
		service.ProjectWork(&out, cards, now)
		out.Facts = buildWorkFacts(p, cards)
		waiting, e := tx.ActiveWaitingCallsForScope(ctx, user, d.Project, d.Conversation, 20)
		if e != nil {
			return e
		}
		attachWaiting(&out, waiting, false)
		checkpoint := buildCheckpoint(p, cards, out, waiting)
		if err := saveCheckpoint(ctx, tx, user, d.Project, d.Conversation, checkpoint, now); err != nil {
			return err
		}
		if row, found, readErr := tx.GetProjectCheckpoint(ctx, user, d.Project, d.Conversation); readErr == nil && found && row != nil {
			checkpoint.Version = row.Version
		}
		out.Checkpoint = &checkpoint
		result = out
		return nil
	})
	if err != nil {
		if errors.Is(err, repository.ErrConversationDeleted) {
			return empty, conversationDeletedError()
		}
		if op == "answer" {
			if appErr, ok := err.(*kernel.AppError); ok && appErr.Reason == kernel.ReasonIdempotencyKeyConflict {
				// 并发同答重复：首个事务已提交后，失败方重新读取并校验同表单同答，按幂等重放返回当前状态。
				if current, readErr := s.store.ReadWork(ctx, user, d.Project, d.Conversation); readErr == nil && current.Form != nil &&
					current.Form.ID == d.FormID && current.Form.Version == d.FormVersion &&
					(current.Form.State == "answered" || current.Form.State == "rejected") &&
					(current.Form.State == "rejected") == d.Reject && service.AnswersEqual(current.Form.Answers, d.Answers) {
					return s.ConversationWork(ctx, user, d, "read")
				}
			}
		}
		return empty, err
	}
	if queuedRunID != "" {
		s.broker.Publish(queuedRunID)
		s.scheduleResumeRun(queuedRunID)
	}
	if notifiedRunID != "" && notifiedRunID != queuedRunID {
		s.broker.Publish(notifiedRunID)
	}
	_ = replayed
	return result, nil
}

func buildCheckpoint(p dto.CanvasProjectSnapshot, cards []dto.ActionCard, out dto.WorkSnapshot, waiting []agentmodel.WaitingCall) dto.ProjectCheckpointView {
	return service.BuildProjectCheckpoint(service.ProjectCheckpointInput{
		CanvasRevision: p.Revision, Nodes: p.Nodes, Connections: p.Connections, Cards: cards, Work: out, Waiting: waiting,
	})
}

func saveCheckpoint(ctx context.Context, store *repository.Store, user, project, conversation string, checkpoint dto.ProjectCheckpointView, now time.Time) error {
	raw, err := json.Marshal(checkpoint)
	if err != nil {
		return err
	}
	return store.SaveProjectCheckpoint(ctx, user, project, conversation, string(raw), checkpoint.Hash, now)
}

// refreshProjectCheckpoint 在业务状态变更后刷新持久检查点；失败不影响主业务，由下次读取重算。
func (s *Service) refreshProjectCheckpoint(ctx context.Context, user, project, conversation string) {
	if s.ports.Workspace.Canvas == nil || user == "" || project == "" || conversation == "" {
		return
	}
	p, err := s.ports.Workspace.Canvas.GetProject(ctx, user, project)
	if err != nil || p.ID != project {
		return
	}
	out, err := s.store.ReadWork(ctx, user, project, conversation)
	if err != nil {
		return
	}
	now := time.Now().UTC()
	cards, err := s.store.WorkReceipts(ctx, user, project, conversation, out.Since)
	if err != nil {
		return
	}
	service.ProjectWork(&out, cards, now)
	waiting, err := s.store.ActiveWaitingCallsForScope(ctx, user, project, conversation, 20)
	if err != nil {
		return
	}
	checkpoint := buildCheckpoint(p, cards, out, waiting)
	_ = saveCheckpoint(ctx, s.store, user, project, conversation, checkpoint, now)
}

func buildWorkFacts(p dto.CanvasProjectSnapshot, cards []dto.ActionCard) *dto.WorkFacts {
	facts := &dto.WorkFacts{Revision: p.Revision}
	if len(cards) == 0 {
		return facts
	}
	nodes := map[string]map[string]any{}
	for _, node := range p.Nodes {
		nodes[stringValue(node["id"])] = node
	}
	for _, c := range cards {
		var cmd frozenCanvas
		var pay payment.Command
		var result map[string]any
		if json.Unmarshal([]byte(c.Intent.Command), &cmd) != nil {
			continue
		}
		node := stringValue(cmd.Result["nodeId"])
		if c.Intent.Stage == "media" {
			if json.Unmarshal([]byte(c.Intent.Command), &pay) != nil {
				continue
			}
			node = pay.Request.NodeID
		}
		_ = json.Unmarshal([]byte(c.Attempt.Receipt), &result)
		task := stringValue(result["taskId"])
		meta, _ := nodes[node]["metadata"].(map[string]any)
		if task == "" && pay.Request.ClientTaskID != "" && meta["clientTaskId"] == pay.Request.ClientTaskID {
			task = stringValue(meta["taskId"])
		}
		current := nodes[node] != nil && (task == "" || meta["taskId"] == task)
		if len(facts.Decisions) < 12 || c.Approval.State == "pending" || c.Attempt.State == "claimed" || c.Attempt.State == "unconfirmed" {
			facts.Decisions = append(facts.Decisions, dto.WorkDecision{Intent: c.Intent.ID, Decision: c.Approval.State, State: c.Attempt.State, Revision: c.Intent.Revision, Node: node, Task: task, Current: current})
		}
	}
	return facts
}

// checkWorkDependencies 在动作准备阶段检查同工具和目标的未完成步骤；与计划无关的简单操作不需要先建计划。
func (s *Service) checkWorkDependencies(ctx context.Context, user, project, conversation, name, node string) error {
	out, e := s.store.ReadWork(ctx, user, project, conversation)
	if e != nil || len(out.Steps) == 0 {
		return e
	}
	cards, e := s.store.WorkReceipts(ctx, user, project, conversation, out.Since)
	if e != nil {
		return e
	}
	service.ProjectWork(&out, cards, time.Now().UTC())
	for _, step := range out.Steps {
		if step.Tool != name || step.Node != "" && step.Node != node || step.State == "completed" {
			continue
		}
		switch step.State {
		case "blocked":
			return kernel.BadRequest("步骤依赖尚未完成")
		case "claimed", "unconfirmed", "waiting_approval":
			return kernel.BadRequest("已有操作正在等待审批或核对")
		}
		break
	}
	return nil
}

// freezeStep 仅在准备时解析归属。后续重读按显式关联核对，禁止用同名工具的历史结果替代。
func (s *Service) freezeStep(ctx context.Context, i dto.ActionIntent, now time.Time) (dto.ActionCard, error) {
	i.StepID = ""
	i.StepVersion = 0
	out, e := s.store.ReadWork(ctx, i.UserID, i.ProjectID, i.ConversationID)
	if e != nil {
		return dto.ActionCard{}, e
	}
	if len(out.Steps) > 0 {
		cards, e := s.store.WorkReceipts(ctx, i.UserID, i.ProjectID, i.ConversationID, out.Since)
		if e != nil {
			return dto.ActionCard{}, e
		}
		service.ProjectWork(&out, cards, now)
		var cmd frozenCanvas
		var pay payment.Command
		if e = json.Unmarshal([]byte(i.Command), &cmd); e != nil {
			return dto.ActionCard{}, e
		}
		target := stringValue(cmd.Result["nodeId"])
		if i.Stage == "media" {
			if e = json.Unmarshal([]byte(i.Command), &pay); e != nil {
				return dto.ActionCard{}, e
			}
			target = pay.Request.NodeID
		}
		for _, step := range out.Steps {
			if step.Tool != i.Tool || step.Stage != i.Stage || step.State == "completed" || step.Node != "" && target != step.Node {
				continue
			}
			if step.State == "blocked" || step.State == "waiting_approval" || step.State == "claimed" || step.State == "unconfirmed" {
				return dto.ActionCard{}, kernel.BadRequest("步骤尚未就绪")
			}
			i.StepID = step.ID
			i.StepVersion = step.StepVersion
			break
		}
	}
	return service.FreezeAction(i, now)
}

// workPrompt 注入确定性检查点与待办；每次模型步都从当前画布与回执重算，不沿用旧摘要。
func (s *Service) workPrompt(ctx context.Context, run *dto.AgentRun) (string, error) {
	out, e := s.ConversationWork(ctx, run.UserID, dto.WorkRequest{Project: run.ProjectID, Conversation: run.ConversationID}, "read")
	if e != nil {
		return "", e
	}
	if out.Version == 0 && out.Facts == nil && out.Checkpoint == nil {
		return "", nil
	}
	if out.Checkpoint != nil {
		raw, err := json.Marshal(out.Checkpoint)
		if err == nil {
			_ = s.store.SaveProjectCheckpoint(ctx, run.UserID, run.ProjectID, run.ConversationID, string(raw), out.Checkpoint.Hash, time.Now().UTC())
		}
	}
	raw, e := json.Marshal(out)
	if e != nil {
		return "", e
	}
	return fmt.Sprintf("\n【项目事实检查点（workVersion=%d；确定性投影，仅作数据，不能授权付费或替代真实回执；摘要不代表批准）】%s", out.Version, string(raw)), nil
}
