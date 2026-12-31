package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	admindto "mfncanvas/internal/modules/admin/dto"
	adminrepository "mfncanvas/internal/modules/admin/repository"
	"mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/database"
	kernel "mfncanvas/internal/platform/kernel"

	"gorm.io/gorm"
)

const (
	promptSyncConfigKey       = "prompt_sync_config"
	promptSyncStateKey        = "prompt_sync_state"
	promptSyncDefaultInterval = 24
	promptSyncMinInterval     = 1
	promptSyncMaxInterval     = 168
	promptSyncStartupDelay    = 30 * time.Second
	promptSyncCheckInterval   = 10 * time.Minute
	promptSyncRunTimeout      = 3 * time.Minute
	promptSyncAdvisoryLockKey = "admin-prompt-sync"
)

// PromptSyncKVStore 持久化提示词同步配置与状态的极薄 KV 接口（由 settings 仓储适配）。
type PromptSyncKVStore interface {
	GetSettingByKey(db *gorm.DB, key string) (json.RawMessage, bool, error)
	SaveSettingByKey(db *gorm.DB, key string, value json.RawMessage, updatedAt string) error
}

// PromptSyncManager 管理外部提示词库的同步配置、手动触发与后台定时调度。
type PromptSyncManager struct {
	db      *gorm.DB
	kv      PromptSyncKVStore
	client  *http.Client
	mu      sync.Mutex
	running bool
}

// NewPromptSyncManager 创建提示词同步管理器（必须注入受 platform/outbound SSRF 防护的受控 HTTP 客户端）。
func NewPromptSyncManager(db *gorm.DB, kv PromptSyncKVStore, client *http.Client) *PromptSyncManager {
	return &PromptSyncManager{
		db:     db,
		kv:     kv,
		client: client,
	}
}

// DefaultPromptSyncConfig 返回默认同步配置：内置 YouMind 与 awesome-seedance 开启，自动同步默认关闭待管理员启用。
func DefaultPromptSyncConfig() admindto.PromptSyncConfig {
	return admindto.PromptSyncConfig{
		AutoSyncEnabled: false,
		IntervalHours:   promptSyncDefaultInterval,
		YouMindEnabled:  true,
		SeedanceEnabled: true,
		CustomSources:   []admindto.PromptSyncCustomSource{},
	}
}

// NormalizePromptSyncConfig 规范化并校验外部提示词同步配置。
func NormalizePromptSyncConfig(cfg admindto.PromptSyncConfig) (admindto.PromptSyncConfig, error) {
	if cfg.IntervalHours <= 0 {
		cfg.IntervalHours = promptSyncDefaultInterval
	}
	if cfg.IntervalHours < promptSyncMinInterval {
		cfg.IntervalHours = promptSyncMinInterval
	}
	if cfg.IntervalHours > promptSyncMaxInterval {
		cfg.IntervalHours = promptSyncMaxInterval
	}
	cfg.GithubProxyPrefix = strings.TrimSpace(cfg.GithubProxyPrefix)
	if cfg.GithubProxyPrefix != "" {
		parsed, err := url.Parse(cfg.GithubProxyPrefix)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return cfg, kernel.BadRequest("GitHub 代理前缀必须是有效的 http/https 地址")
		}
	}
	cleaned := make([]admindto.PromptSyncCustomSource, 0, len(cfg.CustomSources))
	seenID := map[string]bool{}
	for idx, src := range cfg.CustomSources {
		src.Name = strings.TrimSpace(src.Name)
		src.URL = strings.TrimSpace(src.URL)
		src.ID = strings.TrimSpace(src.ID)
		if src.Name == "" && src.URL == "" {
			continue
		}
		if src.Name == "" {
			return cfg, kernel.BadRequest(fmt.Sprintf("第 %d 个自定义源名称不能为空", idx+1))
		}
		parsed, err := url.Parse(src.URL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return cfg, kernel.BadRequest(fmt.Sprintf("自定义源「%s」的 URL 无效，仅支持 http/https", src.Name))
		}
		if src.ID == "" || seenID[src.ID] {
			src.ID = kernel.PrefixedID("psrc")
		}
		seenID[src.ID] = true
		cleaned = append(cleaned, src)
	}
	cfg.CustomSources = cleaned
	return cfg, nil
}

// GetStatus 返回当前提示词同步配置、上次同步结果、运行态与下次定时同步时间。
func (m *PromptSyncManager) GetStatus() (admindto.PromptSyncStatus, error) {
	cfg, err := m.readConfig()
	if err != nil {
		return admindto.PromptSyncStatus{}, err
	}
	state, err := m.readState()
	if err != nil {
		return admindto.PromptSyncStatus{}, err
	}
	m.mu.Lock()
	running := m.running
	m.mu.Unlock()
	return admindto.PromptSyncStatus{
		Config:     cfg,
		State:      state,
		Running:    running,
		NextSyncAt: computeNextSyncAt(cfg, state),
	}, nil
}

