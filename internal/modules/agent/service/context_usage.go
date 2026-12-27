package service

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"sync"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

// 七类上下文 Token 分类固定顺序；展示、校准平局与投影排序都依赖该顺序。
const (
	ContextCategorySystemPrompt  = "system_prompt"
	ContextCategorySkills        = "skills"
	ContextCategoryTools         = "tools"
	ContextCategoryConversation  = "conversation"
	ContextCategoryCanvasContext = "canvas_context"
	ContextCategoryMemory        = "memory"
	ContextCategoryOther         = "other"
)

// ContextUsageCategoryOrder 是唯一七类白名单顺序；返回副本避免调用方修改固定规则。
func ContextUsageCategoryOrder() []string {
	return []string{
		ContextCategorySystemPrompt,
		ContextCategorySkills,
		ContextCategoryTools,
		ContextCategoryConversation,
		ContextCategoryCanvasContext,
		ContextCategoryMemory,
		ContextCategoryOther,
	}
}

func isContextUsageCategory(key string) bool {
	for _, item := range ContextUsageCategoryOrder() {
		if item == key {
			return true
		}
	}
	return false
}

func contextCategoryRank(key string) int {
	for index, item := range ContextUsageCategoryOrder() {
		if item == key {
			return index
		}
	}
	return len(ContextUsageCategoryOrder())
}

// TokenCount 是一次文本计数结果；Available=false 表示该片段无法可靠计数。
type TokenCount struct {
	Tokens    float64
	Method    string
	Available bool
}

// TokenCounter 是 Agent 纯规则消费侧的最小计数器接口，由装配注入，可替换为离线分词器或确定性测试实现。
type TokenCounter interface {
	CountText(text string) TokenCount
}

// HeuristicTokenCounter 是未匹配已验证分词器时的确定性 Unicode 估算：
// CJK 字符按 0.75、其他字符按 0.25 加权，按类别汇总后再取整。
type HeuristicTokenCounter struct{}

func isCJKTokenRune(r rune) bool {
	switch {
	case r >= 0x1100 && r <= 0x11FF,
		r >= 0x2E80 && r <= 0xA4CF,
		r >= 0xAC00 && r <= 0xD7AF,
		r >= 0xF900 && r <= 0xFAFF,
		r >= 0xFE30 && r <= 0xFE4F,
		r >= 0xFF00 && r <= 0xFFEF,
		r >= 0x20000 && r <= 0x2FA1F:
		return true
	default:
		return false
	}
}

func (HeuristicTokenCounter) CountText(text string) TokenCount {
	if text == "" {
		return TokenCount{Tokens: 0, Method: "heuristic", Available: true}
	}
	var total float64
	for _, r := range text {
		if isCJKTokenRune(r) {
			total += 0.75
		} else {
			total += 0.25
		}
	}
	return TokenCount{Tokens: total, Method: "heuristic", Available: true}
}

// TokenCountCache 是单 Run 生命周期内的不可变片段计数缓存：只保存内容哈希与数字，不保存原文；
// 键包含模型/路由编码，策略、Schema、路由或压缩改变文本时自然产生新键，结束/取消/失租后由应用层释放。
type TokenCountCache struct {
	mu      sync.Mutex
	entries map[string]TokenCount
	limit   int
}

func NewTokenCountCache(limit int) *TokenCountCache {
	if limit <= 0 {
		limit = 512
	}
	return &TokenCountCache{entries: map[string]TokenCount{}, limit: limit}
}

func (c *TokenCountCache) Wrap(counter TokenCounter, modelKey string) TokenCounter {
	if counter == nil {
		counter = HeuristicTokenCounter{}
	}
	return cachedTokenCounter{base: counter, cache: c, modelKey: modelKey}
}

type cachedTokenCounter struct {
	base     TokenCounter
	cache    *TokenCountCache
	modelKey string
}

func (c cachedTokenCounter) CountText(text string) TokenCount {
	if c.cache == nil {
		return c.base.CountText(text)
	}
	sum := sha256.Sum256([]byte(text))
	key := c.modelKey + "\x00" + hex.EncodeToString(sum[:])
	c.cache.mu.Lock()
	if existing, ok := c.cache.entries[key]; ok {
		c.cache.mu.Unlock()
		return existing
	}
	c.cache.mu.Unlock()
	count := c.base.CountText(text)
	c.cache.mu.Lock()
	if len(c.cache.entries) < c.cache.limit {
		c.cache.entries[key] = count
	}
	c.cache.mu.Unlock()
	return count
}

