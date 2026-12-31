package service

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	"mfncanvas/internal/platform/outbound"
)

//go:embed reference_pricing_catalog.json
var referencePricingCatalogFS embed.FS

const (
	defaultModelsDevEndpoint = "https://models.dev/api.json"
	modelsDevCacheTTL        = time.Hour
	modelsDevFailureCacheTTL = 60 * time.Second
	modelsDevFetchTimeout    = 10 * time.Second
	modelsDevMaxBodyBytes    = 10 << 20 // 10MB 响应硬顶，防内存放大
)

type builtinReferenceEntry struct {
	ID           string                           `json:"id"`
	Aliases      []string                         `json:"aliases"`
	ProviderName string                           `json:"providerName"`
	Capability   string                           `json:"capability"`
	Currency     string                           `json:"currency"`
	BillingMode  string                           `json:"billingMode"`
	Note         string                           `json:"note"`
	Tiers        []channelsdto.ReferencePriceTier `json:"tiers"`
}

type modelsDevModelEntry struct {
	ModelID             string
	ProviderName        string
	NormalizedID        string
	InputTokenCost      float64
	OutputTokenCost     float64
	CachedTokenCost     float64
	CacheWriteTokenCost float64
}

// ReferencePricingCatalog 统一管理「models.dev 实时官方 Token 基准价」与「内置多模态官方公开 SKU 目录」。
// 所有缓存与 singleflight 状态挂在结构体实例上，无包级可变状态。
type ReferencePricingCatalog struct {
	builtin  []builtinReferenceEntry
	pool     *outbound.Pool
	endpoint string
	client   *http.Client // 仅用于单测注入 httptest 客户端；生产一律走 outbound.Pool

	mu                sync.RWMutex
	modelsDev         []modelsDevModelEntry
	modelsDevAt       time.Time
	modelsDevFailedAt time.Time
	modelsDevLastErr  error
	group             singleflight.Group
}

// NewReferencePricingCatalog 解析嵌入的多模态官方基准目录并创建目录实例。
func NewReferencePricingCatalog(pool *outbound.Pool) (*ReferencePricingCatalog, error) {
	raw, err := referencePricingCatalogFS.ReadFile("reference_pricing_catalog.json")
	if err != nil {
		return nil, fmt.Errorf("读取内置官方基准价目录失败: %w", err)
	}
	var builtin []builtinReferenceEntry
	if err := json.Unmarshal(raw, &builtin); err != nil {
		return nil, fmt.Errorf("解析内置官方基准价目录失败: %w", err)
	}
	return &ReferencePricingCatalog{
		builtin:  builtin,
		pool:     pool,
		endpoint: defaultModelsDevEndpoint,
	}, nil
}

// Lookup 根据能力与模型标识查找官方参考基准成本价：
// - 文本模型优先查 models.dev 实时官方 Token 价（失败或未命中时回退内置官方基准表）；
// - 图片/视频/音频模型优先查内置多模态官方 SKU 基准表，未命中时再查 models.dev 兜底。
func (c *ReferencePricingCatalog) Lookup(ctx context.Context, query channelsdto.ReferencePricingQuery) (*channelsdto.ReferencePricingResult, error) {
	if c == nil {
		return &channelsdto.ReferencePricingResult{Matched: false, Tiers: []channelsdto.ReferencePriceTier{}}, nil
	}
	capability := NormalizeCapability(query.Capability)
	keys := collectPricingLookupKeys(query.ProviderModelKey, query.ModelKey)

	if capability == "text" {
		if entries, err := c.loadModelsDev(ctx); err == nil {
			if matched := matchModelsDevEntry(entries, keys); matched != nil {
				return buildModelsDevResult(matched), nil
			}
		} else {
			slog.Warn("fetch models.dev reference pricing failed, fallback to builtin catalog", "err", err)
		}
		if matched := matchBuiltinEntry(c.builtin, capability, keys); matched != nil {
			return buildBuiltinResult(matched), nil
		}
		return &channelsdto.ReferencePricingResult{
			Matched:    false,
			Tiers:      []channelsdto.ReferencePriceTier{},
			Candidates: c.suggestCandidates(capability),
		}, nil
	}

	if matched := matchBuiltinEntry(c.builtin, capability, keys); matched != nil {
		return buildBuiltinResult(matched), nil
	}
	if entries, err := c.loadModelsDev(ctx); err == nil {
		if matched := matchModelsDevEntry(entries, keys); matched != nil {
			return buildModelsDevResult(matched), nil
		}
	}
	return &channelsdto.ReferencePricingResult{
		Matched:    false,
		Tiers:      []channelsdto.ReferencePriceTier{},
		Candidates: c.suggestCandidates(capability),
	}, nil
}

