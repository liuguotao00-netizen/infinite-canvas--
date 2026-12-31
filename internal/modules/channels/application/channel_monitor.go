package application

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/database"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
)

const (
	channelMonitorTickInterval   = time.Minute
	channelMonitorLockName       = "channel-monitor"
	channelKeyProbeTimeout       = 15 * time.Second
	adminManualProbeTotalTimeout = 2 * time.Minute
)

// ChannelModelProbeFunc 是单渠道轻量文本模型回退探活端口（由 bootstrap 注入 generationApp.RunChannelModelProbe，零循环依赖）。
type ChannelModelProbeFunc = func(ctx context.Context, probe channelssvc.ChannelModelProbe) error

// RunChannelMonitorWorker 是由 bootstrap.Lifecycle 托管的后台周期 Worker：
// 每分钟唤醒检查自动巡检（被动恢复/全量探活）是否到期，经 PostgreSQL 咨询锁保证多副本单例执行。
func (svc Service) RunChannelMonitorWorker(ctx context.Context, fallbackProbe ChannelModelProbeFunc) error {
	if svc.store == nil {
		return nil
	}
	ticker := time.NewTicker(channelMonitorTickInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			svc.tickChannelMonitor(ctx, fallbackProbe)
		}
	}
}

func (svc Service) tickChannelMonitor(ctx context.Context, fallbackProbe ChannelModelProbeFunc) {
	policy, err := svc.readRoutePolicyFromStore(ctx)
	if err != nil {
		slog.Warn("channel monitor read route policy failed", "err", err)
		return
	}
	now := time.Now().UTC()
	if !policy.MonitorEnabled || !dueForMonitorRun(policy.LastMonitorRunAt, time.Duration(policy.MonitorIntervalMinutes)*time.Minute, now) {
		return
	}
	acquired, lockErr := database.TryWithAdvisoryLock(ctx, svc.store, channelMonitorLockName, func(lockCtx context.Context) error {
		// 咨询锁内 Double-Check：重读最新持久化策略与上次巡检时间，防止多副本同时唤醒时基于旧快照重复执行。
		latestPolicy, readErr := svc.readRoutePolicyFromStore(lockCtx)
		if readErr != nil {
			return readErr
		}
		if !latestPolicy.MonitorEnabled || !dueForMonitorRun(latestPolicy.LastMonitorRunAt, time.Duration(latestPolicy.MonitorIntervalMinutes)*time.Minute, time.Now().UTC()) {
			return nil
		}
		_, runErr := svc.runChannelMonitorWithPolicy(lockCtx, latestPolicy, "probe", false, fallbackProbe)
		return runErr
	})
	if lockErr != nil && ctx.Err() == nil {
		if m := svc.metrics(); m != nil {
			m.IncChannelMonitorRun("scheduled", "error")
		}
		slog.Warn("channel monitor tick failed", "acquired", acquired, "err", lockErr)
		return
	}
	if !acquired {
		if m := svc.metrics(); m != nil {
			m.IncChannelMonitorRun("scheduled", "skipped_locked")
		}
	}
}

func dueForMonitorRun(lastRun *time.Time, interval time.Duration, now time.Time) bool {
	if interval <= 0 {
		return false
	}
	if lastRun == nil || lastRun.IsZero() {
		return true
	}
	return !now.Before(lastRun.Add(interval))
}

