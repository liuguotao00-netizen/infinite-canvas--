// GenerationPolicyHolder 维护生成前置安全审核与参考图压缩策略的无锁只读快照（atomic.Pointer）与 Redis 多副本同步：
//   - 热路径（enforceTaskInputModeration / enforceDirectTextModeration / hydrateProviderMedia）O(1) 无锁直读，0 次 PG 查询、0 次重复解密；
//   - 保存路径在单一事务内完成 FOR UPDATE 校验、密钥加密、持久化与 TargetTypeGatewayPolicy 审计，提交后刷新本机快照并广播 Redis Pub/Sub。

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"gorm.io/gorm"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	"mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
	"mfncanvas/internal/platform/outbound"
	platformredis "mfncanvas/internal/platform/redis"
	"mfncanvas/internal/platform/secret"
)

const (
	defaultModerationEndpointURL = "https://api.openai.com/v1/moderations"
	defaultModerationModel       = "omni-moderation-latest"
	maxModerationKeywords        = 2000
	maxModerationCategories      = 64
	generationPolicyRedisChannel = "generation:policy:changed"
)

// CompiledGenerationPolicy 是供热路径无锁读取的编译态策略快照（预编译小写去重敏感词与已解密远程密钥）。
type CompiledGenerationPolicy struct {
	Public               generationdto.GenerationPolicySetting
	Decrypted            generationdto.GenerationPolicySetting
	LowerBlockedKeywords []string
}

// GenerationPolicyHolder 是进程级共享的生成前置策略持有者，同时承载实例级远程审核短熔断器与 4 槽大图解码信号量，
// 严禁使用包级可变全局变量，确保测试与多实例环境完全隔离且可 Reset。
type GenerationPolicyHolder struct {
	current     atomic.Pointer[CompiledGenerationPolicy]
	redis       *platformredis.Manager
	breaker     *moderationCircuitBreaker
	decodeSlots chan struct{}
}

// NewGenerationPolicyHolder 创建生成前置策略持有者并加载默认策略，同时初始化实例级短熔断器与 4 槽解码信号量。
func NewGenerationPolicyHolder(redisManager *platformredis.Manager) *GenerationPolicyHolder {
	holder := &GenerationPolicyHolder{
		redis:       redisManager,
		breaker:     &moderationCircuitBreaker{},
		decodeSlots: make(chan struct{}, imageDecodeConcurrencyLimit),
	}
	holder.current.Store(CompileGenerationPolicy(DefaultGenerationPolicy(), ""))
	return holder
}

// EvaluateModeration 使用当前编译态策略快照与实例级短熔断器执行 L1/L2 内容合规审核并上报指标。
func (h *GenerationPolicyHolder) EvaluateModeration(
	ctx context.Context,
	httpClient *http.Client,
	texts []string,
	imageURLs []string,
	metrics *observability.Metrics,
) error {
	compiled := h.Snapshot()
	var breaker *moderationCircuitBreaker
	if h != nil {
		breaker = h.breaker
	}
	return evaluateCompiledGenerationModeration(ctx, httpClient, compiled, breaker, texts, imageURLs, metrics)
}

// ResetModerationBreaker 清空当前实例的远程审核短熔断状态（供测试隔离或运维手工恢复）。
func (h *GenerationPolicyHolder) ResetModerationBreaker() {
	if h == nil || h.breaker == nil {
		return
	}
	h.breaker.reset()
}

// CompressReferenceImage 使用当前策略快照与实例级 4 槽解码信号量执行参考图 EXIF 扶正与压缩。
func (h *GenerationPolicyHolder) CompressReferenceImage(
	ctx context.Context,
	raw []byte,
	mimeType string,
	modelMaxBytes int64,
) CompressedImageResult {
	return h.CompressReferenceImageWithPolicy(ctx, raw, mimeType, h.Snapshot().Decrypted.ImageCompress, modelMaxBytes)
}

// CompressReferenceImageWithPolicy 使用显式策略与实例级 4 槽解码信号量执行图片压缩（如审核缩略图生成）。
func (h *GenerationPolicyHolder) CompressReferenceImageWithPolicy(
	ctx context.Context,
	raw []byte,
	mimeType string,
	policy generationdto.GenerationImageCompressPolicy,
	modelMaxBytes int64,
) CompressedImageResult {
	var slots chan struct{}
	if h != nil {
		slots = h.decodeSlots
	}
	return compressReferenceImageWithSlots(ctx, slots, raw, mimeType, policy, modelMaxBytes)
}

