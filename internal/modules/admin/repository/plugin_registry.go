package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	adminmodel "mfncanvas/internal/modules/admin/model"
	"mfncanvas/internal/platform/database"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/pluginruntime"
)

const pluginRegistryLockNamespace = "plugin_registry"

var _ pluginruntime.RegistryStore = (*PluginRegistryStore)(nil)

// PluginRegistryStore 是 pluginruntime.RegistryStore 的 PostgreSQL 权威实现，
// 通过事务级 advisory lock 保证跨实例写入的 revision 严格单调递增，
// 通过内容寻址 plugin_package_blobs 保证包体落库幂等且不可变。
type PluginRegistryStore struct {
	db *gorm.DB
}

// NewPluginRegistryStore 构造基于 PostgreSQL 的插件注册表持久化仓储。
func NewPluginRegistryStore(db *gorm.DB) *PluginRegistryStore {
	return &PluginRegistryStore{db: db}
}

func pluginRegistryContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

// lockPluginRegistryTx 在当前事务内按当前 schema 获取全局插件注册表事务级咨询锁，
// 确保同库多实例写操作串行分配单调递增 revision，同时不阻塞隔离 schema 并行测试。
func lockPluginRegistryTx(tx *gorm.DB) error {
	schema := "public"
	var current string
	if err := tx.Raw(`SELECT COALESCE(current_schema(), 'public')`).Scan(&current).Error; err == nil {
		if trimmed := strings.TrimSpace(current); trimmed != "" {
			schema = trimmed
		}
	}
	return database.AdvisoryXactLock(tx, pluginRegistryLockNamespace, schema)
}

func maxPluginRegistryRevisionTx(tx *gorm.DB) (int64, error) {
	var maxRev int64
	if err := tx.Model(&adminmodel.PluginRegistryEntry{}).
		Select("COALESCE(MAX(revision), 0)").
		Scan(&maxRev).Error; err != nil {
		return 0, fmt.Errorf("查询插件注册表最大版本号失败: %w", err)
	}
	return maxRev, nil
}

func formatRegistryTimestamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func parseRegistryTimestamp(raw string) time.Time {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}
	}
	if parsed, err := time.Parse(time.RFC3339Nano, trimmed); err == nil {
		return parsed.UTC()
	}
	if parsed, err := time.Parse(time.RFC3339, trimmed); err == nil {
		return parsed.UTC()
	}
	return time.Time{}
}

func isDeletedRegistryTombstone(row adminmodel.PluginRegistryEntry) bool {
	return row.Withdrawn && strings.TrimSpace(row.ManifestJSON) == ""
}

// ListEntries 读取全量未删除的插件注册表条目，并返回全表（含删除墓碑）的最大单调 revision。
func (s *PluginRegistryStore) ListEntries(ctx context.Context) ([]pluginruntime.PersistedRegistryEntry, int64, error) {
	if s == nil || s.db == nil {
		return nil, 0, errors.New("插件注册表数据库连接未初始化")
	}
	var rows []adminmodel.PluginRegistryEntry
	if err := s.db.WithContext(pluginRegistryContext(ctx)).
		Order("id ASC").
		Find(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("读取插件注册表失败: %w", err)
	}
	entries := make([]pluginruntime.PersistedRegistryEntry, 0, len(rows))
	var maxRev int64
	for _, row := range rows {
		if row.Revision > maxRev {
			maxRev = row.Revision
		}
		if isDeletedRegistryTombstone(row) {
			continue
		}
		entries = append(entries, pluginruntime.PersistedRegistryEntry{
			ID:            strings.TrimSpace(row.ID),
			Source:        strings.TrimSpace(row.Source),
			FileName:      strings.TrimSpace(row.FileName),
			PackageSHA256: strings.ToLower(strings.TrimSpace(row.PackageSHA256)),
			ManifestJSON:  row.ManifestJSON,
			HistoryJSON:   row.HistoryJSON,
			Withdrawn:     row.Withdrawn,
			Revision:      row.Revision,
			InstalledAt:   parseRegistryTimestamp(row.InstalledAt),
			UpdatedAt:     parseRegistryTimestamp(row.UpdatedAt),
		})
	}
	return entries, maxRev, nil
}