// ContextMediaPart 只接收明确元数据；禁止使用 Base64 长度反推媒体 Token。
type ContextMediaPart struct {
	Kind        string
	Width       int
	Height      int
	Bytes       int64
	HasMetadata bool
}

// ContextSection 是一次最终输入中的互斥片段；相同文字真实发送两次时分别计。
type ContextSection struct {
	Category string
	Text     string
	Media    []ContextMediaPart
}

// ContextUsageEstimate 是未校准的网关初估结果。
type ContextUsageEstimate struct {
	Tokens     int64
	Breakdown  []agentdto.ContextBreakdownEntry
	Method     string
	Available  bool
	RawWeights map[string]float64
}

// EstimateImageTokens 使用固定的离散分块规则估算图片 Token；缺少宽高时不可信。
func EstimateImageTokens(width, height int) (int64, bool) {
	if width <= 0 || height <= 0 {
		return 0, false
	}
	tilesX := (width + 511) / 512
	tilesY := (height + 511) / 512
	if tilesX <= 0 {
		tilesX = 1
	}
	if tilesY <= 0 {
		tilesY = 1
	}
	return int64(85 + 170*tilesX*tilesY), true
}

func estimateMediaPart(part ContextMediaPart) (float64, bool) {
	if !part.HasMetadata {
		return 0, false
	}
	switch part.Kind {
	case "image":
		tokens, ok := EstimateImageTokens(part.Width, part.Height)
		return float64(tokens), ok
	default:
		return 0, false
	}
}

// EstimateContextUsage 按七类互斥计量并汇总；任一片段无法可靠计数时不给出不可信分项。
func EstimateContextUsage(sections []ContextSection, counter TokenCounter) ContextUsageEstimate {
	if counter == nil {
		counter = HeuristicTokenCounter{}
	}
	weights := make(map[string]float64, len(ContextUsageCategoryOrder()))
	method := "heuristic"
	available := true
	for _, section := range sections {
		category := section.Category
		if !isContextUsageCategory(category) {
			category = ContextCategoryOther
		}
		if section.Text != "" {
			count := counter.CountText(section.Text)
			if !count.Available {
				available = false
			}
			if count.Method != "" {
				method = count.Method
			}
			weights[category] += count.Tokens
		}
		for _, media := range section.Media {
			tokens, ok := estimateMediaPart(media)
			if !ok {
				available = false
				continue
			}
			// 媒体块属于实际发送的附件输入，即使来自对话消息也归画布与引用素材。
			weights[ContextCategoryCanvasContext] += tokens
		}
	}
	if !available {
		return ContextUsageEstimate{Method: method, Available: false}
	}
	breakdown := make([]agentdto.ContextBreakdownEntry, 0, len(ContextUsageCategoryOrder()))
	var total int64
	for _, category := range ContextUsageCategoryOrder() {
		value := weights[category]
		rounded := int64(math.Round(value))
		if rounded < 0 {
			rounded = 0
		}
		total += rounded
		if rounded > 0 {
			breakdown = append(breakdown, agentdto.ContextBreakdownEntry{Key: category, Tokens: rounded})
		}
	}
	if len(breakdown) == 0 {
		breakdown = nil
	}
	return ContextUsageEstimate{Tokens: total, Breakdown: breakdown, Method: method, Available: true, RawWeights: weights}
}