// DefaultGenerationPolicy 返回开箱安全的默认生成前置策略：
// 参考图压缩默认开启（>1MB 或超模型限制自动等比收敛至最长边 2048px）；内容审核默认关闭待管理员按需开启。
func DefaultGenerationPolicy() generationdto.GenerationPolicySetting {
	return generationdto.GenerationPolicySetting{
		ImageCompress: generationdto.GenerationImageCompressPolicy{
			Enabled:       true,
			MinTriggerKB:  1024,
			MaxLongSidePx: 2048,
			JPEGQuality:   88,
		},
		Moderation: generationdto.GenerationModerationPolicy{
			Enabled:           false,
			BlockedKeywords:   []string{},
			RemoteEnabled:     false,
			RemoteEndpointURL: defaultModerationEndpointURL,
			RemoteModel:       defaultModerationModel,
			CheckImages:       true,
			BlockedCategories: []string{},
			TimeoutSeconds:    5,
			FailOpen:          false,
		},
	}
}

// CompileGenerationPolicy 将公开策略与已解密密钥预编译为热路径零分配快照。
func CompileGenerationPolicy(pub generationdto.GenerationPolicySetting, decryptedAPIKey string) *CompiledGenerationPolicy {
	pub.Moderation.RemoteAPIKey = ""
	decrypted := pub
	decrypted.Moderation.RemoteAPIKey = strings.TrimSpace(decryptedAPIKey)
	lowerKeywords := make([]string, 0, len(pub.Moderation.BlockedKeywords))
	for _, kw := range pub.Moderation.BlockedKeywords {
		if trimmed := strings.ToLower(strings.TrimSpace(kw)); trimmed != "" {
			lowerKeywords = append(lowerKeywords, trimmed)
		}
	}
	return &CompiledGenerationPolicy{
		Public:               pub,
		Decrypted:            decrypted,
		LowerBlockedKeywords: lowerKeywords,
	}
}

// Snapshot 无锁返回当前生效的生成前置策略编译快照。
func (h *GenerationPolicyHolder) Snapshot() *CompiledGenerationPolicy {
	if h == nil {
		return CompileGenerationPolicy(DefaultGenerationPolicy(), "")
	}
	if snap := h.current.Load(); snap != nil {
		return snap
	}
	fallback := CompileGenerationPolicy(DefaultGenerationPolicy(), "")
	h.current.Store(fallback)
	return fallback
}

// SetCompiled 直接替换当前内存快照（供单测与热刷新使用）。
func (h *GenerationPolicyHolder) SetCompiled(compiled *CompiledGenerationPolicy) {
	if h == nil || compiled == nil {
		return
	}
	h.current.Store(compiled)
}

// LoadFromStore 从 PostgreSQL generation_policies 表加载并解密生成前置策略刷新内存快照。
func (h *GenerationPolicyHolder) LoadFromStore(ctx context.Context, db *gorm.DB) error {
	if h == nil || db == nil {
		return nil
	}
	row, found, err := generationrepository.NewStore(db).GetGenerationPolicy(ctx)
	if err != nil {
		return err
	}
	if !found || strings.TrimSpace(row.PolicyJSON) == "" {
		h.current.Store(CompileGenerationPolicy(DefaultGenerationPolicy(), ""))
		return nil
	}
	compiled, err := decodeAndCompileStoredGenerationPolicy(row.PolicyJSON, row.UpdatedBy, row.UpdatedAt)
	if err != nil {
		return err
	}
	h.current.Store(compiled)
	return nil
}