// UpsertEntryAndBlob 在单一事务内按 advisory lock 串行校验 expectedRevision 乐观锁并递增 revision 写入注册表条目，
// 并在 blob 非空时校验摘要后以 ON CONFLICT DO NOTHING 幂等落库插件包二进制体：
// - expectedRevision == 0：要求该 id 当前不存在或为已删除墓碑；
// - expectedRevision > 0：要求该 id 当前存在活跃条目且 revision == expectedRevision；
// - expectedRevision < 0：跳过乐观锁校验（仅供回滚恢复使用）。
// 乐观锁校验不匹配时返回 409 Conflict（包装 pluginruntime.ErrRegistryRevisionConflict），阻止多实例并发 Lost Update。
func (s *PluginRegistryStore) UpsertEntryAndBlob(ctx context.Context, entry pluginruntime.PersistedRegistryEntry, blob []byte, expectedRevision int64) (int64, error) {
	if s == nil || s.db == nil {
		return 0, errors.New("插件注册表数据库连接未初始化")
	}
	id := strings.TrimSpace(entry.ID)
	if id == "" {
		return 0, errors.New("插件注册表条目缺少 id")
	}
	if strings.TrimSpace(entry.ManifestJSON) == "" {
		return 0, fmt.Errorf("插件 %q 缺少清单内容", id)
	}
	digest := strings.ToLower(strings.TrimSpace(entry.PackageSHA256))
	if len(blob) > 0 {
		sum := sha256.Sum256(blob)
		actual := hex.EncodeToString(sum[:])
		if digest == "" {
			digest = actual
		} else if digest != actual {
			return 0, fmt.Errorf("插件 %q 包体摘要不匹配: want=%s got=%s", id, digest, actual)
		}
	}

	now := time.Now().UTC()
	updatedAt := entry.UpdatedAt.UTC()
	if updatedAt.IsZero() {
		updatedAt = now
	}
	installedAt := entry.InstalledAt.UTC()
	if installedAt.IsZero() {
		installedAt = updatedAt
	}

	var nextRev int64
	err := s.db.WithContext(pluginRegistryContext(ctx)).Transaction(func(tx *gorm.DB) error {
		if err := lockPluginRegistryTx(tx); err != nil {
			return fmt.Errorf("获取插件注册表事务锁失败: %w", err)
		}
		if expectedRevision >= 0 {
			var existing adminmodel.PluginRegistryEntry
			findErr := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				First(&existing, "id = ?", id).Error
			active := false
			if findErr == nil {
				active = !isDeletedRegistryTombstone(existing)
			} else if !errors.Is(findErr, gorm.ErrRecordNotFound) {
				return fmt.Errorf("查询插件注册表现有版本失败: %w", findErr)
			}
			if expectedRevision == 0 {
				if active {
					return kernel.WrapAppError(kernel.CodeConflict, "插件状态已被其他实例更新，请刷新后重试", pluginruntime.ErrRegistryRevisionConflict)
				}
			} else {
				if !active || existing.Revision != expectedRevision {
					return kernel.WrapAppError(kernel.CodeConflict, "插件状态已被其他实例更新，请刷新后重试", pluginruntime.ErrRegistryRevisionConflict)
				}
			}
		}
		if len(blob) > 0 {
			blobRow := adminmodel.PluginPackageBlob{
				SHA256:    digest,
				Data:      blob,
				SizeBytes: int64(len(blob)),
				CreatedAt: formatRegistryTimestamp(now),
			}
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "sha256"}},
				DoNothing: true,
			}).Create(&blobRow).Error; err != nil {
				return fmt.Errorf("写入插件包二进制体失败: %w", err)
			}
		}
		maxRev, err := maxPluginRegistryRevisionTx(tx)
		if err != nil {
			return err
		}
		nextRev = maxRev + 1

		row := adminmodel.PluginRegistryEntry{
			ID:            id,
			Source:        strings.TrimSpace(entry.Source),
			FileName:      strings.TrimSpace(entry.FileName),
			PackageSHA256: digest,
			ManifestJSON:  entry.ManifestJSON,
			HistoryJSON:   entry.HistoryJSON,
			Withdrawn:     entry.Withdrawn,
			Revision:      nextRev,
			InstalledAt:   formatRegistryTimestamp(installedAt),
			UpdatedAt:     formatRegistryTimestamp(updatedAt),
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "id"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"source",
				"file_name",
				"package_sha256",
				"manifest_json",
				"history_json",
				"withdrawn",
				"revision",
				"installed_at",
				"updated_at",
			}),
		}).Create(&row).Error; err != nil {
			return fmt.Errorf("保存插件注册表条目失败: %w", err)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return nextRev, nil
}

