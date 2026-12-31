package application

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	settingssvc "mfncanvas/internal/modules/settings/service"
	"mfncanvas/internal/platform/kernel"
)

type directProviderDispatchKey struct{}

// directDispatchTracker 在无 tasks 行的同步直连模型步中精确追踪当前尝试的上游发送状态：
//   - pending：尚未发起生成 HTTP（或收到明确 4xx 未受理且尚未吐出任何流式增量），允许同价/授权内切备线或自动退款；
//   - sending：已向供应商发起生成 HTTP 或已吐出流式增量，任何异常均按 unknown 处理，绝不重发或静默退款。
type directDispatchTracker struct {
	mu           sync.Mutex
	state        string
	emittedAny   bool
	loggedAny    bool
	lastHTTPCode int
}

func newDirectDispatchTracker() *directDispatchTracker {
	return &directDispatchTracker{state: generationdto.ProviderDispatchPending}
}

func withDirectDispatchTracker(ctx context.Context, tracker *directDispatchTracker) context.Context {
	return context.WithValue(kernel.EnsureContext(ctx), directProviderDispatchKey{}, tracker)
}

func directDispatchFromContext(ctx context.Context) *directDispatchTracker {
	if ctx == nil {
		return nil
	}
	tracker, _ := ctx.Value(directProviderDispatchKey{}).(*directDispatchTracker)
	return tracker
}

func (t *directDispatchTracker) resetForNextRoute() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.state = generationdto.ProviderDispatchPending
	t.emittedAny = false
	t.lastHTTPCode = 0
}

func (t *directDispatchTracker) markSending() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.state = generationdto.ProviderDispatchSending
	return nil
}

func (t *directDispatchTracker) markRejected() {
	t.mu.Lock()
	defer t.mu.Unlock()
	// 已向调用方吐出任意流式增量后绝不回退为未受理。
	if t.emittedAny {
		return
	}
	if t.state == generationdto.ProviderDispatchSending {
		t.state = generationdto.ProviderDispatchPending
	}
}

func (t *directDispatchTracker) markEmitted() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.emittedAny = true
	t.state = generationdto.ProviderDispatchSending
}

func (t *directDispatchTracker) markLogged() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.loggedAny = true
}

func (t *directDispatchTracker) recordHTTPStatus(code int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.lastHTTPCode = code
}

func (t *directDispatchTracker) snapshot() (state string, emitted, logged bool, lastHTTPCode int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.state, t.emittedAny, t.loggedAny, t.lastHTTPCode
}

func (t *directDispatchTracker) confirmedNotSubmitted() bool {
	state, emitted, _, _ := t.snapshot()
	return !emitted && (state == "" || state == generationdto.ProviderDispatchPending)
}

// resolvedRouteContext 在选路阶段一次性加载并透传渠道运行时、渠道模型、能力合同与结构化协议绑定，
// 消除同一次直连调用内对渠道/渠道模型/价档/能力合同的重复查库与协议绑定 JSON 往返。
type resolvedRouteContext struct {
	channel          channelsdto.ChannelRuntime
	row              ChannelModel
	capabilityConfig *channelsvc.ModelCapabilityConfig
	binding          generationsvc.TaskProtocolBinding
}

// directTextRouteSelection 保存一次直连思考步选路与协议钉扎结果（仅内存态，不写 tasks 表）。
type directTextRouteSelection struct {
	logicalModelID string
	logicalCode    string
	pricePolicy    string
	routeID        string
	routeCtx       resolvedRouteContext
	routeInput     map[string]any
	resolvedConfig map[string]any
	routed         *channelsvc.RoutedModel
}

