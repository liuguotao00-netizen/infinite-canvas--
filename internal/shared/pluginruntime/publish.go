package pluginruntime

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/protocol"
)

// StagePublishDeclarativeProtocol 校验声明式请求协议标识与乐观并发摘要、生成新版本插件包并写入不可变内容寻址缓存。
// 绝不修改持久化注册表与 c.snap，返回待提交计划与原始记录快照。
func (c *Center) StagePublishDeclarativeProtocol(id, expectedSHA256 string, prepare func(nextVersion string) ([]byte, error)) (StagedMutation, RecordSnapshot, error) {
	c.mutationMu.Lock()
	stored, err := c.readRegistry()
	plugins := c.snap.Load().plugins
	c.mutationMu.Unlock()
	if err != nil {
		return StagedMutation{}, RecordSnapshot{}, err
	}

	var existingStored *registryRecord
	if rec, _, found := findRegistryRecord(stored, id); found {
		cloned := cloneRegistryRecord(rec)
		existingStored = &cloned
	}
	if existingStored != nil && isBuiltInSource(existingStored.Source) {
		return StagedMutation{}, RecordSnapshot{}, kernel.BadRequest("内置插件不能覆盖，请使用新的协议标识")
	}

	active, activeExists := plugins[id]
	otherPlugins := make([]record, 0, len(plugins))
	for otherID, rec := range plugins {
		if otherID != id {
			otherPlugins = append(otherPlugins, rec)
		}
	}

	if activeExists {
		if isBuiltInSource(active.Source) {
			return StagedMutation{}, RecordSnapshot{}, kernel.BadRequest("内置插件不能覆盖，请使用新的协议标识")
		}
		var currentManifest protocol.Manifest
		if err := json.Unmarshal(active.Raw, &currentManifest); err != nil || !isEditableDeclarativeManifest(currentManifest) {
			return StagedMutation{}, RecordSnapshot{}, kernel.BadRequest("该标识已被其他类型插件占用，请更换协议标识")
		}
		if expectedSHA256 == "" {
			return StagedMutation{}, RecordSnapshot{}, kernel.NewAppError(http.StatusConflict, "协议标识已存在，请更换标识或刷新后编辑")
		}
		if !strings.EqualFold(active.PackageSHA256, expectedSHA256) {
			return StagedMutation{}, RecordSnapshot{}, kernel.NewAppError(http.StatusConflict, "协议已被其他管理员更新，请刷新后重新编辑")
		}
	} else if expectedSHA256 != "" {
		return StagedMutation{}, RecordSnapshot{}, kernel.NewAppError(http.StatusConflict, "协议已被卸载或变更，请刷新后重试")
	}

	if err := ensureDeclarativeProviderIDAvailable(id, otherPlugins, stored); err != nil {
		return StagedMutation{}, RecordSnapshot{}, err
	}
	nextVersion := nextDeclarativeProtocolVersion(existingStored)
	pkgBytes, err := prepare(nextVersion)
	if err != nil {
		return StagedMutation{}, RecordSnapshot{}, err
	}
	initialPrev := RecordSnapshot{}
	if existingStored != nil {
		initialPrev = snapshotFromRegistryRecord(*existingStored, true)
	}
	plan, previous, err := c.stageInstall(pkgBytes, id+".yingce-plugin", "协议已被其他管理员更新，请刷新后重新编辑", func(manifest protocol.Manifest) error {
		if manifest.Metadata.ID != id {
			return kernel.BadRequest("声明式协议包标识与目标标识不一致")
		}
		return nil
	})
	if err != nil {
		return StagedMutation{}, RecordSnapshot{}, err
	}
	if !sameRecordSnapshot(previous, initialPrev) {
		c.DiscardStaged(plan)
		return StagedMutation{}, RecordSnapshot{}, kernel.NewAppError(http.StatusConflict, "协议已被其他管理员更新，请刷新后重新编辑")
	}
	return plan, previous, nil
}

func isEditableDeclarativeManifest(manifest protocol.Manifest) bool {
	return len(manifest.Contributes.Providers) == 1 && manifest.Metadata.ID != "" &&
		manifest.Metadata.ID == manifest.Contributes.Providers[0].ID
}

func ensureDeclarativeProviderIDAvailable(id string, otherPlugins []record, stored []registryRecord) error {
	for _, other := range otherPlugins {
		if manifestClaimsProviderID(other.Raw, id) {
			return kernel.BadRequest("协议标识已被其他插件占用，请更换标识")
		}
	}
	for _, rec := range stored {
		if rec.ID != id && manifestClaimsProviderID(rec.Raw, id) {
			return kernel.BadRequest("协议标识已被其他插件占用，请更换标识")
		}
	}
	return nil
}

func manifestClaimsProviderID(raw []byte, id string) bool {
	var manifest protocol.Manifest
	if json.Unmarshal(raw, &manifest) != nil {
		return false
	}
	for _, provider := range manifest.Contributes.Providers {
		if provider.ID == id {
			return true
		}
	}
	return false
}

func nextDeclarativeProtocolVersion(record *registryRecord) string {
	if record == nil {
		return "1.0.0"
	}
	used := make(map[string]struct{}, len(record.History)+1)
	maxMajor := 0
	var current protocol.Manifest
	if json.Unmarshal(record.Raw, &current) == nil && current.Metadata.Version != "" {
		used[current.Metadata.Version] = struct{}{}
		maxMajor = max(maxMajor, majorVersionNumber(current.Metadata.Version))
	}
	for _, release := range record.History {
		used[release.Version] = struct{}{}
		maxMajor = max(maxMajor, majorVersionNumber(release.Version))
	}
	major := maxMajor + 1
	for {
		candidate := fmt.Sprintf("%d.0.0", major)
		if _, exists := used[candidate]; !exists {
			return candidate
		}
		major++
	}
}

func majorVersionNumber(version string) int {
	trimmed := strings.TrimPrefix(strings.TrimSpace(version), "v")
	head, _, _ := strings.Cut(trimmed, ".")
	value, err := strconv.Atoi(head)
	if err != nil || value < 0 {
		return 0
	}
	return value
}