// DeleteEntry 在单一事务内按 expectedRevision 乐观锁校验后将指定条目转为软撤回墓碑并递增单调 revision，
// 确保即使删除表中最后一条活跃记录，全表 MAX(revision) 依然严格单调递增而不发生回退脑裂：
// - expectedRevision > 0：要求目标活跃且当前 revision == expectedRevision，否则返回 409；
// - expectedRevision == 0：要求目标不存在或已墓碑（幂等返回 maxRev），若活跃则返回 409；
// - expectedRevision < 0：无条件删除（仅用于回滚恢复）。
func (s *PluginRegistryStore) DeleteEntry(ctx context.Context, id string, expectedRevision int64) (int64, error) {
	if s == nil || s.db == nil {
		return 0, errors.New("插件注册表数据库连接未初始化")
	}
	targetID := strings.TrimSpace(id)
	if targetID == "" {
		return 0, errors.New("删除插件注册表条目缺少 id")
	}

	var resultRev int64
	err := s.db.WithContext(pluginRegistryContext(ctx)).Transaction(func(tx *gorm.DB) error {
		if err := lockPluginRegistryTx(tx); err != nil {
			return fmt.Errorf("获取插件注册表事务锁失败: %w", err)
		}
		maxRev, err := maxPluginRegistryRevisionTx(tx)
		if err != nil {
			return err
		}
		var existing adminmodel.PluginRegistryEntry
		findErr := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&existing, "id = ?", targetID).Error
		exists := findErr == nil
		if findErr != nil && !errors.Is(findErr, gorm.ErrRecordNotFound) {
			return fmt.Errorf("读取待删除插件条目失败: %w", findErr)
		}
		active := exists && !isDeletedRegistryTombstone(existing)
		if expectedRevision > 0 {
			if !active || existing.Revision != expectedRevision {
				return kernel.WrapAppError(kernel.CodeConflict, "插件状态已被其他操作更新，请刷新后重试", pluginruntime.ErrRegistryRevisionConflict)
			}
		} else if expectedRevision == 0 {
			if active {
				return kernel.WrapAppError(kernel.CodeConflict, "插件状态已被其他操作更新，请刷新后重试", pluginruntime.ErrRegistryRevisionConflict)
			}
			resultRev = maxRev
			return nil
		} else if !active {
			resultRev = maxRev
			return nil
		}
		nextRev := maxRev + 1
		if err := tx.Model(&adminmodel.PluginRegistryEntry{}).
			Where("id = ?", targetID).
			Updates(map[string]any{
				"file_name":      "",
				"package_sha256": "",
				"manifest_json":  "",
				"history_json":   "",
				"withdrawn":      true,
				"revision":       nextRev,
				"updated_at":     formatRegistryTimestamp(time.Now().UTC()),
			}).Error; err != nil {
			return fmt.Errorf("删除插件注册表条目失败: %w", err)
		}
		resultRev = nextRev
		return nil
	})
	if err != nil {
		return 0, err
	}
	return resultRev, nil
}

// GetBlob 按内容寻址 SHA-256 摘要读取插件包二进制体；不存在时返回 pluginruntime.ErrBlobNotFound。
func (s *PluginRegistryStore) GetBlob(ctx context.Context, digest string) ([]byte, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("插件注册表数据库连接未初始化")
	}
	normalized := strings.ToLower(strings.TrimSpace(digest))
	if normalized == "" {
		return nil, pluginruntime.ErrBlobNotFound
	}
	var blob adminmodel.PluginPackageBlob
	if err := s.db.WithContext(pluginRegistryContext(ctx)).
		First(&blob, "sha256 = ?", normalized).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, pluginruntime.ErrBlobNotFound
		}
		return nil, fmt.Errorf("读取插件包二进制体失败: %w", err)
	}
	out := make([]byte, len(blob.Data))
	copy(out, blob.Data)
	return out, nil
}

// PruneOrphanBlobs 在注册表事务锁内扫描全部活跃插件及其历史发行版引用的 SHA-256 集合，
// 清理无任何引用的孤儿 plugin_package_blobs 行，防止长期迭代升级造成存储膨胀。
func (s *PluginRegistryStore) PruneOrphanBlobs(ctx context.Context) (int64, error) {
	if s == nil || s.db == nil {
		return 0, errors.New("插件注册表数据库连接未初始化")
	}
	var deleted int64
	err := s.db.WithContext(pluginRegistryContext(ctx)).Transaction(func(tx *gorm.DB) error {
		if err := lockPluginRegistryTx(tx); err != nil {
			return fmt.Errorf("获取插件注册表事务锁失败: %w", err)
		}
		var rows []adminmodel.PluginRegistryEntry
		if err := tx.Find(&rows).Error; err != nil {
			return fmt.Errorf("扫描插件注册表引用失败: %w", err)
		}
		refSet := make(map[string]struct{})
		for _, row := range rows {
			if isDeletedRegistryTombstone(row) {
				continue
			}
			if sha := strings.ToLower(strings.TrimSpace(row.PackageSHA256)); sha != "" {
				refSet[sha] = struct{}{}
			}
			if trimmed := strings.TrimSpace(row.HistoryJSON); trimmed != "" {
				var history []pluginruntime.PackageVersion
				if json.Unmarshal([]byte(trimmed), &history) == nil {
					for _, release := range history {
						if sha := strings.ToLower(strings.TrimSpace(release.SHA256)); sha != "" {
							refSet[sha] = struct{}{}
						}
					}
				}
			}
		}
		var res *gorm.DB
		if len(refSet) == 0 {
			res = tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&adminmodel.PluginPackageBlob{})
		} else {
			keep := make([]string, 0, len(refSet))
			for sha := range refSet {
				keep = append(keep, sha)
			}
			res = tx.Where("sha256 NOT IN ?", keep).Delete(&adminmodel.PluginPackageBlob{})
		}
		if res.Error != nil {
			return fmt.Errorf("清理孤儿插件包体失败: %w", res.Error)
		}
		deleted = res.RowsAffected
		return nil
	})
	if err != nil {
		return 0, err
	}
	return deleted, nil
}