// ExecuteDirectTextStep 是 Agent 同步流式 LLM Gateway 唯一入口：
//   - 入口一次解析强类型输入，全链路零整包 JSON 往返、零虚拟 Task 构造；
//   - 选模阶段一次加载并透传 resolvedRouteContext（渠道/模型/能力合同/结构化协议绑定），消除重复查库；
//   - 流式 text/reasoning 增量通过内存回调 onDelta(kind, delta) 零延迟传回，绝不写 tasks / task_text_delta 表；
//   - 事务内严格按统一锁序（ensureActiveUserTx → ReserveBillingForModel）创建 task_id=""、scene="agent_direct_text"
//     的幂等预占账单，并通过单向 CAS 推入 running 物理防重；
//   - 确认未发送/明确未受理且未输出流式字节前失败时，仅允许同价/授权内无感直切逻辑模型备线（不改授权上限、不暂停）；
//   - 结束后单事务按统一锁序完成结算（成功实结真实 Token、确认未提交自动退款、已发送异常/中断收敛 uncertain）；
//   - 事务外写入 source="agent"、task_id=""、billing_order_id=orderID 的 api_call_logs。
func (svc Service) ExecuteDirectTextStep(
	ctx context.Context,
	actor Actor,
	req generationdto.DirectTextStepRequest,
	onDelta func(kind, delta string),
) (*generationdto.DirectTextStepResult, error) {
	ctx = kernel.EnsureContext(ctx)
	store := svc.store
	if strings.TrimSpace(actor.ID) == "" {
		return nil, kernel.BadRequest("请先登录")
	}
	if req.MaxCreditsMicrocredits < 0 {
		return nil, kernel.BadRequest("轮次额度上限不能为负数")
	}
	idempotencyKey, err := generationsvc.NormalizeIdempotencyKey(req.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	if err := svc.ensureActiveUser(ctx, store, actor.ID); err != nil {
		return nil, err
	}
	// 事务外执行前置内容合规审核：命中违禁直接返回 400 content_policy_violation，零扣费、零发上游。
	if err := svc.enforceDirectTextModeration(ctx, actor.ID, req); err != nil {
		return nil, err
	}

	operation := strings.TrimSpace(req.Operation)
	if operation == "" {
		operation = "agent_text"
	}
	resolvedInput := resolveDirectTextInput(req, operation)
	if err := svc.requireSystemChannelForTaskInput(resolvedInput.toRouteInputMap(false)); err != nil {
		return nil, err
	}

	// 读取单步模型输出上限与超时限制（Agent 同步思考步唯一消费方）。
	var stepMaxOutputTokens int64
	var stepTimeoutSeconds int
	if svc.deps.Settings.AgentStepLimits != nil {
		maxOut, timeoutSec, policyErr := svc.deps.Settings.AgentStepLimits(store)
		if policyErr != nil {
			return nil, policyErr
		}
		stepMaxOutputTokens, stepTimeoutSeconds = maxOut, timeoutSec
	}

	frontendEnabled, err := svc.featureEnabled(store, settingssvc.FeatureFrontendModels)
	if err != nil {
		return nil, err
	}
	current, err := svc.selectInitialDirectTextRoute(ctx, store, actor, resolvedInput, operation, strings.TrimSpace(req.LogicalModelID), frontendEnabled)
	if err != nil {
		return nil, err
	}

	// 计费预占：单事务统一锁序（活跃用户行 → 算力账户 → 账单/账本），同事务推 running 防止同幂等键并发双发。
	creditsEnabled, err := svc.featureEnabled(store, settingssvc.FeatureCredits)
	if err != nil {
		return nil, err
	}
	var orderID string
	if creditsEnabled {
		reservedOrder, reserveErr := svc.reserveDirectTextBilling(ctx, store, actor, req, idempotencyKey, current)
		if reserveErr != nil {
			return nil, reserveErr
		}
		orderID = reservedOrder.ID
	}

	// 为本次同步执行应用单步超时（如配置）。
	execCtx := ctx
	var cancelStep context.CancelFunc
	if stepTimeoutSeconds > 0 {
		execCtx, cancelStep = context.WithTimeout(ctx, time.Duration(stepTimeoutSeconds)*time.Second)
		defer cancelStep()
	}

	traceID, requestID := generationsvc.TaskTraceIDs(execCtx)
	if traceID == "" {
		traceID = kernel.FirstNonBlankRaw(strings.TrimSpace(req.ClientTaskID), orderID, uuid.NewString())
	}
	tracker := newDirectDispatchTracker()
	excludedRoutes := map[string]bool{}
	if current.routeID != "" {
		excludedRoutes[current.routeID] = true
	}
	excludedKeys := map[string]bool{}

	var finalOut map[string]any
	var finalUsageBody []byte
	var runErr error
	var stepTimedOut bool
	var routeRun int

	maxAttempts := svc.maxFailoverAttempts()
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		routeRun = attempt
		attemptCtx := svc.withDirectTextAnalytics(execCtx, actor.ID, traceID, requestID, orderID, operation, routeRun, current)
		attemptCtx = generationsvc.WithProviderLogSource(attemptCtx, "agent")
		attemptCtx = withDirectDispatchTracker(attemptCtx, tracker)

		out, usageBody, execErr := svc.runDirectTextAttempt(store, attemptCtx, actor.ID, resolvedInput, current, stepMaxOutputTokens, req.BoostOutputBudget, tracker, onDelta)
		if execErr == nil {
			finalOut, finalUsageBody, runErr = out, usageBody, nil
			break
		}
		runErr = execErr
		if errors.Is(execErr, context.DeadlineExceeded) || (cancelStep != nil && errors.Is(execCtx.Err(), context.DeadlineExceeded)) {
			stepTimedOut = true
		}
		if current != nil {
			usedKeyID := strings.TrimSpace(current.routeCtx.channel.SelectedKeyID)
			if usedKeyID != "" {
				excludedKeys[usedKeyID] = true
			}
			svc.recordRouteUpstreamFailureWithKey(execCtx, current.routeCtx.channel.ID, current.routeCtx.row.ID, usedKeyID, execErr)
		}
		// 仅在仍有剩余尝试次数、确认未发送/明确未受理上游且尚未吐出任何流式字节、且上下文未取消/超时时尝试重试。
		// 末次尝试失败绝不再执行切线与预占流水调整。
		if attempt >= maxAttempts || ctx.Err() != nil || execCtx.Err() != nil || stepTimedOut || !tracker.confirmedNotSubmitted() {
			break
		}
		// 优先尝试同渠道内秒切下一把健康 API Key（零渠道差价、零账单事务变更）；池耗尽再切备用渠道。
		if current != nil && svc.deps.Channels.AcquireModelChannel != nil && strings.TrimSpace(current.routeCtx.channel.SelectedKeyID) != "" {
			excludeList := make([]string, 0, len(excludedKeys))
			for id := range excludedKeys {
				excludeList = append(excludeList, id)
			}
			nextKeyChannel, found, keyErr := svc.deps.Channels.AcquireModelChannel(execCtx, store, current.routeCtx.channel.ID, channelsvc.KeySelectOptions{
				ExcludeKeyIDs: excludeList,
			})
			if keyErr == nil && found && nextKeyChannel.Enabled && strings.TrimSpace(nextKeyChannel.SelectedKeyID) != "" {
				if connRef, refErr := protocolConnectionRef(&nextKeyChannel); refErr == nil {
					current.routeCtx.binding.ConnectionRef = connRef
				}
				current.routeCtx.channel = nextKeyChannel
				tracker.resetForNextRoute()
				continue
			}
		}
		nextRoute, switched, switchErr := svc.trySwitchDirectTextRoute(execCtx, store, actor, req, resolvedInput, operation, orderID, current, excludedRoutes)
		if switchErr != nil {
			if isFatalRouteSwitchError(switchErr) {
				runErr = switchErr
			}
			break
		}
		if !switched || nextRoute == nil {
			break
		}
		current = nextRoute
		tracker.resetForNextRoute()
	}

	effectiveThinking := resolvedInput.TextOptions.ThinkingLevel

	// 成功：单事务结算真实 Token 用量并交付结果（业务性结算失败在事务内置 uncertain，绝不回滚已生成文本）。
	if runErr == nil {
		if current != nil {
			affinityKey := channelsvc.ResolveAffinityKey(resolvedInput.PromptCacheKey, generationsvc.MetadataString(resolvedInput.Metadata, "conversationId"))
			if affinityKey != "" {
				if strings.TrimSpace(current.logicalModelID) != "" && strings.TrimSpace(current.routeID) != "" {
					svc.recordLogicalRouteSuccess(execCtx, current.logicalModelID, affinityKey, current.routeID, routeRun > 1)
				}
				if svc.deps.Channels.RecordChannelKeySuccess != nil && strings.TrimSpace(current.routeCtx.channel.SelectedKeyID) != "" {
					svc.deps.Channels.RecordChannelKeySuccess(execCtx, current.routeCtx.channel.ID, affinityKey, current.routeCtx.channel.SelectedKeyID, routeRun > 1)
				}
			}
		}
		if settleErr := svc.settleDirectTextSuccess(store, orderID, current, finalUsageBody); settleErr != nil {
			result := svc.buildDirectTextSuccessResult(store, req, current, effectiveThinking, orderID, finalOut)
			return result, settleErr
		}
		return svc.buildDirectTextSuccessResult(store, req, current, effectiveThinking, orderID, finalOut), nil
	}

	// 失败/超时/取消：区分确认未提交（自动退款）与已发送/流中断/未知（收敛 uncertain，绝不静默退款）。
	confirmedNotSubmitted := tracker.confirmedNotSubmitted()
	_, _, loggedAny, lastHTTPCode := tracker.snapshot()
	if !loggedAny {
		svc.emitDirectTextFallbackLog(execCtx, actor.ID, traceID, requestID, orderID, operation, routeRun, current, lastHTTPCode, runErr)
	}

	cancelledByCaller := errors.Is(runErr, context.Canceled) || errors.Is(ctx.Err(), context.Canceled)
	outcomeStatus := billingdto.TaskOutcomeFailed
	if cancelledByCaller {
		outcomeStatus = billingdto.TaskOutcomeCancelled
	}
	if stepTimedOut && !cancelledByCaller {
		runErr = kernel.NewBusinessError(kernel.ReasonStepTimeout, "单步模型调用超时")
	}

	submissionOutcome := billingdto.SubmissionOutcomeUnknown
	requiresReview := true
	if confirmedNotSubmitted {
		submissionOutcome = billingdto.SubmissionOutcomeNotSubmitted
		requiresReview = false
	}

	settleErr := svc.settleDirectTextFailure(store, orderID, current, outcomeStatus, submissionOutcome, requiresReview, runErr)
	result := svc.buildDirectTextFailureResult(store, req, current, effectiveThinking, orderID, submissionOutcome, cancelledByCaller, stepTimedOut, lastHTTPCode, runErr)
	if settleErr != nil {
		return result, settleErr
	}
	if cancelledByCaller {
		return result, context.Canceled
	}
	return result, nil
}

