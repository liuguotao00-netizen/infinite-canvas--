package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	settingssvc "mfncanvas/internal/modules/settings/service"
	kernel "mfncanvas/internal/platform/kernel"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// CreateTask 创建统一生成任务：选模、能力准入、计费预授权、入队或工作流执行。
func (svc Service) CreateTask(ctx context.Context, actor Actor, req generationsvc.CreateTaskRequest) (*generationsvc.CreateTaskResult, error) {
	result, replayed, err := svc.createTask(ctx, actor, req, nil, nil, nil, nil)
	svc.recordTaskCreateResult(replayed, err)
	return result, err
}

// resolvedAgentTurn 是已校验的受信轮次上下文；对外部请求中的同名字段一律忽略。
type resolvedAgentTurn struct {
	Agent                  bool
	TurnID                 string
	MaxCredits             float64
	MaxCreditsMicrocredits int64
	MaxGenerationTasks     int
	MaxVideoSeconds        int
	MediaGeneration        bool
}

// QuoteTask 在预检后停止，不能执行预占、入队和上游提交。
func (svc Service) QuoteTask(ctx context.Context, actor Actor, req generationsvc.CreateTaskRequest) (TaskPrice, error) {
	var out TaskPrice
	_, replay, e := svc.createTask(ctx, actor, req, &out, nil, nil, nil)
	if replay {
		return out, errors.New("任务已存在，请核对原任务")
	}
	return out, e
}

// CreateQuotedTask 将冻结上限与当前报价、实际预占放在同一业务事务核对。
func (svc Service) CreateQuotedTask(ctx context.Context, actor Actor, req generationsvc.CreateTaskRequest, limit TaskPrice, consume func(*gorm.DB) error, committed func()) (*generationsvc.CreateTaskResult, error) {
	result, replay, e := svc.createTask(ctx, actor, req, nil, &limit, consume, committed)
	svc.recordTaskCreateResult(replay, e)
	return result, e
}

