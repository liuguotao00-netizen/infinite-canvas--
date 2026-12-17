package service

import (
	"context"
	"errors"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/protocol"
	"mfncanvas/internal/repository"
)

const (
	providerCancellationLeaseDuration = time.Minute
	providerCancellationMaxAttempts   = 41
)

type providerCancellationOutcome string

const (
	providerCancellationPending   providerCancellationOutcome = "pending"
	providerCancellationConfirmed providerCancellationOutcome = "confirmed"
	providerCancellationSucceeded providerCancellationOutcome = "succeeded"
	providerCancellationFailed    providerCancellationOutcome = "failed"
)

const (
	providerCancelDeclarative = "declarative"
	providerCancelHandwritten = "handwritten"
	providerCancelUnsupported = "unsupported"
)

var providerCancellationOnce sync.Once

// StartProviderCancellationWorker 对账已请求的上游取消。由 StartTaskWorker 启动。
func StartProviderCancellationWorker() {
	providerCancellationOnce.Do(func() {
		go runProviderCancellationWorker()
	})
}

func runProviderCancellationWorker() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		owner := "provider-cancel:" + uuid.NewString()
		task, err := repository.ClaimNextTaskProviderCancellation(owner, providerCancellationLeaseDuration)
		if err != nil || task == nil {
			if err != nil {
				log.Printf("provider cancellation claim failed err=%v", err)
			}
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		if err := reconcileProviderCancellation(ctx, task); err != nil {
			log.Printf("provider cancellation reconcile failed id=%s err=%v", task.ID, err)
		}
		cancel()
	}
}

func requestProviderCancellation(ctx context.Context, task *model.Task) error {
	if task == nil || strings.TrimSpace(task.ID) == "" {
		return errors.New("任务取消状态无效")
	}
	if err := repository.ClaimTaskProviderCancellation(task.UserID, task.ID, time.Now()); err != nil {
		if errors.Is(err, repository.ErrTaskProviderCancellationConflict) {
			return nil
		}
		return err
	}
	if strings.TrimSpace(task.ProviderRequestID) == "" {
		return markProviderCancellationUncertain(task, "上游未返回任务 ID，无法发送取消请求，费用待核对")
	}
	execCtx, input, adapter, protocolID, rebuildErr := rebuildTaskProtocolExecution(ctx, task)
	mode := classifyProviderCancellation(adapter, protocolID, input.ProtocolPinned)
	if rebuildErr != nil {
		return markProviderCancellationUncertain(task, "读取上游取消配置失败，费用待核对："+truncateRunes(rebuildErr.Error(), 240))
	}
	config := input.Config
	if strings.TrimSpace(config.InterfaceType) == "" {
		config.InterfaceType = protocolID
	}
	requestCtx, cancel := context.WithTimeout(context.WithoutCancel(execCtx), 30*time.Second)
	defer cancel()
	var cancelErr error
	switch mode {
	case providerCancelHandwritten:
		cancelErr = cancelHandwrittenProviderTask(requestCtx, config, task.ProviderRequestID)
	case providerCancelDeclarative:
		cancelErr = cancelDeclarativeProviderTask(requestCtx, input, adapter, task.ProviderRequestID)
	default:
		return markProviderCancellationUncertain(task, "当前上游协议不支持取消，费用待核对")
	}
	if cancelErr != nil {
		return markProviderCancellationUncertain(task, "上游取消请求结果不明确，费用待核对："+truncateRunes(cancelErr.Error(), 240))
	}
	log.Printf("provider cancellation requested id=%s upstream=%s", task.ID, task.ProviderRequestID)
	return nil
}

