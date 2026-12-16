package pluginruntime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"mfncanvas/internal/protocol"
	"mfncanvas/internal/service/payment"
)

const manifestFileName = "manifest.json"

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
	ID            string          `json:"id"`
	Raw           json.RawMessage `json:"manifest"`
	Source        string          `json:"source"`
	FileName      string          `json:"fileName,omitempty"`
	PackagePath   string          `json:"packagePath,omitempty"`
	PackageSHA256 string          `json:"packageSha256,omitempty"`
	InstalledAt   time.Time       `json:"installedAt"`
	UpdatedAt     time.Time       `json:"updatedAt"`
	History       []PackageVersion `json:"requestReleases,omitempty"`
	Withdrawn     bool            `json:"withdrawn,omitempty"`
}

type Center struct {
	mu               sync.RWMutex
	mutationMu       sync.Mutex
	registryPath     string
	packageDir       string
	plugins          map[string]record
	paymentRegistry  *payment.Registry
	protocolRegistry *protocol.Registry
}

var (
	defaultCenter *Center
	defaultOnce   sync.Once
	defaultErr    error
)

func Default() (*Center, error) {
	defaultOnce.Do(func() {
		dataDir := strings.TrimSpace(os.Getenv("PLUGIN_RUNTIME_DATA_DIR"))
		if dataDir == "" {
			dataDir = filepath.Join("data", "plugin-runtime")
		}
		defaultCenter, defaultErr = New(dataDir)
	})
	return defaultCenter, defaultErr
}

func New(dataDir string) (*Center, error) {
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
	center := &Center{
		registryPath: filepath.Join(abs, "plugin_registry.json"),
		packageDir:   packageDir,
		plugins:      make(map[string]record),
	}
	if err := center.bootstrapBundled(); err != nil {
		return nil, err
	}
	if err := center.reload(); err != nil {
		return nil, err
	}
	return center, nil
}

func (c *Center) PaymentRegistry() *payment.Registry {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.paymentRegistry
}

func (c *Center) ProtocolRegistry() *protocol.Registry {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.protocolRegistry
}

