package pluginruntime

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/protocol"
)

func (c *Center) Snapshot() []record {
	plugins := c.snap.Load().plugins
	items := make([]record, 0, len(plugins))
	for _, item := range plugins {
		items = append(items, item)
	}
	return items
}

// StageInstall 在外部事务外只读解析、验签、执行调用方检查并落盘不可变内容寻址包（<sha256>.yingce-plugin）。
// 该阶段绝不修改持久化注册表与内存快照 c.snap。
func (c *Center) StageInstall(data []byte, fileName string, checks ...func(protocol.Manifest) error) (StagedMutation, RecordSnapshot, error) {
	return c.stageInstall(data, fileName, "", checks...)
}

func (c *Center) stageInstall(data []byte, fileName, conflictMessage string, checks ...func(protocol.Manifest) error) (StagedMutation, RecordSnapshot, error) {
	if len(data) == 0 {
		return StagedMutation{}, RecordSnapshot{}, kernel.BadRequest("上传的插件包为空，请选择完整的 .yingce-plugin 文件。")
	}
	if len(data) > protocol.PluginPackageMaxBytes {
		return StagedMutation{}, RecordSnapshot{}, kernel.BadRequest("上传的插件包超过大小限制。")
	}
	pkg, err := protocol.ParsePluginPackage(data)
	if err != nil {
		if errors.Is(err, zip.ErrFormat) || errors.Is(err, zip.ErrChecksum) || errors.Is(err, zip.ErrAlgorithm) {
			return StagedMutation{}, RecordSnapshot{}, kernel.WrapAppError(kernel.CodeInvalidArgument, "无法读取插件 ZIP 包，请重新选择完整的 .yingce-plugin 文件。", err)
		}
		return StagedMutation{}, RecordSnapshot{}, kernel.WrapAppError(kernel.CodeInvalidArgument, "插件包校验失败，请检查根目录的 manifest.json 和所需文件。", err)
	}
	manifest := pkg.Manifest
	backend := strings.TrimSpace(manifest.Runtime.Backend)
	if strings.HasPrefix(backend, "host:") {
		return StagedMutation{}, RecordSnapshot{}, kernel.BadRequest("上传插件不能使用宿主内置执行器")
	}
	if len(manifest.Contributes.PaymentProviders) > 0 || packageContainsBackendPayload(pkg.Files) {
		if config.IsProduction() || !config.Cfg.PaymentPluginDevBuild {
			return StagedMutation{}, RecordSnapshot{}, kernel.Forbidden("生产环境禁止通过 HTTP 上传可执行支付插件，请随镜像只读交付")
		}
	}
	if len(manifest.Contributes.PaymentProviders) > 0 && backend != "" && !strings.EqualFold(backend, "rpc") {
		return StagedMutation{}, RecordSnapshot{}, kernel.BadRequest("支付插件仅支持 rpc 运行时")
	}
	if len(manifest.Contributes.PaymentProviders) == 0 {
		if _, err := protocol.LoadInstalledProviders(pkg.ManifestRaw); err != nil {
			return StagedMutation{}, RecordSnapshot{}, kernel.WrapAppError(kernel.CodeInvalidArgument, "插件声明的请求协议无法加载，请检查 manifest.json 与后端版本。", err)
		}
	}
	// 调用方检查（可能含数据库只读校验）在无锁下执行，避免阻塞 c.mutationMu。
	for _, check := range checks {
		if check == nil {
			continue
		}
		if err := check(manifest); err != nil {
			return StagedMutation{}, RecordSnapshot{}, err
		}
	}

	hash := pluginHash(data)
	packageName := filepath.Base(strings.TrimSpace(fileName))
	if packageName == "." || packageName == "" {
		packageName = manifest.Metadata.ID + ".yingce-plugin"
	}
	stagedPkgFile := hash + ".yingce-plugin"

	// 短暂加锁只读读取 plugin_registry.json 与 c.snap 一致视图，构建目标记录与不可变快照，绝不写磁盘与内存快照。
	c.mutationMu.Lock()
	stored, readErr := c.readRegistry()
	existing, exists := c.snap.Load().plugins[manifest.Metadata.ID]
	c.mutationMu.Unlock()
	if readErr != nil {
		return StagedMutation{}, RecordSnapshot{}, readErr
	}

	oldRecord, _, foundStored := findRegistryRecord(stored, manifest.Metadata.ID)
	previous := snapshotFromRegistryRecord(oldRecord, foundStored)

	if exists && len(manifest.Contributes.Providers) != 0 && existing.Metadata.Version == manifest.Metadata.Version {
		if existing.PackageSHA256 != hash {
			return StagedMutation{}, RecordSnapshot{}, kernel.NewAppError(kernel.CodeConflict, "该版本的请求插件已安装，但包摘要不同。请发布新版本。")
		}
		return StagedMutation{
			id:       manifest.Metadata.ID,
			kind:     mutationKindNoop,
			previous: previous,
			manifest: manifest,
			noopView: existing.view(),
		}, previous, nil
	}
	if exists {
		if err := checkBuiltInReplacement(existing.Source); err != nil {
			return StagedMutation{}, RecordSnapshot{}, err
		}
	}

	now := time.Now().UTC()
	var history []PackageVersion
	installedAt := now
	if foundStored {
		if err := checkBuiltInReplacement(oldRecord.Source); err != nil {
			return StagedMutation{}, RecordSnapshot{}, err
		}
		if !oldRecord.Withdrawn && exists {
			for _, release := range existing.History {
				if release.Version == manifest.Metadata.Version && release.SHA256 == hash {
					return StagedMutation{
						id:       manifest.Metadata.ID,
						kind:     mutationKindNoop,
						previous: previous,
						manifest: manifest,
						noopView: existing.view(),
					}, previous, nil
				}
			}
		}
		history, err = retainRequestPackage(oldRecord, manifest, hash)
		if err != nil {
			return StagedMutation{}, RecordSnapshot{}, err
		}
		installedAt = oldRecord.InstalledAt
	}

	manifest.Metadata.Enabled = exists && existing.Metadata.Enabled
	manifestData, err := json.Marshal(manifest)
	if err != nil {
		return StagedMutation{}, RecordSnapshot{}, err
	}

	packagePath := filepath.Join(c.packageDir, stagedPkgFile)
	createdPackage, err := writePluginFile(packagePath, data, hash)
	if err != nil {
		return StagedMutation{}, RecordSnapshot{}, fmt.Errorf("保存插件包失败：%w", err)
	}

	newRecord := registryRecord{
		ID:            manifest.Metadata.ID,
		Raw:           manifestData,
		Source:        OriginUploaded,
		FileName:      packageName,
		PackagePath:   stagedPkgFile,
		PackageSHA256: hash,
		InstalledAt:   installedAt,
		UpdatedAt:     now,
		History:       history,
		Withdrawn:     false,
	}
	removeOnCommit := ""
	if len(newRecord.History) == 0 && exists && existing.PackagePath != "" && filepath.Base(existing.PackagePath) != stagedPkgFile {
		removeOnCommit = filepath.Base(existing.PackagePath)
	}

	plan := StagedMutation{
		id:              newRecord.ID,
		kind:            mutationKindUpsert,
		target:          newRecord,
		previous:        previous,
		manifest:        manifest,
		stagedPackage:   stagedPkgFile,
		stagedBlob:      append([]byte(nil), data...),
		createdPackage:  createdPackage,
		removeOnCommit:  removeOnCommit,
		conflictMessage: conflictMessage,
	}
	return plan, previous, nil
}