// selectInitialDirectTextRoute 完成首次渠道选路、能力准入与协议发行包结构化绑定（单次加载并透传 resolvedRouteContext）。
func (svc Service) selectInitialDirectTextRoute(
	ctx context.Context,
	store *gorm.DB,
	actor Actor,
	resolvedInput *directTextResolvedInput,
	operation, logicalModelID string,
	frontendEnabled bool,
) (*directTextRouteSelection, error) {
	workingInput := resolvedInput.toRouteInputMap(false)
	routedSelection, resolvedMap, err := svc.resolveDirectTextModelSelection(store, actor, workingInput, operation, logicalModelID, frontendEnabled)
	if err != nil {
		return nil, err
	}
	var routed *channelsvc.RoutedModel
	if routedSelection != nil {
		routed = routedSelection.Routed
	}
	return svc.finalizeDirectTextRouteSelection(ctx, store, actor, resolvedMap, routed, logicalModelID)
}

// finalizeDirectTextRouteSelection 汇总选路后的单次加载上下文：
// 逻辑模型路由直接复用 routed.ChannelModel（不二次查 ChannelModel / PriceTiers），仅查 1 次 AcquireModelChannel，
// 并直接生成结构化 TaskProtocolBinding 与能力合同供执行复用。
func (svc Service) finalizeDirectTextRouteSelection(
	ctx context.Context,
	store *gorm.DB,
	actor Actor,
	resolvedMap map[string]any,
	routed *channelsvc.RoutedModel,
	logicalModelID string,
) (*directTextRouteSelection, error) {
	if err := svc.requireSystemChannelForTaskInput(resolvedMap); err != nil {
		return nil, err
	}
	if err := svc.ValidateTaskCapability(store, resolvedMap); err != nil {
		return nil, err
	}
	var channel channelsdto.ChannelRuntime
	var row ChannelModel
	var err error
	if routed != nil && strings.TrimSpace(routed.ChannelModel.ChannelID) != "" {
		channel, row, err = svc.loadRoutedDirectTextChannel(ctx, store, routed.ChannelModel, routed.Intent.AffinityKey)
	} else {
		channel, row, err = svc.resolveCreateTaskChannelModel(store, actor, resolvedMap, "text")
		if err == nil && svc.deps.Channels.AttachChannelModelPriceTiers != nil {
			err = svc.deps.Channels.AttachChannelModelPriceTiers(store, &row)
		}
	}
	if err != nil {
		return nil, err
	}
	protocolID := strings.TrimSpace(row.Protocol)
	if isWorkflowProviderProtocol(protocolID) {
		return nil, kernel.BadRequest("工作流协议不支持同步直连文本步").WithPublicMessage("当前模型暂不可用，请联系管理员处理")
	}
	ok, err := svc.isDeclarativeProtocol(protocolID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, kernel.BadRequest("模型协议不可执行").WithPublicMessage("当前模型暂不可用，请联系管理员处理")
	}
	binding, _, hasBinding, err := svc.captureTaskProtocolBindingStruct(store, resolvedMap, &channel, &row)
	if err != nil {
		return nil, err
	}
	if !hasBinding {
		return nil, kernel.BadRequest("任务缺少协议钉扎").WithPublicMessage("当前模型暂不可用，请联系管理员处理")
	}
	capProfile, capErr := svc.resolveStoredChannelModelCapability(store, row)
	if capErr != nil {
		return nil, channelsvc.InvalidModelSelection("指定的模型能力配置无效，请联系管理员")
	}
	resolvedCfg, _ := resolvedMap["config"].(map[string]any)
	sel := &directTextRouteSelection{
		logicalModelID: logicalModelID,
		routeCtx: resolvedRouteContext{
			channel:          channel,
			row:              row,
			capabilityConfig: capProfile,
			binding:          binding,
		},
		routeInput:     resolvedMap,
		resolvedConfig: resolvedCfg,
	}
	if routed != nil {
		sel.routed = routed
		sel.logicalModelID = kernel.FirstNonBlankRaw(routed.LogicalModel.ID, logicalModelID)
		sel.logicalCode = strings.TrimSpace(routed.LogicalModel.Code)
		sel.pricePolicy = strings.TrimSpace(routed.LogicalModel.PricePolicy)
		sel.routeID = strings.TrimSpace(routed.Route.ID)
	}
	return sel, nil
}