func reconcileProviderCancellation(ctx context.Context, task *model.Task) error {
	if task == nil {
		return nil
	}
	if task.ProviderCancelAttempts >= providerCancellationMaxAttempts {
		return markProviderCancellationUncertain(task, "上游取消状态长时间未确认，费用待核对")
	}
	execCtx, input, adapter, protocolID, err := rebuildTaskProtocolExecution(ctx, task)
	mode := classifyProviderCancellation(adapter, protocolID, input.ProtocolPinned)
	if err != nil {
		return markProviderCancellationUncertain(task, "读取上游对账配置失败，费用待核对："+truncateRunes(err.Error(), 240))
	}
	config := input.Config
	if strings.TrimSpace(config.InterfaceType) == "" {
		config.InterfaceType = protocolID
	}
	var outcome providerCancellationOutcome
	var providerStatus string
	var queryErr error
	switch mode {
	case providerCancelHandwritten:
		outcome, providerStatus, queryErr = queryHandwrittenProviderCancellation(execCtx, config, task.ProviderRequestID)
	case providerCancelDeclarative:
		outcome, providerStatus, queryErr = queryDeclarativeProviderCancellation(execCtx, input, adapter, task.ProviderRequestID)
	default:
		return markProviderCancellationUncertain(task, "读取上游对账配置失败，费用待核对")
	}
	if queryErr != nil {
		if task.ProviderCancelAttempts >= providerCancellationMaxAttempts-1 {
			return markProviderCancellationUncertain(task, "连续查询上游取消状态失败，费用待核对："+truncateRunes(queryErr.Error(), 240))
		}
		next := time.Now().Add(30 * time.Second)
		return repository.UpdateTaskProviderCancellation(task.ID, model.ProviderCancelStatusRequested, model.ProviderCancelStatusRequested, truncateRunes(queryErr.Error(), 1000), &next, nil)
	}
	switch outcome {
	case providerCancellationConfirmed:
		if err := taskBilling().RefundBilling(task.BillingOrderID, "上游已确认取消"); err != nil {
			return deferProviderCancellation(task, "上游已取消，但积分退回失败："+err.Error())
		}
		now := time.Now()
		if err := repository.UpdateTaskProviderCancellation(task.ID, model.ProviderCancelStatusRequested, model.ProviderCancelStatusConfirmed, "", nil, &now); err != nil {
			return err
		}
		log.Printf("provider cancellation confirmed id=%s status=%s", task.ID, providerStatus)
	case providerCancellationSucceeded:
		errorText := "取消请求发出前上游已完成，费用已结算"
		var billingErr error
		if err := taskBilling().SettleBilling(task.BillingOrderID, task.ProviderRequestID); err != nil {
			errorText = "取消请求发出前上游已完成，但费用结算失败，需人工核对：" + err.Error()
			billingErr = err
			if uncertainErr := taskBilling().MarkBillingUncertain(task.BillingOrderID, errorText); uncertainErr != nil {
				billingErr = errors.Join(billingErr, uncertainErr)
			}
		}
		if err := repository.UpdateTaskProviderCancellation(task.ID, model.ProviderCancelStatusRequested, model.ProviderCancelStatusUncertain, truncateRunes(errorText, 1000), nil, nil); err != nil {
			return err
		}
		log.Printf("provider finished before cancellation id=%s status=%s", task.ID, providerStatus)
		return billingErr
	case providerCancellationFailed:
		errorText := "上游任务已失败，取消状态无法确认，积分已退回"
		if err := taskBilling().RefundBilling(task.BillingOrderID, errorText); err != nil {
			return deferProviderCancellation(task, "上游任务已失败，但积分退回失败："+err.Error())
		}
		if err := repository.UpdateTaskProviderCancellation(task.ID, model.ProviderCancelStatusRequested, model.ProviderCancelStatusUncertain, errorText, nil, nil); err != nil {
			return err
		}
		log.Printf("provider failed before cancellation confirm id=%s status=%s", task.ID, providerStatus)
	default:
		next := time.Now().Add(15 * time.Second)
		return repository.UpdateTaskProviderCancellation(task.ID, model.ProviderCancelStatusRequested, model.ProviderCancelStatusRequested, "", &next, nil)
	}
	return nil
}

func deferProviderCancellation(task *model.Task, errorText string) error {
	next := time.Now().Add(30 * time.Second)
	return repository.UpdateTaskProviderCancellation(task.ID, model.ProviderCancelStatusRequested, model.ProviderCancelStatusRequested, truncateRunes(errorText, 1000), &next, nil)
}

func markProviderCancellationUncertain(task *model.Task, errorText string) error {
	message := truncateRunes(errorText, 1000)
	if err := repository.UpdateTaskProviderCancellation(task.ID, model.ProviderCancelStatusRequested, model.ProviderCancelStatusUncertain, message, nil, nil); err != nil {
		return err
	}
	if err := taskBilling().MarkBillingUncertain(task.BillingOrderID, message); err != nil {
		log.Printf("provider cancellation uncertain but billing update failed id=%s err=%v", task.ID, err)
		return err
	}
	log.Printf("provider cancellation uncertain id=%s message=%s", task.ID, message)
	return nil
}

func supportsHandwrittenProviderCancellation(protocolID string) bool {
	id := model.ChannelInterfaceType(strings.ToLower(strings.TrimSpace(protocolID)))
	return id == model.ChannelInterfaceGeminiVeo || model.IsVolcengineArkVideoProtocol(id)
}