// SavePolicy 在单一事务内校验、加密、持久化生成前置策略并写入 TargetTypeGatewayPolicy 审计，
// 提交后原子刷新本机快照并通过 Redis Pub/Sub 通知集群其他副本同步重载。
func (h *GenerationPolicyHolder) SavePolicy(ctx context.Context, db *gorm.DB, actorID string, input generationdto.GenerationPolicySetting) (generationdto.GenerationPolicySetting, error) {
	if db == nil {
		return generationdto.GenerationPolicySetting{}, kernel.NewAppError(500, "数据库连接未就绪")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var compiled *CompiledGenerationPolicy
	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		repo := generationrepository.NewStore(tx)
		existing, found, err := repo.GetGenerationPolicyForUpdateTx(ctx, tx)
		if err != nil {
			return err
		}
		var currentRaw json.RawMessage
		if found {
			currentRaw = json.RawMessage(existing.PolicyJSON)
		}
		now := time.Now().UTC()
		encoded, nextCompiled, err := prepareGenerationPolicyForSave(currentRaw, input, actorID, now)
		if err != nil {
			return err
		}
		if err := repo.SaveGenerationPolicyTx(ctx, tx, string(encoded), strings.TrimSpace(actorID), now); err != nil {
			return err
		}
		if err := audit.AppendAdminAudit(
			tx,
			strings.TrimSpace(actorID),
			"generation.policy.save",
			string(audit.TargetTypeGatewayPolicy),
			generationrepository.DefaultGenerationPolicyRowID,
			"更新网关生成前置策略（参考图压缩与内容合规审核）",
			map[string]any{
				"imageCompressEnabled": nextCompiled.Public.ImageCompress.Enabled,
				"moderationEnabled":    nextCompiled.Public.Moderation.Enabled,
				"remoteModeration":     nextCompiled.Public.Moderation.RemoteEnabled,
				"keywordCount":         len(nextCompiled.Public.Moderation.BlockedKeywords),
			},
		); err != nil {
			return err
		}
		compiled = nextCompiled
		return nil
	}); err != nil {
		return generationdto.GenerationPolicySetting{}, err
	}
	if h != nil && compiled != nil {
		h.current.Store(compiled)
		h.publishChanged(ctx)
	}
	if compiled == nil {
		return DefaultGenerationPolicy(), nil
	}
	return compiled.Public, nil
}

// RunSyncSubscriber 订阅 Redis Pub/Sub generation:policy:changed，实现多副本热更新。
func (h *GenerationPolicyHolder) RunSyncSubscriber(ctx context.Context, db *gorm.DB) error {
	if h == nil || h.redis == nil || db == nil {
		return nil
	}
	channelName := platformredis.Key(generationPolicyRedisChannel)
	for ctx.Err() == nil {
		client, err := h.redis.Client()
		if err != nil {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(3 * time.Second):
				continue
			}
		}
		pubsub := client.Subscribe(ctx, channelName)
		ch := pubsub.Channel()
		for {
			select {
			case <-ctx.Done():
				_ = pubsub.Close()
				return nil
			case _, ok := <-ch:
				if !ok {
					_ = pubsub.Close()
					goto reconnect
				}
				if loadErr := h.LoadFromStore(ctx, db); loadErr != nil {
					slog.Warn("reload generation policy on pubsub event failed", "err", loadErr)
				}
			}
		}
	reconnect:
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Second):
		}
	}
	return nil
}

func (h *GenerationPolicyHolder) publishChanged(ctx context.Context) {
	if h == nil || h.redis == nil {
		return
	}
	client, err := h.redis.Client()
	if err != nil {
		return
	}
	pubCtx, cancel := context.WithTimeout(context.WithoutCancel(kernel.EnsureContext(ctx)), 3*time.Second)
	defer cancel()
	if err := client.Publish(pubCtx, platformredis.Key(generationPolicyRedisChannel), time.Now().UTC().Format(time.RFC3339Nano)).Err(); err != nil {
		slog.Warn("publish generation policy changed event failed", "err", err)
	}
}

type storedGenerationPolicy struct {
	ImageCompress generationdto.GenerationImageCompressPolicy `json:"imageCompress"`
	Moderation    storedModerationPolicy                      `json:"moderation"`
	UpdatedBy     string                                      `json:"updatedBy,omitempty"`
	UpdatedAt     *time.Time                                  `json:"updatedAt,omitempty"`
}

type storedModerationPolicy struct {
	Enabled                bool     `json:"enabled"`
	BlockedKeywords        []string `json:"blockedKeywords"`
	RemoteEnabled          bool     `json:"remoteEnabled"`
	RemoteEndpointURL      string   `json:"remoteEndpointUrl"`
	RemoteAPIKeyCiphertext string   `json:"remoteApiKeyCiphertext,omitempty"`
	RemoteModel            string   `json:"remoteModel"`
	CheckImages            bool     `json:"checkImages"`
	BlockedCategories      []string `json:"blockedCategories"`
	TimeoutSeconds         int      `json:"timeoutSeconds"`
	FailOpen               bool     `json:"failOpen"`
}

// PrepareGenerationPolicyForSave 校验、规范化并加密生成前置策略；修改远程审核 Endpoint URL 时严禁沿用旧密钥。
func PrepareGenerationPolicyForSave(currentRaw json.RawMessage, input generationdto.GenerationPolicySetting, actorID string, now time.Time) (json.RawMessage, generationdto.GenerationPolicySetting, error) {
	raw, compiled, err := prepareGenerationPolicyForSave(currentRaw, input, actorID, now)
	if err != nil {
		return nil, generationdto.GenerationPolicySetting{}, err
	}
	return raw, compiled.Public, nil
}