// StageUninstall 只读校验卸载前提（存在性、非内置、调用方生命周期检查）并返回待提交计划与原始记录快照。
// 绝不修改 plugin_registry.json、内存快照或删除磁盘包文件。
func (c *Center) StageUninstall(id string, checks ...func(PluginView) error) (StagedMutation, RecordSnapshot, error) {
	targetID := strings.TrimSpace(id)
	rec, ok := c.snap.Load().plugins[targetID]
	if !ok && c.store != nil {
		_ = c.reconcileFromStore(context.Background())
		rec, ok = c.snap.Load().plugins[targetID]
	}
	if !ok {
		return StagedMutation{}, RecordSnapshot{}, kernel.NotFound(fmt.Sprintf("插件 %q 不存在", id))
	}
	if isBuiltInSource(rec.Source) {
		return StagedMutation{}, RecordSnapshot{}, kernel.Conflict(fmt.Sprintf("内置插件 %q 不能卸载，可停用该插件", id))
	}
	view := rec.view()
	for _, check := range checks {
		if check == nil {
			continue
		}
		if err := check(view); err != nil {
			return StagedMutation{}, RecordSnapshot{}, err
		}
	}

	c.mutationMu.Lock()
	stored, readErr := c.readRegistry()
	currentRec, exists := c.snap.Load().plugins[targetID]
	c.mutationMu.Unlock()
	if readErr != nil {
		return StagedMutation{}, RecordSnapshot{}, readErr
	}
	if !exists {
		return StagedMutation{}, RecordSnapshot{}, kernel.NotFound(fmt.Sprintf("插件 %q 不存在", id))
	}
	if isBuiltInSource(currentRec.Source) {
		return StagedMutation{}, RecordSnapshot{}, kernel.Conflict(fmt.Sprintf("内置插件 %q 不能卸载，可停用该插件", id))
	}
	oldRecord, _, foundStored := findRegistryRecord(stored, currentRec.Metadata.ID)
	if !foundStored {
		return StagedMutation{}, RecordSnapshot{}, kernel.NotFound(fmt.Sprintf("插件 %q 不存在", id))
	}
	previous := snapshotFromRegistryRecord(oldRecord, true)

	var manifest protocol.Manifest
	if err := json.Unmarshal(oldRecord.Raw, &manifest); err != nil {
		return StagedMutation{}, RecordSnapshot{}, err
	}
	if len(manifest.Contributes.Providers) > 0 && oldRecord.PackagePath != "" {
		withdrawn := cloneRegistryRecord(oldRecord)
		withdrawn.Withdrawn = true
		withdrawn.UpdatedAt = time.Now().UTC()
		return StagedMutation{
			id:       oldRecord.ID,
			kind:     mutationKindWithdraw,
			target:   withdrawn,
			previous: previous,
			manifest: manifest,
		}, previous, nil
	}
	removeOnCommit := ""
	if oldRecord.PackagePath != "" {
		removeOnCommit = filepath.Base(oldRecord.PackagePath)
	}
	return StagedMutation{
		id:             oldRecord.ID,
		kind:           mutationKindDelete,
		previous:       previous,
		manifest:       manifest,
		removeOnCommit: removeOnCommit,
	}, previous, nil
}