// CalibrateContextBreakdown 用供应商实报输入总量校准分类：
// 分类和不足时差额并入 other；过大时按比例缩小并用最大余数法取整，平局按七类固定顺序。
func CalibrateContextBreakdown(breakdown []agentdto.ContextBreakdownEntry, target int64) ([]agentdto.ContextBreakdownEntry, error) {
	if target < 0 {
		return nil, errors.New("目标 Token 总量不能为负")
	}
	weights := map[string]int64{}
	var sum int64
	for _, entry := range breakdown {
		if !isContextUsageCategory(entry.Key) || entry.Tokens < 0 {
			return nil, errors.New("分类 Token 明细无效")
		}
		if _, exists := weights[entry.Key]; exists {
			return nil, errors.New("分类 Token 明细重复")
		}
		weights[entry.Key] = entry.Tokens
		sum += entry.Tokens
	}
	if sum == 0 {
		if target == 0 {
			return nil, nil
		}
		return []agentdto.ContextBreakdownEntry{{Key: ContextCategoryOther, Tokens: target}}, nil
	}
	if sum < target {
		weights[ContextCategoryOther] += target - sum
	} else if sum > target {
		if target == 0 {
			return nil, nil
		}
		type remainderItem struct {
			key       string
			base      int64
			remainder int64
			rank      int
		}
		items := make([]remainderItem, 0, len(weights))
		var assigned int64
		for key, value := range weights {
			product := value * target
			base := product / sum
			rem := product % sum
			assigned += base
			items = append(items, remainderItem{key: key, base: base, remainder: rem, rank: contextCategoryRank(key)})
		}
		left := target - assigned
		sort.Slice(items, func(i, j int) bool {
			if items[i].remainder != items[j].remainder {
				return items[i].remainder > items[j].remainder
			}
			return items[i].rank < items[j].rank
		})
		for index := 0; index < len(items) && left > 0; index++ {
			items[index].base++
			left--
		}
		for _, item := range items {
			weights[item.key] = item.base
		}
	}
	out := make([]agentdto.ContextBreakdownEntry, 0, len(weights))
	for _, category := range ContextUsageCategoryOrder() {
		if tokens, ok := weights[category]; ok && tokens > 0 {
			out = append(out, agentdto.ContextBreakdownEntry{Key: category, Tokens: tokens})
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// ComputeContextInputBudget 是唯一的展示用输入预算规则：
// 额外开销为窗口的 4% 向下取整并限制到 4000–32000；预算 = 窗口 - 实际输出限制 - 开销。
func ComputeContextInputBudget(contextWindow, maxOutputTokens int64) (int64, bool) {
	if contextWindow <= 0 || maxOutputTokens <= 0 || maxOutputTokens >= contextWindow {
		return 0, false
	}
	overhead := contextWindow * 4 / 100
	if overhead < 4000 {
		overhead = 4000
	}
	if overhead > 32000 {
		overhead = 32000
	}
	budget := contextWindow - maxOutputTokens - overhead
	if budget <= 0 {
		return 0, false
	}
	return budget, true
}

func positiveInt64Ptr(value int64) *int64 {
	if value <= 0 {
		return nil
	}
	copyValue := value
	return &copyValue
}

func nonNegativeInt64Ptr(value int64) *int64 {
	if value < 0 {
		return nil
	}
	copyValue := value
	return &copyValue
}

// NewModelInputAvailable 构造模型输入有效快照载荷；窗口/限制不明确时保持 nil 以 omission 表达未知。
func NewModelInputAvailable(step, attempt int, source string, tokens int64, breakdown []agentdto.ContextBreakdownEntry, contextWindow, maxOutputTokens, inputBudget int64) agentdto.ContextUsagePayload {
	payload := agentdto.ContextUsagePayload{
		SchemaVersion:   agentdto.ContextUsageSchemaVersion,
		Scope:           agentdto.ContextUsageScopeModelInput,
		State:           agentdto.ContextUsageStateAvailable,
		Source:          source,
		Step:            step,
		Attempt:         attempt,
		Tokens:          nonNegativeInt64Ptr(tokens),
		Breakdown:       normalizeBreakdownOrder(breakdown),
		ContextWindow:   positiveInt64Ptr(contextWindow),
		MaxOutputTokens: positiveInt64Ptr(maxOutputTokens),
		InputBudget:     positiveInt64Ptr(inputBudget),
	}
	return payload
}

// NewSessionAvailable 构造 Pi 会话估算快照载荷；禁止携带模型步号、预算或分类。
func NewSessionAvailable(tokens int64, contextWindow int64) agentdto.ContextUsagePayload {
	return agentdto.ContextUsagePayload{
		SchemaVersion: agentdto.ContextUsageSchemaVersion,
		Scope:         agentdto.ContextUsageScopeSession,
		State:         agentdto.ContextUsageStateAvailable,
		Source:        agentdto.ContextUsageSourcePiEstimate,
		Tokens:        nonNegativeInt64Ptr(tokens),
		ContextWindow: positiveInt64Ptr(contextWindow),
	}
}

// NewModelInputInvalidated 构造模型输入失效载荷。
func NewModelInputInvalidated(step, attempt int, reason string) agentdto.ContextUsagePayload {
	return agentdto.ContextUsagePayload{
		SchemaVersion: agentdto.ContextUsageSchemaVersion,
		Scope:         agentdto.ContextUsageScopeModelInput,
		State:         agentdto.ContextUsageStateInvalidated,
		Step:          step,
		Attempt:       attempt,
		Reason:        reason,
	}
}

// NewSessionInvalidated 构造会话估算失效载荷。
func NewSessionInvalidated(reason string) agentdto.ContextUsagePayload {
	return agentdto.ContextUsagePayload{
		SchemaVersion: agentdto.ContextUsageSchemaVersion,
		Scope:         agentdto.ContextUsageScopeSession,
		State:         agentdto.ContextUsageStateInvalidated,
		Reason:        reason,
	}
}

func normalizeBreakdownOrder(entries []agentdto.ContextBreakdownEntry) []agentdto.ContextBreakdownEntry {
	if len(entries) == 0 {
		return nil
	}
	out := make([]agentdto.ContextBreakdownEntry, len(entries))
	copy(out, entries)
	sort.SliceStable(out, func(i, j int) bool {
		return contextCategoryRank(out[i].Key) < contextCategoryRank(out[j].Key)
	})
	return out
}

// ValidateContextUsagePayload 严格校验双范围、状态、必填与禁止字段以及分类合计。
func ValidateContextUsagePayload(payload agentdto.ContextUsagePayload) error {
	if payload.SchemaVersion != agentdto.ContextUsageSchemaVersion {
		return fmt.Errorf("context_usage.schemaVersion 必须为 %d", agentdto.ContextUsageSchemaVersion)
	}
	switch payload.Scope {
	case agentdto.ContextUsageScopeModelInput:
		return validateModelInputContextUsage(payload)
	case agentdto.ContextUsageScopeSession:
		return validateSessionContextUsage(payload)
	default:
		return errors.New("context_usage.scope 无效")
	}
}

func validateModelInputContextUsage(payload agentdto.ContextUsagePayload) error {
	if payload.Step <= 0 || payload.Attempt <= 0 {
		return errors.New("model_input 必须携带正整数 step/attempt")
	}
	switch payload.State {
	case agentdto.ContextUsageStateAvailable:
		if payload.Reason != "" {
			return errors.New("model_input available 禁止携带 reason")
		}
		if payload.Source != agentdto.ContextUsageSourceGatewayEstimate && payload.Source != agentdto.ContextUsageSourceProviderInput {
			return errors.New("model_input available.source 无效")
		}
		if payload.Tokens == nil || *payload.Tokens < 0 {
			return errors.New("model_input available 必须携带非负 tokens")
		}
		for _, value := range []*int64{payload.ContextWindow, payload.MaxOutputTokens, payload.InputBudget} {
			if value != nil && *value <= 0 {
				return errors.New("model_input 窗口、输出限制与预算必须为正整数")
			}
		}
		if payload.Breakdown != nil {
			if len(payload.Breakdown) < 1 || len(payload.Breakdown) > len(ContextUsageCategoryOrder()) {
				return errors.New("model_input breakdown 数量必须在 1–7 之间")
			}
			seen := map[string]bool{}
			var sum int64
			for _, entry := range payload.Breakdown {
				if !isContextUsageCategory(entry.Key) {
					return errors.New("model_input breakdown 含未知分类")
				}
				if seen[entry.Key] {
					return errors.New("model_input breakdown 分类重复")
				}
				if entry.Tokens < 0 {
					return errors.New("model_input breakdown Token 不能为负")
				}
				seen[entry.Key] = true
				sum += entry.Tokens
			}
			if sum != *payload.Tokens {
				return errors.New("model_input breakdown 合计必须等于 tokens")
			}
		}
		return nil
	case agentdto.ContextUsageStateInvalidated:
		if payload.Reason != contextInvalidatedCompacted && payload.Reason != contextInvalidatedRetry &&
			payload.Reason != contextInvalidatedRouteChanged && payload.Reason != contextInvalidatedCancelled &&
			payload.Reason != contextInvalidatedSubmissionFailed {
			return errors.New("model_input invalidated.reason 无效")
		}
		if payload.Source != "" || payload.Tokens != nil || payload.ContextWindow != nil || payload.MaxOutputTokens != nil || payload.InputBudget != nil || len(payload.Breakdown) > 0 {
			return errors.New("model_input invalidated 禁止携带来源、用量、预算或明细")
		}
		return nil
	default:
		return errors.New("context_usage.state 无效")
	}
}

func validateSessionContextUsage(payload agentdto.ContextUsagePayload) error {
	if payload.Step != 0 || payload.Attempt != 0 || payload.MaxOutputTokens != nil || payload.InputBudget != nil || len(payload.Breakdown) > 0 {
		return errors.New("session 禁止携带 step/attempt/breakdown/maxOutputTokens/inputBudget")
	}
	switch payload.State {
	case agentdto.ContextUsageStateAvailable:
		if payload.Source != agentdto.ContextUsageSourcePiEstimate {
			return errors.New("session available.source 必须为 pi_estimate")
		}
		if payload.Tokens == nil || *payload.Tokens < 0 {
			return errors.New("session available 必须携带非负 tokens")
		}
		if payload.ContextWindow != nil && *payload.ContextWindow <= 0 {
			return errors.New("session contextWindow 必须为正整数")
		}
		if payload.Reason != "" {
			return errors.New("session available 禁止携带 reason")
		}
		return nil
	case agentdto.ContextUsageStateInvalidated:
		if payload.Reason != contextInvalidatedCompacted && payload.Reason != contextInvalidatedCancelled {
			return errors.New("session invalidated.reason 无效")
		}
		if payload.Source != "" || payload.Tokens != nil || payload.ContextWindow != nil {
			return errors.New("session invalidated 禁止携带来源、用量或预算")
		}
		return nil
	default:
		return errors.New("context_usage.state 无效")
	}
}

const (
	contextInvalidatedCompacted        = "compacted"
	contextInvalidatedRetry            = "retry"
	contextInvalidatedRouteChanged     = "route_changed"
	contextInvalidatedCancelled        = "cancelled"
	contextInvalidatedSubmissionFailed = "submission_failed"
)

// DecodeStrictContextUsagePayload 严格解码 Pi/Bridge 用量信号：拒绝未知字段、小数、负数、溢出与缺失必填。
func DecodeStrictContextUsagePayload(data []byte) (agentdto.ContextUsagePayload, error) {
	type wirePayload struct {
		SchemaVersion   *int64                           `json:"schemaVersion"`
		Scope           string                           `json:"scope"`
		State           string                           `json:"state"`
		Source          string                           `json:"source,omitempty"`
		Step            int                              `json:"step,omitempty"`
		Attempt         int                              `json:"attempt,omitempty"`
		Tokens          *int64                           `json:"tokens,omitempty"`
		ContextWindow   *int64                           `json:"contextWindow,omitempty"`
		MaxOutputTokens *int64                           `json:"maxOutputTokens,omitempty"`
		InputBudget     *int64                           `json:"inputBudget,omitempty"`
		Breakdown       []agentdto.ContextBreakdownEntry `json:"breakdown,omitempty"`
		Reason          string                           `json:"reason,omitempty"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var wire wirePayload
	if err := decoder.Decode(&wire); err != nil {
		return agentdto.ContextUsagePayload{}, fmt.Errorf("context_usage 载荷无效：%w", err)
	}
	if decoder.More() {
		return agentdto.ContextUsagePayload{}, errors.New("context_usage 载荷包含多余内容")
	}
	if wire.SchemaVersion == nil {
		return agentdto.ContextUsagePayload{}, errors.New("context_usage 缺少 schemaVersion")
	}
	payload := agentdto.ContextUsagePayload{
		SchemaVersion:   int(*wire.SchemaVersion),
		Scope:           wire.Scope,
		State:           wire.State,
		Source:          wire.Source,
		Step:            wire.Step,
		Attempt:         wire.Attempt,
		Tokens:          wire.Tokens,
		ContextWindow:   wire.ContextWindow,
		MaxOutputTokens: wire.MaxOutputTokens,
		InputBudget:     wire.InputBudget,
		Breakdown:       wire.Breakdown,
		Reason:          wire.Reason,
	}
	if err := ValidateContextUsagePayload(payload); err != nil {
		return agentdto.ContextUsagePayload{}, err
	}
	return payload, nil
}
