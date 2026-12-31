package service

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
	"sync"
	"time"

	generationdto "mfncanvas/internal/modules/generation/dto"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
	"mfncanvas/internal/platform/outbound"
)

const (
	// ReasonContentPolicyViolation 复用平台 kernel 的前置内容合规拦截错误码。
	ReasonContentPolicyViolation = kernel.ReasonContentPolicyViolation
	moderationMaxResponseBytes   = 1 << 20
	moderationMaxTextChars       = 16000
	moderationBreakerThreshold   = 3
	moderationBreakerCooldown    = 15 * time.Second
)

type moderationBreakerEntry struct {
	consecutiveFailures int
	openUntil           time.Time
}

type moderationCircuitBreaker struct {
	mu      sync.Mutex
	entries map[string]*moderationBreakerEntry
}

func (b *moderationCircuitBreaker) isOpen(endpoint string, now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	entry := b.entries[endpoint]
	if entry == nil {
		return false
	}
	if !entry.openUntil.IsZero() && now.Before(entry.openUntil) {
		return true
	}
	return false
}

func (b *moderationCircuitBreaker) recordSuccess(endpoint string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.entries, endpoint)
}

func (b *moderationCircuitBreaker) recordFailure(endpoint string, now time.Time) (opened bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.entries == nil {
		b.entries = make(map[string]*moderationBreakerEntry)
	}
	entry := b.entries[endpoint]
	if entry == nil {
		entry = &moderationBreakerEntry{}
		b.entries[endpoint] = entry
	}
	if !entry.openUntil.IsZero() && !now.Before(entry.openUntil) {
		// 冷却期后半开探测失败：直接续期冷却，避免反复阻塞。
		entry.openUntil = now.Add(moderationBreakerCooldown)
		entry.consecutiveFailures = moderationBreakerThreshold
		return true
	}
	entry.consecutiveFailures++
	if entry.consecutiveFailures >= moderationBreakerThreshold {
		entry.openUntil = now.Add(moderationBreakerCooldown)
		return true
	}
	return false
}

func (b *moderationCircuitBreaker) reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.entries = nil
}

type remoteModerationError struct {
	err         error
	tripCircuit bool
	statusCode  int
}

func (e *remoteModerationError) Error() string { return e.err.Error() }
func (e *remoteModerationError) Unwrap() error { return e.err }

// EvaluateGenerationModeration 执行两层事务外内容合规审核：
// L1 本地敏感词零延迟拦截 -> L2 可选 OpenAI /v1/moderations 兼容远程审核。
// 命中违规返回 HTTP 400 + reason=content_policy_violation，严禁继续进入计费预占或发往上游。
func EvaluateGenerationModeration(
	ctx context.Context,
	httpClient *http.Client,
	policy generationdto.GenerationModerationPolicy,
	texts []string,
	imageURLs []string,
) error {
	compiled := CompileGenerationPolicy(generationdto.GenerationPolicySetting{Moderation: policy}, policy.RemoteAPIKey)
	return evaluateCompiledGenerationModeration(ctx, httpClient, compiled, nil, texts, imageURLs, nil)
}

// evaluateCompiledGenerationModeration 消费预编译策略快照与可选实例级短熔断器执行审核并上报 Prometheus 指标。
func evaluateCompiledGenerationModeration(
	ctx context.Context,
	httpClient *http.Client,
	compiled *CompiledGenerationPolicy,
	breaker *moderationCircuitBreaker,
	texts []string,
	imageURLs []string,
	metrics *observability.Metrics,
) error {
	if compiled == nil || !compiled.Decrypted.Moderation.Enabled {
		return nil
	}
	policy := compiled.Decrypted.Moderation
	cleanedTexts := compactModerationTexts(texts)
	if len(cleanedTexts) > 0 && len(compiled.LowerBlockedKeywords) > 0 {
		for _, text := range cleanedTexts {
			lowerText := strings.ToLower(text)
			for _, kw := range compiled.LowerBlockedKeywords {
				if strings.Contains(lowerText, kw) {
					slog.Warn("generation blocked by local moderation keyword", "keyword_len", len([]rune(kw)))
					metrics.IncGenerationModeration("local", "blocked")
					return contentPolicyViolationError()
				}
			}
		}
		metrics.IncGenerationModeration("local", "passed")
	}
	if !policy.RemoteEnabled {
		return nil
	}
	var cleanedImages []string
	if policy.CheckImages {
		for _, raw := range imageURLs {
			trimmed := strings.TrimSpace(raw)
			if trimmed != "" {
				cleanedImages = append(cleanedImages, trimmed)
			}
		}
	}
	if len(cleanedTexts) == 0 && len(cleanedImages) == 0 {
		return nil
	}

	endpointKey := strings.ToLower(strings.TrimSpace(policy.RemoteEndpointURL))
	now := time.Now()
	if breaker != nil && endpointKey != "" && breaker.isOpen(endpointKey, now) {
		slog.Warn("remote moderation circuit open, applying fail policy", "failOpen", policy.FailOpen)
		if policy.FailOpen {
			metrics.IncGenerationModeration("remote", "circuit_open_fail_open")
			return nil
		}
		metrics.IncGenerationModeration("remote", "circuit_open_fail_closed")
		return kernel.NewBusinessError(kernel.ReasonUnavailable, "内容安全审核服务暂不可用，请稍后重试")
	}

	if err := evaluateRemoteModeration(ctx, httpClient, policy, cleanedTexts, cleanedImages); err != nil {
		var appErr *kernel.AppError
		if isContentPolicyViolation(err, &appErr) {
			if breaker != nil && endpointKey != "" {
				breaker.recordSuccess(endpointKey)
			}
			metrics.IncGenerationModeration("remote", "blocked")
			return err
		}
		var remoteErr *remoteModerationError
		if errors.As(err, &remoteErr) && remoteErr.tripCircuit && breaker != nil && endpointKey != "" {
			if breaker.recordFailure(endpointKey, time.Now()) {
				slog.Warn("remote moderation circuit breaker tripped", "cooldownSec", int(moderationBreakerCooldown.Seconds()), "err", err)
			}
		}
		slog.Warn("remote moderation check error", "failOpen", policy.FailOpen, "err", err)
		if policy.FailOpen {
			metrics.IncGenerationModeration("remote", "error_fail_open")
			return nil
		}
		metrics.IncGenerationModeration("remote", "error_fail_closed")
		return kernel.NewBusinessError(kernel.ReasonUnavailable, "内容安全审核服务暂不可用，请稍后重试")
	}
	if breaker != nil && endpointKey != "" {
		breaker.recordSuccess(endpointKey)
	}
	metrics.IncGenerationModeration("remote", "passed")
	return nil
}

