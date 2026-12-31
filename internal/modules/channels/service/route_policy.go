package service

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	"mfncanvas/internal/platform/kernel"
)

const (
	RouteCircuitScopeChannel      = "channel"
	RouteCircuitScopeChannelModel = "channel_model"

	defaultAffinityTTLSeconds       = 3600
	minAffinityTTLSeconds           = 60
	maxAffinityTTLSeconds           = 86400
	defaultMaxFailoverAttempts      = 4
	minFailoverAttempts             = 1
	maxFailoverAttempts             = 5
	defaultRateLimitMaxTTLSeconds   = 600
	defaultKeywordCircuitTTLSeconds = 1800
	minCircuitTTLSeconds            = 5
	maxCircuitTTLSeconds            = 86400
	maxStatusCodeCircuitRules       = 32
	maxBlockedErrorKeywords         = 200

	defaultMonitorIntervalMinutes = 15
	minMonitorIntervalMinutes     = 5
	maxMonitorIntervalMinutes     = 1440
	defaultMonitorConcurrency     = 4
	minMonitorConcurrency         = 1
	maxMonitorConcurrency         = 16
	passiveRecoveryHoldDuration   = 24 * time.Hour
)

// CircuitDecision 描述单次上游故障触发的熔断与单 Key 自动停用决策。
type CircuitDecision struct {
	Key                  string
	Duration             time.Duration
	IsKeyScope           bool
	ShouldAutoDisableKey bool
	AutoDisableCode      string
	AutoDisableReason    string
}

// DefaultBlockedErrorKeywords 返回覆盖主流官方与中转渠道欠费、停用、额度耗尽的默认报错关键词副本。
func DefaultBlockedErrorKeywords() []string {
	return []string{
		"insufficient_quota",
		"quota_exceeded",
		"credit balance is too low",
		"account_deactivated",
		"arrearage",
		"billing_not_active",
		"余额不足",
		"额度不足",
		"账户已停用",
		"账户欠费",
	}
}

// DefaultRoutePolicy 返回系统默认渠道亲和、容错熔断与自动巡检策略。
func DefaultRoutePolicy() channelsdto.RoutePolicy {
	return channelsdto.RoutePolicy{
		AffinityEnabled:         true,
		AffinityTTLSeconds:      defaultAffinityTTLSeconds,
		AffinitySwitchOnSuccess: true,
		MaxFailoverAttempts:     defaultMaxFailoverAttempts,
		StatusCodeRules: []channelsdto.StatusCodeCircuitRule{
			{StartCode: 401, EndCode: 401, Scope: RouteCircuitScopeChannel, TTLSeconds: 600},
			{StartCode: 403, EndCode: 403, Scope: RouteCircuitScopeChannel, TTLSeconds: 600},
			{StartCode: 404, EndCode: 404, Scope: RouteCircuitScopeChannelModel, TTLSeconds: 600},
			{StartCode: 429, EndCode: 429, Scope: RouteCircuitScopeChannel, TTLSeconds: 30},
		},
		RateLimitMaxTTLSeconds:   defaultRateLimitMaxTTLSeconds,
		KeywordCircuitEnabled:    true,
		KeywordCircuitScope:      RouteCircuitScopeChannel,
		KeywordCircuitTTLSeconds: defaultKeywordCircuitTTLSeconds,
		BlockedErrorKeywords:     DefaultBlockedErrorKeywords(),
		MonitorEnabled:           false,
		MonitorIntervalMinutes:   defaultMonitorIntervalMinutes,
		MonitorConcurrency:       defaultMonitorConcurrency,
		ProbeMode:                channelsdto.ChannelProbeModePassiveRecovery,
		AutoDisableInvalidKey:    true,
	}
}