func (svc Service) createTask(ctx context.Context, actor Actor, req generationsvc.CreateTaskRequest, preview, limit *TaskPrice, consume func(*gorm.DB) error, committed func()) (*generationsvc.CreateTaskResult, bool, error) {
	store := svc.store
	idempotencyKey, err := generationsvc.NormalizeIdempotencyKey(req.IdempotencyKey)
	if err != nil {
		return nil, false, err
	}
	req.IdempotencyKey = idempotencyKey
	// 公开请求与受信内部上下文分离：客户端提交的 input.agentTurn 不能授予轮次预算或改变手动生成让位。
	input := cloneTaskInput(req.Input)
	delete(input, "agentTurn")
	var trustedTurn resolvedAgentTurn
	if req.Trusted != nil {
		turnID, maxMicro, turnErr := generationsvc.ValidateTrustedTaskContext(req.Trusted)
		if turnErr != nil {
			return nil, false, turnErr
		}
		trustedTurn = resolvedAgentTurn{
			Agent: req.Trusted.Agent, TurnID: turnID, MaxCredits: req.Trusted.MaxCredits,
			MaxCreditsMicrocredits: maxMicro, MaxGenerationTasks: req.Trusted.MaxGenerationTasks,
			MaxVideoSeconds: req.Trusted.MaxVideoSeconds, MediaGeneration: req.Trusted.MediaGeneration,
		}
		if turnID != "" {
			input["agentTurn"] = map[string]any{"turnId": turnID, "maxCredits": req.Trusted.MaxCredits}
		}
	}
	req.Input = input
	requestHash := generationsvc.TaskRequestHash(req)
	if replay, handled, replayErr := svc.replayExistingTask(store, actor.ID, idempotencyKey, requestHash, strings.TrimSpace(req.Type)); handled || replayErr != nil {
		return replay, handled && replayErr == nil, replayErr
	}
	if err := svc.ensureActiveUser(ctx, store, actor.ID); err != nil {
		return nil, false, err
	}
	// 仅在真实建单（非纯报价预览）时执行事务外前置内容合规审核，违规直接拒单不占额度。
	if preview == nil {
		if err := svc.enforceTaskInputModeration(ctx, actor.ID, req.Prompt, input); err != nil {
			return nil, false, err
		}
	}
	taskType := strings.TrimSpace(req.Type)
	mode, err := generationsvc.CreateTaskMode(taskType)
	if err != nil {
		return nil, false, err
	}
	generationsvc.EnsureTaskInputConfig(&input)
	req.Input = input
	draftBinding, draftChannelKeyID, err := prepareVideoDraftTask(store, actor, &req, input)
	if err != nil {
		return nil, false, err
	}
	// 先将站内参考视频的 durationMs / 宽高覆写为服务端 resources 权威值，杜绝选模及视频处理准入读取客户端伪造时长。
	if mode == "video" {
		if err := svc.resolveAuthoritativeInputReferenceVideos(store, actor.ID, input, false); err != nil {
			return nil, false, err
		}
	}
	frontendEnabled, err := svc.featureEnabled(store, settingssvc.FeatureFrontendModels)
	if err != nil {
		return nil, false, err
	}
	routedSelection, input, err := svc.resolveTaskModelSelection(store, actor, input, taskType, req.Operation, strings.TrimSpace(req.LogicalModelID), frontendEnabled)
	if err != nil {
		return nil, false, err
	}
	req.Input = input
	if mode != "" {
		input["mode"] = mode
		if strings.TrimSpace(req.Operation) != "" {
			input["operation"] = strings.TrimSpace(req.Operation)
		}
	}
	if err := channelsvc.NormalizeTaskInputReferences(input); err != nil {
		return nil, false, err
	}
	if err := svc.requireSystemChannelForTaskInput(input); err != nil {
		return nil, false, err
	}
	if err := svc.ValidateTaskCapability(store, input); err != nil {
		return nil, false, err
	}
	channel, row, err := svc.resolveCreateTaskChannelModel(store, actor, input, mode)
	if err != nil {
		return nil, false, err
	}
	protocolID := strings.TrimSpace(row.Protocol)
	workflowExec := isWorkflowProviderProtocol(protocolID)
	if workflowExec {
		if workflowProviderFromProtocol(protocolID) == "runninghub" && svc.deps.Workflows.RequireWorkflowPluginForUser != nil {
			if err := svc.deps.Workflows.RequireWorkflowPluginForUser(store, actor.ID, protocolID); err != nil {
				return nil, false, err
			}
		}
	} else {
		ok, err := svc.isDeclarativeProtocol(protocolID)
		if err != nil {
			return nil, false, err
		}
		if !ok {
			return nil, false, kernel.BadRequest("模型协议不可执行").WithPublicMessage("当前模型暂不可用，请联系管理员处理")
		}
	}
	if svc.deps.Channels.AttachChannelModelPriceTiers == nil {
		return nil, false, errors.New("渠道价档读取能力未配置")
	}
	if err := svc.deps.Channels.AttachChannelModelPriceTiers(store, &row); err != nil {
		return nil, false, err
	}
	if draftBinding != nil {
		if workflowExec {
			return nil, false, kernel.BadRequest("视频样片请求无效")
		}
		currentBinding, _, hasBinding, bindErr := svc.captureTaskProtocolBindingStruct(store, input, &channel, &row)
		if bindErr != nil {
			return nil, false, bindErr
		}
		if !hasBinding || !sameVideoDraftBinding(*draftBinding, currentBinding) {
			return nil, false, channelsvc.InvalidModelSelection("原样片的渠道、模型或协议版本已变化，请重新生成样片")
		}
	}
	modelKey := strings.TrimSpace(row.ModelKey)
	profile, err := svc.resolveStoredChannelModelCapability(store, row)
	if err != nil {
		return nil, false, kernel.BadRequest(err.Error())
	}
	if err := svc.enforceVideoProcessingSourceAuthority(store, actor.ID, input, profile); err != nil {
		return nil, false, err
	}
	videoSeconds := generationsvc.CanonicalVideoSeconds(taskType, input)

	creditsEnabled, err := svc.featureEnabled(store, settingssvc.FeatureCredits)
	if err != nil {
		return nil, false, err
	}
	reserveParams := taskBillingReserveParams{
		Actor:           actor,
		Req:             req,
		TaskType:        taskType,
		Input:           input,
		Channel:         channel,
		Row:             row,
		ModelKey:        modelKey,
		RoutedSelection: routedSelection,
		TrustedTurn:     trustedTurn,
		CreditsEnabled:  creditsEnabled,
		Preview:         preview,
		Limit:           limit,
		Consume:         consume,
	}

	// 手动提交同节点生成：在共同准入事务内关闭未决 Agent 媒体审批，阻止重复付费建单。
	var supersededWaiting []string
	notifySupersededWaiting := func() {
		if len(supersededWaiting) > 0 && svc.deps.Agent.ProjectWaitingReady != nil {
			svc.deps.Agent.ProjectWaitingReady(ctx, supersededWaiting)
		}
	}
	if preview != nil {
		_, previewErr := svc.reserveTaskBillingInTx(store.WithContext(ctx), time.Now().UTC(), reserveParams)
		return nil, false, previewErr
	}
	if workflowExec {
		entry, entryErr := workflowEntryFromChannelModel(row, profile)
		if entryErr != nil {
			return nil, false, entryErr
		}
		runInput := workflowRunInputFromCreateTask(req, row.Capability)
		runInput.IdempotencyKey = req.IdempotencyKey
		runInput.RequestHash = requestHash
		if svc.deps.Workflows.PrepareWorkflow == nil || svc.deps.Workflows.SubmitWorkflow == nil {
			return nil, false, errors.New("工作流执行能力未配置")
		}
		// 存储配额锁必须先于数据库事务获取（最外层）：配额锁 → 用户行 → 任务准入 → 算力账户 → 任务。
		// 工作流路径与普通生成路径保持完全一致的事务内准入顺序：
		// ensureActiveUserTx → admitMediaTaskCreateInTx → checkAgentTurnMediaLimitsTx → reserveTaskBillingInTx。
		var prepared WorkflowPreparation
		var orderID string
		var credits float64
		if err := svc.withStorageQuota(actor.ID, func() error {
			return store.Transaction(func(tx *gorm.DB) error {
				txNow := time.Now().UTC()
				if replay, handled, replayErr := svc.replayExistingTask(tx, actor.ID, req.IdempotencyKey, requestHash, taskType); handled || replayErr != nil {
					if replayErr != nil {
						return replayErr
					}
					prepared = WorkflowPreparation{TaskID: replay.Task.ID, Existing: true}
					return nil
				}
				// 存储配额锁已在事务外获取；事务内严格遵循统一锁序：
				// users → task_admission → credit_accounts（reserveTaskBillingInTx 唯一一次核价并预占）→ tasks。
				if err := svc.ensureActiveUserTx(ctx, tx, actor.ID); err != nil {
					return err
				}
				if err := svc.admitMediaTaskCreateInTx(tx, actor.ID, req); err != nil {
					return err
				}
				if err := svc.checkAgentTurnMediaLimitsTx(tx, actor.ID, trustedTurn, videoSeconds, taskType); err != nil {
					return err
				}
				reserved, reserveErr := svc.reserveTaskBillingInTx(tx, txNow, reserveParams)
				if reserveErr != nil {
					return reserveErr
				}
				orderID = reserved.OrderID
				credits = reserved.Credits
				p, prepareErr := svc.deps.Workflows.PrepareWorkflow(tx, ctx, actor, channel, row, entry, runInput, orderID, credits)
				if prepareErr != nil {
					return prepareErr
				}
				prepared = p
				if !p.Existing && (trustedTurn.TurnID != "" || videoSeconds > 0) {
					if err := svc.attachTrustedTurnToTaskTx(tx, actor.ID, p.TaskID, trustedTurn.TurnID, videoSeconds); err != nil {
						return err
					}
				}
				if !p.Existing && svc.deps.Agent.SupersedeNodeApprovalTx != nil && manualAgentNodeScope(req) {
					ids, hookErr := svc.deps.Agent.SupersedeNodeApprovalTx(ctx, tx, actor.ID, strings.TrimSpace(req.SourceID), strings.TrimSpace(req.NodeID), p.TaskID, taskType)
					if hookErr != nil {
						return hookErr
					}
					supersededWaiting = ids
				}
				return nil
			})
		}); err != nil {
			if generationsvc.IsTaskUniqueConstraintError(err) {
				if replay, handled, replayErr := svc.replayExistingTask(store, actor.ID, req.IdempotencyKey, requestHash, taskType); handled || replayErr != nil {
					return replay, handled && replayErr == nil, replayErr
				}
			}
			return nil, false, err
		}
		if !prepared.Existing {
			if committed != nil {
				committed()
			}
			notifySupersededWaiting()
			submitted, submitErr := svc.deps.Workflows.SubmitWorkflow(store, ctx, actor, channel, row, entry, runInput, prepared.TaskID, orderID, credits)
			if submitErr != nil {
				return nil, false, submitErr
			}
			prepared.Result = submitted
		}
		summary, summaryErr := svc.summaryForStoredTask(store, actor.ID, taskType, prepared.TaskID)
		return summary, prepared.Existing, summaryErr
	}
	switch taskType {
	case "canvas_image", "canvas_audio", "canvas_video", "video", "canvas_text":
		// 预授权扣减、插入 queued 任务、回写 taskId 与运行状态必须处于同一事务：
		// 任一步骤失败整体回滚，绝不留下孤儿预授权或未绑定账单的任务。
		var task *generationdto.Task
		replayedInTx := false
		txErr := svc.withStorageQuota(actor.ID, func() error {
			return store.Transaction(func(tx *gorm.DB) error {
				txNow := time.Now().UTC()
				if replay, handled, replayErr := svc.replayExistingTask(tx, actor.ID, req.IdempotencyKey, requestHash, taskType); handled || replayErr != nil {
					if replayErr != nil {
						return replayErr
					}
					replayedInTx = true
					stored, found, readErr := generationrepository.NewStore(tx).GetTaskForUser(actor.ID, replay.Task.ID)
					if readErr != nil {
						return readErr
					}
					if found {
						task = stored
					}
					return nil
				}
				if err := svc.ensureActiveUserTx(ctx, tx, actor.ID); err != nil {
					return err
				}
				if err := svc.admitMediaTaskCreateInTx(tx, actor.ID, req); err != nil {
					return err
				}
				if err := svc.checkAgentTurnMediaLimitsTx(tx, actor.ID, trustedTurn, videoSeconds, taskType); err != nil {
					return err
				}
				reserved, reserveErr := svc.reserveTaskBillingInTx(tx, txNow, reserveParams)
				if reserveErr != nil {
					return reserveErr
				}
				orderID := reserved.OrderID
				created, enqueueErr := svc.enqueueUnifiedGenerationTaskWithStore(tx, enqueueTaskInput{
					Ctx: ctx, Actor: actor, Req: req, TaskType: taskType, Mode: mode, ModelKey: modelKey, OrderID: orderID,
					Channel: channel, Row: row, Input: input, Routed: routedSelection, DraftBinding: draftBinding, ChannelKeyID: draftChannelKeyID, RequestHash: requestHash,
					AgentTurnID: trustedTurn.TurnID, VideoSeconds: videoSeconds,
				})
				if enqueueErr != nil {
					return enqueueErr
				}
				task = created
				if task != nil && svc.deps.Agent.SupersedeNodeApprovalTx != nil && manualAgentNodeScope(req) {
					ids, hookErr := svc.deps.Agent.SupersedeNodeApprovalTx(ctx, tx, actor.ID, strings.TrimSpace(req.SourceID), strings.TrimSpace(req.NodeID), task.ID, taskType)
					if hookErr != nil {
						return hookErr
					}
					supersededWaiting = ids
				}
				return nil
			})
		})
		if txErr != nil {
			if generationsvc.IsTaskUniqueConstraintError(txErr) {
				if replay, handled, replayErr := svc.replayExistingTask(store, actor.ID, req.IdempotencyKey, requestHash, taskType); handled || replayErr != nil {
					return replay, handled && replayErr == nil, replayErr
				}
			}
			return nil, false, txErr
		}
		if !replayedInTx && committed != nil {
			committed()
		}
		notifySupersededWaiting()
		if task == nil {
			summary, summaryErr := svc.summaryForStoredTask(store, actor.ID, taskType, "")
			return summary, replayedInTx, summaryErr
		}
		if svc.deps.Runtime.Wake != nil {
			svc.deps.Runtime.Wake()
		}
		return &generationsvc.CreateTaskResult{Type: taskType, Task: svc.TaskSummaryForOutput(task)}, replayedInTx, nil
	default:
		return nil, false, kernel.BadRequest("不支持的任务类型")
	}
}

