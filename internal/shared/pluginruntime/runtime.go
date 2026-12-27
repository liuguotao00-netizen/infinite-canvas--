package pluginruntime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"mfncanvas/internal/platform/config"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"mfncanvas/internal/shared/protocol"
)

const (
	manifestFileName             = "manifest.json"
	defaultClusterSyncInterval   = 60 * time.Second
	clusterBroadcastTimeout      = 2 * time.Second
	clusterReconnectDelay        = time.Second
	defaultUnpackedGCGracePeriod = 30 * time.Second
)

type record struct {
	Raw           []byte
	Metadata      protocol.Metadata
	Source        string
	FileName      string
	PackagePath   string
	PackageSHA256 string
	SHA256        string
	InstalledAt   time.Time
	UpdatedAt     time.Time
	Status        string
	Error         string
	History       []PackageVersion
	// viewCache 在 reload/变更后预计算，避免 List 每次全量 Unmarshal（百级插件时可达数秒～分钟）。
	viewCache PluginView
}

type registryRecord struct {
	ID            string           `json:"id"`
	Raw           json.RawMessage  `json:"manifest"`
	Source        string           `json:"source"`
	FileName      string           `json:"fileName,omitempty"`
	PackagePath   string           `json:"packagePath,omitempty"`
	PackageSHA256 string           `json:"packageSha256,omitempty"`
	Revision      int64            `json:"revision,omitempty"`
	InstalledAt   time.Time        `json:"installedAt"`
	UpdatedAt     time.Time        `json:"updatedAt"`
	History       []PackageVersion `json:"requestReleases,omitempty"`
	Withdrawn     bool             `json:"withdrawn,omitempty"`
}

// runtimeSnapshot 是一次 reload 的完整只读结果，发布后不得修改。
type runtimeSnapshot struct {
	plugins  map[string]record
	protocol *protocol.Registry
	payment  PaymentRegistry
}

type Center struct {
	resync                bundledResyncState
	packages              *officialPluginPackageCacheState
	mutationMu            sync.Mutex
	packageDir            string
	unpackedDir           string
	unpackedGCGracePeriod time.Duration
	// unpackedUnreferencedAt 记录各解包目录首次脱离活跃快照的时间（受 mutationMu 保护），
	// 30s 宽限期严格从脱离活跃快照起算，彻底杜绝已运行 >30s 的插件热切瞬间 0ms 被误删。
	unpackedUnreferencedAt map[string]time.Time
	nowFn                  func() time.Time
	paymentBuilder         PaymentRegistryBuilder
	// store 为插件注册表权威存储（生产为 PostgreSQL，未显式注入时默认纯内存 RegistryStore）。
	store               RegistryStore
	redisClient         *redis.Client
	broadcaster         func(ctx context.Context, rev int64) error
	clusterSyncInterval time.Duration
	instanceID          string
	localRevision       atomic.Int64
	// bundledRecords 保存本机只读镜像内的内置/官方插件基线（受 mutationMu 保护）。
	bundledRecords map[string]registryRecord
	// snap 是插件/协议注册表/支付注册表的单一不可变快照；读路径只 Load，reload 构建完整新快照后一次性替换。
	snap           atomic.Pointer[runtimeSnapshot]
	reloadObserver func(result string)
}

// WithReloadObserver 注入插件运行时重载结果观察者（ok/error），由 bootstrap 接入指标采集。
func WithReloadObserver(observer func(result string)) Option {
	return func(c *Center) {
		c.reloadObserver = observer
	}
}

// WithRegistryStore 注入跨实例共享的 PostgreSQL 插件注册表持久层实现；
// 未注入时默认使用纯内存 RegistryStore（不再支持本地 plugin_registry.json 文件模式）。
func WithRegistryStore(store RegistryStore) Option {
	return func(c *Center) {
		c.store = store
	}
}

// WithUnpackedGCGracePeriod 覆盖过期解包目录回收宽限期（默认 30s）；传 0 时立即回收，便于单测确定性验证。
func WithUnpackedGCGracePeriod(grace time.Duration) Option {
	return func(c *Center) {
		if grace >= 0 {
			c.unpackedGCGracePeriod = grace
		}
	}
}

// WithRedisBroadcaster 注入自定义跨实例热重载广播回调（载荷为持久化后的最新 revision）。
func WithRedisBroadcaster(pub func(ctx context.Context, rev int64) error) Option {
	return func(c *Center) {
		c.broadcaster = pub
	}
}

