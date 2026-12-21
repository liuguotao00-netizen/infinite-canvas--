package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"

	billingsvc "mfncanvas/internal/modules/billing/service"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	settingssvc "mfncanvas/internal/modules/settings/service"
	kernel "mfncanvas/internal/platform/kernel"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// CreateTask 创建统一生成任务：选模、能力准入、计费预授权、入队或工作流执行。
func (svc Service) CreateTask(ctx context.Context, actor Actor, req generationsvc.CreateTaskRequest) (*generationsvc.CreateTaskResult, error) {
	result, replayed, err := svc.createTask(ctx, actor, req)
	svc.recordTaskCreateResult(replayed, err)
	return result, err
}

func (svc Service) createTask(ctx context.Context, actor Actor, req generationsvc.CreateTaskRequest) (*generationsvc.CreateTaskResult, bool, error) {
	store := svc.store
	idempotencyKey, err := generationsvc.NormalizeIdempotencyKey(req.IdempotencyKey)
	if err != nil {
		return nil, false, err
	}
	req.IdempotencyKey = idempotencyKey
	requestHash := generationsvc.TaskRequestHash(req)
	if replay, handled, replayErr := svc.replayExistingTask(store, actor.ID, idempotencyKey, requestHash, strings.TrimSpace(req.Type)); handled || replayErr != nil {
		return replay, handled && replayErr == nil, replayErr
	}
	taskType := strings.TrimSpace(req.Type)
	mode, err := generationsvc.CreateTaskMode(taskType)
	if err != nil {
		return nil, false, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	generationsvc.EnsureTaskInputConfig(&input)
	if err := prepareVideoDraftTask(store, actor, &req, input); err != nil {
		return nil, false, err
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
	if err := svc.requireSystemChannelForTaskInput(store, actor, input); err != nil {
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
			return nil, false, settingssvc.BadRequest("模型协议不可执行")
		}
	}
	if svc.deps.Channels.AttachChannelModelPriceTiers == nil {
		return nil, false, errors.New("渠道价档读取能力未配置")
	}
	if err := svc.deps.Channels.AttachChannelModelPriceTiers(store, &row); err != nil {
		return nil, false, err
	}
	modelKey := strings.TrimSpace(row.ModelKey)
	profile, err := svc.resolveStoredChannelModelCapability(row)
	if err != nil {
		return nil, false, settingssvc.BadRequest(err.Error())
	}

	var orderID string
	var credits float64
	creditsEnabled, err := svc.featureEnabled(store, settingssvc.FeatureCredits)
	if err != nil {
		return nil, false, err
	}
	// reserveBillingInTx 在同一事务内完成积分预授权扣减并记录订单 ID 与预授权额度。
	reserveBillingInTx := func(tx *gorm.DB) error {
		if !creditsEnabled {
			return nil
		}

		billInput := generationsvc.GenerationInputForBilling(input)
		refUsage := referenceVideoUsageFromTaskInput(input, billInput)
		if err := generationsvc.ValidateReferenceVideoUsageForReserve(row.ReferenceVideoBilling, refUsage); err != nil {
			return err
		}
		decision := channelsvc.ChannelSelectionDecisionFromInput(input, nil)
		if routedSelection != nil {
			decision = channelsvc.ChannelSelectionDecisionFromInput(input, routedSelection.Routed)
		}
		priceTierID := decision.PriceTierID
		if priceTierID == "" {
			return channelsvc.ModelPriceNotConfigured("当前模型尚未配置所选规格的用户积分价格")
		}
		usage := billingsvc.DeriveBillingUsage(row.Capability, billInput, countTaskBillingImageInputs(input), refUsage.Count, refUsage.Seconds, priceTierID)
		if usage.Quantity <= 0 && strings.TrimSpace(row.Capability) == "video" {
			return settingssvc.BadRequest("缺少视频时长（videoSeconds）")
		}
		quoteReq := billingsvc.QuoteRequestFromUsage(actor.ID, modelKey, channel.ID, usage)
		if svc.deps.Billing.QuoteModelPrice == nil {
			return errors.New("模型报价能力未配置")
		}
		if err := svc.deps.Billing.QuoteModelPrice(tx, quoteReq); err != nil {
			return channelsvc.ModelPriceNotConfigured("当前模型尚未配置所选规格的用户积分价格")
		}
		if svc.deps.Billing.ReserveBillingForModel == nil {
			return errors.New("计费预授权能力未配置")
		}
		order, err := svc.deps.Billing.ReserveBillingForModel(tx, billingsvc.ReserveRequestFromQuote(quoteReq, req.IdempotencyKey, row.Capability, "", "create_task:"+taskType))
		if err != nil {
			return err
		}
		orderID = order.ID
		credits = float64(order.ReservedAmountMicrocredits) / 1_000_000
		return nil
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
		// 计费预占与工作流任务记录在同一短事务内提交；上游网络提交在事务外执行，
		// 失败由工作流域写入失败终态并退款补偿，避免持有数据库事务等待网络。
		var prepared WorkflowPreparation
		if err := store.Transaction(func(tx *gorm.DB) error {
			if replay, handled, replayErr := svc.replayExistingTask(tx, actor.ID, req.IdempotencyKey, requestHash, taskType); handled || replayErr != nil {
				if replayErr != nil {
					return replayErr
				}
				prepared = WorkflowPreparation{TaskID: replay.Task.ID, Existing: true}
				return nil
			}
			if err := svc.admitMediaTaskCreateInTx(tx, actor.ID, req); err != nil {
				return err
			}
			if err := reserveBillingInTx(tx); err != nil {
				return err
			}
			p, prepareErr := svc.deps.Workflows.PrepareWorkflow(tx, ctx, actor, channel, row, entry, runInput, orderID, credits)
			if prepareErr != nil {
				return prepareErr
			}
			prepared = p
			return nil
		}); err != nil {
			if generationsvc.IsTaskUniqueConstraintError(err) {
				if replay, handled, replayErr := svc.replayExistingTask(store, actor.ID, req.IdempotencyKey, requestHash, taskType); handled || replayErr != nil {
					return replay, handled && replayErr == nil, replayErr
				}
			}
			return nil, false, err
		}
		if !prepared.Existing {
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
		txErr := store.Transaction(func(tx *gorm.DB) error {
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
			if err := svc.admitMediaTaskCreateInTx(tx, actor.ID, req); err != nil {
				return err
			}
			if err := reserveBillingInTx(tx); err != nil {
				return err
			}
			created, enqueueErr := svc.enqueueUnifiedGenerationTaskWithStore(tx, enqueueTaskInput{
				Ctx: ctx, Actor: actor, Req: req, TaskType: taskType, Mode: mode, ModelKey: modelKey, OrderID: orderID,
				Channel: channel, Row: row, Input: input, Routed: routedSelection, RequestHash: requestHash,
			})
			if enqueueErr != nil {
				return enqueueErr
			}
			task = created
			return nil
		})
		if txErr != nil {
			if generationsvc.IsTaskUniqueConstraintError(txErr) {
				if replay, handled, replayErr := svc.replayExistingTask(store, actor.ID, req.IdempotencyKey, requestHash, taskType); handled || replayErr != nil {
					return replay, handled && replayErr == nil, replayErr
				}
			}
			return nil, false, txErr
		}
		if task == nil {
			summary, summaryErr := svc.summaryForStoredTask(store, actor.ID, taskType, "")
			return summary, replayedInTx, summaryErr
		}
		if svc.deps.Runtime.Wake != nil {
			svc.deps.Runtime.Wake()
		}
		return &generationsvc.CreateTaskResult{Type: taskType, Task: svc.TaskSummaryForOutput(task)}, replayedInTx, nil
	default:
		return nil, false, settingssvc.BadRequest("不支持的任务类型")
	}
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
	Ctx         context.Context
	Actor       Actor
	Req         generationsvc.CreateTaskRequest
	TaskType    string
	Mode        string
	ModelKey    string
	OrderID     string
	Channel     channelsdto.ChannelRuntime
	Row         ChannelModel
	Input       map[string]any
	Routed      *generationsvc.RoutedTaskSelection
	RequestHash string
}

// admitMediaTaskCreateInTx 在创建事务内做配额准入：先按账号串行化，再把当前 tx 交给 AdmitMediaTaskCreate。
func (svc Service) admitMediaTaskCreateInTx(tx *gorm.DB, userID string, req generationsvc.CreateTaskRequest) error {
	if err := generationrepository.NewStore(tx).LockUserTaskAdmission(userID); err != nil {
		return err
	}
	if svc.deps.Storage.AdmitMediaTaskCreate == nil {
		return nil
	}
	encoded, err := json.Marshal(req.Input)
	if err != nil {
		return settingssvc.BadRequest("任务参数无效")
	}
	return svc.deps.Storage.AdmitMediaTaskCreate(tx, userID, int64(len(encoded)+len(req.Prompt)+4096))
}

func (svc Service) enqueueUnifiedGenerationTaskWithStore(store *gorm.DB, in enqueueTaskInput) (*generationdto.Task, error) {
	encoded, err := json.Marshal(in.Input)
	if err != nil {
		return nil, settingssvc.BadRequest("任务参数无效")
	}
	if svc.deps.Storage.AdmitMediaTaskCreate != nil {
		if err := svc.deps.Storage.AdmitMediaTaskCreate(store, in.Actor.ID, int64(len(encoded)+len(in.Req.Prompt)+4096)); err != nil {
			return nil, err
		}
	}
	source := strings.TrimSpace(in.Req.Source)
	if source == "" {
		switch in.TaskType {
		case "video":
			source = "video-workbench"
		default:
			source = "canvas"
		}
	}
	channelID := in.Channel.ID
	if channelID == "" || channelID == "custom" {
		return nil, settingssvc.BadRequest("请选择系统渠道")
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
		Stream:         in.TaskType == "canvas_text" && generationsvc.CanvasTextInputWantsStream(in.Input),
		Capability:     strings.TrimSpace(in.Row.Capability),
		Protocol:       strings.TrimSpace(in.Row.Protocol),
		VideoSeconds:   channelsvc.StringifyCatalogValue(billInput["videoSeconds"]),
		Size:           channelsvc.StringifyCatalogValue(billInput["size"]),
		Mode:           in.Mode,
	}
	inputJSON, err := generationsvc.WithTaskExecEnvelope(in.Input, exec)
	if err != nil {
		return nil, settingssvc.BadRequest("任务参数无效")
	}
	binding := ""
	if !isWorkflowProviderProtocol(in.Row.Protocol) {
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
		ProtocolBindingJSON:   binding,
		InputJSON:             inputJSON,
		RouteRun:              1,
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

// requireSystemChannelForTaskInput 仅允许系统渠道，任何携带渠道凭据的任务输入直接拒绝。
func (svc Service) requireSystemChannelForTaskInput(_ *gorm.DB, _ Actor, input map[string]any) error {
	if taskInputUsesLegacyChannel(input) || taskInputHasChannelCredentials(input) {
		return settingssvc.BadRequest("请选择系统渠道")
	}
	return nil
}

func taskInputHasChannelCredentials(input map[string]any) bool {
	config, ok := generationsvc.TaskInputConfig(input)
	if !ok {
		return false
	}
	for _, key := range []string{"baseUrl", "apiKey", "secretKey", "headers"} {
		if strings.TrimSpace(generationsvc.TaskConfigString(config, key)) != "" {
			return true
		}
	}
	return false
}

// resolveCreateTaskChannelModel 在选模之后解析可执行系统渠道与渠道模型行。
func (svc Service) resolveCreateTaskChannelModel(store *gorm.DB, actor Actor, input map[string]any, mode string) (channelsdto.ChannelRuntime, ChannelModel, error) {
	if taskInputHasChannelCredentials(input) {
		return channelsdto.ChannelRuntime{}, ChannelModel{}, settingssvc.BadRequest("请选择系统渠道")
	}
	_ = actor
	config, _ := input["config"].(map[string]any)
	channelID := generationsvc.TaskConfigString(config, "channelId")
	modelKey := strings.TrimPrefix(generationsvc.TaskConfigString(config, "model"), "models/")
	if channelID == "" || channelID == "custom" || modelKey == "" {
		return channelsdto.ChannelRuntime{}, ChannelModel{}, settingssvc.BadRequest("必须指定系统渠道和模型")
	}
	if svc.deps.Channels.GetModelChannel == nil || svc.deps.Channels.GetChannelModel == nil {
		return channelsdto.ChannelRuntime{}, ChannelModel{}, errors.New("渠道查询能力未配置")
	}
	channel, found, err := svc.deps.Channels.GetModelChannel(store, channelID)
	if err != nil {
		return channelsdto.ChannelRuntime{}, ChannelModel{}, err
	}
	if !found || !channel.Enabled {
		return channelsdto.ChannelRuntime{}, ChannelModel{}, settingssvc.BadRequest("指定的渠道不可用")
	}
	row, found, err := svc.deps.Channels.GetChannelModel(store, channel.ID, modelKey)
	if err != nil {
		return channelsdto.ChannelRuntime{}, ChannelModel{}, err
	}
	if !found || !row.Enabled {
		return channelsdto.ChannelRuntime{}, ChannelModel{}, settingssvc.BadRequest("渠道模型未启用")
	}
	if strings.ToLower(strings.TrimSpace(row.Capability)) != mode {
		return channelsdto.ChannelRuntime{}, ChannelModel{}, settingssvc.BadRequest("模型能力与任务类型不匹配")
	}
	return channel, row, nil
}

func taskInputUsesLegacyChannel(input map[string]any) bool {
	if taskInputUsesWorkflowProvider(input) {
		return false
	}
	config, ok := generationsvc.TaskInputConfig(input)
	if !ok {
		return false
	}
	if generationsvc.TaskInputUsesSystemChannel(input) {
		return false
	}
	return generationsvc.TaskConfigString(config, "baseUrl") != "" && generationsvc.TaskConfigString(config, "apiKey") != ""
}

func taskInputUsesWorkflowProvider(input map[string]any) bool {
	config, ok := generationsvc.TaskInputConfig(input)
	if !ok {
		return false
	}
	if generationsvc.TaskConfigString(config, "channelId") != "" {
		return false
	}
	return isWorkflowProviderProtocol(generationsvc.TaskConfigString(config, "interfaceType"))
}

func (svc Service) resolveTaskModelSelection(store *gorm.DB, actor Actor, input map[string]any, taskType, operation, logicalModelID string, frontendEnabled bool) (*generationsvc.RoutedTaskSelection, map[string]any, error) {
	if input == nil {
		input = map[string]any{}
	}
	if taskInputUsesLegacyChannel(input) || taskInputHasChannelCredentials(input) {
		return nil, input, settingssvc.BadRequest("请选择系统渠道")
	}
	if frontendEnabled && !generationsvc.TaskInputUsesSystemChannel(input) {
		logicalModelID = strings.TrimSpace(logicalModelID)
		if logicalModelID == "" {
			return nil, input, channelsvc.InvalidModelSelection("前台模型模式下必须指定 logicalModelId")
		}
		if svc.deps.Channels.ResolveLogicalModelSelection == nil {
			return nil, input, errors.New("逻辑模型路由能力未配置")
		}
		resolved, routed, err := svc.deps.Channels.ResolveLogicalModelSelection(store, actor, logicalModelID, input, taskType, operation)
		if err != nil {
			return nil, input, err
		}
		return &generationsvc.RoutedTaskSelection{Routed: routed, Input: resolved}, resolved, nil
	}
	if strings.TrimSpace(logicalModelID) != "" {
		return nil, input, channelsvc.ModelCatalogMismatch("模型目录已更新，请重新选择")
	}
	if svc.deps.Channels.ResolveSystemChannelModelSelection == nil {
		return nil, input, errors.New("系统渠道选模能力未配置")
	}
	resolved, err := svc.deps.Channels.ResolveSystemChannelModelSelection(store, svc.isDeclarativeProtocol, actor, input, taskType, operation)
	if err != nil {
		return nil, input, err
	}
	return nil, resolved, nil
}

func (svc Service) isDeclarativeProtocol(protocolID string) (bool, error) {
	if svc.deps.Channels.IsDeclarativeProtocol != nil {
		return svc.deps.Channels.IsDeclarativeProtocol(protocolID)
	}
	protocolID = strings.TrimSpace(protocolID)
	if protocolID == "" {
		return false, nil
	}
	if svc.deps.Runtime.ProtocolRegistry == nil {
		return false, errors.New("协议注册表不可用")
	}
	registry, err := svc.deps.Runtime.ProtocolRegistry()
	if err != nil {
		return false, err
	}
	adapter, ok := registry.Resolve(protocolID)
	if !ok || adapter.Metadata().Execution != "declarative" {
		return false, nil
	}
	return true, nil
}

func (svc Service) resolveStoredChannelModelCapability(row ChannelModel) (*channelsvc.ModelCapabilityConfig, error) {
	if svc.deps.Channels.ResolveStoredChannelModelCapability != nil {
		return svc.deps.Channels.ResolveStoredChannelModelCapability(row)
	}
	protocolID := strings.TrimSpace(row.Protocol)
	if protocolID != "" && !isWorkflowProviderProtocol(protocolID) {
		if svc.deps.Runtime.ProtocolRegistry == nil {
			return nil, errors.New("协议注册表不可用")
		}
		registry, err := svc.deps.Runtime.ProtocolRegistry()
		if err != nil {
			return nil, err
		}
		if _, err := channelsvc.SelectModelRelease(registry, protocolID, row.ProtocolRelease); err != nil {
			return nil, err
		}
	}
	identity := strings.TrimSpace(row.ProviderModelKey)
	if identity == "" {
		identity = strings.TrimSpace(row.ModelKey)
	}
	return channelsvc.ResolveModelCapabilityConfigForProtocol(protocolID, row.Capability, []byte(row.CapabilityConfigJSON), identity)
}

// ValidateTaskCapability 委托渠道域的唯一能力准入规则，生成层不重复实现。
func (svc Service) ValidateTaskCapability(store *gorm.DB, input map[string]any) error {
	if svc.deps.Channels.ValidateTaskCapability == nil {
		return errors.New("能力准入能力未配置")
	}
	return svc.deps.Channels.ValidateTaskCapability(store, input)
}

func workflowEntryFromChannelModel(row ChannelModel, profile *channelsvc.ModelCapabilityConfig) (WorkflowEntry, error) {
	if profile == nil || profile.Workflow == nil {
		return WorkflowEntry{}, settingssvc.BadRequest("模型未配置工作流合同")
	}
	kind := strings.ToLower(strings.TrimSpace(profile.Workflow.Kind))
	if kind != "workflow" && kind != "app" {
		return WorkflowEntry{}, settingssvc.BadRequest("工作流类型无效")
	}
	workflowID := channelsvc.AdminFirstNonEmpty(row.ProviderModelKey, row.ModelKey)
	if workflowID == "" {
		return WorkflowEntry{}, settingssvc.BadRequest("工作流标识缺失")
	}
	fields := append([]settingsdto.WorkflowFieldMapping(nil), profile.Workflow.Fields...)
	return WorkflowEntry{
		Provider:      workflowProviderFromProtocol(row.Protocol),
		Kind:          kind,
		WorkflowID:    workflowID,
		Title:         channelsvc.AdminFirstNonEmpty(row.DisplayName, row.ModelKey),
		Capability:    strings.ToLower(strings.TrimSpace(row.Capability)),
		Enabled:       true,
		Fields:        fields,
		WorkflowJSON:  profile.Workflow.WorkflowJSON,
		WorkflowGraph: profile.Workflow.WorkflowGraph,
	}, nil
}

func workflowRunInputFromCreateTask(req generationsvc.CreateTaskRequest, capability string) WorkflowRunInput {
	in := req.Input
	if in == nil {
		in = map[string]any{}
	}
	source := strings.TrimSpace(req.Source)
	if source == "" {
		if strings.TrimSpace(req.Type) == "video" {
			source = "video-workbench"
		} else {
			source = "canvas"
		}
	}
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		prompt = generationsvc.WorkflowInputString(in["prompt"])
	}
	seconds := generationsvc.WorkflowInputString(in["videoSeconds"])
	fieldValues, _ := in["fieldValues"].(map[string]any)
	return WorkflowRunInput{
		ExpectedCapability:    strings.ToLower(strings.TrimSpace(capability)),
		Prompt:                prompt,
		SystemPrompt:          generationsvc.WorkflowInputString(in["systemPrompt"]),
		FieldValues:           fieldValues,
		ReferenceImages:       generationsvc.WorkflowMediaList(in["referenceImages"]),
		ReferenceVideos:       generationsvc.WorkflowMediaList(in["referenceVideos"]),
		ReferenceAudios:       generationsvc.WorkflowMediaList(in["referenceAudios"]),
		Mask:                  generationsvc.WorkflowInputString(in["mask"]),
		Size:                  generationsvc.WorkflowInputString(in["size"]),
		Quality:               generationsvc.WorkflowInputString(in["quality"]),
		TransparentBackground: generationsvc.WorkflowInputBool(in["transparentBackground"]),
		Count:                 generationsvc.WorkflowInputInt(in["count"]),
		VideoSeconds:          seconds,
		VideoQuality:          generationsvc.WorkflowInputString(in["vquality"]),
		VideoGenerateAudio:    generationsvc.WorkflowInputBool(in["videoGenerateAudio"]),
		VideoWatermark:        generationsvc.WorkflowInputBool(in["videoWatermark"]),
		AudioVoice:            generationsvc.WorkflowInputString(in["audioVoice"]),
		AudioFormat:           generationsvc.WorkflowInputString(in["audioFormat"]),
		AudioSpeed:            generationsvc.WorkflowInputFloat(in["audioSpeed"]),
		AudioInstructions:     generationsvc.WorkflowInputString(in["audioInstructions"]),
		Source:                source,
		SourceID:              req.SourceID,
		NodeID:                req.NodeID,
		ClientTaskID:          req.ClientTaskID,
	}
}