// AdminRunChannelMonitor 手动触发一次全站渠道探活巡检；底层探测剥离请求取消并设 2 分钟硬超时，防浏览器断连中断巡检落库。
func (svc Service) AdminRunChannelMonitor(ctx context.Context, actor Actor, mode string, fallbackProbe ChannelModelProbeFunc) (*channelsdto.ChannelMonitorRunSummary, error) {
	if err := requireAdminChannelActor(actor); err != nil {
		return nil, err
	}
	normMode := normalizeMonitorRunMode(mode)
	probeCtx, cancel := context.WithTimeout(context.WithoutCancel(kernel.EnsureContext(ctx)), adminManualProbeTotalTimeout)
	defer cancel()

	policy, err := svc.readRoutePolicyFromStore(probeCtx)
	if err != nil {
		return nil, err
	}
	var summary *channelsdto.ChannelMonitorRunSummary
	acquired, lockErr := database.TryWithAdvisoryLock(probeCtx, svc.store, channelMonitorLockName, func(lockCtx context.Context) error {
		latestPolicy, readErr := svc.readRoutePolicyFromStore(lockCtx)
		if readErr == nil {
			policy = latestPolicy
		}
		var runErr error
		summary, runErr = svc.runChannelMonitorWithPolicy(lockCtx, policy, normMode, true, fallbackProbe)
		return runErr
	})
	if lockErr != nil {
		if m := svc.metrics(); m != nil {
			m.IncChannelMonitorRun("manual", "error")
		}
		return nil, lockErr
	}
	if !acquired {
		if m := svc.metrics(); m != nil {
			m.IncChannelMonitorRun("manual", "skipped_locked")
		}
		return nil, kernel.NewBusinessError(kernel.ReasonConflict, "已有渠道巡检任务正在执行，请稍后再试")
	}
	return summary, nil
}

// AdminProbeChannelKeys 手动触发单渠道下全部启用/自动停用 Key 的轻量探活；底层探测使用 WithoutCancel + 2 分钟上限。
func (svc Service) AdminProbeChannelKeys(ctx context.Context, actor Actor, channelID string, fallbackProbe ChannelModelProbeFunc) (*channelsdto.ChannelKeyPoolResponse, error) {
	if err := requireAdminChannelActor(actor); err != nil {
		return nil, err
	}
	probeCtx, cancel := context.WithTimeout(context.WithoutCancel(kernel.EnsureContext(ctx)), adminManualProbeTotalTimeout)
	defer cancel()

	channel, err := adminSystemChannel(svc.store, channelID)
	if err != nil {
		return nil, err
	}
	policy, err := svc.readRoutePolicyFromStore(probeCtx)
	if err != nil {
		return nil, err
	}
	var recovered, disabled atomic.Int64
	group, gCtx := errgroup.WithContext(probeCtx)
	concurrency := policy.MonitorConcurrency
	if concurrency < 1 {
		concurrency = 4
	}
	group.SetLimit(concurrency)
	for _, key := range channel.Keys {
		if key.Status == channelsdto.ChannelKeyStatusDisabled {
			continue
		}
		item := key
		group.Go(func() error {
			defer observability.RecoverGoroutine("channel_key_probe", nil)
			svc.probeSingleChannelKey(gCtx, channel, item, policy, fallbackProbe, &recovered, &disabled)
			return nil
		})
	}
	_ = group.Wait()
	if m := svc.metrics(); m != nil {
		m.IncChannelMonitorRun("single_channel", "success")
	}
	if recovered.Load() > 0 || disabled.Load() > 0 {
		svc.InvalidateCatalog()
	}
	return svc.AdminGetChannelKeyPool(ctx, actor, channel.ID)
}

func normalizeMonitorRunMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "probe":
		return "probe"
	default:
		return "probe"
	}
}