// StageSetEnabled 只读构建插件启停变更计划，不修改 plugin_registry.json 与 c.snap。
func (c *Center) StageSetEnabled(id string, enabled bool) (StagedMutation, RecordSnapshot, error) {
	targetID := strings.TrimSpace(id)
	c.mutationMu.Lock()
	stored, readErr := c.readRegistry()
	rec, ok := c.snap.Load().plugins[targetID]
	c.mutationMu.Unlock()
	if readErr != nil {
		return StagedMutation{}, RecordSnapshot{}, readErr
	}
	if !ok {
		return StagedMutation{}, RecordSnapshot{}, kernel.NotFound(fmt.Sprintf("插件 %q 不存在", id))
	}
	oldRecord, _, foundStored := findRegistryRecord(stored, rec.Metadata.ID)
	if !foundStored {
		return StagedMutation{}, RecordSnapshot{}, kernel.NotFound(fmt.Sprintf("插件 %q 不存在", id))
	}
	previous := snapshotFromRegistryRecord(oldRecord, true)

	var manifest protocol.Manifest
	if err := json.Unmarshal(oldRecord.Raw, &manifest); err != nil {
		return StagedMutation{}, RecordSnapshot{}, err
	}
	if manifest.Metadata.Enabled == enabled && ((enabled && rec.Status == "enabled") || (!enabled && rec.Status == "disabled")) {
		return StagedMutation{
			id:       oldRecord.ID,
			kind:     mutationKindNoop,
			previous: previous,
			manifest: manifest,
			noopView: rec.view(),
		}, previous, nil
	}
	manifest.Metadata.Enabled = enabled
	raw, err := json.Marshal(manifest)
	if err != nil {
		return StagedMutation{}, RecordSnapshot{}, err
	}
	target := cloneRegistryRecord(oldRecord)
	target.Raw = raw
	target.UpdatedAt = time.Now().UTC()
	return StagedMutation{
		id:       oldRecord.ID,
		kind:     mutationKindUpsert,
		target:   target,
		previous: previous,
		manifest: manifest,
	}, previous, nil
}