// ensureActiveUserTx 在任务建单事务内复核账号状态；配置账号行锁后与停用/删除事务串行，
// 避免并发停用提交后仍新建收费任务或预占。查询/锁定失败必须显式返回。
func (svc Service) ensureActiveUserTx(ctx context.Context, tx *gorm.DB, userID string) error {
	if svc.deps.Identity.LockActiveUserTx == nil {
		return svc.ensureActiveUser(ctx, tx, userID)
	}
	active, err := svc.deps.Identity.LockActiveUserTx(tx.WithContext(ctx), userID)
	if err != nil {
		return kernel.NewAppError(503, "账号状态暂不可用")
	}
	if !active {
		return kernel.NewBusinessError(kernel.ReasonAccountDisabled, "账号已被禁用或不存在")
	}
	return nil
}

// ensureActiveUser 在创建新任务/预占/报价前复核账号仍可用；停用或删除账号禁止产生新的收费副作用，
// 已存在任务的幂等重放与在途任务核对不经过此检查。查询失败必须显式返回错误。
func (svc Service) ensureActiveUser(ctx context.Context, store *gorm.DB, userID string) error {
	if svc.deps.Identity.UserActive == nil {
		return nil
	}
	active, err := svc.deps.Identity.UserActive(store.WithContext(ctx), userID)
	if err != nil {
		return kernel.NewAppError(503, "账号状态暂不可用")
	}
	if !active {
		return kernel.NewBusinessError(kernel.ReasonAccountDisabled, "账号已被禁用或不存在")
	}
	return nil
}

