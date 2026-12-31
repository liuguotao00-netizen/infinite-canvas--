package application

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/textproto"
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
	logsdto "mfncanvas/internal/modules/logs/dto"
	logssvc "mfncanvas/internal/modules/logs/service"
	settingssvc "mfncanvas/internal/modules/settings/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/outbound"
	taskstate "mfncanvas/internal/shared/taskstate"
)

const (
	voiceStudioUpstreamTimeout      = 2 * time.Minute
	voiceStudioMaxResponseBodyBytes = 16 << 20
	voiceStudioMaxSampleAudioBytes  = 20 << 20 // 克隆参考音频硬上限 20MB
	voiceStudioMaxKeyAttempts       = 3        // 渠道多 Key 池单次调用最多无感切换尝试 3 把 Key
	voiceStudioDefaultPreviewSample = "你好，这是一段通过文字描述生成的专属音色试听样本。"
)

type voiceStudioExecOptions struct {
	Operation         string
	EndpointPath      string
	UpstreamPath      string
	ModelName         string
	ChannelID         string
	LogicalModelID    string
	SampleResourceKey string
	ModerationTexts   []string
	Payload           map[string]any
}

type loadedVoiceSampleAudio struct {
	Data     []byte
	MimeType string
	Filename string
}

// ExecuteDirectVoiceDesign 执行 MiniMax 文字描述音色设计（/v1/voice_design），
// 严格遵循统一计费建单锁序：活跃用户校验 → 前置内容审核 → 渠道权限校验 → 算力预占 → 事务外防 SSRF 出站 → 结算/退款/uncertain。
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
	return svc.executeDirectVoiceStudio(ctx, actor, voiceStudioExecOptions{
		Operation:       "voice_design",
		EndpointPath:    "/tts/voices/design",
		UpstreamPath:    "/v1/voice_design",
		ModelName:       modelName,
		ChannelID:       strings.TrimSpace(req.ChannelID),
		LogicalModelID:  strings.TrimSpace(req.LogicalModelID),
		ModerationTexts: []string{prompt, previewText},
		Payload:         payload,
	})
}

// ExecuteDirectVoiceClone 执行 MiniMax 声音快速复刻（/v1/voice_clone），
// 支持直接传 fileId 或传站内音频 sampleResourceKey（服务端自动校验归属并用同一把渠道 API Key 先上传 /v1/files/upload 再复刻）；
// 同样走 generation 唯一权威前置审核、计费预占、出站安全校验与终态结算闭环。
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
	sampleResourceKey := strings.TrimSpace(req.SampleResourceKey)
	if fileID == "" && sampleResourceKey == "" {
		return nil, kernel.BadRequest("克隆音色必须提供参考音频 fileId 或站内音频资源 sampleResourceKey")
	}
	voiceID := strings.TrimSpace(req.VoiceID)
	if voiceID == "" {
		voiceID = "vc_" + uuid.NewString()
	}
	payload := map[string]any{
		"voice_id":                  voiceID,
		"need_noise_reduction":      req.NeedNoiseReduction,
		"need_volume_normalization": req.NeedVolumeNormalization,
	}
	if fileID != "" {
		payload["file_id"] = fileID
	}
	var moderationTexts []string
	if text := strings.TrimSpace(req.Text); text != "" {
		payload["text"] = text
		payload["model"] = modelName
		moderationTexts = append(moderationTexts, text)
	}
	return svc.executeDirectVoiceStudio(ctx, actor, voiceStudioExecOptions{
		Operation:         "voice_clone",
		EndpointPath:      "/tts/voices/clone",
		UpstreamPath:      "/v1/voice_clone",
		ModelName:         modelName,
		ChannelID:         strings.TrimSpace(req.ChannelID),
		LogicalModelID:    strings.TrimSpace(req.LogicalModelID),
		SampleResourceKey: sampleResourceKey,
		ModerationTexts:   moderationTexts,
		Payload:           payload,
	})
}