// NormalizeRoutePolicy 校验并规范化渠道路由、熔断与自动巡检策略；存在非法状态码或越界项时返回业务错误。
func NormalizeRoutePolicy(input channelsdto.RoutePolicy) (channelsdto.RoutePolicy, error) {
	out := input
	out.AffinityTTLSeconds = kernel.ClampInt(out.AffinityTTLSeconds, minAffinityTTLSeconds, maxAffinityTTLSeconds, defaultAffinityTTLSeconds)
	out.MaxFailoverAttempts = kernel.ClampInt(out.MaxFailoverAttempts, minFailoverAttempts, maxFailoverAttempts, defaultMaxFailoverAttempts)
	out.RateLimitMaxTTLSeconds = kernel.ClampInt(out.RateLimitMaxTTLSeconds, minCircuitTTLSeconds, maxCircuitTTLSeconds, defaultRateLimitMaxTTLSeconds)
	out.KeywordCircuitTTLSeconds = kernel.ClampInt(out.KeywordCircuitTTLSeconds, minCircuitTTLSeconds, maxCircuitTTLSeconds, defaultKeywordCircuitTTLSeconds)
	out.MonitorIntervalMinutes = kernel.ClampInt(out.MonitorIntervalMinutes, minMonitorIntervalMinutes, maxMonitorIntervalMinutes, defaultMonitorIntervalMinutes)
	out.MonitorConcurrency = kernel.ClampInt(out.MonitorConcurrency, minMonitorConcurrency, maxMonitorConcurrency, defaultMonitorConcurrency)

	switch strings.ToLower(strings.TrimSpace(out.ProbeMode)) {
	case "", channelsdto.ChannelProbeModePassiveRecovery:
		out.ProbeMode = channelsdto.ChannelProbeModePassiveRecovery
	case channelsdto.ChannelProbeModeScheduledAll:
		out.ProbeMode = channelsdto.ChannelProbeModeScheduledAll
	default:
		return channelsdto.RoutePolicy{}, kernel.BadRequest("巡检模式无效，仅支持 passive_recovery 或 scheduled_all")
	}

	scope, err := normalizeRouteCircuitScope(out.KeywordCircuitScope)
	if err != nil {
		return channelsdto.RoutePolicy{}, kernel.BadRequest("关键词熔断粒度无效：" + err.Error())
	}
	out.KeywordCircuitScope = scope

	if len(out.StatusCodeRules) > maxStatusCodeCircuitRules {
		return channelsdto.RoutePolicy{}, kernel.BadRequest(fmt.Sprintf("状态码熔断规则最多配置 %d 条", maxStatusCodeCircuitRules))
	}
	rules := make([]channelsdto.StatusCodeCircuitRule, 0, len(out.StatusCodeRules))
	for i, rule := range out.StatusCodeRules {
		if rule.StartCode < 400 || rule.StartCode > 599 || rule.EndCode < 400 || rule.EndCode > 599 || rule.EndCode < rule.StartCode {
			return channelsdto.RoutePolicy{}, kernel.BadRequest(fmt.Sprintf("第 %d 条状态码区间无效（允许 400~599 且结束码不小于起始码）", i+1))
		}
		ruleScope, scopeErr := normalizeRouteCircuitScope(rule.Scope)
		if scopeErr != nil {
			return channelsdto.RoutePolicy{}, kernel.BadRequest(fmt.Sprintf("第 %d 条状态码规则粒度无效：%s", i+1, scopeErr.Error()))
		}
		ttl := rule.TTLSeconds
		if ttl < minCircuitTTLSeconds || ttl > maxCircuitTTLSeconds {
			return channelsdto.RoutePolicy{}, kernel.BadRequest(fmt.Sprintf("第 %d 条状态码规则熔断时长必须在 %d~%d 秒之间", i+1, minCircuitTTLSeconds, maxCircuitTTLSeconds))
		}
		rules = append(rules, channelsdto.StatusCodeCircuitRule{
			StartCode:  rule.StartCode,
			EndCode:    rule.EndCode,
			Scope:      ruleScope,
			TTLSeconds: ttl,
		})
	}
	out.StatusCodeRules = rules

	seen := make(map[string]bool, len(out.BlockedErrorKeywords))
	keywords := make([]string, 0, len(out.BlockedErrorKeywords))
	for _, raw := range out.BlockedErrorKeywords {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if len([]rune(trimmed)) > 120 {
			return channelsdto.RoutePolicy{}, kernel.BadRequest("单条熔断报错关键词不能超过 120 个字符")
		}
		lower := strings.ToLower(trimmed)
		if seen[lower] {
			continue
		}
		seen[lower] = true
		keywords = append(keywords, trimmed)
		if len(keywords) > maxBlockedErrorKeywords {
			return channelsdto.RoutePolicy{}, kernel.BadRequest(fmt.Sprintf("熔断报错关键词最多配置 %d 条", maxBlockedErrorKeywords))
		}
	}
	out.BlockedErrorKeywords = keywords
	return out, nil
}