// WithRedisClient 注入共享 Redis 客户端，用于向标准频道 mfncanvas:plugins:reload:v1 发布与订阅重载通知。
func WithRedisClient(client *redis.Client) Option {
	return func(c *Center) {
		c.redisClient = client
	}
}

// WithClusterSyncInterval 覆盖保底周期对账间隔（默认 60 秒）；传入非正值时忽略。
func WithClusterSyncInterval(interval time.Duration) Option {
	return func(c *Center) {
		if interval > 0 {
			c.clusterSyncInterval = interval
		}
	}
}

// RuntimeDataDir 统一从配置 DATA_DIR 派生（可用 PLUGIN_RUNTIME_DATA_DIR 显式覆盖）。
func RuntimeDataDir() string {
	if dataDir := strings.TrimSpace(config.Cfg.PluginRuntimeDataDir); dataDir != "" {
		return dataDir
	}
	return config.DataPath("plugin-runtime")
}

func New(dataDir string, options ...Option) (*Center, error) {
	dataDir = strings.TrimSpace(dataDir)
	if dataDir == "" {
		return nil, errors.New("plugin runtime data directory is empty")
	}
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, fmt.Errorf("create plugin runtime data dir: %w", err)
	}
	packageDir := filepath.Join(abs, "plugin-packages")
	if err := os.MkdirAll(packageDir, 0o700); err != nil {
		return nil, fmt.Errorf("create plugin package cache: %w", err)
	}
	unpackedDir := filepath.Join(abs, "unpacked")
	if err := os.MkdirAll(unpackedDir, 0o700); err != nil {
		return nil, fmt.Errorf("create plugin unpacked cache: %w", err)
	}
	center := &Center{
		packages:               newOfficialPluginPackageCacheState(),
		packageDir:             packageDir,
		unpackedDir:            unpackedDir,
		unpackedGCGracePeriod:  defaultUnpackedGCGracePeriod,
		unpackedUnreferencedAt: make(map[string]time.Time),
		nowFn:                  time.Now,
		clusterSyncInterval:    defaultClusterSyncInterval,
		instanceID:             uuid.NewString(),
	}
	for _, option := range options {
		if option != nil {
			option(center)
		}
	}
	if center.store == nil {
		center.store = NewMemoryRegistryStore()
	}
	if err := center.bootstrapBundled(); err != nil {
		return nil, err
	}
	if err := center.reload(); err != nil {
		return nil, err
	}
	return center, nil
}

func (c *Center) PaymentRegistry() PaymentRegistry {
	return c.snap.Load().payment
}

func (c *Center) ProtocolRegistry() *protocol.Registry {
	return c.snap.Load().protocol
}

func (c *Center) List() []PluginView {
	plugins := c.snap.Load().plugins
	items := make([]PluginView, 0, len(plugins))
	for _, item := range plugins {
		items = append(items, item.view())
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Manifest.ID < items[j].Manifest.ID })
	return items
}

func (item record) view() PluginView {
	if item.viewCache.Manifest.ID != "" || item.viewCache.Status != "" {
		return item.viewCache
	}
	return item.buildView()
}

func (item record) buildView() PluginView {
	return PluginView{
		Manifest:    manifestView(item.Raw, item.Metadata, item.Source),
		Source:      item.Source,
		FileName:    item.FileName,
		Package:     item.PackagePath,
		SHA256:      item.SHA256,
		InstalledAt: item.InstalledAt,
		UpdatedAt:   item.UpdatedAt,
		Status:      item.Status,
		Error:       item.Error,
	}
}

func (item record) withViewCache() record {
	item.viewCache = item.buildView()
	return item
}

