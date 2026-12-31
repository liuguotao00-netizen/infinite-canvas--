package service

import (
	"context"
	cryptorand "crypto/rand"
	"encoding/binary"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
)

// KeySelectOptions 控制单渠道多 Key 池的运行时选 Key 行为。
type KeySelectOptions struct {
	// PinnedKeyID 非空时严格锁定该 Key（用于已提交异步任务的轮询、取消与视频样片升成片）。
	PinnedKeyID string
	// ExcludeKeyIDs 排除本次请求已尝试失败的 Key（用于同渠道内无感换 Key 重试）。
	ExcludeKeyIDs []string
	// PreferredKeyID 会话亲和优先命中的 Key ID（不健康时自动回退池内其他健康 Key）。
	PreferredKeyID string
	// AffinityKey 会话亲和键（如 PromptCacheKey）；若未显式传入 PreferredKeyID，由应用层按亲和缓存自动反查。
	AffinityKey string
}

// KeySelector 维护分渠道无锁原子轮询游标，作为实例注入避免包级可变全局状态。
type KeySelector struct {
	cursors sync.Map // map[channelID]*atomic.Uint64
	metrics *observability.Metrics
}

// NewKeySelector 创建渠道多 Key 选择器实例。
func NewKeySelector() *KeySelector {
	return &KeySelector{}
}

// SetMetrics 注入观测指标实例，用于上报密钥池枯竭（pool_exhausted）等运行时事件。
func (s *KeySelector) SetMetrics(metrics *observability.Metrics) {
	if s == nil {
		return
	}
	s.metrics = metrics
}

func (s *KeySelector) resolveMetrics(breaker *RouteCircuitBreaker) *observability.Metrics {
	if s != nil && s.metrics != nil {
		return s.metrics
	}
	if breaker != nil {
		return breaker.Metrics()
	}
	return nil
}

func (s *KeySelector) nextIndex(channelID string, n int) int {
	if n <= 1 {
		return 0
	}
	if s == nil {
		return cryptoRandIntn(n)
	}
	val, _ := s.cursors.LoadOrStore(channelID, &atomic.Uint64{})
	counter := val.(*atomic.Uint64)
	seq := counter.Add(1) - 1
	return int(seq % uint64(n))
}

func cryptoRandIntn(n int) int {
	if n <= 1 {
		return 0
	}
	var buf [8]byte
	if _, err := cryptorand.Read(buf[:]); err != nil {
		return int(time.Now().UnixNano() % int64(n))
	}
	return int(binary.LittleEndian.Uint64(buf[:]) % uint64(n))
}

// SelectExecutionKey 在未解密的渠道密钥元数据（channel.Keys）上完成目标 Key ID 选路，并投影到 ChannelRuntime：
//   - 无密钥渠道（如免密钥本地服务或仅 Comfy Bridge 渠道）直接返回运行时投影；
//   - 携带 PinnedKeyID 时精确匹配原 Key（即使处于临时冷却也放行，保证在途异步任务正常轮询/取消）；
//   - 普通派发仅从 status=active 且未熔断、未被排除的 Key 元数据中按亲和/轮询/随机选取；
//   - 若目标 Key 在元数据中未携带明文 APIKey，由应用层 AcquireChannelRuntime 按需单把解密填入，杜绝整池解密。
func (s *KeySelector) SelectExecutionKey(ctx context.Context, channel channelsdto.ModelChannel, opts KeySelectOptions, breaker *RouteCircuitBreaker) (channelsdto.ChannelRuntime, error) {
	rt := RuntimeChannelFromModel(channel)
	keys := channel.Keys
	if len(keys) == 0 {
		// 免密钥渠道或单测内存构造的直传 APIKey 保持直接放行。
		return rt, nil
	}

	pinnedID := strings.TrimSpace(opts.PinnedKeyID)
	if pinnedID != "" {
		for _, k := range keys {
			if k.ID == pinnedID {
				rt.APIKey = k.APIKey
				rt.SelectedKeyID = k.ID
				rt.SelectedKeyMasked = k.MaskedKey
				return rt, nil
			}
		}
		return channelsdto.ChannelRuntime{}, kernel.BadRequest("任务绑定的渠道 API Key 已被删除，无法继续原上游请求")
	}

	excluded := make(map[string]bool, len(opts.ExcludeKeyIDs))
	for _, id := range opts.ExcludeKeyIDs {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			excluded[trimmed] = true
		}
	}

	healthy := make([]channelsdto.ChannelAPIKey, 0, len(keys))
	for _, k := range keys {
		if k.Status != channelsdto.ChannelKeyStatusActive || strings.TrimSpace(k.ID) == "" {
			continue
		}
		if excluded[k.ID] {
			continue
		}
		if breaker != nil && breaker.IsKeyBlocked(ctx, k.ID) {
			continue
		}
		healthy = append(healthy, k)
	}
	if len(healthy) == 0 {
		if m := s.resolveMetrics(breaker); m != nil {
			m.IncChannelKeyEvent("pool_exhausted")
		}
		return channelsdto.ChannelRuntime{}, kernel.NewBusinessError(kernel.ReasonUnavailable, "当前渠道暂无可用 API Key（可能均处于熔断或停用状态）")
	}

	if preferred := strings.TrimSpace(opts.PreferredKeyID); preferred != "" {
		for _, k := range healthy {
			if k.ID == preferred {
				rt.APIKey = k.APIKey
				rt.SelectedKeyID = k.ID
				rt.SelectedKeyMasked = k.MaskedKey
				return rt, nil
			}
		}
	}

	var picked channelsdto.ChannelAPIKey
	switch strings.ToLower(strings.TrimSpace(channel.KeySelectionMode)) {
	case channelsdto.KeySelectionModeRandom:
		picked = healthy[cryptoRandIntn(len(healthy))]
	default:
		picked = healthy[s.nextIndex(channel.ID, len(healthy))]
	}
	rt.APIKey = picked.APIKey
	rt.SelectedKeyID = picked.ID
	rt.SelectedKeyMasked = picked.MaskedKey
	return rt, nil
}