func normalizeRouteCircuitScope(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", RouteCircuitScopeChannel:
		return RouteCircuitScopeChannel, nil
	case RouteCircuitScopeChannelModel:
		return RouteCircuitScopeChannelModel, nil
	default:
		return "", fmt.Errorf("仅支持 %s 或 %s", RouteCircuitScopeChannel, RouteCircuitScopeChannelModel)
	}
}

// DecodeStoredRoutePolicy 反序列化持久化的路由策略 JSON；反序列化失败时返回明确错误。
func DecodeStoredRoutePolicy(raw string) (channelsdto.RoutePolicy, error) {
	if strings.TrimSpace(raw) == "" {
		return DefaultRoutePolicy(), nil
	}
	var parsed channelsdto.RoutePolicy
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return channelsdto.RoutePolicy{}, fmt.Errorf("解析渠道路由策略失败: %w", err)
	}
	return NormalizeRoutePolicy(parsed)
}

// CompiledRoutePolicy 是供选路与熔断热路径无锁读取的只读编译快照。
type CompiledRoutePolicy struct {
	Policy        channelsdto.RoutePolicy
	lowerKeywords []string
}

// CompileRoutePolicy 预编译路由与熔断策略，避免请求热路径重复做字符串归一化。
func CompileRoutePolicy(policy channelsdto.RoutePolicy) *CompiledRoutePolicy {
	normalized, err := NormalizeRoutePolicy(policy)
	if err != nil {
		normalized = DefaultRoutePolicy()
	}
	lowerKeywords := make([]string, 0, len(normalized.BlockedErrorKeywords))
	for _, kw := range normalized.BlockedErrorKeywords {
		if trimmed := strings.ToLower(strings.TrimSpace(kw)); trimmed != "" {
			lowerKeywords = append(lowerKeywords, trimmed)
		}
	}
	return &CompiledRoutePolicy{
		Policy:        normalized,
		lowerKeywords: lowerKeywords,
	}
}

// MatchCircuitDecision 按当前编译策略判定渠道/模型级熔断目标与时长（不含单 Key 维度）。
func (c *CompiledRoutePolicy) MatchCircuitDecision(channelID, channelModelID string, statusCode int, errorText string, retryAfter time.Duration) (key string, duration time.Duration) {
	decision := c.MatchCircuitDecisionWithKey(channelID, channelModelID, "", statusCode, errorText, retryAfter)
	return decision.Key, decision.Duration
}

// IsAutoDisableStructuredErrorCode 判断结构化错误码是否属于明确的欠费/停用/凭证失效枚举。
// 仅严格白名单结构化码可在 400/422 等客户端错误响应中触发单 Key 自动停用，彻底阻断 C 端用户 Prompt 回显 DoS 攻击。
func IsAutoDisableStructuredErrorCode(code string) bool {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "insufficient_quota",
		"account_deactivated",
		"arrearage",
		"invalid_api_key",
		"billing_hard_limit_reached",
		"balance_not_enough":
		return true
	default:
		return false
	}
}