func (c *Center) bootstrapBundled() error {
	byID := make(map[string]registryRecord, len(c.bundledRecords))
	for id, row := range c.bundledRecords {
		byID[id] = cloneRegistryRecord(row)
	}
	roots, err := packageRoots()
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	packageZipIDs := make(map[string]struct{})
	discoveredBundledIDs := make(map[string]struct{})
	preserveTimestamps := func(prev, next registryRecord) registryRecord {
		if !prev.InstalledAt.IsZero() {
			next.InstalledAt = prev.InstalledAt
		} else {
			next.InstalledAt = now
		}
		if prev.ID == next.ID &&
			prev.Source == next.Source &&
			prev.FileName == next.FileName &&
			prev.PackagePath == next.PackagePath &&
			prev.PackageSHA256 == next.PackageSHA256 &&
			string(prev.Raw) == string(next.Raw) &&
			!prev.UpdatedAt.IsZero() {
			next.UpdatedAt = prev.UpdatedAt
		} else {
			next.UpdatedAt = now
		}
		return next
	}
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || strings.HasPrefix(name, "._") || !strings.HasSuffix(strings.ToLower(name), ".yingce-plugin") {
				continue
			}
			official, err := c.inspectOfficialPluginPackage(filepath.Join(root, entry.Name()))
			if err != nil {
				return fmt.Errorf("校验官方插件包 %s：%w", entry.Name(), err)
			}
			pkg := official.info
			if len(pkg.Manifest.Contributes.PaymentProviders) == 0 {
				if _, err := protocol.LoadInstalledProviders(pkg.ManifestRaw); err != nil {
					return fmt.Errorf("加载官方插件 %q：%w", pkg.Manifest.Metadata.ID, err)
				}
			}
			id := strings.TrimSpace(pkg.Manifest.Metadata.ID)
			if id == "" {
				continue
			}
			packageZipIDs[id] = struct{}{}
			discoveredBundledIDs[id] = struct{}{}
			manifest := pkg.Manifest
			prev := byID[id]
			if manifest.Metadata.Enabled {
				manifest.Metadata.Enabled = true
			} else if len(prev.Raw) > 0 {
				var previous protocol.Manifest
				if err := json.Unmarshal(prev.Raw, &previous); err == nil {
					manifest.Metadata.Enabled = previous.Metadata.Enabled
				}
			} else {
				manifest.Metadata.Enabled = true
			}
			encoded, err := json.Marshal(manifest)
			if err != nil {
				return err
			}
			hash := official.hash
			packageName := hash + ".yingce-plugin"
			if err := cachePluginPackage(filepath.Join(c.packageDir, packageName), official); err != nil {
				return fmt.Errorf("缓存官方插件 %q：%w", id, err)
			}
			row := cloneRegistryRecord(prev)
			row.ID = id
			row.Raw = encoded
			row.Source = bundledSource(id)
			row.FileName = entry.Name()
			row.PackagePath = packageName
			row.PackageSHA256 = hash
			byID[id] = preserveTimestamps(prev, row)
		}
	}
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() || strings.HasPrefix(entry.Name(), "._") {
				continue
			}
			manifestPath := filepath.Join(root, entry.Name(), manifestFileName)
			raw, err := os.ReadFile(manifestPath)
			if err != nil {
				continue
			}
			var manifest protocol.Manifest
			if err := json.Unmarshal(raw, &manifest); err != nil {
				return fmt.Errorf("解析插件清单 %s：%w", manifestPath, err)
			}
			id := strings.TrimSpace(manifest.Metadata.ID)
			if id == "" {
				continue
			}
			if _, fromZip := packageZipIDs[id]; fromZip {
				continue
			}
			discoveredBundledIDs[id] = struct{}{}
			prev := byID[id]
			if manifest.Metadata.Enabled {
				manifest.Metadata.Enabled = true
			} else if len(prev.Raw) > 0 {
				var previous protocol.Manifest
				if err := json.Unmarshal(prev.Raw, &previous); err == nil {
					manifest.Metadata.Enabled = previous.Metadata.Enabled
				}
			} else if manifest.Metadata.ID != "" {
				manifest.Metadata.Enabled = true
			}
			encoded, err := json.Marshal(manifest)
			if err != nil {
				return err
			}
			row := cloneRegistryRecord(prev)
			row.ID = id
			row.Raw = encoded
			row.Source = bundledSource(id)
			row.FileName = filepath.Join(entry.Name(), manifestFileName)
			row.PackagePath = filepath.Join(root, entry.Name())
			byID[id] = preserveTimestamps(prev, row)
		}
	}
	builtInIDs := make(map[string]struct{}, len(byID))
	for id := range byID {
		builtInIDs[id] = struct{}{}
	}
	for _, bundled := range bundledPaymentPluginManifests() {
		id := strings.TrimSpace(bundled.Metadata.ID)
		if id == "" {
			continue
		}
		builtInIDs[id] = struct{}{}
		discoveredBundledIDs[id] = struct{}{}
		prev := byID[id]
		if strings.TrimSpace(prev.PackagePath) != "" && isSystemPaymentPluginID(id) {
			continue
		}
		manifest := bundled
		if len(prev.Raw) > 0 {
			var previous protocol.Manifest
			if err := json.Unmarshal(prev.Raw, &previous); err == nil {
				manifest.Metadata.Enabled = previous.Metadata.Enabled
			}
		}
		encoded, err := json.Marshal(manifest)
		if err != nil {
			return fmt.Errorf("编码内置支付插件 %q：%w", id, err)
		}
		row := cloneRegistryRecord(prev)
		row.ID = id
		row.Raw = encoded
		row.Source = bundledSource(id)
		row.FileName = ""
		row.PackagePath = ""
		byID[id] = preserveTimestamps(prev, row)
	}
	for _, bundled := range bundledWorkflowPluginManifests() {
		id := strings.TrimSpace(bundled.Metadata.ID)
		if id == "" {
			continue
		}
		builtInIDs[id] = struct{}{}
		discoveredBundledIDs[id] = struct{}{}
		prev := byID[id]
		if strings.TrimSpace(prev.PackagePath) != "" {
			continue
		}
		manifest := bundled
		if len(prev.Raw) > 0 {
			var previous protocol.Manifest
			if err := json.Unmarshal(prev.Raw, &previous); err == nil {
				manifest.Metadata.Enabled = previous.Metadata.Enabled
			}
		}
		encoded, err := json.Marshal(manifest)
		if err != nil {
			return fmt.Errorf("编码内置工作流插件 %q：%w", id, err)
		}
		row := cloneRegistryRecord(prev)
		row.ID = id
		row.Raw = encoded
		row.Source = "official"
		row.FileName = ""
		row.PackagePath = ""
		byID[id] = preserveTimestamps(prev, row)
	}
	nextBundled := make(map[string]registryRecord, len(discoveredBundledIDs))
	for id := range discoveredBundledIDs {
		nextBundled[id] = cloneRegistryRecord(byID[id])
	}
	c.bundledRecords = nextBundled
	return nil
}