// CommitPlan 在单一 c.mutationMu 锁下通过 RegistryStore 乐观锁原子提交注册表变更并执行重载替换 c.snap：
// 落库成功后立即清理无引用孤儿 Blob 并发布 Redis 广播通知其他实例；
// 若期间该插件记录已被本机或其他实例修改则返回 409 Conflict；若重载失败则自动恢复原状态并重新加载。
func (c *Center) CommitPlan(plan StagedMutation) (PluginView, RecordSnapshot, error) {
	if strings.TrimSpace(plan.id) == "" {
		return PluginView{}, RecordSnapshot{}, kernel.BadRequest("插件变更计划无效")
	}
	if !plan.Changed() {
		return plan.noopView, plan.previous, nil
	}

	var broadcastRev int64
	view, prev, err := func() (PluginView, RecordSnapshot, error) {
		c.mutationMu.Lock()
		defer c.mutationMu.Unlock()

		ctx := context.Background()
		stored, _, err := c.readRegistryLocked(ctx)
		if err != nil {
			return PluginView{}, RecordSnapshot{}, err
		}
		oldRecord, _, found := findRegistryRecord(stored, plan.id)
		actualPrevious := snapshotFromRegistryRecord(oldRecord, found)
		if !sameRecordSnapshot(actualPrevious, plan.previous) {
			if plan.createdPackage && plan.stagedPackage != "" {
				c.removeUnreferencedPackageLocked(stored, plan.stagedPackage)
			}
			msg := strings.TrimSpace(plan.conflictMessage)
			if msg == "" {
				msg = "插件状态已被其他操作更新，请刷新后重试"
			}
			return PluginView{}, RecordSnapshot{}, kernel.Conflict(msg)
		}

		expectedRev := int64(0)
		if plan.previous.existed {
			expectedRev = plan.previous.record.Revision
		}

		var newRev int64
		switch plan.kind {
		case mutationKindUpsert, mutationKindWithdraw:
			entry, convErr := registryRecordToPersisted(cloneRegistryRecord(plan.target))
			if convErr != nil {
				return PluginView{}, RecordSnapshot{}, convErr
			}
			newRev, err = c.store.UpsertEntryAndBlob(ctx, entry, plan.stagedBlob, expectedRev)
		case mutationKindDelete:
			newRev, err = c.store.DeleteEntry(ctx, plan.id, expectedRev)
		default:
			return PluginView{}, RecordSnapshot{}, kernel.BadRequest("不支持的插件变更类型")
		}
		if err != nil {
			if plan.createdPackage && plan.stagedPackage != "" {
				c.removeUnreferencedPackageLocked(stored, plan.stagedPackage)
			}
			if errors.Is(err, ErrRegistryRevisionConflict) {
				msg := strings.TrimSpace(plan.conflictMessage)
				if msg == "" {
					msg = "插件状态已被其他操作更新，请刷新后重试"
				}
				return PluginView{}, RecordSnapshot{}, kernel.WrapAppError(kernel.CodeConflict, msg, ErrRegistryRevisionConflict)
			}
			var appErr *kernel.AppError
			if errors.As(err, &appErr) {
				return PluginView{}, RecordSnapshot{}, appErr
			}
			return PluginView{}, RecordSnapshot{}, fmt.Errorf("保存插件注册表失败：%w", err)
		}
		if reloadErr := c.reloadWithContextLocked(ctx); reloadErr != nil {
			if revertRev, revertErr := c.persistRestoreSnapshotLocked(ctx, plan.id, actualPrevious); revertErr == nil {
				broadcastRev = revertRev
			}
			_ = c.reloadWithContextLocked(ctx)
			if plan.createdPackage && plan.stagedPackage != "" {
				c.removeUnreferencedPackageLocked(stored, plan.stagedPackage)
			}
			return PluginView{}, RecordSnapshot{}, reloadErr
		}
		// 孤儿 Blob 回收后置到阶段 3 外部 PG 事务确认成功后的 CleanupCommittedPlan，
		// 确保阶段 3 失败执行 RestoreRecord 时原版本 Blob 100% 完好无损。
		broadcastRev = newRev
		if plan.kind == mutationKindDelete || plan.kind == mutationKindWithdraw {
			return PluginView{}, actualPrevious, nil
		}
		if loaded, ok := c.snap.Load().plugins[plan.id]; ok {
			return loaded.view(), actualPrevious, nil
		}
		return PluginView{}, actualPrevious, errors.New("插件保存后未加载")
	}()
	if broadcastRev > 0 {
		c.broadcastRevision(broadcastRev)
	}
	return view, prev, err
}