// ExtractUpstreamStructuredErrorCode 解析常见上游 JSON 错误体中的结构化错误码：
// 依次检查 error.code、error.type、base_resp.status_msg、顶层 code；
// 若多个字段同时存在，优先返回命中明确欠费/停用枚举的字段值，避免被外层泛化 type 掩盖。
func ExtractUpstreamStructuredErrorCode(errorText string) string {
	return extractUpstreamStructuredErrorCode(errorText)
}

func extractUpstreamStructuredErrorCode(errorText string) string {
	trimmed := strings.TrimSpace(errorText)
	if trimmed == "" {
		return ""
	}
	start := strings.IndexByte(trimmed, '{')
	end := strings.LastIndexByte(trimmed, '}')
	if start < 0 || end <= start {
		return ""
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(trimmed[start:end+1]), &payload); err != nil || payload == nil {
		return ""
	}
	candidates := make([]string, 0, 4)
	appendCandidate := func(val any) {
		switch typed := val.(type) {
		case string:
			if s := strings.ToLower(strings.TrimSpace(typed)); s != "" {
				candidates = append(candidates, s)
			}
		case float64:
			candidates = append(candidates, strings.TrimSpace(fmt.Sprintf("%.0f", typed)))
		}
	}
	if errObj, ok := payload["error"].(map[string]any); ok && errObj != nil {
		appendCandidate(errObj["code"])
		appendCandidate(errObj["type"])
	}
	if baseResp, ok := payload["base_resp"].(map[string]any); ok && baseResp != nil {
		appendCandidate(baseResp["status_msg"])
	}
	appendCandidate(payload["code"])

	first := ""
	for _, c := range candidates {
		if first == "" {
			first = c
		}
		if IsAutoDisableStructuredErrorCode(c) {
			return c
		}
	}
	return first
}