func (svc Service) executeDirectVoiceStudio(
	ctx context.Context,
	actor Actor,
	opts voiceStudioExecOptions,
) (*generationdto.DirectVoiceStudioResult, error) {
	ctx = kernel.EnsureContext(ctx)
	store := svc.store
	if strings.TrimSpace(actor.ID) == "" {
		return nil, kernel.Unauthorized("请先登录")
	}
	if err := svc.ensureActiveUser(ctx, store, actor.ID); err != nil {
		return nil, err
	}
	// 0. 事务外前置内容合规审核：违规直接拒单，零预占、零发上游。
	if len(opts.ModerationTexts) > 0 {
		if err := svc.EvaluateModeration(ctx, actor.ID, opts.ModerationTexts, nil); err != nil {
			return nil, err
		}
	}

	operation := opts.Operation
	modelName := opts.ModelName
	channelID := opts.ChannelID

	// 若未提供上游 file_id 而传入站内音频资源键，先校验资源归属、就绪态、audio/* MIME 及 <= 20MB 体积限制，
	// 校验不通过直接拒单，绝不进入计费预占。
	var sampleAudio *loadedVoiceSampleAudio
	if operation == "voice_clone" && strings.TrimSpace(stringValueAny(opts.Payload["file_id"])) == "" && opts.SampleResourceKey != "" {
		loaded, loadErr := svc.loadVoiceCloneSampleAudio(ctx, actor.ID, opts.SampleResourceKey)
		if loadErr != nil {
			return nil, loadErr
		}
		sampleAudio = loaded
	}

	// 1. 渠道、逻辑模型与用户组访问权限及 operation 级价档准入（与标准生成任务同源，兼容前台逻辑模型模式与系统渠道模式）。
	routeCfg := map[string]any{"model": modelName}
	if channelID != "" && channelID != "logical" {
		routeCfg["channelId"] = channelID
	}
	if opts.LogicalModelID != "" {
		routeCfg["logicalModelId"] = opts.LogicalModelID
	}
	routeInput := map[string]any{
		"mode":      "audio",
		"operation": operation,
		"config":    routeCfg,
	}
	var (
		priceTierID    string
		logicalModelID = opts.LogicalModelID
		pricePolicy    string
		channelModelID string
	)
	frontendEnabled := false
	if svc.deps.Settings.FeatureEnabled != nil {
		if enabled, featErr := svc.deps.Settings.FeatureEnabled(store, settingssvc.FeatureFrontendModels); featErr != nil {
			return nil, featErr
		} else {
			frontendEnabled = enabled
		}
	}
	useLogicalRoute := (frontendEnabled && !generationsvc.TaskInputUsesSystemChannel(routeInput)) || (logicalModelID != "" && !generationsvc.TaskInputUsesSystemChannel(routeInput))
	if useLogicalRoute {
		if logicalModelID == "" {
			return nil, channelsvc.InvalidModelSelection("前台模型模式下必须指定 logicalModelId")
		}
		if svc.deps.Channels.ResolveLogicalModelSelection == nil {
			return nil, errors.New("逻辑模型路由能力未配置")
		}
		resolved, routed, resolveErr := svc.deps.Channels.ResolveLogicalModelSelection(
			store,
			actor,
			logicalModelID,
			routeInput,
			"canvas_audio",
			operation,
			"",
		)
		if resolveErr != nil {
			return nil, resolveErr
		}
		decision := channelsvc.ChannelSelectionDecisionFromInput(resolved, routed)
		if decision.ChannelID != "" {
			channelID = decision.ChannelID
		}
		if decision.ModelKey != "" {
			modelName = decision.ModelKey
		}
		if decision.PriceTierID != "" {
			priceTierID = decision.PriceTierID
		}
		if routed != nil {
			if strings.TrimSpace(routed.LogicalModel.ID) != "" {
				logicalModelID = strings.TrimSpace(routed.LogicalModel.ID)
			}
			if strings.TrimSpace(routed.LogicalModel.PricePolicy) != "" {
				pricePolicy = strings.TrimSpace(routed.LogicalModel.PricePolicy)
			}
			if strings.TrimSpace(routed.ChannelModel.ID) != "" {
				channelModelID = strings.TrimSpace(routed.ChannelModel.ID)
			}
		}
		if resolvedCfg, ok := resolved["config"].(map[string]any); ok {
			if v := generationsvc.TaskConfigString(resolvedCfg, "logicalModelId"); v != "" {
				logicalModelID = v
			}
			if v := generationsvc.TaskConfigString(resolvedCfg, "pricePolicy"); v != "" {
				pricePolicy = v
			}
			if v := generationsvc.TaskConfigString(resolvedCfg, "channelModelId"); v != "" {
				channelModelID = v
			}
		}
	} else if svc.deps.Channels.ResolveSystemChannelModelSelection != nil {
		resolved, resolveErr := svc.deps.Channels.ResolveSystemChannelModelSelection(
			store,
			svc.isDeclarativeProtocol,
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
			channelModelID = generationsvc.TaskConfigString(resolvedCfg, "channelModelId")
		}
	}
	if svc.deps.Channels.AcquireModelChannel == nil {
		return nil, errors.New("渠道路由未配置")
	}
	if strings.TrimSpace(channelID) == "" {
		return nil, kernel.BadRequest("缺少系统渠道 ID")
	}
	channel, found, err := svc.deps.Channels.AcquireModelChannel(ctx, store, channelID, channelsvc.KeySelectOptions{})
	if err != nil {
		return nil, err
	}
	if !found || !channel.Enabled {
		return nil, kernel.BadRequest("指定的渠道不可用")
	}
	if channelModelID == "" && svc.deps.Channels.GetChannelModel != nil {
		if row, ok, rowErr := svc.deps.Channels.GetChannelModel(store, channel.ID, modelName); rowErr == nil && ok {
			channelModelID = strings.TrimSpace(row.ID)
		}
	}

	var client *http.Client
	if svc.deps.Runtime.Pool != nil {
		client = svc.deps.Runtime.Pool.OutboundHTTPClient(voiceStudioUpstreamTimeout)
	} else {
		client = outbound.NewPool().OutboundHTTPClient(voiceStudioUpstreamTimeout)
	}

	excludedKeys := make([]string, 0, voiceStudioMaxKeyAttempts)
	keyAttempts := 1
	acquireNextHealthyKey := func(failedKeyID string) (channelsdto.ChannelRuntime, bool) {
		failedKeyID = strings.TrimSpace(failedKeyID)
		if failedKeyID == "" || keyAttempts >= voiceStudioMaxKeyAttempts || ctx.Err() != nil {
			return channelsdto.ChannelRuntime{}, false
		}
		excludedKeys = append(excludedKeys, failedKeyID)
		nextCh, ok, nextErr := svc.deps.Channels.AcquireModelChannel(ctx, store, channelID, channelsvc.KeySelectOptions{
			ExcludeKeyIDs: excludedKeys,
		})
		if nextErr != nil || !ok || !nextCh.Enabled {
			return channelsdto.ChannelRuntime{}, false
		}
		nextKeyID := strings.TrimSpace(nextCh.SelectedKeyID)
		if nextKeyID == "" || nextKeyID == failedKeyID {
			return channelsdto.ChannelRuntime{}, false
		}
		keyAttempts++
		return nextCh, true
	}

	// uploadSampleWithFailover 使用当前选定 Key 上传参考音频；若遇 401/403 明确拒绝则停用故障 Key 并无感切换下一把健康 Key 重试。
	uploadSampleWithFailover := func() error {
		if sampleAudio == nil {
			return nil
		}
		for {
			uploadedFileID, statusCode, uploadErr := svc.uploadVoiceCloneSampleFile(ctx, client, actor, channel, channelModelID, modelName, operation, opts.EndpointPath, sampleAudio)
			if uploadErr == nil {
				opts.Payload["file_id"] = uploadedFileID
				return nil
			}
			if isVoiceStudioRetryableAuthStatus(statusCode) {
				if nextCh, switched := acquireNextHealthyKey(channel.SelectedKeyID); switched {
					channel = nextCh
					continue
				}
			}
			return uploadErr
		}
	}

	// 1.5 站内音频一条龙克隆：在计费预占之前，使用已选定的同一把 channel.APIKey 上传 /v1/files/upload 获取 file_id，
	// 保证上传与复刻严格绑定同一把 API Key 且上传失败不产生无效账单；遇 401/403 自动切换下一把健康 Key。
	if err := uploadSampleWithFailover(); err != nil {
		return nil, err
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

	// 3. 事务外防 SSRF 出站调用上游 MiniMax 接口，遇 401/403 明确拒绝自动停用故障 Key 并切下一把健康 Key 重试（最多 3 把）。
	// 音色克隆带 sampleAudio 切 Key 后会自动使用新 Key 重新上传音频以获取该 Key 归属的新 file_id。
	for {
		rawBody, marshalErr := json.Marshal(opts.Payload)
		if marshalErr != nil {
			_ = svc.settleDirectVoiceStudioFailure(store, orderID, channel.ID, modelName, billingdto.SubmissionOutcomeNotSubmitted, false, marshalErr)
			return nil, kernel.BadRequest("请求序列化失败")
		}
		targetURL := resolveVoiceStudioUpstreamURL(channel, opts.UpstreamPath)
		if _, validateErr := outbound.ValidateOutboundURLWithProxy(targetURL, outbound.ProxyURLFor(targetURL)); validateErr != nil {
			_ = svc.settleDirectVoiceStudioFailure(store, orderID, channel.ID, modelName, billingdto.SubmissionOutcomeNotSubmitted, false, validateErr)
			return nil, kernel.BadRequest("音色服务地址不合法")
		}
		callCtx, cancel := context.WithTimeout(ctx, voiceStudioUpstreamTimeout)
		httpReq, reqErr := http.NewRequestWithContext(callCtx, http.MethodPost, targetURL, bytes.NewReader(rawBody))
		if reqErr != nil {
			cancel()
			_ = svc.settleDirectVoiceStudioFailure(store, orderID, channel.ID, modelName, billingdto.SubmissionOutcomeNotSubmitted, false, reqErr)
			return nil, errors.New("音色服务请求构造失败")
		}
		if authErr := svc.applyVoiceStudioOutboundAuth(httpReq, channel, modelName); authErr != nil {
			cancel()
			_ = svc.settleDirectVoiceStudioFailure(store, orderID, channel.ID, modelName, billingdto.SubmissionOutcomeNotSubmitted, false, authErr)
			return nil, kernel.BadRequest(authErr.Error())
		}
		httpReq.Header.Set("Content-Type", "application/json")

		startedAt := time.Now()
		resp, doErr := client.Do(httpReq)
		if doErr != nil {
			// 出站已发起但连接失败/超时，无法确认上游是否已受理，按 uncertain 收敛，绝不静默退款。
			svc.logVoiceStudioCall(callCtx, actor, channel, modelName, operation, logsdto.ApiCallRequestKindCreate, opts.EndpointPath, targetURL, orderID, startedAt, 0, doErr.Error())
			svc.recordRouteUpstreamFailureWithKey(callCtx, channel.ID, channelModelID, channel.SelectedKeyID, doErr)
			cancel()
			_ = svc.settleDirectVoiceStudioFailure(store, orderID, channel.ID, modelName, billingdto.SubmissionOutcomeUnknown, true, doErr)
			return nil, errors.New("音色服务请求失败")
		}
		respBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, voiceStudioMaxResponseBodyBytes))
		_ = resp.Body.Close()
		if readErr != nil {
			svc.logVoiceStudioCall(callCtx, actor, channel, modelName, operation, logsdto.ApiCallRequestKindCreate, opts.EndpointPath, targetURL, orderID, startedAt, resp.StatusCode, readErr.Error())
			cancel()
			_ = svc.settleDirectVoiceStudioFailure(store, orderID, channel.ID, modelName, billingdto.SubmissionOutcomeUnknown, true, readErr)
			return nil, errors.New("读取音色服务响应失败")
		}

		// 4. 根据上游明确状态码与业务 base_resp 完成精准结算、退款、单 Key 熔断上报与同池切线重试。
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			svc.logVoiceStudioCall(callCtx, actor, channel, modelName, operation, logsdto.ApiCallRequestKindCreate, opts.EndpointPath, targetURL, orderID, startedAt, resp.StatusCode, string(respBytes))
			svc.recordRouteUpstreamFailureWithKey(callCtx, channel.ID, channelModelID, channel.SelectedKeyID, generationsvc.ProtocolHTTPStatusError{
				StatusCode: resp.StatusCode,
				Body:       string(respBytes),
				RetryAfter: generationsvc.ParseProtocolRetryAfter(resp.Header.Get("Retry-After")),
			})
			cancel()

			if isVoiceStudioRetryableAuthStatus(resp.StatusCode) {
				if nextCh, switched := acquireNextHealthyKey(channel.SelectedKeyID); switched {
					channel = nextCh
					// 音色克隆使用站内样本时，file_id 强绑定上传所用的 API Key，切 Key 后必须重传音频换取新 file_id。
					if reuploadErr := uploadSampleWithFailover(); reuploadErr != nil {
						_ = svc.settleDirectVoiceStudioFailure(store, orderID, channel.ID, modelName, billingdto.SubmissionOutcomeNotSubmitted, false, reuploadErr)
						return nil, reuploadErr
					}
					continue
				}
			}

			definiteReject := taskstate.IsDefinitiveRejectionStatus(resp.StatusCode)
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
			svc.logVoiceStudioCall(callCtx, actor, channel, modelName, operation, logsdto.ApiCallRequestKindCreate, opts.EndpointPath, targetURL, orderID, startedAt, resp.StatusCode, msg)
			cancel()
			_ = svc.settleDirectVoiceStudioFailure(store, orderID, channel.ID, modelName, billingdto.SubmissionOutcomeNotSubmitted, false, errors.New(msg))
			return nil, kernel.BadRequest(msg)
		}

		svc.logVoiceStudioCall(callCtx, actor, channel, modelName, operation, logsdto.ApiCallRequestKindCreate, opts.EndpointPath, targetURL, orderID, startedAt, resp.StatusCode, "")
		cancel()
		if settleErr := svc.settleDirectVoiceStudioSuccess(store, orderID, channel.ID, modelName); settleErr != nil {
			slog.Error("direct voice studio settle success failed", "orderId", orderID, "userId", actor.ID, "model", modelName, "err", settleErr)
		}
		return &generationdto.DirectVoiceStudioResult{
			BillingOrderID: orderID,
			RawPayload:     json.RawMessage(respBytes),
		}, nil
	}
}

