package application

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	logssvc "mfncanvas/internal/modules/logs/service"
	settingssvc "mfncanvas/internal/modules/settings/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/outbound"
)

const (
	voiceStudioUpstreamTimeout      = 2 * time.Minute
	voiceStudioMaxResponseBodyBytes = 16 << 20
	voiceStudioDefaultPreviewSample = "你好，这是一段通过文字描述生成的专属音色试听样本。"
)

// ExecuteDirectVoiceDesign 执行 MiniMax 文字描述音色设计（/v1/voice_design），
// 严格遵循统一计费建单锁序：活跃用户校验 → 渠道权限校验 → 算力预占 → 事务外防 SSRF 出站 → 结算/退款/uncertain。
func (svc Service) ExecuteDirectVoiceDesign(
	ctx context.Context,
	actor Actor,
	req generationdto.DirectVoiceDesignRequest,
) (*generationdto.DirectVoiceStudioResult, error) {
	modelName := strings.TrimSpace(req.Model)
	if modelName == "" {
		return nil, kernel.BadRequest("缺少音频模型名称")
	}
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		return nil, kernel.BadRequest("请填写音色特征描述")
	}
	previewText := strings.TrimSpace(req.PreviewText)
	if previewText == "" {
		previewText = voiceStudioDefaultPreviewSample
	}
	payload := map[string]any{
		"prompt":       prompt,
		"preview_text": previewText,
	}
	if voiceID := strings.TrimSpace(req.VoiceID); voiceID != "" {
		payload["voice_id"] = voiceID
	}
	if req.AigcWatermark {
		payload["aigc_watermark"] = true
	}
	return svc.executeDirectVoiceStudio(ctx, actor, "voice_design", "/tts/voices/design", "/v1/voice_design", modelName, strings.TrimSpace(req.ChannelID), payload)
}

// ExecuteDirectVoiceClone 执行 MiniMax 声音快速复刻（/v1/voice_clone），
// 同样走 generation 唯一权威计费预占、出站安全校验与终态结算闭环。
func (svc Service) ExecuteDirectVoiceClone(
	ctx context.Context,
	actor Actor,
	req generationdto.DirectVoiceCloneRequest,
) (*generationdto.DirectVoiceStudioResult, error) {
	modelName := strings.TrimSpace(req.Model)
	if modelName == "" {
		return nil, kernel.BadRequest("缺少音频模型名称")
	}
	fileID := strings.TrimSpace(req.FileID)
	voiceID := strings.TrimSpace(req.VoiceID)
	if fileID == "" || voiceID == "" {
		return nil, kernel.BadRequest("克隆音色必须提供参考音频 fileId 与目标 voiceId")
	}
	payload := map[string]any{
		"file_id":                   fileID,
		"voice_id":                  voiceID,
		"need_noise_reduction":      req.NeedNoiseReduction,
		"need_volume_normalization": req.NeedVolumeNormalization,
	}
	if text := strings.TrimSpace(req.Text); text != "" {
		payload["text"] = text
		payload["model"] = modelName
	}
	return svc.executeDirectVoiceStudio(ctx, actor, "voice_clone", "/tts/voices/clone", "/v1/voice_clone", modelName, strings.TrimSpace(req.ChannelID), payload)
}