func contentPolicyViolationError() *kernel.AppError {
	return kernel.NewBusinessError(kernel.ReasonContentPolicyViolation, "输入内容触发安全合规限制，请调整提示词或参考素材后重试")
}

func isContentPolicyViolation(err error, target **kernel.AppError) bool {
	if err == nil {
		return false
	}
	appErr, ok := err.(*kernel.AppError)
	if ok && appErr != nil && appErr.Reason == ReasonContentPolicyViolation {
		if target != nil {
			*target = appErr
		}
		return true
	}
	return false
}

func evaluateRemoteModeration(
	ctx context.Context,
	httpClient *http.Client,
	policy generationdto.GenerationModerationPolicy,
	texts []string,
	imageURLs []string,
) error {
	endpoint := strings.TrimSpace(policy.RemoteEndpointURL)
	if endpoint == "" {
		return fmt.Errorf("未配置远程审核接口地址")
	}
	timeout := time.Duration(policy.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	reqCtx := ctx
	if reqCtx == nil {
		reqCtx = context.Background()
	}
	reqCtx, cancel := context.WithTimeout(reqCtx, timeout)
	defer cancel()

	if httpClient == nil {
		if _, err := outbound.ValidateOutboundURL(endpoint); err != nil {
			return err
		}
		pool := outbound.NewPool()
		defer pool.Close()
		httpClient = pool.OutboundHTTPClient(timeout)
	}

	modelName := strings.TrimSpace(policy.RemoteModel)
	if modelName == "" {
		modelName = "omni-moderation-latest"
	}
	var inputPayload any
	if len(imageURLs) > 0 {
		parts := make([]map[string]any, 0, len(texts)+len(imageURLs))
		for _, text := range texts {
			parts = append(parts, map[string]any{"type": "text", "text": text})
		}
		for _, img := range imageURLs {
			parts = append(parts, map[string]any{
				"type":      "image_url",
				"image_url": map[string]any{"url": img},
			})
		}
		inputPayload = parts
	} else if len(texts) == 1 {
		inputPayload = texts[0]
	} else {
		inputPayload = texts
	}

	bodyBytes, err := json.Marshal(map[string]any{
		"model": modelName,
		"input": inputPayload,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey := strings.TrimSpace(policy.RemoteAPIKey); apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		// 调用方主动取消不计入远端故障，仅超时或网络故障触发短熔断计数。
		trip := ctx == nil || ctx.Err() == nil
		return &remoteModerationError{err: err, tripCircuit: trip}
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, moderationMaxResponseBytes))
	if err != nil {
		return &remoteModerationError{err: err, tripCircuit: true, statusCode: resp.StatusCode}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &remoteModerationError{
			err:         fmt.Errorf("审核接口返回 HTTP %d", resp.StatusCode),
			tripCircuit: resp.StatusCode >= 500 || resp.StatusCode == http.StatusRequestTimeout,
			statusCode:  resp.StatusCode,
		}
	}

	var parsed struct {
		Results []struct {
			Flagged    bool            `json:"flagged"`
			Categories map[string]bool `json:"categories"`
		} `json:"results"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return fmt.Errorf("解析审核接口响应失败: %w", err)
	}

	allowedFilter := make(map[string]bool, len(policy.BlockedCategories))
	for _, cat := range policy.BlockedCategories {
		if normalized := strings.ToLower(strings.TrimSpace(cat)); normalized != "" {
			allowedFilter[normalized] = true
		}
	}
	for _, item := range parsed.Results {
		if len(allowedFilter) == 0 {
			if item.Flagged {
				return contentPolicyViolationError()
			}
			continue
		}
		for cat, hit := range item.Categories {
			if hit && allowedFilter[strings.ToLower(strings.TrimSpace(cat))] {
				return contentPolicyViolationError()
			}
		}
	}
	return nil
}

func compactModerationTexts(texts []string) []string {
	out := make([]string, 0, len(texts))
	totalRunes := 0
	for _, raw := range texts {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		runes := []rune(trimmed)
		remaining := moderationMaxTextChars - totalRunes
		if remaining <= 0 {
			break
		}
		if len(runes) > remaining {
			trimmed = string(runes[:remaining])
			totalRunes = moderationMaxTextChars
		} else {
			totalRunes += len(runes)
		}
		out = append(out, trimmed)
	}
	return out
}