// classifyProviderCancellation：钉扎发行包优先走声明式 Cancel+Poll；未钉扎的 Gemini Veo / 方舟视频走手写取消。
func classifyProviderCancellation(adapter protocol.Adapter, protocolID string, pinned bool) string {
	if !pinned && supportsHandwrittenProviderCancellation(protocolID) {
		return providerCancelHandwritten
	}
	if adapter != nil {
		meta := adapter.Metadata()
		if strings.TrimSpace(meta.Cancel) != "" && strings.TrimSpace(meta.Poll) != "" && (meta.DetachedPolling || supportsHandwrittenProviderCancellation(protocolID)) {
			return providerCancelDeclarative
		}
	}
	return providerCancelUnsupported
}

func rebuildTaskProtocolExecution(ctx context.Context, task *model.Task) (context.Context, generation.Input, protocol.Adapter, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if task == nil {
		return ctx, generation.Input{}, nil, "", errors.New("缺少任务")
	}
	exec := parseTaskExecEnvelope(task.InputJSON)
	inputMap := parseTaskInputMap(task.InputJSON)
	channel, row, err := resolveUnifiedTaskChannel(task.UserID, inputMap, exec)
	mode := strings.TrimSpace(exec.Mode)
	if mode == "" {
		mode, _ = createTaskMode(task.Type)
	}
	ctx = withAICallLogMeta(ctx, taskAICallLogMeta(task, channel, exec.ModelKey, firstNonEmpty(mode, exec.Capability), 0))
	protocolID := firstNonEmpty(strings.TrimSpace(row.Protocol), strings.TrimSpace(exec.Protocol))
	if protocolID == "" && err == nil {
		protocolID, _ = channelModelProtocolBinding(channel, exec.ModelKey)
	}
	if err != nil {
		return ctx, generation.Input{}, nil, protocolID, err
	}
	// preparePinnedCanvasInput 经 resolveProviderConfig 重建渠道凭据与钉扎发行包。
	ctx, genInput, row, genErr := preparePinnedCanvasInput(ctx, task, channel, row, mode)
	ctx = withAICallLogMeta(ctx, AICallLogMeta{
		ChannelID:   firstNonEmpty(genInput.Config.ChannelID, channel.ID),
		ChannelName: firstNonEmpty(channel.Name, row.ChannelLabel),
		Model:       firstNonEmpty(exec.ModelKey, genInput.Config.Model),
		Capability:  firstNonEmpty(mode, row.Capability),
	})
	protocolID = firstNonEmpty(strings.TrimSpace(genInput.Config.InterfaceType), strings.TrimSpace(row.Protocol), protocolID)
	adapter, found := generation.DeclarativeProtocolAdapterForContext(ctx, protocolID)
	if !found {
		adapter = nil
	}
	if genErr != nil && adapter == nil {
		if regCtx, regErr := ContextWithProtocolRegistry(context.Background()); regErr == nil {
			if live, ok := generation.DeclarativeProtocolAdapterForContext(regCtx, protocolID); ok {
				adapter = live
			}
		}
	}
	if genErr != nil {
		return ctx, generation.Input{}, adapter, protocolID, genErr
	}
	return ctx, genInput, adapter, protocolID, nil
}

func cancelDeclarativeProviderTask(ctx context.Context, input generation.Input, adapter protocol.Adapter, providerRequestID string) error {
	if adapter == nil {
		return errors.New("当前上游协议不支持取消")
	}
	request := protocolRequestFromInput(input)
	transport := protocolTransportFromInput(input)
	spec, err := adapter.BuildCancel(ctx, protocol.PollContext{
		BaseURL: transport.BaseURL, Model: request.Model, Request: request, TaskID: providerRequestID,
	})
	if err != nil {
		return err
	}
	_, err = executeProtocolRequest(ctx, transport, spec)
	return err
}

func queryDeclarativeProviderCancellation(ctx context.Context, input generation.Input, adapter protocol.Adapter, providerRequestID string) (providerCancellationOutcome, string, error) {
	if adapter == nil {
		return "", "", errors.New("当前上游协议不支持取消状态查询")
	}
	state, err := pollDeclarativeProtocolTask(ctx, input, adapter, protocolRequestFromInput(input), providerRequestID)
	if err != nil {
		return "", "", err
	}
	status := string(state.Status)
	switch state.Status {
	case protocol.StatusCancelled:
		return providerCancellationConfirmed, status, nil
	case protocol.StatusSucceeded:
		return providerCancellationSucceeded, status, nil
	case protocol.StatusFailed:
		return providerCancellationFailed, firstNonEmpty(state.Message, status), nil
	default:
		return providerCancellationPending, firstNonEmpty(state.Stage, status), nil
	}
}