func (svc Service) executeDirectVoiceStudio(
	ctx context.Context,
	actor Actor,
	operation, endpointPath, upstreamPath, modelName, channelID string,
	payload map[string]any,
) (*generationdto.DirectVoiceStudioResult, error) {
	ctx = kernel.EnsureContext(ctx)
	store := svc.store
	if strings.TrimSpace(actor.ID) == "" {
		return nil, kernel.Unauthorized("请先登录")
	}
	if err := svc.ensureActiveUser(ctx, store, actor.ID); err != nil {
		return nil, err
	}

	// 1. 渠道、逻辑模型与用户组访问权限及 operation 级价档准入（与标准生成任务同源）。
	routeCfg := map[string]any{"model": modelName}
	if channelID != "" {
		routeCfg["channelId"] = channelID
	}
	routeInput := map[string]any{
		"mode":      "audio",
		"operation": operation,
		"config":    routeCfg,
	}
	var (
		priceTierID    string
		logicalModelID string
		pricePolicy    string
	)
	if svc.deps.Channels.ResolveSystemChannelModelSelection != nil {
		resolved, resolveErr := svc.deps.Channels.ResolveSystemChannelModelSelection(
			store,
			func(key string) (bool, error) { return svc.featureEnabled(store, key) },
			actor,
			routeInput,
			"canvas_audio",
			operation,
		)
		if resolveErr != nil {
			return nil, resolveErr
		}
		decision := channelsvc.ChannelSelectionDecisionFromInput(resolved, nil)
		if decision.ChannelID != "" {
			channelID = decision.ChannelID
		}
		if decision.ModelKey != "" {
			modelName = decision.ModelKey
		}
		if decision.PriceTierID != "" {
			priceTierID = decision.PriceTierID
		}
		if resolvedCfg, ok := resolved["config"].(map[string]any); ok {
			logicalModelID = generationsvc.TaskConfigString(resolvedCfg, "logicalModelId")
			pricePolicy = generationsvc.TaskConfigString(resolvedCfg, "pricePolicy")
		}
	}
	if svc.deps.Channels.SelectModelChannel == nil {
		return nil, errors.New("渠道路由未配置")
	}
	channel, err := svc.deps.Channels.SelectModelChannel(modelName, channelID)
	if err != nil {
		return nil, kernel.BadRequest(err.Error())
	}

	// 2. 计费预占：单事务统一锁序（活跃用户行 → 算力账户 → 账单），同事务推 running。
	creditsEnabled, err := svc.featureEnabled(store, settingssvc.FeatureCredits)
	if err != nil {
		return nil, err
	}
	var orderID string
	if creditsEnabled {
		reserved, reserveErr := svc.reserveDirectVoiceStudioBilling(
			ctx, store, actor, channel, modelName, operation, priceTierID, logicalModelID, pricePolicy,
		)
		if reserveErr != nil {
			return nil, reserveErr
		}
		orderID = reserved.ID
	}

	// 3. 事务外防 SSRF 出站调用上游 MiniMax 接口。
	rawBody, err := json.Marshal(payload)
	if err != nil {
		_ = svc.settleDirectVoiceStudioFailure(store, orderID, channel.ID, modelName, billingdto.SubmissionOutcomeNotSubmitted, false, err)
		return nil, kernel.BadRequest("请求序列化失败")
	}
	targetURL := resolveVoiceStudioUpstreamURL(channel, upstreamPath)
	if _, validateErr := outbound.ValidateOutboundURLWithProxy(targetURL, outbound.ProxyURLFor(targetURL)); validateErr != nil {
		_ = svc.settleDirectVoiceStudioFailure(store, orderID, channel.ID, modelName, billingdto.SubmissionOutcomeNotSubmitted, false, validateErr)
		return nil, kernel.BadRequest("音色服务地址不合法")
	}
	callCtx, cancel := context.WithTimeout(ctx, voiceStudioUpstreamTimeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(callCtx, http.MethodPost, targetURL, bytes.NewReader(rawBody))
	if err != nil {
		_ = svc.settleDirectVoiceStudioFailure(store, orderID, channel.ID, modelName, billingdto.SubmissionOutcomeNotSubmitted, false, err)
		return nil, errors.New("音色服务请求构造失败")
	}
	if svc.deps.Channels.ApplyChannelModelOutboundAuth != nil {
		if err := svc.deps.Channels.ApplyChannelModelOutboundAuth(httpReq, channel, modelName); err != nil {
			_ = svc.settleDirectVoiceStudioFailure(store, orderID, channel.ID, modelName, billingdto.SubmissionOutcomeNotSubmitted, false, err)
			return nil, kernel.BadRequest(err.Error())
		}
	} else if apiKey := strings.TrimSpace(channel.APIKey); apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+apiKey)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	var client *http.Client
	if svc.deps.Runtime.Pool != nil {
		client = svc.deps.Runtime.Pool.OutboundHTTPClient(voiceStudioUpstreamTimeout)
	} else {
		client = outbound.NewPool().OutboundHTTPClient(voiceStudioUpstreamTimeout)
	}

	startedAt := time.Now()
	resp, doErr := client.Do(httpReq)
	if doErr != nil {
		// 出站已发起但连接失败/超时，无法确认上游是否已受理，按 uncertain 收敛，绝不静默退款。
		svc.logVoiceStudioCall(callCtx, actor, channel, modelName, operation, endpointPath, targetURL, orderID, startedAt, 0, doErr.Error())
		_ = svc.settleDirectVoiceStudioFailure(store, orderID, channel.ID, modelName, billingdto.SubmissionOutcomeUnknown, true, doErr)
		return nil, errors.New("音色服务请求失败")
	}
	defer resp.Body.Close()
	respBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, voiceStudioMaxResponseBodyBytes))
	if readErr != nil {
		svc.logVoiceStudioCall(callCtx, actor, channel, modelName, operation, endpointPath, targetURL, orderID, startedAt, resp.StatusCode, readErr.Error())
		_ = svc.settleDirectVoiceStudioFailure(store, orderID, channel.ID, modelName, billingdto.SubmissionOutcomeUnknown, true, readErr)
		return nil, errors.New("读取音色服务响应失败")
	}

	// 4. 根据上游明确状态码与业务 base_resp 完成精准结算或退款。
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		svc.logVoiceStudioCall(callCtx, actor, channel, modelName, operation, endpointPath, targetURL, orderID, startedAt, resp.StatusCode, string(respBytes))
		// 4xx（除 408/429）为上游明确拒绝，自动退款；5xx / 408 / 429 存在已受理风险，收敛 uncertain。
		definiteReject := resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != http.StatusRequestTimeout && resp.StatusCode != http.StatusTooManyRequests
		outcome := billingdto.SubmissionOutcomeUnknown
		if definiteReject {
			outcome = billingdto.SubmissionOutcomeNotSubmitted
		}
		errMsg := fmt.Sprintf("音色服务返回错误（HTTP %d）", resp.StatusCode)
		_ = svc.settleDirectVoiceStudioFailure(store, orderID, channel.ID, modelName, outcome, !definiteReject, errors.New(errMsg))
		return nil, kernel.BadRequest(errMsg)
	}

	var parsed struct {
		BaseResp *struct {
			StatusCode int    `json:"status_code"`
			StatusMsg  string `json:"status_msg"`
		} `json:"base_resp"`
	}
	_ = json.Unmarshal(respBytes, &parsed)
	if parsed.BaseResp != nil && parsed.BaseResp.StatusCode != 0 {
		msg := strings.TrimSpace(parsed.BaseResp.StatusMsg)
		if msg == "" {
			msg = fmt.Sprintf("音色服务业务失败（code=%d）", parsed.BaseResp.StatusCode)
		}
		svc.logVoiceStudioCall(callCtx, actor, channel, modelName, operation, endpointPath, targetURL, orderID, startedAt, resp.StatusCode, msg)
		_ = svc.settleDirectVoiceStudioFailure(store, orderID, channel.ID, modelName, billingdto.SubmissionOutcomeNotSubmitted, false, errors.New(msg))
		return nil, kernel.BadRequest(msg)
	}

	svc.logVoiceStudioCall(callCtx, actor, channel, modelName, operation, endpointPath, targetURL, orderID, startedAt, resp.StatusCode, "")
	if settleErr := svc.settleDirectVoiceStudioSuccess(store, orderID, channel.ID, modelName); settleErr != nil {
		slog.Error("direct voice studio settle success failed", "orderId", orderID, "userId", actor.ID, "model", modelName, "err", settleErr)
	}
	return &generationdto.DirectVoiceStudioResult{
		BillingOrderID: orderID,
		RawPayload:     json.RawMessage(respBytes),
	}, nil
}