// loadRoutedDirectTextChannel 直接复用路由已加载的 ChannelModel，仅查 1 次 AcquireModelChannel 获取运行时凭据与可用态。
func (svc Service) loadRoutedDirectTextChannel(ctx context.Context, store *gorm.DB, dtoRow channelsdto.ChannelModel, affinityKey string) (channelsdto.ChannelRuntime, ChannelModel, error) {
	row := ChannelModelFromChannelsDTO(dtoRow)
	if !row.Enabled {
		return channelsdto.ChannelRuntime{}, ChannelModel{}, kernel.BadRequest("渠道模型未启用").WithPublicMessage("当前模型暂不可用，请联系管理员处理")
	}
	if strings.ToLower(strings.TrimSpace(row.Capability)) != "text" {
		return channelsdto.ChannelRuntime{}, ChannelModel{}, kernel.BadRequest("模型能力与任务类型不匹配").WithPublicMessage("当前模型暂不可用，请联系管理员处理")
	}
	if svc.deps.Channels.AcquireModelChannel == nil {
		return channelsdto.ChannelRuntime{}, ChannelModel{}, kernel.BadRequest("渠道查询能力未配置").WithPublicMessage("当前模型暂不可用，请联系管理员处理")
	}
	channel, found, err := svc.deps.Channels.AcquireModelChannel(kernel.EnsureContext(ctx), store, row.ChannelID, channelsvc.KeySelectOptions{
		AffinityKey: strings.TrimSpace(affinityKey),
	})
	if err != nil {
		return channelsdto.ChannelRuntime{}, ChannelModel{}, err
	}
	if !found || !channel.Enabled {
		return channelsdto.ChannelRuntime{}, ChannelModel{}, kernel.BadRequest("指定的渠道不可用").WithPublicMessage("当前模型暂不可用，请联系管理员处理")
	}
	return channel, row, nil
}