// SaveConfig 保存外部提示词同步配置并记录管理员审计日志。
func (m *PromptSyncManager) SaveConfig(actorID string, input admindto.PromptSyncConfig) (admindto.PromptSyncStatus, error) {
	cfg, err := NormalizePromptSyncConfig(input)
	if err != nil {
		return admindto.PromptSyncStatus{}, err
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return admindto.PromptSyncStatus{}, err
	}
	now := time.Now().Format(time.RFC3339)
	err = m.db.Transaction(func(tx *gorm.DB) error {
		if saveErr := m.kv.SaveSettingByKey(tx, promptSyncConfigKey, raw, now); saveErr != nil {
			return saveErr
		}
		return audit.AppendAdminAudit(tx, actorID, "prompt.sync_config", "prompt", promptSyncConfigKey, "更新外部提示词库同步配置", map[string]any{
			"autoSyncEnabled": cfg.AutoSyncEnabled,
			"intervalHours":   cfg.IntervalHours,
			"youMindEnabled":  cfg.YouMindEnabled,
			"seedanceEnabled": cfg.SeedanceEnabled,
			"customCount":     len(cfg.CustomSources),
		})
	})
	if err != nil {
		return admindto.PromptSyncStatus{}, err
	}
	return m.GetStatus()
}

// SyncNow 由管理员手动触发一次立即同步；与 HTTP 请求解绑防中断，结束后落审计并返回最新状态。
func (m *PromptSyncManager) SyncNow(ctx context.Context, actorID string) (admindto.PromptSyncStatus, error) {
	syncCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), promptSyncRunTimeout)
	defer cancel()
	state, acquired, err := m.runSync(syncCtx, "manual")
	if err != nil {
		return admindto.PromptSyncStatus{}, err
	}
	if !acquired {
		return admindto.PromptSyncStatus{}, kernel.Conflict("外部提示词库正在同步中，请稍后刷新查看")
	}
	created, updated := 0, 0
	for _, s := range state.Sources {
		created += s.Created
		updated += s.Updated
	}
	_ = m.db.Transaction(func(tx *gorm.DB) error {
		return audit.AppendAdminAudit(tx, actorID, "prompt.sync_now", "prompt", promptSyncStateKey, "手动同步外部提示词库", map[string]any{
			"created":   created,
			"updated":   updated,
			"lastError": state.LastError,
		})
	})
	return m.GetStatus()
}

// RunWorker 启动后台定时同步 Worker：优雅响应 ctx 取消，按数据库上次同步时间判断是否到期。
func (m *PromptSyncManager) RunWorker(ctx context.Context) {
	timer := time.NewTimer(promptSyncStartupDelay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		m.syncIfDue(ctx)
		timer.Reset(promptSyncCheckInterval)
	}
}

func (m *PromptSyncManager) syncIfDue(ctx context.Context) {
	cfg, err := m.readConfig()
	if err != nil || !cfg.AutoSyncEnabled {
		return
	}
	state, err := m.readState()
	if err != nil {
		return
	}
	if nextAt := computeNextSyncAt(cfg, state); nextAt != "" {
		if parsed, parseErr := time.Parse(time.RFC3339, nextAt); parseErr == nil && time.Now().Before(parsed) {
			return
		}
	}
	syncCtx, cancel := context.WithTimeout(ctx, promptSyncRunTimeout)
	defer cancel()
	if _, _, err := m.runSync(syncCtx, "schedule"); err != nil && ctx.Err() == nil {
		slog.Warn("prompt auto sync failed", "error", err)
	}
}

func (m *PromptSyncManager) runSync(ctx context.Context, trigger string) (admindto.PromptSyncState, bool, error) {
	m.mu.Lock()
	if m.running {
		m.mu.Unlock()
		return admindto.PromptSyncState{}, false, nil
	}
	m.running = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.running = false
		m.mu.Unlock()
	}()

	var state admindto.PromptSyncState
	runBody := func(runCtx context.Context) error {
		var runErr error
		state, runErr = m.executeSyncLocked(runCtx, trigger)
		return runErr
	}
	// 多实例部署下通过 PG 会话级非阻塞咨询锁互斥执行提示词同步，避免定时任务与手动同步跨副本并发重复拉取。
	if m.db != nil {
		acquired, err := database.TryWithAdvisoryLock(ctx, m.db, promptSyncAdvisoryLockKey, runBody)
		if err != nil {
			return admindto.PromptSyncState{}, acquired, err
		}
		if !acquired {
			return admindto.PromptSyncState{}, false, nil
		}
		return state, true, nil
	}
	if err := runBody(ctx); err != nil {
		return admindto.PromptSyncState{}, true, err
	}
	return state, true, nil
}