func resolveVoiceStudioUpstreamURL(channel channelsdto.ChannelRuntime, upstreamPath string) string {
	base := strings.TrimRight(strings.TrimSpace(channel.BaseURL), "/")
	if strings.HasSuffix(base, "/v1") && strings.HasPrefix(upstreamPath, "/v1/") {
		return base + strings.TrimPrefix(upstreamPath, "/v1")
	}
	return base + upstreamPath
}

func (svc Service) reserveDirectVoiceStudioBilling(
	ctx context.Context,
	store *gorm.DB,
	actor Actor,
	channel channelsdto.ChannelRuntime,
	modelName, operation, priceTierID, logicalModelID, pricePolicy string,
) (*generationdto.BillingOrderView, error) {
	if svc.deps.Billing.ReserveBillingForModel == nil {
		return nil, errors.New("计费预占能力未配置")
	}
	idemKey := fmt.Sprintf("voice_studio:%s:%s:%s", actor.ID, operation, uuid.NewString())
	var reserved *generationdto.BillingOrderView
	err := store.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := svc.ensureActiveUserTx(ctx, tx, actor.ID); err != nil {
			return err
		}
		order, reserveErr := svc.deps.Billing.ReserveBillingForModel(tx, billingsvc.ReserveBillingRequest{
			UserID:         actor.ID,
			TaskID:         "",
			Scene:          operation,
			Capability:     "audio",
			ChannelID:      channel.ID,
			ModelKey:       modelName,
			LogicalModelID: logicalModelID,
			PricePolicy:    pricePolicy,
			PriceTierID:    priceTierID,
			Quantity:       1,
			Context:        map[string]string{"operation": operation},
			IdempotencyKey: idemKey,
		})
		if reserveErr != nil {
			return reserveErr
		}
		if order != nil && svc.deps.Billing.MarkBillingRunning != nil {
			if err := svc.deps.Billing.MarkBillingRunning(tx, order.ID, ""); err != nil {
				return err
			}
		}
		reserved = order
		return nil
	})
	if err != nil {
		return nil, err
	}
	if reserved == nil {
		return &generationdto.BillingOrderView{}, nil
	}
	return reserved, nil
}