// RestoreRecord 在单一 c.mutationMu 锁下将注册表中 id 精确恢复为 previous，
// 100% 无损保留原 History/Withdrawn/Enabled/InstalledAt 等全部字段并执行单次重载；
// 同步写回权威存储、清理孤儿 Blob 并广播最新 revision 通知其他实例。
// 回滚成功后如原活跃记录引入了无引用的新包文件，一并安全清理，避免磁盘孤儿包残留。
func (c *Center) RestoreRecord(id string, previous RecordSnapshot) error {
	targetID := strings.TrimSpace(id)
	if targetID == "" {
		return nil
	}
	var broadcastRev int64
	err := func() error {
		c.mutationMu.Lock()
		defer c.mutationMu.Unlock()

		ctx := context.Background()
		stored, _, err := c.readRegistryLocked(ctx)
		if err != nil {
			return err
		}
		currentRec, _, found := findRegistryRecord(stored, targetID)
		var rolledBackPackages []string
		if found {
			if currentRec.PackagePath != "" {
				rolledBackPackages = append(rolledBackPackages, filepath.Base(currentRec.PackagePath))
			}
			for _, release := range currentRec.History {
				if release.SHA256 != "" {
					rolledBackPackages = append(rolledBackPackages, release.SHA256+".yingce-plugin")
				}
			}
		}

		newRev, persistErr := c.persistRestoreSnapshotLocked(ctx, targetID, previous)
		if persistErr != nil {
			return fmt.Errorf("恢复插件注册表失败：%w", persistErr)
		}
		if err := c.reloadWithContextLocked(ctx); err != nil {
			return err
		}
		if _, pruneErr := c.store.PruneOrphanBlobs(ctx); pruneErr != nil {
			slog.Warn("plugin runtime prune orphan blobs failed after restore", "plugin_id", targetID, "err", pruneErr)
		}
		broadcastRev = newRev
		if afterStored, _, readErr := c.readRegistryLocked(ctx); readErr == nil {
			for _, pkgFile := range rolledBackPackages {
				c.removeUnreferencedPackageLocked(afterStored, pkgFile)
			}
		}
		return nil
	}()
	if broadcastRev > 0 {
		c.broadcastRevision(broadcastRev)
	}
	return err
}

// DiscardStaged 在未提交或提交失败后安全清理本次 Stage 新写入且无引用的内容寻址包文件。
func (c *Center) DiscardStaged(plan StagedMutation) {
	if !plan.createdPackage || plan.stagedPackage == "" {
		return
	}
	c.mutationMu.Lock()
	defer c.mutationMu.Unlock()
	stored, _, err := c.readRegistryLocked(context.Background())
	if err != nil {
		return
	}
	c.removeUnreferencedPackageLocked(stored, plan.stagedPackage)
}

// CleanupCommittedPlan 在阶段 3 外部 PG 事务提交确认成功后，清理孤儿 Blob 与被替换/卸载且全量注册表已零引用的旧包文件。
func (c *Center) CleanupCommittedPlan(plan StagedMutation) {
	if !plan.Changed() {
		return
	}
	c.mutationMu.Lock()
	defer c.mutationMu.Unlock()
	ctx := context.Background()
	if c.store != nil {
		if _, pruneErr := c.store.PruneOrphanBlobs(ctx); pruneErr != nil {
			slog.Warn("plugin runtime prune orphan blobs failed after commit", "plugin_id", plan.id, "err", pruneErr)
		}
	}
	if plan.removeOnCommit == "" {
		return
	}
	stored, _, err := c.readRegistryLocked(ctx)
	if err != nil {
		return
	}
	c.removeUnreferencedPackageLocked(stored, plan.removeOnCommit)
}

func (c *Center) PackageBytes(id string) ([]byte, string, error) {
	rec, ok := c.snap.Load().plugins[strings.TrimSpace(id)]
	if !ok {
		return nil, "", kernel.NotFound(fmt.Sprintf("插件 %q 不存在", id))
	}
	if rec.PackagePath == "" {
		return nil, "", kernel.NotFound(fmt.Sprintf("插件 %q 没有可下载的包文件", id))
	}
	cachePath := filepath.Join(c.packageDir, filepath.Base(rec.PackagePath))
	if data, err := os.ReadFile(cachePath); err == nil {
		return data, rec.FileName, nil
	}
	if c.store != nil && isValidSHA256Hex(rec.PackageSHA256) {
		if data, found, err := c.ensurePackageArchiveCached(context.Background(), rec.PackageSHA256); err == nil && found {
			return data, rec.FileName, nil
		}
	}
	manifestPath := filepath.Join(rec.PackagePath, manifestFileName)
	if _, err := os.Stat(manifestPath); err != nil {
		return nil, "", fmt.Errorf("读取插件包失败：%w", err)
	}
	return packManifestDir(rec.PackagePath)
}