func isVoiceStudioRetryableAuthStatus(statusCode int) bool {
	return statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden
}

// loadVoiceCloneSampleAudio 校验站内参考音频资源归属、就绪态、audio/* MIME 与 <= 20MB 体积上限并读出字节。
func (svc Service) loadVoiceCloneSampleAudio(ctx context.Context, userID, sampleResourceKey string) (*loadedVoiceSampleAudio, error) {
	if svc.deps.Media.LoadGenerationMedia == nil || svc.deps.Media.OpenGenerationMedia == nil {
		return nil, errors.New("站内音频资源读取能力未配置")
	}
	resID := moderationResourceIDFromRef(sampleResourceKey)
	if resID == "" {
		// 兼容裸资源 ID（禁止路径穿越字符）。
		candidate := strings.TrimSpace(sampleResourceKey)
		if candidate != "" && !strings.ContainsAny(candidate, `/\:?#`) {
			resID = candidate
		}
	}
	if resID == "" {
		return nil, kernel.BadRequest("无效的站内参考音频资源标识")
	}
	object, err := svc.deps.Media.LoadGenerationMedia(userID, resID)
	if err != nil {
		return nil, kernel.NotFound("找不到当前用户的参考音频资源")
	}
	if !object.Ready {
		return nil, kernel.BadRequest("参考音频资源尚未上传完成，请稍后重试")
	}
	mimeType := strings.ToLower(strings.TrimSpace(object.MimeType))
	if !strings.HasPrefix(mimeType, "audio/") {
		return nil, kernel.BadRequest("克隆参考素材必须是音频文件（audio/*）")
	}
	if object.Size > voiceStudioMaxSampleAudioBytes {
		return nil, kernel.BadRequest("克隆参考音频不能超过 20MB")
	}
	stream, err := svc.deps.Media.OpenGenerationMedia(ctx, object)
	if err != nil {
		return nil, fmt.Errorf("读取参考音频失败：%w", err)
	}
	defer stream.Close()
	data, err := io.ReadAll(io.LimitReader(stream, voiceStudioMaxSampleAudioBytes+1))
	if err != nil {
		return nil, fmt.Errorf("读取参考音频内容失败：%w", err)
	}
	if len(data) == 0 {
		return nil, kernel.BadRequest("参考音频内容为空")
	}
	if int64(len(data)) > voiceStudioMaxSampleAudioBytes {
		return nil, kernel.BadRequest("克隆参考音频不能超过 20MB")
	}
	return &loadedVoiceSampleAudio{
		Data:     data,
		MimeType: mimeType,
		Filename: voiceSampleFilename(resID, mimeType),
	}, nil
}