func prepareGenerationPolicyForSave(currentRaw json.RawMessage, input generationdto.GenerationPolicySetting, actorID string, now time.Time) (json.RawMessage, *CompiledGenerationPolicy, error) {
	var current storedGenerationPolicy
	if len(currentRaw) > 0 {
		if err := json.Unmarshal(currentRaw, &current); err != nil {
			return nil, nil, fmt.Errorf("解析现有生成前置策略失败: %w", err)
		}
	} else {
		def := DefaultGenerationPolicy()
		current = storedGenerationPolicy{
			ImageCompress: def.ImageCompress,
			Moderation: storedModerationPolicy{
				RemoteEndpointURL: def.Moderation.RemoteEndpointURL,
				RemoteModel:       def.Moderation.RemoteModel,
				CheckImages:       def.Moderation.CheckImages,
				TimeoutSeconds:    def.Moderation.TimeoutSeconds,
			},
		}
	}

	def := DefaultGenerationPolicy()
	img := input.ImageCompress
	img.MinTriggerKB = kernel.ClampInt(img.MinTriggerKB, 64, 32768, def.ImageCompress.MinTriggerKB)
	img.MaxLongSidePx = kernel.ClampInt(img.MaxLongSidePx, 512, 8192, def.ImageCompress.MaxLongSidePx)
	img.JPEGQuality = kernel.ClampInt(img.JPEGQuality, 50, 98, def.ImageCompress.JPEGQuality)

	modIn := input.Moderation
	keywords, err := normalizeDistinctPolicyStrings(modIn.BlockedKeywords, maxModerationKeywords, 120, "本地敏感词")
	if err != nil {
		return nil, nil, err
	}
	categories, err := normalizeDistinctPolicyStrings(modIn.BlockedCategories, maxModerationCategories, 80, "审核拦截类别")
	if err != nil {
		return nil, nil, err
	}

	rawEndpoint := strings.TrimSpace(modIn.RemoteEndpointURL)
	endpoint := rawEndpoint
	if endpoint == "" {
		endpoint = defaultModerationEndpointURL
	}
	// 安全守卫：对任何非空 RemoteEndpointURL（不论 RemoteEnabled 是否开启）均强制校验防 SSRF，
	// 防止先以关闭状态保存内网探测地址，后续再开启造成安全绕过。
	if rawEndpoint != "" || modIn.RemoteEnabled {
		if _, urlErr := outbound.ValidateOutboundURL(endpoint); urlErr != nil {
			return nil, nil, kernel.BadRequest("远程审核接口地址无效：" + urlErr.Error())
		}
	}
	remoteModel := strings.TrimSpace(modIn.RemoteModel)
	if remoteModel == "" {
		remoteModel = defaultModerationModel
	}
	timeoutSec := kernel.ClampInt(modIn.TimeoutSeconds, 1, 30, def.Moderation.TimeoutSeconds)

	// 安全守卫：修改 RemoteEndpointURL 时禁止沿用旧加密密钥，防止将旧凭据外发到新地址。
	prevEndpoint := strings.TrimSpace(current.Moderation.RemoteEndpointURL)
	endpointChanged := prevEndpoint != "" && !strings.EqualFold(prevEndpoint, endpoint)
	nextCipher := strings.TrimSpace(current.Moderation.RemoteAPIKeyCiphertext)
	newPlainKey := strings.TrimSpace(modIn.RemoteAPIKey)
	plainForCache := ""
	switch {
	case modIn.ClearRemoteAPIKey:
		nextCipher = ""
	case newPlainKey != "":
		encrypted, encErr := secret.EncryptFor(secret.DomainGenerationModerationAPIKey, newPlainKey)
		if encErr != nil {
			return nil, nil, fmt.Errorf("加密内容审核 API Key 失败: %w", encErr)
		}
		nextCipher = encrypted
		plainForCache = newPlainKey
	case endpointChanged && nextCipher != "":
		return nil, nil, kernel.BadRequest("修改远程审核接口地址时必须重新填写 API Key 或显式清除旧密钥")
	default:
		if nextCipher != "" {
			plain, decErr := secret.DecryptFor(secret.DomainGenerationModerationAPIKey, nextCipher)
			if decErr != nil {
				return nil, nil, fmt.Errorf("解密内容审核 API Key 失败: %w", decErr)
			}
			plainForCache = plain
		}
	}

	updatedAt := now.UTC()
	nextStored := storedGenerationPolicy{
		ImageCompress: img,
		Moderation: storedModerationPolicy{
			Enabled:                modIn.Enabled,
			BlockedKeywords:        keywords,
			RemoteEnabled:          modIn.RemoteEnabled,
			RemoteEndpointURL:      endpoint,
			RemoteAPIKeyCiphertext: nextCipher,
			RemoteModel:            remoteModel,
			CheckImages:            modIn.CheckImages,
			BlockedCategories:      categories,
			TimeoutSeconds:         timeoutSec,
			FailOpen:               modIn.FailOpen,
		},
		UpdatedBy: strings.TrimSpace(actorID),
		UpdatedAt: &updatedAt,
	}
	encoded, err := json.Marshal(nextStored)
	if err != nil {
		return nil, nil, err
	}
	pub := projectGenerationPolicyPublic(nextStored)
	return encoded, CompileGenerationPolicy(pub, plainForCache), nil
}