func (svc Service) settleDirectVoiceStudioSuccess(store *gorm.DB, orderID, channelID, modelName string) error {
	orderID = strings.TrimSpace(orderID)
	if orderID == "" {
		return nil
	}
	settleCtx, cancel := kernel.BoundedContext(15 * time.Second)
	defer cancel()
	return store.WithContext(settleCtx).Transaction(func(tx *gorm.DB) error {
		if err := svc.lockTaskSettlementAccountTx(tx, orderID); err != nil {
			return err
		}
		return svc.finalizeTaskOutcomeInTx(tx, orderID, billingdto.TaskSettlementOutcome{
			Status: billingdto.TaskOutcomeSucceeded,
			Evidence: billingdto.SettlementEvidence{
				TaskType:          "canvas_audio",
				ModelKey:          modelName,
				ChannelID:         channelID,
				Capability:        "audio",
				SubmissionOutcome: billingdto.SubmissionOutcomeAccepted,
				ProviderSubmitted: true,
				UpstreamSucceeded: true,
				Delivered:         true,
				RecordedAt:        time.Now().UTC().Format(time.RFC3339),
			},
		})
	})
}

func (svc Service) settleDirectVoiceStudioFailure(
	store *gorm.DB,
	orderID, channelID, modelName, submissionOutcome string,
	requiresReview bool,
	cause error,
) error {
	orderID = strings.TrimSpace(orderID)
	if orderID == "" {
		return nil
	}
	settleCtx, cancel := kernel.BoundedContext(15 * time.Second)
	defer cancel()
	reason := "音色服务调用失败"
	if cause != nil && strings.TrimSpace(cause.Error()) != "" {
		reason = strings.TrimSpace(cause.Error())
	}
	return store.WithContext(settleCtx).Transaction(func(tx *gorm.DB) error {
		if err := svc.lockTaskSettlementAccountTx(tx, orderID); err != nil {
			return err
		}
		return svc.finalizeTaskOutcomeInTx(tx, orderID, billingdto.TaskSettlementOutcome{
			Status: billingdto.TaskOutcomeFailed,
			Reason: kernel.TruncateRunes(reason, 400),
			Review: requiresReview,
			Evidence: billingdto.SettlementEvidence{
				TaskType:          "canvas_audio",
				ModelKey:          modelName,
				ChannelID:         channelID,
				Capability:        "audio",
				SubmissionOutcome: submissionOutcome,
				ProviderSubmitted: !(!requiresReview && submissionOutcome == billingdto.SubmissionOutcomeNotSubmitted),
				UpstreamFailed:    !requiresReview && submissionOutcome == billingdto.SubmissionOutcomeNotSubmitted,
				Delivered:         false,
				Summary:           kernel.TruncateRunes(reason, 240),
				RecordedAt:        time.Now().UTC().Format(time.RFC3339),
			},
		})
	})
}

func (svc Service) logVoiceStudioCall(
	_ context.Context,
	actor Actor,
	channel channelsdto.ChannelRuntime,
	modelName, operation, endpointPath, targetURL, orderID string,
	startedAt time.Time,
	statusCode int,
	errText string,
) {
	if svc.deps.Logs.LogUpstreamCall == nil {
		return
	}
	// 使用独立有界上下文记录日志，防止上游超时导致 callCtx 已取消时丢日志。
	logCtx, cancel := kernel.BoundedContext(5 * time.Second)
	defer cancel()
	svc.deps.Logs.LogUpstreamCall(logCtx, generationdto.TaskLogEntry{
		UserID:         actor.ID,
		BillingOrderID: orderID,
		Source:         "voice_studio",
		Path:           endpointPath,
		Method:         http.MethodPost,
		RequestKind:    operation,
		ChannelID:      channel.ID,
		ChannelName:    channel.Name,
		Model:          modelName,
		Capability:     "audio",
		UpstreamURL:    logssvc.RedactLogURL(targetURL),
		StatusCode:     statusCode,
		DurationMs:     time.Since(startedAt).Milliseconds(),
		Error:          kernel.TruncateRunes(logssvc.RedactLogURL(strings.TrimSpace(errText)), 500),
	})
}