// uploadVoiceCloneSampleFile 使用同一把已选定的渠道 API Key 将参考音频通过 multipart/form-data 上传至 /v1/files/upload，
// 解析返回的 file.file_id 供紧随其后的 /v1/voice_clone 复用，失败时上报单 Key 熔断并返回 HTTP 状态码以便调用方决定是否切 Key 重试。
func (svc Service) uploadVoiceCloneSampleFile(
	ctx context.Context,
	client *http.Client,
	actor Actor,
	channel channelsdto.ChannelRuntime,
	channelModelID, modelName, operation, endpointPath string,
	sample *loadedVoiceSampleAudio,
) (any, int, error) {
	targetURL := resolveVoiceStudioUpstreamURL(channel, "/v1/files/upload")
	if _, validateErr := outbound.ValidateOutboundURLWithProxy(targetURL, outbound.ProxyURLFor(targetURL)); validateErr != nil {
		return nil, 0, kernel.BadRequest("音色文件上传地址不合法")
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("purpose", "voice_clone"); err != nil {
		return nil, 0, errors.New("构造音频上传表单失败")
	}
	partHeader := make(textproto.MIMEHeader)
	partHeader.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, sample.Filename))
	partHeader.Set("Content-Type", sample.MimeType)
	part, err := writer.CreatePart(partHeader)
	if err != nil {
		return nil, 0, errors.New("构造音频文件分片失败")
	}
	if _, err := part.Write(sample.Data); err != nil {
		return nil, 0, errors.New("写入音频上传分片失败")
	}
	if err := writer.Close(); err != nil {
		return nil, 0, errors.New("封装备份上传表单失败")
	}

	callCtx, cancel := context.WithTimeout(ctx, voiceStudioUpstreamTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(callCtx, http.MethodPost, targetURL, &body)
	if err != nil {
		return nil, 0, errors.New("构造音频上传请求失败")
	}
	if err := svc.applyVoiceStudioOutboundAuth(req, channel, modelName); err != nil {
		return nil, 0, kernel.BadRequest(err.Error())
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())

	startedAt := time.Now()
	resp, doErr := client.Do(req)
	if doErr != nil {
		svc.logVoiceStudioCall(callCtx, actor, channel, modelName, operation, logsdto.ApiCallRequestKindUpload, endpointPath, targetURL, "", startedAt, 0, doErr.Error())
		svc.recordRouteUpstreamFailureWithKey(callCtx, channel.ID, channelModelID, channel.SelectedKeyID, doErr)
		return nil, 0, errors.New("上传克隆参考音频失败")
	}
	defer resp.Body.Close()
	respBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, voiceStudioMaxResponseBodyBytes))
	if readErr != nil {
		svc.logVoiceStudioCall(callCtx, actor, channel, modelName, operation, logsdto.ApiCallRequestKindUpload, endpointPath, targetURL, "", startedAt, resp.StatusCode, readErr.Error())
		return nil, resp.StatusCode, errors.New("读取音频上传响应失败")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		svc.logVoiceStudioCall(callCtx, actor, channel, modelName, operation, logsdto.ApiCallRequestKindUpload, endpointPath, targetURL, "", startedAt, resp.StatusCode, string(respBytes))
		svc.recordRouteUpstreamFailureWithKey(callCtx, channel.ID, channelModelID, channel.SelectedKeyID, generationsvc.ProtocolHTTPStatusError{
			StatusCode: resp.StatusCode,
			Body:       string(respBytes),
			RetryAfter: generationsvc.ParseProtocolRetryAfter(resp.Header.Get("Retry-After")),
		})
		return nil, resp.StatusCode, kernel.BadRequest(fmt.Sprintf("上传克隆参考音频失败（HTTP %d）", resp.StatusCode))
	}

	var parsed struct {
		File *struct {
			FileID any `json:"file_id"`
		} `json:"file"`
		FileID   any `json:"file_id"`
		BaseResp *struct {
			StatusCode int    `json:"status_code"`
			StatusMsg  string `json:"status_msg"`
		} `json:"base_resp"`
	}
	dec := json.NewDecoder(bytes.NewReader(respBytes))
	dec.UseNumber()
	if err := dec.Decode(&parsed); err != nil {
		svc.logVoiceStudioCall(callCtx, actor, channel, modelName, operation, logsdto.ApiCallRequestKindUpload, endpointPath, targetURL, "", startedAt, resp.StatusCode, err.Error())
		return nil, resp.StatusCode, errors.New("解析音频上传响应失败")
	}
	if parsed.BaseResp != nil && parsed.BaseResp.StatusCode != 0 {
		msg := strings.TrimSpace(parsed.BaseResp.StatusMsg)
		if msg == "" {
			msg = fmt.Sprintf("音频上传业务失败（code=%d）", parsed.BaseResp.StatusCode)
		}
		svc.logVoiceStudioCall(callCtx, actor, channel, modelName, operation, logsdto.ApiCallRequestKindUpload, endpointPath, targetURL, "", startedAt, resp.StatusCode, msg)
		return nil, resp.StatusCode, kernel.BadRequest(msg)
	}
	var rawFileID any
	if parsed.File != nil && parsed.File.FileID != nil {
		rawFileID = parsed.File.FileID
	} else if parsed.FileID != nil {
		rawFileID = parsed.FileID
	}
	fileIDText := strings.TrimSpace(stringValueAny(rawFileID))
	if fileIDText == "" {
		svc.logVoiceStudioCall(callCtx, actor, channel, modelName, operation, logsdto.ApiCallRequestKindUpload, endpointPath, targetURL, "", startedAt, resp.StatusCode, "missing file.file_id")
		return nil, resp.StatusCode, errors.New("上游音频上传未返回有效的 file_id")
	}
	svc.logVoiceStudioCall(callCtx, actor, channel, modelName, operation, logsdto.ApiCallRequestKindUpload, endpointPath, targetURL, "", startedAt, resp.StatusCode, "")
	if num, ok := rawFileID.(json.Number); ok {
		if intVal, err := num.Int64(); err == nil {
			return intVal, resp.StatusCode, nil
		}
	}
	return fileIDText, resp.StatusCode, nil
}