func (svc Service) runChannelMonitorWithPolicy(ctx context.Context, policy channelsdto.RoutePolicy, mode string, manual bool, fallbackProbe ChannelModelProbeFunc) (*channelsdto.ChannelMonitorRunSummary, error) {
	metricMode := "scheduled"
	if manual {
		metricMode = "manual"
	}
	channels, err := channelsrepository.NewStore(svc.store).WithContext(ctx).ListModelChannels()
	if err != nil {
		if m := svc.metrics(); m != nil {
			m.IncChannelMonitorRun(metricMode, "error")
		}
		return nil, err
	}

	var (
		probedKeys    atomic.Int64
		recoveredKeys atomic.Int64
		disabledKeys  atomic.Int64
		enabledCount  int
	)

	group, gCtx := errgroup.WithContext(ctx)
	concurrency := policy.MonitorConcurrency
	if concurrency < 1 {
		concurrency = 4
	}
	group.SetLimit(concurrency)

	for _, ch := range channels {
		if !ch.Enabled || strings.TrimSpace(ch.BaseURL) == "" || len(ch.Keys) == 0 {
			continue
		}
		enabledCount++
		channel := ch
		for _, k := range channel.Keys {
			if k.Status == channelsdto.ChannelKeyStatusDisabled {
				continue
			}
			key := k
			shouldProbeKey := manual || policy.ProbeMode == channelsdto.ChannelProbeModeScheduledAll
			if !shouldProbeKey {
				// passive_recovery 模式：仅探测当前处于熔断冷却、整渠熔断或 auto_disabled 的 Key，健康 Key 零消耗。
				isBlocked := svc.deps.CircuitBreaker != nil && (svc.deps.CircuitBreaker.IsKeyBlocked(gCtx, key.ID) || svc.deps.CircuitBreaker.IsChannelBlocked(gCtx, channel.ID))
				shouldProbeKey = isBlocked || key.Status == channelsdto.ChannelKeyStatusAutoDisabled
			}
			if !shouldProbeKey {
				continue
			}
			group.Go(func() error {
				defer observability.RecoverGoroutine("channel_monitor", nil)
				probedKeys.Add(1)
				svc.probeSingleChannelKey(gCtx, channel, key, policy, fallbackProbe, &recoveredKeys, &disabledKeys)
				return nil
			})
		}
	}
	_ = group.Wait()

	finishedAt := time.Now().UTC()
	if ctx.Err() == nil && svc.deps.PolicyHolder != nil {
		if touchErr := svc.deps.PolicyHolder.TouchMonitorTimestamp(ctx, svc.store, &finishedAt); touchErr != nil {
			slog.Warn("channel monitor touch timestamp failed", "err", touchErr)
		}
	}
	if recoveredKeys.Load() > 0 || disabledKeys.Load() > 0 {
		svc.InvalidateCatalog()
	}
	if m := svc.metrics(); m != nil {
		result := "success"
		if ctx.Err() != nil {
			result = "canceled"
		}
		m.IncChannelMonitorRun(metricMode, result)
	}

	return &channelsdto.ChannelMonitorRunSummary{
		Mode:          mode,
		ChannelsCount: enabledCount,
		ProbedKeys:    int(probedKeys.Load()),
		RecoveredKeys: int(recoveredKeys.Load()),
		DisabledKeys:  int(disabledKeys.Load()),
		FinishedAt:    finishedAt,
	}, nil
}

