package pluginruntime

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"mfncanvas/internal/platform/kernel"
	platformredis "mfncanvas/internal/platform/redis"
	"mfncanvas/internal/shared/protocol"
)

// ClusterReloadChannel 返回多实例插件运行时中心跨实例热重载通知的统一前缀 Redis PubSub 频道。
func ClusterReloadChannel() string {
	return platformredis.Key("plugins", "reload", "v1")
}

// ErrBlobNotFound 表示指定 SHA-256 摘要对应的插件包二进制体在共享存储中不存在。
var ErrBlobNotFound = errors.New("plugin package blob not found")

// ErrRegistryRevisionConflict 表示乐观锁版本号不匹配（目标插件已被其他实例更新）。
var ErrRegistryRevisionConflict = errors.New("plugin registry revision conflict")

// PersistedRegistryEntry 是多实例共享存储中插件注册表条目的纯领域数据载体（无 GORM 依赖）。
type PersistedRegistryEntry struct {
	ID            string
	Source        string
	FileName      string
	PackageSHA256 string
	ManifestJSON  string
	HistoryJSON   string
	Withdrawn     bool
	Revision      int64
	InstalledAt   time.Time
	UpdatedAt     time.Time
}

// RegistryStore 定义插件运行时中心所需的跨实例持久化端口。
// 底层实现位于业务模块仓储（PostgreSQL），pluginruntime 通过该端口保持共享层纯净、零 GORM 依赖。
type RegistryStore interface {
	// ListEntries 返回全部未删除的注册表条目及全表最大单调递增 revision（包含已删除墓碑的版本推进）。
	ListEntries(ctx context.Context) ([]PersistedRegistryEntry, int64, error)
	// UpsertEntryAndBlob 在单一数据库事务内按 expectedRevision 乐观锁校验后递增 revision 落库注册表条目，
	// 并在 blob 非空时按 SHA-256 幂等落库插件包二进制体，返回最新 revision：
	// - expectedRevision == 0：期望目标不存在或已删除墓碑；
	// - expectedRevision > 0：期望目标存在且当前 revision 等于 expectedRevision；
	// - expectedRevision < 0：无条件覆写（仅用于回滚恢复）。
	// 乐观锁不匹配时返回 409 Conflict（包装 ErrRegistryRevisionConflict）。
	UpsertEntryAndBlob(ctx context.Context, entry PersistedRegistryEntry, blob []byte, expectedRevision int64) (int64, error)
	// DeleteEntry 在单一数据库事务内按 expectedRevision 乐观锁校验后删除/软撤回指定条目并递增 revision，返回最新 revision：
	// - expectedRevision > 0：期望目标存在且未删且当前 revision 等于 expectedRevision；不匹配返 409（包装 ErrRegistryRevisionConflict）；
	// - expectedRevision == 0：期望目标不存在或已删除墓碑（幂等返回当前 maxRev），若仍活跃返 409；
	// - expectedRevision < 0：无条件删除（仅用于回滚恢复）。
	DeleteEntry(ctx context.Context, id string, expectedRevision int64) (int64, error)
	// GetBlob 按内容寻址 SHA-256 摘要读取插件包原始字节；不存在时返回 ErrBlobNotFound。
	GetBlob(ctx context.Context, sha256 string) ([]byte, error)
	// PruneOrphanBlobs 清理不再被任何活跃插件条目及其历史发行版引用的孤儿包体，返回清理条数。
	PruneOrphanBlobs(ctx context.Context) (int64, error)
}

// memoryRegistryStore 是仅供单机/单元测试使用的纯内存 RegistryStore 实现，
// 与 PostgreSQL 实现共享同一套 expectedRevision 乐观锁、单调 revision 与孤儿 Blob 回收语义。
type memoryRegistryStore struct {
	mu      sync.Mutex
	maxRev  int64
	entries map[string]PersistedRegistryEntry
	blobs   map[string][]byte
}

// NewMemoryRegistryStore 创建并发安全的纯内存插件注册表存储（替代旧 plugin_registry.json 本地文件模式）。
func NewMemoryRegistryStore() RegistryStore {
	return &memoryRegistryStore{
		entries: make(map[string]PersistedRegistryEntry),
		blobs:   make(map[string][]byte),
	}
}