func (svc Service) applyVoiceStudioOutboundAuth(req *http.Request, channel channelsdto.ChannelRuntime, modelName string) error {
	if svc.deps.Channels.ApplyChannelModelOutboundAuth != nil {
		return svc.deps.Channels.ApplyChannelModelOutboundAuth(req, channel, modelName)
	}
	if apiKey := strings.TrimSpace(channel.APIKey); apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	return nil
}

func voiceSampleFilename(resourceID, mimeType string) string {
	ext := ".mp3"
	switch strings.ToLower(strings.TrimSpace(mimeType)) {
	case "audio/wav", "audio/x-wav", "audio/wave":
		ext = ".wav"
	case "audio/mp4", "audio/m4a", "audio/x-m4a", "audio/aac":
		ext = ".m4a"
	case "audio/ogg":
		ext = ".ogg"
	case "audio/flac":
		ext = ".flac"
	case "audio/webm":
		ext = ".webm"
	}
	cleanID := strings.TrimSpace(resourceID)
	if cleanID == "" {
		cleanID = "sample"
	}
	return cleanID + ext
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
	modelName, operation, requestKind, endpointPath, targetURL, orderID string,
	startedAt time.Time,
	statusCode int,
	errText string,
) {
	if svc.deps.Logs.LogUpstreamCall == nil {
		return
	}
	if strings.TrimSpace(requestKind) == "" {
		requestKind = logsdto.ApiCallRequestKindCreate
	}
	// 使用独立有界上下文记录日志，并通过 ProviderAnalyticsContext 透传 Operation 与单 Key 元数据，
	// 防止上游超时导致 callCtx 已取消时丢日志，且保证模型性能与运营大盘能正确统计 create 根日志。
	logCtx, cancel := kernel.BoundedContext(5 * time.Second)
	defer cancel()
	logCtx = context.WithValue(logCtx, logssvc.ProviderAnalyticsKey{}, logssvc.ProviderAnalyticsContext{
		UserID:           actor.ID,
		BillingOrderID:   orderID,
		ChannelID:        channel.ID,
		ChannelName:      channel.Name,
		ChannelKeyID:     channel.SelectedKeyID,
		ChannelKeyMasked: channel.SelectedKeyMasked,
		Model:            modelName,
		Capability:       "audio",
		Operation:        operation,
	})
	svc.deps.Logs.LogUpstreamCall(logCtx, generationdto.TaskLogEntry{
		UserID:           actor.ID,
		BillingOrderID:   orderID,
		Source:           "voice_studio",
		Path:             endpointPath,
		Method:           http.MethodPost,
		RequestKind:      requestKind,
		ChannelID:        channel.ID,
		ChannelName:      channel.Name,
		ChannelKeyID:     channel.SelectedKeyID,
		ChannelKeyMasked: channel.SelectedKeyMasked,
		Model:            modelName,
		Capability:       "audio",
		UpstreamURL:      logssvc.RedactLogURL(targetURL),
		StatusCode:       statusCode,
		DurationMs:       time.Since(startedAt).Milliseconds(),
		Error:            kernel.TruncateRunes(logssvc.RedactLogURL(strings.TrimSpace(errText)), 500),
	})
}