// probeSingleChannelKey 优先使用零费用上游模型目录接口校验单把 Key；
// 若上游不支持 /models 目录接口（404/405），且渠道配置了启用文本模型与回退探针端口，则回退发起最小文本推理探测。
// 关键安全边界：
//  1. 仅按需解密本把待探活 Key；
//  2. 探测返回后首行检查 ctx.Err() != nil，服务关停或取消时绝不覆写失败状态或误停 Key；
//  3. 静态 /models 返回 200 仅清 ClearKeyCircuit；仅当真实推理探针通过或渠道未处于整渠熔断时才清 ClearChannelCircuit；
//  4. 停用判定仅基于类型化 HTTP 状态码与结构化错误码，严禁使用裸数字 "401" 子串匹配。
func (svc Service) probeSingleChannelKey(ctx context.Context, channel channelsdto.ModelChannel, key channelsdto.ChannelAPIKey, policy channelsdto.RoutePolicy, fallbackProbe ChannelModelProbeFunc, recoveredCounter, disabledCounter *atomic.Int64) {
	if ctx.Err() != nil {
		return
	}
	plainKey := strings.TrimSpace(key.APIKey)
	if plainKey == "" && svc.store != nil && strings.TrimSpace(key.ID) != "" {
		decrypted, decErr := channelsrepository.DecryptChannelAPIKeyByID(svc.store.WithContext(ctx), channel.ID, key.ID)
		if decErr != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Warn("decrypt channel key for probe failed", "channelId", channel.ID, "keyId", key.ID, "err", decErr)
			return
		}
		plainKey = strings.TrimSpace(decrypted)
	}
	if plainKey == "" {
		return
	}

	probeChannel := channel
	probeChannel.APIKey = plainKey
	probeChannel.Timeout = int(channelKeyProbeTimeout.Seconds())
	started := time.Now()
	usedModelProbe := false
	_, err := svc.fetchAdminChannelModelCatalog(ctx, probeChannel, nil)
	if err != nil && ctx.Err() == nil && fallbackProbe != nil && isCatalogEndpointUnsupportedError(err) {
		if probeInput, ok := svc.buildFallbackTextProbeForChannel(probeChannel); ok {
			probeCtx, cancel := context.WithTimeout(ctx, channelKeyProbeTimeout)
			usedModelProbe = true
			err = fallbackProbe(probeCtx, probeInput)
			cancel()
		}
	}
	// 首行取消守卫：进程关停或上游 ctx 取消时直接返回，绝不覆写 last_probe_ok=false 或误停 Key。
	if ctx.Err() != nil {
		return
	}
	latencyMs := time.Since(started).Milliseconds()
	repo := channelsrepository.NewStore(svc.store)

	if err == nil {
		channelBlocked := svc.deps.CircuitBreaker != nil && svc.deps.CircuitBreaker.IsChannelBlocked(ctx, channel.ID)
		keyBlocked := svc.deps.CircuitBreaker != nil && svc.deps.CircuitBreaker.IsKeyBlocked(ctx, key.ID)
		wasAutoDisabled := key.Status == channelsdto.ChannelKeyStatusAutoDisabled
		clearedChannel := false
		if svc.deps.CircuitBreaker != nil {
			svc.deps.CircuitBreaker.ClearKeyCircuit(ctx, key.ID)
			// 静态 /models 返回 200 仅能证明单 Key 鉴权有效，不能误清渠道级 5xx 熔断；
			// 仅当真实推理探针通过或该渠原本仅因单 Key 熔断（未触发整渠熔断）时才清理整渠熔断键。
			if usedModelProbe || !channelBlocked {
				svc.deps.CircuitBreaker.ClearChannelCircuit(ctx, channel.ID)
				clearedChannel = channelBlocked
			}
		}
		if saveErr := repo.UpdateChannelAPIKeyProbeResult(ctx, key.ID, true, latencyMs, "", wasAutoDisabled); saveErr != nil {
			slog.Warn("update channel key probe success result failed", "channelId", channel.ID, "keyId", key.ID, "err", saveErr)
		}
		if keyBlocked || clearedChannel || wasAutoDisabled {
			recoveredCounter.Add(1)
			if m := svc.metrics(); m != nil {
				m.IncChannelKeyEvent("recovered")
			}
		}
		return
	}

	safeErr := channelssvc.SanitizeSecretFromText(err.Error(), plainKey)
	if saveErr := repo.UpdateChannelAPIKeyProbeResult(ctx, key.ID, false, latencyMs, safeErr, false); saveErr != nil {
		slog.Warn("update channel key probe failure result failed", "channelId", channel.ID, "keyId", key.ID, "err", saveErr)
	}

	// 探测失败时仅基于类型化 HTTP 状态码与结构化错误码判定是否自动停用（彻底移除裸数字 "401" 子串匹配）。
	if policy.AutoDisableInvalidKey && key.Status == channelsdto.ChannelKeyStatusActive {
		statusCode := channelssvc.ExtractHTTPStatusCode(err)
		rawBody := channelssvc.ExtractUpstreamErrorBody(err)
		structuredCode := channelssvc.ExtractUpstreamStructuredErrorCode(rawBody)
		isAuthInvalid := statusCode == http.StatusUnauthorized ||
			structuredCode == "invalid_api_key" ||
			structuredCode == "authentication_error"
		isStructuredQuotaDisable := channelssvc.IsAutoDisableStructuredErrorCode(structuredCode)
		hitQuotaKeyword := false
		if policy.KeywordCircuitEnabled && statusCode == http.StatusTooManyRequests {
			lowerErr := strings.ToLower(safeErr)
			for _, kw := range policy.BlockedErrorKeywords {
				if trimmed := strings.ToLower(strings.TrimSpace(kw)); trimmed != "" && strings.Contains(lowerErr, trimmed) {
					hitQuotaKeyword = true
					break
				}
			}
		}
		if isAuthInvalid || isStructuredQuotaDisable || (statusCode == http.StatusForbidden) || hitQuotaKeyword {
			disabledCode := channelsdto.ChannelKeyDisabledCodeAuthInvalid
			if (isStructuredQuotaDisable && structuredCode != "invalid_api_key") || (hitQuotaKeyword && !isAuthInvalid) {
				disabledCode = channelsdto.ChannelKeyDisabledCodeQuotaKeyword
			}
			reason := fmt.Sprintf("巡检探活确认密钥不可用：%s", safeErr)
			changed, disableErr := repo.AutoDisableChannelAPIKey(ctx, key.ID, disabledCode, reason)
			if disableErr != nil {
				slog.Warn("auto disable channel key after probe failed", "channelId", channel.ID, "keyId", key.ID, "err", disableErr)
			} else if changed {
				disabledCounter.Add(1)
				if m := svc.metrics(); m != nil {
					m.IncChannelKeyEvent("auto_disabled")
				}
			}
		}
	}
}