func (c *Center) List() []PluginView {
	c.mu.RLock()
	defer c.mu.RUnlock()
	items := make([]PluginView, 0, len(c.plugins))
	for _, item := range c.plugins {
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
	stored, err := c.readRegistry()
	if err != nil {
		return err
	}
	byID := make(map[string]registryRecord, len(stored))
	for _, row := range stored {
		byID[row.ID] = row
	}
	roots, err := packageRoots()
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	packageZipIDs := make(map[string]struct{})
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
			official, err := inspectOfficialPluginPackage(filepath.Join(root, entry.Name()))
			if err != nil {
				return fmt.Errorf("校验官方插件包 %s：%w", entry.Name(), err)
			}
			pkg := official.info
			if strings.HasPrefix(strings.TrimSpace(pkg.Manifest.Runtime.Backend), "host:") {
				return fmt.Errorf("官方插件 %q 不能依赖 host 执行器", pkg.Manifest.Metadata.ID)
			}
			if len(pkg.Manifest.Contributes.PaymentProviders) == 0 {
				if _, err := protocol.LoadInstalledProviders(pkg.ManifestRaw, nil); err != nil {
					return fmt.Errorf("加载官方插件 %q：%w", pkg.Manifest.Metadata.ID, err)
				}
			}
			id := strings.TrimSpace(pkg.Manifest.Metadata.ID)
			if id == "" {
				continue
			}
			packageZipIDs[id] = struct{}{}
			manifest := pkg.Manifest
			row := byID[id]
			diskEnabled := packageManifestEnabled(pkg.ManifestRaw, manifest)
			if diskEnabled {
				manifest.Metadata.Enabled = true
			} else if len(row.Raw) > 0 {
				var previous protocol.Manifest
				if err := json.Unmarshal(row.Raw, &previous); err == nil {
					manifest.Metadata.Enabled = previous.Metadata.Enabled
				}
			} else if !manifest.Metadata.Enabled {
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
			if row.InstalledAt.IsZero() {
				row.InstalledAt = now
			}
			row.ID = id
			row.Raw = encoded
			row.Source = bundledSource(id)
			row.FileName = entry.Name()
			row.PackagePath = packageName
			row.PackageSHA256 = hash
			row.UpdatedAt = now
			byID[id] = row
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
			row := byID[id]
			diskEnabled := packageManifestEnabled(raw, manifest)
			if diskEnabled {
				manifest.Metadata.Enabled = true
			} else if len(row.Raw) > 0 {
				var previous protocol.Manifest
				if err := json.Unmarshal(row.Raw, &previous); err == nil {
					manifest.Metadata.Enabled = previous.Metadata.Enabled
				}
			} else if !manifest.Metadata.Enabled && manifest.Metadata.ID != "" {
				manifest.Metadata.Enabled = true
			}
			encoded, err := json.Marshal(manifest)
			if err != nil {
				return err
			}
			if row.InstalledAt.IsZero() {
				row.InstalledAt = now
			}
			row.ID = id
			row.Raw = encoded
			row.Source = bundledSource(id)
			row.FileName = filepath.Join(entry.Name(), manifestFileName)
			row.PackagePath = filepath.Join(root, entry.Name())
			row.UpdatedAt = now
			byID[id] = row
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
		row := byID[id]
		if strings.TrimSpace(row.PackagePath) != "" && isSystemPaymentPluginID(id) {
			continue
		}
		manifest := bundled
		if len(row.Raw) > 0 {
			var previous protocol.Manifest
			if err := json.Unmarshal(row.Raw, &previous); err == nil {
				manifest.Metadata.Enabled = previous.Metadata.Enabled
			}
		}
		encoded, err := json.Marshal(manifest)
		if err != nil {
			return fmt.Errorf("编码内置支付插件 %q：%w", id, err)
		}
		if row.InstalledAt.IsZero() {
			row.InstalledAt = now
		}
		row.ID = id
		row.Raw = encoded
		row.Source = bundledSource(id)
		row.FileName = ""
		row.PackagePath = ""
		row.UpdatedAt = now
		byID[id] = row
	}
	for _, bundled := range bundledWorkflowPluginManifests() {
		id := strings.TrimSpace(bundled.Metadata.ID)
		if id == "" {
			continue
		}
		builtInIDs[id] = struct{}{}
		row := byID[id]
		if strings.TrimSpace(row.PackagePath) != "" {
			continue
		}
		manifest := bundled
		if len(row.Raw) > 0 {
			var previous protocol.Manifest
			if err := json.Unmarshal(row.Raw, &previous); err == nil {
				manifest.Metadata.Enabled = previous.Metadata.Enabled
			}
		}
		encoded, err := json.Marshal(manifest)
		if err != nil {
			return fmt.Errorf("编码内置工作流插件 %q：%w", id, err)
		}
		if row.InstalledAt.IsZero() {
			row.InstalledAt = now
		}
		row.ID = id
		row.Raw = encoded
		row.Source = "official"
		row.FileName = ""
		row.PackagePath = ""
		row.UpdatedAt = now
		byID[id] = row
	}
	records := make([]registryRecord, 0, len(byID))
	for _, row := range byID {
		if isBuiltInSource(row.Source) {
			if _, exists := builtInIDs[row.ID]; !exists {
				var manifest protocol.Manifest
				if err := json.Unmarshal(row.Raw, &manifest); err != nil {
					return err
				}
				if row.PackageSHA256 == "" && len(manifest.Contributes.Providers) == 0 {
					continue
				}
				row.Withdrawn = true
			}
		}
		records = append(records, row)
	}
	sort.Slice(records, func(i, j int) bool { return records[i].ID < records[j].ID })
	return c.writeRegistry(records)
}

func bundledSource(pluginID string) string {
	if isSystemPaymentPluginID(pluginID) {
		return OriginSystem
	}
	return OriginOfficial
}

func (c *Center) reload() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reloadLocked()
}

func (c *Center) persistLocked() error {
	records := make([]registryRecord, 0, len(c.plugins))
	for id, item := range c.plugins {
		records = append(records, registryRecord{
			ID: id, Raw: item.Raw, Source: item.Source, FileName: item.FileName,
			PackagePath: item.PackagePath, PackageSHA256: item.PackageSHA256,
			InstalledAt: item.InstalledAt, UpdatedAt: item.UpdatedAt, History: item.History,
		})
	}
	sort.Slice(records, func(i, j int) bool { return records[i].ID < records[j].ID })
	return c.writeRegistry(records)
}

func (c *Center) readRegistry() ([]registryRecord, error) {
	raw, err := os.ReadFile(c.registryPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []registryRecord{}, nil
		}
		return nil, err
	}
	var records []registryRecord
	if err := json.Unmarshal(raw, &records); err != nil {
		return nil, fmt.Errorf("decode plugin registry: %w", err)
	}
	return records, nil
}

func (c *Center) writeRegistry(records []registryRecord) error {
	raw, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return err
	}
	tmp := c.registryPath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.registryPath)
}

func pluginHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}