// resolveDirectTextModelSelection 复用逻辑模型与系统渠道选模；允许在已指定 logicalModelId 且未显式填 channelId 时按逻辑模型选路。
func (svc Service) resolveDirectTextModelSelection(
	store *gorm.DB,
	actor Actor,
	input map[string]any,
	operation, logicalModelID string,
	frontendEnabled bool,
) (*generationsvc.RoutedTaskSelection, map[string]any, error) {
	if err := svc.requireSystemChannelForTaskInput(input); err != nil {
		return nil, input, err
	}
	logicalModelID = strings.TrimSpace(logicalModelID)
	if logicalModelID != "" && !generationsvc.TaskInputUsesSystemChannel(input) && svc.deps.Channels.ResolveLogicalModelSelection != nil {
		resolved, routed, err := svc.deps.Channels.ResolveLogicalModelSelection(store, actor, logicalModelID, input, "canvas_text", operation, "")
		if err != nil {
			return nil, input, err
		}
		return &generationsvc.RoutedTaskSelection{Routed: routed, Input: resolved}, resolved, nil
	}
	return svc.resolveTaskModelSelection(store, actor, input, "canvas_text", operation, logicalModelID, frontendEnabled)
}

// reserveDirectTextBilling 在单事务内按统一锁序（活跃用户行 → 算力账户 → 账单/账本）预占直连文本账单，
// 并以 task_id=""、scene="agent_direct_text" 与单向 reserved→running 推进杜绝同幂等键并发双发。
func (svc Service) reserveDirectTextBilling(
	ctx context.Context,
	store *gorm.DB,
	actor Actor,
	req generationdto.DirectTextStepRequest,
	idempotencyKey string,
	sel *directTextRouteSelection,
) (*generationdto.BillingOrderView, error) {
	if svc.deps.Billing.ReserveBillingForModel == nil {
		return nil, errors.New("计费预授权能力未配置")
	}
	quoteReq, err := directTextQuoteRequest(actor.ID, sel)
	if err != nil {
		return nil, err
	}
	reserveReq := billingsvc.ReserveRequestFromQuote(quoteReq, idempotencyKey, sel.routeCtx.row.Capability, "", billingdto.SceneAgentDirectText)
	reserveReq.TaskID = ""
	reserveReq.Scene = billingdto.SceneAgentDirectText
	reserveReq.AgentTurnID = strings.TrimSpace(req.AgentTurnID)
	reserveReq.MaxCreditsMicrocredits = req.MaxCreditsMicrocredits

	var reserved *generationdto.BillingOrderView
	txErr := store.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 统一锁序：先锁活跃用户行（与账号停用/注销串行），再锁算力账户并落预占账单。
		if err := svc.ensureActiveUserTx(ctx, tx, actor.ID); err != nil {
			return err
		}
		order, err := svc.deps.Billing.ReserveBillingForModel(tx, reserveReq)
		if err != nil {
			return err
		}
		if order == nil || strings.TrimSpace(order.ID) == "" {
			return errors.New("计费预授权未返回账单")
		}
		// 若同幂等键命中的账单已处于 running/settled/refunded/uncertain，绝不再次向上游发付费请求。
		if order.Status != billingdto.BillingStatusReserved {
			return kernel.NewBusinessError(kernel.ReasonConflict, "该幂等请求正在执行或已结束，请勿重复提交")
		}
		if svc.deps.Billing.MarkBillingRunning != nil {
			if err := svc.deps.Billing.MarkBillingRunning(tx, order.ID, ""); err != nil {
				return err
			}
			order.Status = billingdto.BillingStatusRunning
		}
		reserved = order
		return nil
	})
	if txErr != nil {
		return nil, txErr
	}
	return reserved, nil
}