func bundledSource(pluginID string) string {
	if isSystemPaymentPluginID(pluginID) {
		return OriginSystem
	}
	return OriginOfficial
}

func (c *Center) reload() error {
	c.mutationMu.Lock()
	defer c.mutationMu.Unlock()
	return c.reloadLocked()
}

func (c *Center) readRegistry() ([]registryRecord, error) {
	return c.readAndSyncIfStaleLocked(context.Background())
}

func (c *Center) readAndSyncIfStaleLocked(ctx context.Context) ([]registryRecord, error) {
	records, remoteRev, err := c.readRegistryLocked(ctx)
	if err != nil {
		return nil, err
	}
	if remoteRev > c.localRevision.Load() {
		if err := c.applyReloadLocked(ctx, records, remoteRev); err != nil {
			return nil, err
		}
	}
	return records, nil
}

func (c *Center) readRegistryLocked(ctx context.Context) ([]registryRecord, int64, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	entries, maxRev, err := c.store.ListEntries(ctx)
	if err != nil {
		return nil, 0, err
	}
	records, err := c.mergeBundledAndPersistedLocked(entries)
	if err != nil {
		return nil, 0, err
	}
	return records, maxRev, nil
}

func findRegistryRecord(records []registryRecord, id string) (registryRecord, int, bool) {
	for index, item := range records {
		if item.ID == id {
			return item, index, true
		}
	}
	return registryRecord{}, -1, false
}

// packageReferencedInRegistry 判断内容寻址包文件是否仍被任一活跃记录或历史发行版引用。
func packageReferencedInRegistry(records []registryRecord, packageFileName string) bool {
	base := filepath.Base(strings.TrimSpace(packageFileName))
	if base == "" || base == "." {
		return false
	}
	for _, rec := range records {
		if rec.PackagePath != "" && filepath.Base(rec.PackagePath) == base {
			return true
		}
		if rec.PackageSHA256 != "" && rec.PackageSHA256+".yingce-plugin" == base {
			return true
		}
		for _, release := range rec.History {
			if release.SHA256 != "" && release.SHA256+".yingce-plugin" == base {
				return true
			}
		}
	}
	return false
}

// removeUnreferencedPackageLocked 仅在确认包文件属于内容寻址缓存且全量注册表零引用时安全删除。
func (c *Center) removeUnreferencedPackageLocked(records []registryRecord, packageFileName string) {
	base := filepath.Base(strings.TrimSpace(packageFileName))
	if base == "" || base == "." || !strings.HasSuffix(strings.ToLower(base), ".yingce-plugin") {
		return
	}
	if packageReferencedInRegistry(records, base) {
		return
	}
	_ = os.Remove(filepath.Join(c.packageDir, base))
}

func pluginHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