// SanitizeSecretFromText 从诊断与报错文本中擦除明文密钥，严防凭据泄漏到日志或数据库。
func SanitizeSecretFromText(raw string, secrets ...string) string {
	out := strings.TrimSpace(raw)
	if out == "" {
		return ""
	}
	for _, sec := range secrets {
		s := strings.TrimSpace(sec)
		if len(s) < 6 {
			continue
		}
		out = strings.ReplaceAll(out, s, "[REDACTED]")
	}
	return out
}

// ToAdminChannelKeyViews 将渠道密钥池转换为脱敏管理视图并附加实时熔断冷却剩余秒数。
func ToAdminChannelKeyViews(ctx context.Context, keys []channelsdto.ChannelAPIKey, breaker *RouteCircuitBreaker) []channelsdto.AdminChannelKeyView {
	views := make([]channelsdto.AdminChannelKeyView, 0, len(keys))
	for _, k := range keys {
		cooling := int64(0)
		if breaker != nil && k.Status == channelsdto.ChannelKeyStatusActive {
			cooling = breaker.KeyCoolingRemainingSeconds(ctx, k.ID)
		}
		views = append(views, channelsdto.AdminChannelKeyView{
			ID:                      k.ID,
			ChannelID:               k.ChannelID,
			Name:                    k.Name,
			MaskedKey:               k.MaskedKey,
			Status:                  k.Status,
			DisabledCode:            k.DisabledCode,
			DisabledReason:          k.DisabledReason,
			DisabledAt:              k.DisabledAt,
			CoolingRemainingSeconds: cooling,
			LastCheckedAt:           k.LastCheckedAt,
			LastProbeOK:             k.LastProbeOK,
			LastProbeLatencyMs:      k.LastProbeLatencyMs,
			LastError:               k.LastError,
			SortOrder:               k.SortOrder,
			CreatedAt:               k.CreatedAt,
			UpdatedAt:               k.UpdatedAt,
		})
	}
	return views
}

// SummarizeChannelKeyPool 汇总单渠道密钥池健康数量。
func SummarizeChannelKeyPool(ctx context.Context, channel channelsdto.ModelChannel, breaker *RouteCircuitBreaker) channelsdto.ChannelKeyPoolSummary {
	summary := channelsdto.ChannelKeyPoolSummary{
		TotalKeys: len(channel.Keys),
	}
	if len(channel.Keys) == 0 {
		return summary
	}
	for _, k := range channel.Keys {
		switch k.Status {
		case channelsdto.ChannelKeyStatusActive:
			summary.ActiveKeys++
			if breaker != nil && breaker.IsKeyBlocked(ctx, k.ID) {
				summary.CoolingKeys++
			} else {
				summary.HealthyKeys++
			}
		case channelsdto.ChannelKeyStatusAutoDisabled:
			summary.AutoDisabledKeys++
		default:
			summary.DisabledKeys++
		}
		if k.LastCheckedAt != nil && (summary.LastCheckedAt == nil || k.LastCheckedAt.After(*summary.LastCheckedAt)) {
			ts := *k.LastCheckedAt
			summary.LastCheckedAt = &ts
		}
	}
	return summary
}

// NormalizeKeySelectionMode 规范化多 Key 池分发模式（默认 round_robin）。
func NormalizeKeySelectionMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case channelsdto.KeySelectionModeRandom:
		return channelsdto.KeySelectionModeRandom
	default:
		return channelsdto.KeySelectionModeRoundRobin
	}
}