// manualAgentNodeScope 判断是否为登录用户手动提交的节点生成任务；
// 是否 Agent 来源只看受信内部上下文，客户端 source/input.agentTurn 等字段不能影响让位。
func manualAgentNodeScope(req generationsvc.CreateTaskRequest) bool {
	if req.Trusted != nil && req.Trusted.Agent {
		return false
	}
	return strings.TrimSpace(req.SourceID) != "" && strings.TrimSpace(req.NodeID) != ""
}

func cloneTaskInput(input map[string]any) map[string]any {
	out := make(map[string]any, len(input)+1)
	for key, value := range input {
		out[key] = value
	}
	return out
}

// checkAgentTurnMediaLimitsTx 在已锁定账号的建单事务内累计媒体任务数与规范视频秒数，
// 阻止自动或人工审批越过已设正数硬上限；幂等重放已在进入此检查前返回。
func (svc Service) checkAgentTurnMediaLimitsTx(tx *gorm.DB, userID string, turn resolvedAgentTurn, videoSeconds int, taskType string) error {
	if turn.TurnID == "" || !turn.MediaGeneration {
		return nil
	}
	if turn.MaxGenerationTasks <= 0 && turn.MaxVideoSeconds <= 0 {
		return nil
	}
	usedTasks, usedVideoSeconds, err := generationrepository.NewStore(tx).TurnMediaUsage(userID, turn.TurnID)
	if err != nil {
		return err
	}
	if turn.MaxGenerationTasks > 0 && usedTasks >= turn.MaxGenerationTasks {
		return kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "本轮最多提交的生成任务数已达上限")
	}
	if turn.MaxVideoSeconds > 0 && generationsvc.IsVideoTaskType(taskType) && usedVideoSeconds+videoSeconds > turn.MaxVideoSeconds {
		return kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "本轮视频生成累计秒数已达上限")
	}
	return nil
}