func (c *ReferencePricingCatalog) loadModelsDev(ctx context.Context) ([]modelsDevModelEntry, error) {
	c.mu.RLock()
	if len(c.modelsDev) > 0 && time.Since(c.modelsDevAt) < modelsDevCacheTTL {
		cached := c.modelsDev
		c.mu.RUnlock()
		return cached, nil
	}
	if !c.modelsDevFailedAt.IsZero() && time.Since(c.modelsDevFailedAt) < modelsDevFailureCacheTTL && c.modelsDevLastErr != nil {
		cachedErr := c.modelsDevLastErr
		c.mu.RUnlock()
		return nil, cachedErr
	}
	c.mu.RUnlock()

	value, err, _ := c.group.Do("models-dev", func() (any, error) {
		c.mu.RLock()
		if len(c.modelsDev) > 0 && time.Since(c.modelsDevAt) < modelsDevCacheTTL {
			cached := c.modelsDev
			c.mu.RUnlock()
			return cached, nil
		}
		if !c.modelsDevFailedAt.IsZero() && time.Since(c.modelsDevFailedAt) < modelsDevFailureCacheTTL && c.modelsDevLastErr != nil {
			cachedErr := c.modelsDevLastErr
			c.mu.RUnlock()
			return nil, cachedErr
		}
		c.mu.RUnlock()

		// singleflight 共享拉取必须剥离首个调用者的取消信号，避免单请求取消连带中断并发等待者。
		parentCtx := context.Background()
		if ctx != nil {
			parentCtx = context.WithoutCancel(ctx)
		}
		fetchCtx, cancel := context.WithTimeout(parentCtx, modelsDevFetchTimeout)
		defer cancel()

		recordFailure := func(err error) (any, error) {
			c.mu.Lock()
			c.modelsDevFailedAt = time.Now()
			c.modelsDevLastErr = err
			c.mu.Unlock()
			return nil, err
		}

		endpoint := strings.TrimSpace(c.endpoint)
		if endpoint == "" {
			endpoint = defaultModelsDevEndpoint
		}
		var httpClient *http.Client
		if c.client != nil {
			httpClient = c.client
		} else {
			if _, validateErr := outbound.ValidateOutboundURL(endpoint); validateErr != nil {
				return recordFailure(validateErr)
			}
			pool := c.pool
			if pool == nil {
				pool = outbound.NewPool()
				defer pool.Close()
			}
			httpClient = pool.OutboundHTTPClient(modelsDevFetchTimeout)
		}

		req, reqErr := http.NewRequestWithContext(fetchCtx, http.MethodGet, endpoint, nil)
		if reqErr != nil {
			return recordFailure(reqErr)
		}
		req.Header.Set("Accept", "application/json")
		resp, doErr := httpClient.Do(req)
		if doErr != nil {
			return recordFailure(doErr)
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return recordFailure(fmt.Errorf("models.dev 返回状态码 %d", resp.StatusCode))
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, modelsDevMaxBodyBytes+1))
		if readErr != nil {
			return recordFailure(readErr)
		}
		if len(body) > modelsDevMaxBodyBytes {
			return recordFailure(fmt.Errorf("models.dev 响应体超过 %d 字节上限", modelsDevMaxBodyBytes))
		}
		entries, parseErr := parseModelsDevCatalogJSON(body)
		if parseErr != nil {
			return recordFailure(parseErr)
		}
		c.mu.Lock()
		c.modelsDev = entries
		c.modelsDevAt = time.Now()
		c.modelsDevFailedAt = time.Time{}
		c.modelsDevLastErr = nil
		c.mu.Unlock()
		return entries, nil
	})
	if err != nil {
		return nil, err
	}
	return value.([]modelsDevModelEntry), nil
}