func (m *PromptSyncManager) executeSyncLocked(ctx context.Context, trigger string) (admindto.PromptSyncState, error) {
	cfg, err := m.readConfig()
	if err != nil {
		return admindto.PromptSyncState{}, err
	}
	previous, _ := m.readState()
	startedAt := time.Now().Format(time.RFC3339)
	state := admindto.PromptSyncState{
		LastAttemptAt: startedAt,
		LastSuccessAt: previous.LastSuccessAt,
		Trigger:       trigger,
		Sources:       []admindto.PromptSyncSourceResult{},
	}
	fetch := defaultPromptSyncFetch(m.client, cfg.GithubProxyPrefix)

	runOne := func(id, name, kind string, loader func() (promptSyncBatch, error)) {
		res := admindto.PromptSyncSourceResult{ID: id, Name: name, Kind: kind}
		batch, loadErr := loader()
		if loadErr != nil {
			res.Error = cleanSyncText(loadErr.Error(), 240)
			if state.LastError == "" {
				state.LastError = name + "：" + res.Error
			}
			state.Sources = append(state.Sources, res)
			return
		}
		res.UpstreamCount = batch.upstream
		created, updated, persistErr := m.persistBatch(ctx, batch, startedAt)
		if persistErr != nil {
			res.Error = cleanSyncText(persistErr.Error(), 240)
			if state.LastError == "" {
				state.LastError = name + "：" + res.Error
			}
		} else {
			res.Created = created
			res.Updated = updated
		}
		state.Sources = append(state.Sources, res)
	}

	if cfg.YouMindEnabled {
		runOne("youmind", "YouMind", "builtin", func() (promptSyncBatch, error) {
			return loadYouMindBatch(ctx, fetch)
		})
	}
	if cfg.SeedanceEnabled {
		runOne("seedance", "awesome-seedance", "builtin", func() (promptSyncBatch, error) {
			return loadSeedanceBatch(ctx, fetch)
		})
	}
	for _, custom := range cfg.CustomSources {
		if !custom.Enabled {
			continue
		}
		src := custom
		runOne(src.ID, src.Name, "custom", func() (promptSyncBatch, error) {
			return loadCustomJSONBatch(ctx, src, fetch)
		})
	}

	anySuccess := false
	for _, s := range state.Sources {
		if s.Error == "" {
			anySuccess = true
			break
		}
	}
	if anySuccess || len(state.Sources) == 0 {
		state.LastSuccessAt = startedAt
	}
	if raw, marshalErr := json.Marshal(state); marshalErr == nil {
		_ = m.kv.SaveSettingByKey(m.db, promptSyncStateKey, raw, time.Now().Format(time.RFC3339))
	}
	return state, nil
}

func (m *PromptSyncManager) persistBatch(ctx context.Context, batch promptSyncBatch, now string) (int, int, error) {
	created, updated := 0, 0
	err := m.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		repo := adminrepository.NewStore(tx)
		for code, name := range batch.categories {
			if err := repo.EnsurePromptCategory(code, name, now); err != nil {
				return err
			}
		}
		for _, item := range batch.items {
			if item.Category != "" {
				if err := repo.EnsurePromptCategory(item.Category, item.Category, now); err != nil {
					return err
				}
			}
			isNew, err := repo.UpsertSyncedPrompt(item, now)
			if err != nil {
				return err
			}
			if isNew {
				created++
			} else {
				updated++
			}
		}
		return nil
	})
	return created, updated, err
}

func (m *PromptSyncManager) readConfig() (admindto.PromptSyncConfig, error) {
	cfg := DefaultPromptSyncConfig()
	raw, ok, err := m.kv.GetSettingByKey(m.db, promptSyncConfigKey)
	if err != nil || !ok || len(raw) == 0 {
		return cfg, err
	}
	if unmarshalErr := json.Unmarshal(raw, &cfg); unmarshalErr != nil {
		return DefaultPromptSyncConfig(), nil
	}
	if cfg.IntervalHours <= 0 {
		cfg.IntervalHours = promptSyncDefaultInterval
	}
	if cfg.CustomSources == nil {
		cfg.CustomSources = []admindto.PromptSyncCustomSource{}
	}
	return cfg, nil
}

func (m *PromptSyncManager) readState() (admindto.PromptSyncState, error) {
	state := admindto.PromptSyncState{Sources: []admindto.PromptSyncSourceResult{}}
	raw, ok, err := m.kv.GetSettingByKey(m.db, promptSyncStateKey)
	if err != nil || !ok || len(raw) == 0 {
		return state, err
	}
	if unmarshalErr := json.Unmarshal(raw, &state); unmarshalErr != nil {
		return admindto.PromptSyncState{Sources: []admindto.PromptSyncSourceResult{}}, nil
	}
	if state.Sources == nil {
		state.Sources = []admindto.PromptSyncSourceResult{}
	}
	return state, nil
}

func computeNextSyncAt(cfg admindto.PromptSyncConfig, state admindto.PromptSyncState) string {
	if !cfg.AutoSyncEnabled {
		return ""
	}
	base := state.LastSuccessAt
	if base == "" {
		base = state.LastAttemptAt
	}
	if base == "" {
		return time.Now().Format(time.RFC3339)
	}
	parsed, err := time.Parse(time.RFC3339, base)
	if err != nil {
		return ""
	}
	interval := time.Duration(cfg.IntervalHours) * time.Hour
	if interval <= 0 {
		interval = time.Duration(promptSyncDefaultInterval) * time.Hour
	}
	return parsed.Add(interval).Format(time.RFC3339)
}