func decodeAndCompileStoredGenerationPolicy(raw, updatedBy string, updatedAt time.Time) (*CompiledGenerationPolicy, error) {
	var parsed storedGenerationPolicy
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return nil, fmt.Errorf("解析生成前置策略失败: %w", err)
	}
	if strings.TrimSpace(updatedBy) != "" {
		parsed.UpdatedBy = strings.TrimSpace(updatedBy)
	}
	if !updatedAt.IsZero() {
		ts := updatedAt.UTC()
		parsed.UpdatedAt = &ts
	}
	pub := projectGenerationPolicyPublic(parsed)
	plain := ""
	if cipher := strings.TrimSpace(parsed.Moderation.RemoteAPIKeyCiphertext); cipher != "" {
		decrypted, err := secret.DecryptFor(secret.DomainGenerationModerationAPIKey, cipher)
		if err != nil {
			return nil, fmt.Errorf("解密内容审核 API Key 失败: %w", err)
		}
		plain = decrypted
	}
	return CompileGenerationPolicy(pub, plain), nil
}

func projectGenerationPolicyPublic(stored storedGenerationPolicy) generationdto.GenerationPolicySetting {
	def := DefaultGenerationPolicy()
	img := stored.ImageCompress
	img.MinTriggerKB = kernel.ClampInt(img.MinTriggerKB, 64, 32768, def.ImageCompress.MinTriggerKB)
	img.MaxLongSidePx = kernel.ClampInt(img.MaxLongSidePx, 512, 8192, def.ImageCompress.MaxLongSidePx)
	img.JPEGQuality = kernel.ClampInt(img.JPEGQuality, 50, 98, def.ImageCompress.JPEGQuality)

	keywords := stored.Moderation.BlockedKeywords
	if keywords == nil {
		keywords = []string{}
	}
	categories := stored.Moderation.BlockedCategories
	if categories == nil {
		categories = []string{}
	}
	endpoint := strings.TrimSpace(stored.Moderation.RemoteEndpointURL)
	if endpoint == "" {
		endpoint = defaultModerationEndpointURL
	}
	remoteModel := strings.TrimSpace(stored.Moderation.RemoteModel)
	if remoteModel == "" {
		remoteModel = defaultModerationModel
	}
	return generationdto.GenerationPolicySetting{
		ImageCompress: img,
		Moderation: generationdto.GenerationModerationPolicy{
			Enabled:           stored.Moderation.Enabled,
			BlockedKeywords:   keywords,
			RemoteEnabled:     stored.Moderation.RemoteEnabled,
			RemoteEndpointURL: endpoint,
			RemoteAPIKeySet:   strings.TrimSpace(stored.Moderation.RemoteAPIKeyCiphertext) != "",
			RemoteModel:       remoteModel,
			CheckImages:       stored.Moderation.CheckImages,
			BlockedCategories: categories,
			TimeoutSeconds:    kernel.ClampInt(stored.Moderation.TimeoutSeconds, 1, 30, def.Moderation.TimeoutSeconds),
			FailOpen:          stored.Moderation.FailOpen,
		},
		UpdatedBy: stored.UpdatedBy,
		UpdatedAt: stored.UpdatedAt,
	}
}

func normalizeDistinctPolicyStrings(items []string, maxCount, maxRuneLen int, label string) ([]string, error) {
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, raw := range items {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if len([]rune(trimmed)) > maxRuneLen {
			return nil, kernel.BadRequest(fmt.Sprintf("%s单项长度不能超过 %d 个字符", label, maxRuneLen))
		}
		lower := strings.ToLower(trimmed)
		if seen[lower] {
			continue
		}
		seen[lower] = true
		out = append(out, trimmed)
		if len(out) > maxCount {
			return nil, kernel.BadRequest(fmt.Sprintf("%s最多配置 %d 项", label, maxCount))
		}
	}
	return out, nil
}