func isCatalogEndpointUnsupportedError(err error) bool {
	if err == nil {
		return false
	}
	statusCode := channelssvc.ExtractHTTPStatusCode(err)
	if statusCode == http.StatusNotFound || statusCode == http.StatusMethodNotAllowed {
		return true
	}
	if statusCode > 0 {
		return false
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "not found") ||
		strings.Contains(lower, "method not allowed")
}

// buildFallbackTextProbeForChannel 在渠道无 /models 目录接口时，选取首个已启用且绑定非工作流协议的文本模型构造最小探针。
func (svc Service) buildFallbackTextProbeForChannel(channel channelsdto.ModelChannel) (channelssvc.ChannelModelProbe, bool) {
	if svc.store == nil || strings.TrimSpace(channel.ID) == "" {
		return channelssvc.ChannelModelProbe{}, false
	}
	rows, err := channelsrepository.NewStore(svc.store).ListChannelModelsByChannelID(channel.ID)
	if err != nil {
		return channelssvc.ChannelModelProbe{}, false
	}
	for _, row := range rows {
		if !row.Enabled || strings.ToLower(strings.TrimSpace(row.Capability)) != "text" {
			continue
		}
		protocolID := strings.TrimSpace(row.Protocol)
		if protocolID == "" || channelsdto.IsWorkflowProviderProtocol(protocolID) {
			continue
		}
		providerKey := strings.TrimSpace(row.ProviderModelKey)
		if providerKey == "" {
			providerKey = strings.TrimSpace(row.ModelKey)
		}
		if providerKey == "" {
			continue
		}
		profile, _ := svc.resolveStoredChannelModelCapability(row)
		return channelssvc.ChannelModelProbe{
			Channel:          channel,
			Capability:       "text",
			Protocol:         protocolID,
			ModelKey:         strings.TrimSpace(row.ModelKey),
			ProviderModelKey: providerKey,
			Profile:          profile,
		}, true
	}
	return channelssvc.ChannelModelProbe{}, false
}