// MatchCircuitDecisionWithKey 结合单把 API Key 维度判定熔断目标、持续时长及是否自动停用失效 Key：
//   - 前置强校验 statusCode ∈ [400, 599]，客户端取消/本地解析错误绝不触发熔断或停 Key；
//   - 防 Prompt 回显误杀：仅当 statusCode == 401/403、命中结构化欠费/停用枚举码、或 statusCode == 429 && hitKeyword 时允许 ShouldAutoDisableKey=true；
//     对 statusCode == 400/422 仅自由文本命中宽泛关键词但无结构化欠费码的情况，绝不持久化 auto_disabled；
//   - 404/5xx 等与单 Key 无关的故障仍按原粒度熔断 channel_model 或 channel；
//   - 开启 passive_recovery 自动巡检时，非 429 临时限流故障延长至半开待探活保护窗口，直至探活通过主动解封。
func (c *CompiledRoutePolicy) MatchCircuitDecisionWithKey(channelID, channelModelID, channelKeyID string, statusCode int, errorText string, retryAfter time.Duration) CircuitDecision {
	if c == nil || statusCode < 400 || statusCode > 599 {
		return CircuitDecision{}
	}
	channelID = strings.TrimSpace(channelID)
	channelModelID = strings.TrimSpace(channelModelID)
	channelKeyID = strings.TrimSpace(channelKeyID)

	structuredCode := extractUpstreamStructuredErrorCode(errorText)
	hitStructuredDisable := IsAutoDisableStructuredErrorCode(structuredCode)

	matchedKeyword := ""
	if c.Policy.KeywordCircuitEnabled && len(c.lowerKeywords) > 0 && strings.TrimSpace(errorText) != "" {
		lowerErr := strings.ToLower(errorText)
		for _, kw := range c.lowerKeywords {
			if strings.Contains(lowerErr, kw) {
				matchedKeyword = kw
				break
			}
		}
	}
	hitKeyword := matchedKeyword != ""

	// 是否属于可信的欠费/账号停用信号（排除 400/422 自由文本回显用户 Prompt 触发的误杀）。
	isClientValidationStatus := statusCode == 400 || statusCode == 422
	allowAutoDisableOnError := statusCode == 401 || statusCode == 403 || hitStructuredDisable || (statusCode == 429 && hitKeyword)

	if hitStructuredDisable || (hitKeyword && !isClientValidationStatus) {
		dur := time.Duration(c.Policy.KeywordCircuitTTLSeconds) * time.Second
		if c.Policy.MonitorEnabled && c.Policy.ProbeMode == channelsdto.ChannelProbeModePassiveRecovery && dur < passiveRecoveryHoldDuration {
			dur = passiveRecoveryHoldDuration
		}
		disableCode := channelsdto.ChannelKeyDisabledCodeQuotaKeyword
		disableReason := "命中上游欠费/停用关键词: " + matchedKeyword
		if hitStructuredDisable {
			if structuredCode == "invalid_api_key" {
				disableCode = channelsdto.ChannelKeyDisabledCodeAuthInvalid
			}
			disableReason = "命中上游结构化错误码: " + structuredCode
		}
		if channelKeyID != "" && c.Policy.KeywordCircuitScope == RouteCircuitScopeChannel {
			return CircuitDecision{
				Key:                  "channel-key:" + channelKeyID,
				Duration:             dur,
				IsKeyScope:           true,
				ShouldAutoDisableKey: c.Policy.AutoDisableInvalidKey && allowAutoDisableOnError,
				AutoDisableCode:      disableCode,
				AutoDisableReason:    disableReason,
			}
		}
		if target := circuitTargetKey(c.Policy.KeywordCircuitScope, channelID, channelModelID); target != "" {
			return CircuitDecision{Key: target, Duration: dur}
		}
	}

	for _, rule := range c.Policy.StatusCodeRules {
		if statusCode < rule.StartCode || statusCode > rule.EndCode {
			continue
		}
		dur := time.Duration(rule.TTLSeconds) * time.Second
		if statusCode == 429 && retryAfter > 0 {
			maxDur := time.Duration(c.Policy.RateLimitMaxTTLSeconds) * time.Second
			if retryAfter > maxDur {
				dur = maxDur
			} else if retryAfter > dur {
				dur = retryAfter
			}
		}
		// 被动探活恢复模式下，401/403 与 5xx 故障进入半开长保护窗口，交由巡检探活确认恢复后主动解封；
		// 429 属于明确有冷却时间窗的限流，仍按 Retry-After/规则短 TTL 自动恢复。
		if c.Policy.MonitorEnabled && c.Policy.ProbeMode == channelsdto.ChannelProbeModePassiveRecovery && statusCode != 429 && dur < passiveRecoveryHoldDuration {
			dur = passiveRecoveryHoldDuration
		}
		isCredentialOrQuotaErr := statusCode == 401 || statusCode == 403 || statusCode == 429
		if channelKeyID != "" && rule.Scope == RouteCircuitScopeChannel && isCredentialOrQuotaErr {
			decision := CircuitDecision{
				Key:        "channel-key:" + channelKeyID,
				Duration:   dur,
				IsKeyScope: true,
			}
			if (statusCode == 401 || statusCode == 403) && c.Policy.AutoDisableInvalidKey {
				decision.ShouldAutoDisableKey = true
				decision.AutoDisableCode = channelsdto.ChannelKeyDisabledCodeAuthInvalid
				decision.AutoDisableReason = fmt.Sprintf("上游返回 HTTP %d 鉴权失败", statusCode)
			}
			return decision
		}
		target := circuitTargetKey(rule.Scope, channelID, channelModelID)
		if target == "" {
			return CircuitDecision{}
		}
		return CircuitDecision{Key: target, Duration: dur}
	}
	return CircuitDecision{}
}

func circuitTargetKey(scope, channelID, channelModelID string) string {
	switch scope {
	case RouteCircuitScopeChannelModel:
		if channelModelID != "" {
			return "channel-model:" + channelModelID
		}
		if channelID != "" {
			return "channel:" + channelID
		}
	default:
		if channelID != "" {
			return "channel:" + channelID
		}
		if channelModelID != "" {
			return "channel-model:" + channelModelID
		}
	}
	return ""
}