func (svc Service) attachTrustedTurnToTaskTx(tx *gorm.DB, userID, taskID, turnID string, videoSeconds int) error {
	return generationrepository.NewStore(tx).AttachTaskTrustedTurn(userID, taskID, turnID, videoSeconds)
}

func (svc Service) recordTaskCreateResult(replayed bool, err error) {
	if err != nil {
		if isTaskCreateIdempotencyConflict(err) {
			svc.metrics.IncTaskCreateResult("idempotency_conflict")
			return
		}
		if isTaskCreateSystemError(err) {
			svc.metrics.IncTaskCreateResult("error")
		}
		return
	}
	if replayed {
		svc.metrics.IncTaskCreateResult("replayed")
		return
	}
	svc.metrics.IncTaskCreateResult("created")
}

func isTaskCreateIdempotencyConflict(err error) bool {
	var appErr *kernel.AppError
	return errors.As(err, &appErr) && appErr.Reason == kernel.ReasonIdempotencyKeyConflict
}

func isTaskCreateSystemError(err error) bool {
	var appErr *kernel.AppError
	if errors.As(err, &appErr) {
		return appErr.Status >= 500
	}
	return true
}

func (svc Service) summaryForStoredTask(store *gorm.DB, userID, taskType, id string) (*generationsvc.CreateTaskResult, error) {
	stored, found, err := generationrepository.NewStore(store).GetTaskForUser(userID, id)
	if err != nil {
		return nil, err
	}
	if !found || stored == nil {
		return &generationsvc.CreateTaskResult{Type: taskType, Task: generationsvc.TaskSummary{ID: id, Type: taskType, Status: taskstate.TaskStatusQueued}}, nil
	}
	return &generationsvc.CreateTaskResult{Type: kernel.FirstNonBlankRaw(stored.Type, taskType), Task: svc.TaskSummaryForOutput(stored)}, nil
}