func parseModelsDevCatalogJSON(raw []byte) ([]modelsDevModelEntry, error) {
	var providers map[string]struct {
		Name   string `json:"name"`
		Models map[string]struct {
			ID   string `json:"id"`
			Cost struct {
				Input      float64 `json:"input"`
				Output     float64 `json:"output"`
				CacheRead  float64 `json:"cache_read"`
				CacheWrite float64 `json:"cache_write"`
			} `json:"cost"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &providers); err != nil {
		return nil, fmt.Errorf("解析 models.dev JSON 失败: %w", err)
	}
	entries := make([]modelsDevModelEntry, 0, 256)
	for providerKey, provider := range providers {
		providerName := strings.TrimSpace(provider.Name)
		if providerName == "" {
			providerName = providerKey
		}
		for modelKey, item := range provider.Models {
			if item.Cost.Input <= 0 && item.Cost.Output <= 0 {
				continue
			}
			id := strings.TrimSpace(item.ID)
			if id == "" {
				id = strings.TrimSpace(modelKey)
			}
			entries = append(entries, modelsDevModelEntry{
				ModelID:             id,
				ProviderName:        providerName,
				NormalizedID:        normalizePricingModelKey(id),
				InputTokenCost:      item.Cost.Input,
				OutputTokenCost:     item.Cost.Output,
				CachedTokenCost:     item.Cost.CacheRead,
				CacheWriteTokenCost: item.Cost.CacheWrite,
			})
		}
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].NormalizedID != entries[j].NormalizedID {
			return entries[i].NormalizedID < entries[j].NormalizedID
		}
		return entries[i].ProviderName < entries[j].ProviderName
	})
	return entries, nil
}

func collectPricingLookupKeys(values ...string) []string {
	seen := make(map[string]bool, len(values)*2)
	keys := make([]string, 0, len(values)*2)
	for _, raw := range values {
		norm := normalizePricingModelKey(raw)
		if norm == "" {
			continue
		}
		if !seen[norm] {
			seen[norm] = true
			keys = append(keys, norm)
		}
		// 剥离 "provider/" 前缀（如 "openai/gpt-4.1" -> "gpt-4.1"）
		if idx := strings.LastIndex(norm, "/"); idx >= 0 && idx+1 < len(norm) {
			tail := norm[idx+1:]
			if !seen[tail] {
				seen[tail] = true
				keys = append(keys, tail)
			}
		}
	}
	return keys
}

func normalizePricingModelKey(raw string) string {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	trimmed = strings.TrimPrefix(trimmed, "models/")
	return trimmed
}

func matchModelsDevEntry(entries []modelsDevModelEntry, keys []string) *modelsDevModelEntry {
	if len(entries) == 0 || len(keys) == 0 {
		return nil
	}
	// 1. 精确匹配
	for _, key := range keys {
		for i := range entries {
			if entries[i].NormalizedID == key {
				return &entries[i]
			}
		}
	}
	// 2. 前缀包含匹配（优先匹配更长的规范标识，如 gpt-4.1-mini 优先于 gpt-4.1）
	var best *modelsDevModelEntry
	bestScore := 0
	for _, key := range keys {
		for i := range entries {
			cand := entries[i].NormalizedID
			if strings.HasPrefix(key, cand) || strings.HasPrefix(cand, key) {
				score := len(cand)
				if score > bestScore {
					bestScore = score
					best = &entries[i]
				}
			}
		}
	}
	return best
}

func matchBuiltinEntry(entries []builtinReferenceEntry, capability string, keys []string) *builtinReferenceEntry {
	if len(entries) == 0 || len(keys) == 0 {
		return nil
	}
	var best *builtinReferenceEntry
	bestScore := 0
	for i := range entries {
		entry := &entries[i]
		if capability != "" && NormalizeCapability(entry.Capability) != capability {
			continue
		}
		candidates := append([]string{entry.ID}, entry.Aliases...)
		for _, alias := range candidates {
			normAlias := normalizePricingModelKey(alias)
			if normAlias == "" {
				continue
			}
			for _, key := range keys {
				if key == normAlias {
					return entry
				}
				if strings.Contains(key, normAlias) || strings.Contains(normAlias, key) {
					score := len(normAlias)
					if score > bestScore {
						bestScore = score
						best = entry
					}
				}
			}
		}
	}
	return best
}

func buildModelsDevResult(entry *modelsDevModelEntry) *channelsdto.ReferencePricingResult {
	return &channelsdto.ReferencePricingResult{
		Matched:        true,
		Source:         "models_dev",
		SourceLabel:    "models.dev 官方实时基准价",
		MatchedModelID: entry.ModelID,
		ProviderName:   entry.ProviderName,
		Currency:       "USD",
		BillingMode:    "per_token",
		Note:           "单位：USD / 1M Tokens，来源 models.dev 公开价格表",
		Tiers: []channelsdto.ReferencePriceTier{
			{
				Name:                "Token 计费",
				Selector:            map[string]string{},
				BillingMode:         "per_token",
				Currency:            "USD",
				InputTokenCost:      entry.InputTokenCost,
				OutputTokenCost:     entry.OutputTokenCost,
				CachedTokenCost:     entry.CachedTokenCost,
				CacheWriteTokenCost: entry.CacheWriteTokenCost,
			},
		},
	}
}

func buildBuiltinResult(entry *builtinReferenceEntry) *channelsdto.ReferencePricingResult {
	tiers := make([]channelsdto.ReferencePriceTier, len(entry.Tiers))
	copy(tiers, entry.Tiers)
	return &channelsdto.ReferencePricingResult{
		Matched:        true,
		Source:         "builtin_official",
		SourceLabel:    "内置官方公开 SKU 基准价",
		MatchedModelID: entry.ID,
		ProviderName:   entry.ProviderName,
		Currency:       entry.Currency,
		BillingMode:    entry.BillingMode,
		Note:           entry.Note,
		Tiers:          tiers,
	}
}

func (c *ReferencePricingCatalog) suggestCandidates(capability string) []channelsdto.ReferencePricingCandidate {
	out := make([]channelsdto.ReferencePricingCandidate, 0, 8)
	for _, entry := range c.builtin {
		if capability != "" && NormalizeCapability(entry.Capability) != capability {
			continue
		}
		out = append(out, channelsdto.ReferencePricingCandidate{
			ModelID:      entry.ID,
			ProviderName: entry.ProviderName,
			Capability:   entry.Capability,
			Currency:     entry.Currency,
			Source:       "builtin_official",
		})
		if len(out) >= 8 {
			break
		}
	}
	return out
}