func directTextQuoteRequest(userID string, sel *directTextRouteSelection) (billingsvc.QuoteRequest, error) {
	decision := channelsvc.ChannelSelectionDecisionFromInput(sel.routeInput, sel.routed)
	priceTierID := strings.TrimSpace(decision.PriceTierID)
	if priceTierID == "" {
		return billingsvc.QuoteRequest{}, channelsvc.ModelPriceNotConfigured("当前模型尚未配置所选规格的用户积分价格")
	}
	billInput := generationsvc.GenerationInputForBilling(sel.routeInput)
	usage := billingsvc.DeriveBillingUsage(sel.routeCtx.row.Capability, billInput, generationsvc.CountBillingImageInputs(sel.routeInput), 0, 0, priceTierID)
	quoteReq := billingsvc.QuoteRequestFromUsage(userID, strings.TrimSpace(sel.routeCtx.row.ModelKey), sel.routeCtx.channel.ID, usage)
	if sel.routed != nil {
		quoteReq.LogicalModelID = sel.routed.LogicalModel.ID
		quoteReq.PricePolicy = sel.routed.LogicalModel.PricePolicy
	} else if sel.logicalModelID != "" {
		quoteReq.LogicalModelID = sel.logicalModelID
		if sel.pricePolicy != "" {
			quoteReq.PricePolicy = sel.pricePolicy
		}
	}
	return quoteReq, nil
}