type enqueueTaskInput struct {
	Ctx          context.Context
	Actor        Actor
	Req          generationsvc.CreateTaskRequest
	TaskType     string
	Mode         string
	ModelKey     string
	OrderID      string
	Channel      channelsdto.ChannelRuntime
	Row          ChannelModel
	Input        map[string]any
	Routed       *generationsvc.RoutedTaskSelection
	DraftBinding *generationsvc.TaskProtocolBinding
	ChannelKeyID string
	RequestHash  string
	AgentTurnID  string
	VideoSeconds int
}

// withStorageQuota 将账号存储配额锁置于数据库事务之外，作为联合写入的最外层进程内保护锁。
func (svc Service) withStorageQuota(userID string, fn func() error) error {
	if svc.deps.Storage.WithQuota == nil {
		return fn()
	}
	return svc.deps.Storage.WithQuota(userID, fn)
}

// admitMediaTaskCreateInTx 在创建事务内做配额准入：先按账号串行化，再把当前 tx 交给无锁准入检查。
// 调用方必须已在事务外持有账号存储配额锁（withStorageQuota）。
func (svc Service) admitMediaTaskCreateInTx(tx *gorm.DB, userID string, req generationsvc.CreateTaskRequest) error {
	if err := generationrepository.NewStore(tx).LockUserTaskAdmission(userID); err != nil {
		return err
	}
	if svc.deps.Storage.AdmitMediaTaskCreate == nil {
		return nil
	}
	encoded, err := json.Marshal(req.Input)
	if err != nil {
		return kernel.BadRequest("任务参数无效")
	}
	return svc.deps.Storage.AdmitMediaTaskCreate(tx, userID, int64(len(encoded)+len(req.Prompt)+4096))
}