func (m *memoryRegistryStore) ListEntries(_ context.Context) ([]PersistedRegistryEntry, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]PersistedRegistryEntry, 0, len(m.entries))
	for _, item := range m.entries {
		if item.Withdrawn && strings.TrimSpace(item.ManifestJSON) == "" {
			continue
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, m.maxRev, nil
}

func (m *memoryRegistryStore) UpsertEntryAndBlob(_ context.Context, entry PersistedRegistryEntry, blob []byte, expectedRevision int64) (int64, error) {
	id := strings.TrimSpace(entry.ID)
	if id == "" {
		return 0, errors.New("插件注册表条目缺少 id")
	}
	if strings.TrimSpace(entry.ManifestJSON) == "" {
		return 0, fmt.Errorf("插件 %q 缺少清单内容", id)
	}
	digest := strings.ToLower(strings.TrimSpace(entry.PackageSHA256))
	if len(blob) > 0 {
		actual := pluginHash(blob)
		if digest == "" {
			digest = actual
		} else if digest != actual {
			return 0, fmt.Errorf("插件 %q 包体摘要不匹配: want=%s got=%s", id, digest, actual)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	cur, exists := m.entries[id]
	active := exists && !(cur.Withdrawn && strings.TrimSpace(cur.ManifestJSON) == "")
	if expectedRevision == 0 {
		if active {
			return 0, kernel.WrapAppError(kernel.CodeConflict, "插件状态已被其他操作更新，请刷新后重试", ErrRegistryRevisionConflict)
		}
	} else if expectedRevision > 0 {
		if !active || cur.Revision != expectedRevision {
			return 0, kernel.WrapAppError(kernel.CodeConflict, "插件状态已被其他操作更新，请刷新后重试", ErrRegistryRevisionConflict)
		}
	}

	if len(blob) > 0 {
		if _, dup := m.blobs[digest]; !dup {
			m.blobs[digest] = append([]byte(nil), blob...)
		}
	}
	now := time.Now().UTC()
	if entry.UpdatedAt.IsZero() {
		entry.UpdatedAt = now
	}
	if entry.InstalledAt.IsZero() {
		entry.InstalledAt = entry.UpdatedAt
	}
	m.maxRev++
	entry.ID = id
	entry.Source = strings.TrimSpace(entry.Source)
	entry.FileName = strings.TrimSpace(entry.FileName)
	entry.PackageSHA256 = digest
	entry.Revision = m.maxRev
	m.entries[id] = entry
	return m.maxRev, nil
}

func (m *memoryRegistryStore) DeleteEntry(_ context.Context, id string, expectedRevision int64) (int64, error) {
	targetID := strings.TrimSpace(id)
	if targetID == "" {
		return 0, errors.New("删除插件注册表条目缺少 id")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, exists := m.entries[targetID]
	active := exists && !(cur.Withdrawn && strings.TrimSpace(cur.ManifestJSON) == "")
	if expectedRevision > 0 {
		if !active || cur.Revision != expectedRevision {
			return 0, kernel.WrapAppError(kernel.CodeConflict, "插件状态已被其他操作更新，请刷新后重试", ErrRegistryRevisionConflict)
		}
	} else if expectedRevision == 0 {
		if active {
			return 0, kernel.WrapAppError(kernel.CodeConflict, "插件状态已被其他操作更新，请刷新后重试", ErrRegistryRevisionConflict)
		}
		return m.maxRev, nil
	} else if !active {
		return m.maxRev, nil
	}
	m.maxRev++
	m.entries[targetID] = PersistedRegistryEntry{
		ID:        targetID,
		Source:    cur.Source,
		Withdrawn: true,
		Revision:  m.maxRev,
		UpdatedAt: time.Now().UTC(),
	}
	return m.maxRev, nil
}

func (m *memoryRegistryStore) GetBlob(_ context.Context, digest string) ([]byte, error) {
	normalized := strings.ToLower(strings.TrimSpace(digest))
	if normalized == "" {
		return nil, ErrBlobNotFound
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	data, ok := m.blobs[normalized]
	if !ok {
		return nil, ErrBlobNotFound
	}
	return append([]byte(nil), data...), nil
}

func (m *memoryRegistryStore) PruneOrphanBlobs(_ context.Context) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	referenced := make(map[string]struct{})
	for _, item := range m.entries {
		if item.Withdrawn && strings.TrimSpace(item.ManifestJSON) == "" {
			continue
		}
		if sha := normalizeSHA256Hex(item.PackageSHA256); sha != "" {
			referenced[sha] = struct{}{}
		}
		if trimmed := strings.TrimSpace(item.HistoryJSON); trimmed != "" {
			var history []PackageVersion
			if json.Unmarshal([]byte(trimmed), &history) == nil {
				for _, release := range history {
					if sha := normalizeSHA256Hex(release.SHA256); sha != "" {
						referenced[sha] = struct{}{}
					}
				}
			}
		}
	}
	var deleted int64
	for digest := range m.blobs {
		if _, ok := referenced[digest]; !ok {
			delete(m.blobs, digest)
			deleted++
		}
	}
	return deleted, nil
}

func isValidSHA256Hex(value string) bool {
	normalized := strings.ToLower(strings.TrimSpace(value))
	if len(normalized) != 64 {
		return false
	}
	_, err := hex.DecodeString(normalized)
	return err == nil
}

func normalizeSHA256Hex(value string) string {
	normalized := strings.ToLower(strings.TrimSpace(value))
	if !isValidSHA256Hex(normalized) {
		return ""
	}
	return normalized
}

func registryRecordToPersisted(rec registryRecord) (PersistedRegistryEntry, error) {
	historyJSON := ""
	if len(rec.History) > 0 {
		raw, err := json.Marshal(rec.History)
		if err != nil {
			return PersistedRegistryEntry{}, fmt.Errorf("编码插件 %s 历史发行版失败: %w", rec.ID, err)
		}
		historyJSON = string(raw)
	}
	return PersistedRegistryEntry{
		ID:            strings.TrimSpace(rec.ID),
		Source:        strings.TrimSpace(rec.Source),
		FileName:      strings.TrimSpace(rec.FileName),
		PackageSHA256: strings.ToLower(strings.TrimSpace(rec.PackageSHA256)),
		ManifestJSON:  string(rec.Raw),
		HistoryJSON:   historyJSON,
		Withdrawn:     rec.Withdrawn,
		InstalledAt:   rec.InstalledAt.UTC(),
		UpdatedAt:     rec.UpdatedAt.UTC(),
	}, nil
}

func persistedToRegistryRecord(entry PersistedRegistryEntry) (registryRecord, error) {
	var history []PackageVersion
	if trimmed := strings.TrimSpace(entry.HistoryJSON); trimmed != "" {
		if err := json.Unmarshal([]byte(trimmed), &history); err != nil {
			return registryRecord{}, fmt.Errorf("解析插件 %s 历史发行版失败: %w", entry.ID, err)
		}
	}
	sha := normalizeSHA256Hex(entry.PackageSHA256)
	packagePath := ""
	if sha != "" {
		packagePath = sha + ".yingce-plugin"
	}
	return registryRecord{
		ID:            strings.TrimSpace(entry.ID),
		Raw:           json.RawMessage(entry.ManifestJSON),
		Source:        strings.TrimSpace(entry.Source),
		FileName:      strings.TrimSpace(entry.FileName),
		PackagePath:   packagePath,
		PackageSHA256: sha,
		Revision:      entry.Revision,
		InstalledAt:   entry.InstalledAt.UTC(),
		UpdatedAt:     entry.UpdatedAt.UTC(),
		History:       history,
		Withdrawn:     entry.Withdrawn,
	}, nil
}

// LocalRevision 返回本实例当前已生效的共享注册表版本号（单机文件模式恒为 0）。
func (c *Center) LocalRevision() int64 {
	return c.localRevision.Load()
}

// UnpackedPackageDir 返回指定 SHA-256 摘要对应的本机不可变解包目录路径（摘要非法时返回空字符串）。
func (c *Center) UnpackedPackageDir(digest string) string {
	normalized := normalizeSHA256Hex(digest)
	if normalized == "" {
		return ""
	}
	return filepath.Join(c.unpackedDir, normalized)
}

// ReloadFromStore 强制从共享持久化存储（PG）拉取最新插件注册表及缺失包体，
// 原子重建并替换本机内存快照 c.snap。未配置 store 时回退为本机 reload。
func (c *Center) ReloadFromStore(ctx context.Context) error {
	if c.store == nil {
		return c.reload()
	}
	if ctx == nil {
		ctx = context.Background()
	}
	c.mutationMu.Lock()
	defer c.mutationMu.Unlock()
	return c.reloadWithContextLocked(ctx)
}

// reconcileFromStore 轻量对账：先查 PG 最大 revision，仅当远端领先本机版本时才加锁执行完整重载，
// 避免无变更时的周期性空转重建与日志噪声。
func (c *Center) reconcileFromStore(ctx context.Context) error {
	if c.store == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	_, remoteRev, err := c.store.ListEntries(ctx)
	if err != nil {
		return err
	}
	if remoteRev <= c.localRevision.Load() {
		return nil
	}
	c.mutationMu.Lock()
	defer c.mutationMu.Unlock()
	if remoteRev <= c.localRevision.Load() {
		return nil
	}
	return c.reloadWithContextLocked(ctx)
}

// mergeBundledAndPersistedLocked 将本机镜像内的内置插件基线与 PG 权威条目合并：
// - 上传/声明式协议插件完全以 PG 为准；
// - 内置/官方插件以本机镜像清单与路径为底，应用 PG 持久化的 Enabled/Withdrawn/UpdatedAt 覆盖。
func (c *Center) mergeBundledAndPersistedLocked(entries []PersistedRegistryEntry) ([]registryRecord, error) {
	byID := make(map[string]registryRecord, len(c.bundledRecords)+len(entries))
	for id, row := range c.bundledRecords {
		byID[id] = cloneRegistryRecord(row)
	}
	for _, entry := range entries {
		rec, err := persistedToRegistryRecord(entry)
		if err != nil {
			return nil, err
		}
		if rec.ID == "" {
			continue
		}
		if bundled, isBundled := byID[rec.ID]; isBundled {
			var persistedManifest protocol.Manifest
			var bundledManifest protocol.Manifest
			if json.Unmarshal(rec.Raw, &persistedManifest) == nil && json.Unmarshal(bundled.Raw, &bundledManifest) == nil {
				bundledManifest.Metadata.Enabled = persistedManifest.Metadata.Enabled
				if encoded, encErr := json.Marshal(bundledManifest); encErr == nil {
					bundled.Raw = encoded
				}
			}
			bundled.Withdrawn = rec.Withdrawn
			bundled.Revision = rec.Revision
			if !rec.InstalledAt.IsZero() {
				bundled.InstalledAt = rec.InstalledAt
			}
			if !rec.UpdatedAt.IsZero() {
				bundled.UpdatedAt = rec.UpdatedAt
			}
			byID[rec.ID] = bundled
			continue
		}
		byID[rec.ID] = rec
	}
	records := make([]registryRecord, 0, len(byID))
	for _, row := range byID {
		records = append(records, row)
	}
	sort.Slice(records, func(i, j int) bool { return records[i].ID < records[j].ID })
	return records, nil
}

func (c *Center) persistRestoreSnapshotLocked(ctx context.Context, targetID string, previous RecordSnapshot) (int64, error) {
	if previous.existed {
		restored := cloneRegistryRecord(previous.record)
		if restored.ID == "" {
			restored.ID = targetID
		}
		entry, err := registryRecordToPersisted(restored)
		if err != nil {
			return 0, err
		}
		var blob []byte
		if sha := normalizeSHA256Hex(restored.PackageSHA256); sha != "" {
			if data, readErr := os.ReadFile(filepath.Join(c.packageDir, sha+".yingce-plugin")); readErr == nil && pluginHash(data) == sha {
				blob = data
			}
		}
		return c.store.UpsertEntryAndBlob(ctx, entry, blob, -1)
	}
	return c.store.DeleteEntry(ctx, targetID, -1)
}

type clusterReloadPayload struct {
	Revision int64  `json:"revision"`
	Sender   string `json:"sender,omitempty"`
}

func parseClusterReloadPayload(raw string) (int64, string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, "", false
	}
	var msg clusterReloadPayload
	if err := json.Unmarshal([]byte(trimmed), &msg); err == nil && msg.Revision > 0 {
		return msg.Revision, strings.TrimSpace(msg.Sender), true
	}
	if rev, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
		return rev, "", true
	}
	return 0, "", false
}

// broadcastRevision 在释放本机锁后向集群广播最新版本号；
// 广播失败仅记告警而不回滚已提交的 PG 权威状态（由 60 秒保底对账收敛）。
func (c *Center) broadcastRevision(rev int64) {
	if rev <= 0 {
		return
	}
	if c.broadcaster == nil && c.redisClient == nil {
		return
	}
	pubCtx, cancel := context.WithTimeout(context.Background(), clusterBroadcastTimeout)
	defer cancel()
	if c.broadcaster != nil {
		if err := c.broadcaster(pubCtx, rev); err != nil {
			slog.Warn("plugin runtime cluster broadcast callback failed", "revision", rev, "err", err)
		}
		return
	}
	encoded, err := json.Marshal(clusterReloadPayload{Revision: rev, Sender: c.instanceID})
	if err != nil {
		slog.Warn("plugin runtime encode cluster reload payload failed", "revision", rev, "err", err)
		return
	}
	channel := ClusterReloadChannel()
	if err := c.redisClient.Publish(pubCtx, channel, string(encoded)).Err(); err != nil {
		slog.Warn("plugin runtime redis publish reload failed", "channel", channel, "revision", rev, "err", err)
	}
}

// RunClusterSyncListener 监听跨实例插件重载广播频道 mfncanvas:plugins:reload:v1，
// 收到 revision > localRevision 时立即调用 ReloadFromStore(ctx) 原子替换快照，
// 同时配备保底周期对账 ticker（默认 60 秒）防止 Redis 丢消息或短暂断连导致的多实例脑裂。
// 该函数同步阻塞直至 ctx 取消，供 bootstrap 挂入 lifecycle.GoWorker 托管。
func (c *Center) RunClusterSyncListener(ctx context.Context, client *redis.Client) error {
	if c == nil {
		<-ctx.Done()
		return nil
	}
	if client == nil {
		client = c.redisClient
	}
	interval := c.clusterSyncInterval
	if interval <= 0 {
		interval = defaultClusterSyncInterval
	}
	if client == nil {
		if c.store == nil {
			<-ctx.Done()
			return nil
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return nil
			case <-ticker.C:
				if err := c.reconcileFromStore(ctx); err != nil && ctx.Err() == nil {
					slog.Warn("plugin runtime periodic store reconcile failed", "err", err)
				}
			}
		}
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	reconnectTimer := time.NewTimer(clusterReconnectDelay)
	reconnectTimer.Stop()
	defer reconnectTimer.Stop()

	waitReconnect := func() bool {
		reconnectTimer.Reset(clusterReconnectDelay)
		for {
			select {
			case <-ctx.Done():
				return false
			case <-ticker.C:
				if err := c.reconcileFromStore(ctx); err != nil && ctx.Err() == nil {
					slog.Warn("plugin runtime periodic store reconcile failed during reconnect", "err", err)
				}
			case <-reconnectTimer.C:
				return true
			}
		}
	}

	channel := ClusterReloadChannel()
	for {
		if ctx.Err() != nil {
			return nil
		}
		pubsub := client.Subscribe(ctx, channel)
		if _, err := pubsub.Receive(ctx); err != nil {
			_ = pubsub.Close()
			if ctx.Err() != nil {
				return nil
			}
			slog.Warn("plugin runtime cluster sync subscribe failed", "channel", channel, "err", err)
			if !waitReconnect() {
				return nil
			}
			continue
		}
		// 订阅就绪（含断线重连后）立即对账一次，弥合断线窗口内错过的通知。
		if err := c.reconcileFromStore(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("plugin runtime reconcile after subscribe failed", "err", err)
		}
		ch := pubsub.Channel()
		disconnected := false
		for !disconnected {
			select {
			case <-ctx.Done():
				_ = pubsub.Close()
				return nil
			case <-ticker.C:
				if err := c.reconcileFromStore(ctx); err != nil && ctx.Err() == nil {
					slog.Warn("plugin runtime periodic store reconcile failed", "err", err)
				}
			case msg, ok := <-ch:
				if !ok {
					disconnected = true
					break
				}
				if msg == nil {
					continue
				}
				rev, _, parsed := parseClusterReloadPayload(msg.Payload)
				if !parsed {
					continue
				}
				if rev > 0 && rev <= c.localRevision.Load() {
					continue
				}
				if err := c.ReloadFromStore(ctx); err != nil && ctx.Err() == nil {
					slog.Warn("plugin runtime cluster sync reload failed", "revision", rev, "err", err)
				}
			}
		}
		_ = pubsub.Close()
		if ctx.Err() != nil {
			return nil
		}
		slog.Warn("plugin runtime cluster sync pubsub disconnected; reconnecting", "channel", channel)
		if !waitReconnect() {
			return nil
		}
	}
}