// runDirectTextAttempt 直接基于强类型输入与透传的 resolvedRouteContext 钉扎协议、水合多图并同步流式执行（零 JSON 往返、零重复查库）。
func (svc Service) runDirectTextAttempt(
	store *gorm.DB,
	ctx context.Context,
	userID string,
	resolvedInput *directTextResolvedInput,
	sel *directTextRouteSelection,
	stepMaxOutputTokens int64,
	boostOutputBudget bool,
	tracker *directDispatchTracker,
	onDelta func(kind, delta string),
) (map[string]any, []byte, error) {
	baseInput := resolvedInput.toChannelInput(sel.resolvedConfig)
	ctx, genInput, row, err := svc.preparePinnedDirectTextInput(store, ctx, baseInput, sel.routeCtx)
	if err != nil {
		return nil, nil, err
	}
	if genInput.ReleaseWithdrawn {
		return nil, nil, kernel.BadRequest("当前渠道协议插件已撤下，无法发起请求").WithPublicMessage("当前模型暂不可用，请联系管理员处理")
	}
	modelCap := 0
	if genInput.Config.CapabilityConfig != nil && genInput.Config.CapabilityConfig.Text != nil {
		modelCap = genInput.Config.CapabilityConfig.Text.MaxOutputTokens
	}
	genInput.MaxOutputTokens = generationsvc.ResolveEffectiveStepMaxOutputTokens(genInput.MaxOutputTokens, stepMaxOutputTokens, modelCap, boostOutputBudget)
	if svc.deps.Channels.ChannelMediaTransport != nil || directTextInputHasMedia(genInput) {
		if err := svc.prepareCanvasGenerationMedia(store, ctx, userID, &genInput); err != nil {
			return nil, nil, err
		}
	}
	bindDirectTextCallbacks(&genInput, tracker, onDelta)
	return svc.executePreparedCanvasText(store, ctx, row, genInput)
}

func bindDirectTextCallbacks(input *channelsvc.Input, tracker *directDispatchTracker, onDelta func(kind, delta string)) {
	if input == nil || onDelta == nil {
		return
	}
	supports := true
	if cfg := input.Config.CapabilityConfig; cfg != nil && cfg.Text != nil && cfg.Text.Streaming != nil {
		supports = *cfg.Text.Streaming
	}
	if !supports {
		return
	}
	input.StreamText = true
	input.OnTextDelta = func(delta string) {
		if delta == "" {
			return
		}
		if tracker != nil {
			tracker.markEmitted()
		}
		onDelta("text", delta)
	}
	input.OnReasoningDelta = func(delta string) {
		if delta == "" {
			return
		}
		if tracker != nil {
			tracker.markEmitted()
		}
		onDelta("reasoning", delta)
	}
}

func directTextInputHasMedia(input channelsvc.Input) bool {
	for _, msg := range input.Messages {
		parts, ok := contentMediaParts(msg.Content)
		if !ok {
			continue
		}
		for _, raw := range parts {
			part, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if _, isMedia := textMessageMediaKind(messagePartString(part["type"])); isMedia {
				return true
			}
		}
	}
	return false
}