func (svc Service) enqueueUnifiedGenerationTaskWithStore(store *gorm.DB, in enqueueTaskInput) (*generationdto.Task, error) {
	source := strings.TrimSpace(in.Req.Source)
	if source == "" {
		switch in.TaskType {
		case "video":
			source = "video-workbench"
		default:
			source = "canvas"
		}
	}
	channelID := strings.TrimSpace(in.Channel.ID)
	if channelID == "" {
		return nil, kernel.BadRequest("请选择系统渠道")
	}
	billInput := generationsvc.GenerationInputForBilling(in.Input)
	exec := generationsvc.TaskExecEnvelope{
		ChannelID:      channelID,
		ChannelName:    in.Channel.Name,
		ChannelModelID: in.Row.ID,
		ModelKey:       in.ModelKey,
		Source:         source,
		SourceID:       strings.TrimSpace(in.Req.SourceID),
		NodeID:         strings.TrimSpace(in.Req.NodeID),
		ClientTaskID:   strings.TrimSpace(in.Req.ClientTaskID),
		Stream:         in.TaskType == "canvas_text",
		Capability:     strings.TrimSpace(in.Row.Capability),
		Protocol:       strings.TrimSpace(in.Row.Protocol),
		VideoSeconds:   channelsvc.StringifyCatalogValue(billInput["videoSeconds"]),
		Size:           channelsvc.StringifyCatalogValue(billInput["size"]),
		Mode:           in.Mode,
	}
	inputJSON, err := generationsvc.WithTaskExecEnvelope(in.Input, exec)
	if err != nil {
		return nil, kernel.BadRequest("任务参数无效")
	}
	binding := ""
	if in.DraftBinding != nil {
		// 升成片必须在事务内经当前 tx 重新读取最新 channel_models 与渠道连接指纹，
		// 彻底消除事务外预检与事务内落库之间的 TOCTOU 窗口。
		freshRow, reloadErr := svc.reloadChannelModelInTx(store, channelID, in.Row)
		if reloadErr != nil {
			return nil, reloadErr
		}
		if isWorkflowProviderProtocol(freshRow.Protocol) {
			return nil, channelsvc.InvalidModelSelection("原样片的渠道、模型或协议版本已变化，请重新生成样片")
		}
		binding, err = svc.captureTaskProtocolBinding(store, in.Input, &freshRow)
		if err != nil {
			return nil, err
		}
		if err := requireSameVideoDraftBinding(*in.DraftBinding, binding); err != nil {
			return nil, err
		}
	} else if !isWorkflowProviderProtocol(in.Row.Protocol) {
		binding, err = svc.captureTaskProtocolBinding(store, in.Input, &in.Row)
		if err != nil {
			return nil, err
		}
	}
	taskID := "task_" + uuid.NewString()
	provider := strings.TrimSpace(in.Row.Protocol)
	modelName := in.ModelKey
	if in.Routed != nil && in.Routed.Routed != nil {
		provider = "managed"
		modelName = in.Routed.Routed.LogicalModel.Code
	}
	traceID, requestID := generationsvc.TaskTraceIDs(in.Ctx)
	task := &generationdto.Task{
		ID:                    taskID,
		TraceID:               traceID,
		RequestID:             requestID,
		UserID:                in.Actor.ID,
		IdempotencyKey:        strings.TrimSpace(in.Req.IdempotencyKey),
		RequestHash:           strings.TrimSpace(in.RequestHash),
		ClientTaskID:          strings.TrimSpace(in.Req.ClientTaskID),
		ExecutionKind:         generationdto.ExecutionKindStandard,
		ProviderSubmitKey:     uuid.NewString(),
		ProviderDispatchState: generationdto.ProviderDispatchPending,
		ProjectID:             strings.TrimSpace(in.Req.SourceID),
		Source:                source,
		Type:                  in.TaskType,
		Status:                taskstate.TaskStatusQueued,
		Prompt:                in.Req.Prompt,
		Operation:             strings.TrimSpace(in.Req.Operation),
		Provider:              provider,
		Model:                 modelName,
		BillingOrderID:        in.OrderID,
		ChannelModelID:        in.Row.ID,
		ChannelKeyID:          strings.TrimSpace(in.ChannelKeyID),
		ProtocolBindingJSON:   binding,
		InputJSON:             inputJSON,
		RouteRun:              1,
		AgentTurnID:           strings.TrimSpace(in.AgentTurnID),
		VideoSeconds:          in.VideoSeconds,
	}
	if in.Routed != nil && in.Routed.Routed != nil {
		task.LogicalModelID = in.Routed.Routed.LogicalModel.ID
		task.LogicalModelRevisionID = in.Routed.Routed.Revision.ID
		task.RouteID = in.Routed.Routed.Route.ID
	}
	if err := generationrepository.NewStore(store).CreateTask(task); err != nil {
		return nil, err
	}
	if orderID := strings.TrimSpace(in.OrderID); orderID != "" {
		if svc.deps.Billing.UpdateBillingOrderTaskID != nil {
			if err := svc.deps.Billing.UpdateBillingOrderTaskID(store, orderID, task.ID); err != nil {
				return nil, err
			}
		}
		if svc.deps.Billing.MarkBillingRunning != nil {
			// 创建阶段只把账单推进到 running，上游真实任务号等受理后再绑定。
			if err := svc.deps.Billing.MarkBillingRunning(store, orderID, ""); err != nil {
				return nil, err
			}
		}
	}
	return task, nil
}

// reloadChannelModelInTx 在建单事务内经当前 tx 重新加载最新渠道模型行，消除升成片绑定复核的 TOCTOU 窗口。
func (svc Service) reloadChannelModelInTx(tx *gorm.DB, channelID string, snapshot ChannelModel) (ChannelModel, error) {
	var (
		fresh ChannelModel
		found bool
		err   error
	)
	switch {
	case svc.deps.Channels.GetChannelModelByID != nil && strings.TrimSpace(snapshot.ID) != "":
		fresh, found, err = svc.deps.Channels.GetChannelModelByID(tx, snapshot.ID)
	case svc.deps.Channels.GetChannelModel != nil:
		fresh, found, err = svc.deps.Channels.GetChannelModel(tx, channelID, snapshot.ModelKey)
	default:
		return ChannelModel{}, errors.New("渠道查询能力未配置")
	}
	if err != nil {
		return ChannelModel{}, err
	}
	if !found || !fresh.Enabled || strings.TrimSpace(fresh.ChannelID) != strings.TrimSpace(channelID) {
		return ChannelModel{}, channelsvc.InvalidModelSelection("原样片的渠道、模型或协议版本已变化，请重新生成样片")
	}
	return fresh, nil
}