func (c *Center) VerifiedRequestManifest(id string, release PackageVersion, enabled bool) (*protocol.Manifest, error) {
	if _, err := parseSHA256(release.SHA256); err != nil {
		return nil, fmt.Errorf("请求插件 %s@%s 包摘要无效", id, release.Version)
	}
	data, err := os.ReadFile(filepath.Join(c.packageDir, release.SHA256+".yingce-plugin"))
	if err != nil && c.store != nil {
		if cached, found, fetchErr := c.ensurePackageArchiveCached(context.Background(), release.SHA256); fetchErr == nil && found {
			data, err = cached, nil
		}
	}
	if err != nil {
		return nil, fmt.Errorf("读取请求插件 %s@%s：%w", id, release.Version, err)
	}
	if pluginHash(data) != release.SHA256 {
		return nil, fmt.Errorf("请求插件 %s@%s 包摘要校验失败", id, release.Version)
	}
	pkg, err := protocol.ParsePluginPackage(data)
	if err != nil {
		return nil, err
	}
	if pkg.Manifest.Metadata.ID != id || pkg.Manifest.Metadata.Version != release.Version {
		return nil, fmt.Errorf("请求插件 %s@%s 与原包清单不符", id, release.Version)
	}
	pkg.Manifest.Metadata.Enabled = enabled
	return &pkg.Manifest, nil
}

func retainRequestPackage(record registryRecord, next protocol.Manifest, digest string) ([]PackageVersion, error) {
	history := append([]PackageVersion(nil), record.History...)
	if record.PackageSHA256 == "" || record.PackagePath == "" {
		return history, nil
	}
	var previous protocol.Manifest
	if err := json.Unmarshal(record.Raw, &previous); err != nil {
		return nil, err
	}
	if len(previous.Contributes.Providers) == 0 {
		return history, nil
	}
	if len(next.Contributes.Providers) == 0 {
		return nil, kernel.NewAppError(kernel.CodeConflict, "已安装请求插件的新版本必须继续提供请求协议。")
	}
	if previous.Metadata.Version != next.Metadata.Version {
		history = append(history, PackageVersion{Version: previous.Metadata.Version, SHA256: record.PackageSHA256})
	} else if record.PackageSHA256 != digest {
		return nil, kernel.NewAppError(kernel.CodeConflict, "该版本的请求插件已安装，但包摘要不同。请发布新版本。")
	}
	for index, release := range history {
		if release.Version != next.Metadata.Version {
			continue
		}
		if release.SHA256 != digest {
			return nil, kernel.NewAppError(kernel.CodeConflict, "该版本的请求插件已安装，但包摘要不同。请发布新版本。")
		}
		return append(history[:index], history[index+1:]...), nil
	}
	return history, nil
}

// checkBuiltInReplacement 严格禁止任何上传包覆盖内置/官方插件（无支付插件豁免）。
func checkBuiltInReplacement(source string) error {
	if !isBuiltInSource(source) {
		return nil
	}
	return kernel.NewAppError(kernel.CodeConflict, "内置插件不能通过上传覆盖，请随影策版本更新。")
}

// packageContainsBackendPayload 检查插件包内是否携带 backend/ 下的后端可执行载荷。
func packageContainsBackendPayload(files map[string][]byte) bool {
	for name := range files {
		if strings.HasPrefix(name, "backend/") {
			return true
		}
	}
	return false
}

func isPaymentManifest(manifest protocol.Manifest) bool {
	backend := strings.TrimSpace(manifest.Runtime.Backend)
	return len(manifest.Contributes.PaymentProviders) > 0 && (backend == "" || strings.EqualFold(backend, "rpc"))
}

func isBuiltInSource(source string) bool {
	return source == OriginOfficial || source == OriginSystem
}

// writePluginFile 将不可变内容寻址包原子落盘；若磁盘已存在同摘要内容则直接复用并返回 created=false。
func writePluginFile(path string, data []byte, expectedHash string) (bool, error) {
	if existing, err := os.ReadFile(path); err == nil && pluginHash(existing) == expectedHash {
		return false, nil
	}
	tmpFile, err := os.CreateTemp(filepath.Dir(path), ".plugin-pkg-*.tmp")
	if err != nil {
		return false, err
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmpFile.Chmod(0o600); err != nil {
		_ = tmpFile.Close()
		return false, err
	}
	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		return false, err
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return false, err
	}
	if err := tmpFile.Close(); err != nil {
		return false, err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return false, err
	}
	cleanup = false
	return true, nil
}
