package pluginruntime

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"mfncanvas/internal/kernel"
	"mfncanvas/internal/protocol"
)

func (c *Center) PublishDeclarativeProtocol(id, expectedSHA256 string, prepare func(nextVersion string) ([]byte, error)) (PluginView, error) {
	c.mutationMu.Lock()
	defer c.mutationMu.Unlock()

	stored, err := c.readRegistry()
	if err != nil {
		return PluginView{}, err
	}
	var existingStored *registryRecord
	for index := range stored {
		if stored[index].ID == id {
			existingStored = &stored[index]
			break
		}
	}
	if existingStored != nil && isBuiltInSource(existingStored.Source) {
		return PluginView{}, kernel.BadAuthRequest("内置插件不能覆盖，请使用新的协议标识")
	}

	c.mu.RLock()
	active, activeExists := c.plugins[id]
	otherPlugins := make([]record, 0, len(c.plugins))
	for otherID, rec := range c.plugins {
		if otherID != id {
			otherPlugins = append(otherPlugins, rec)
		}
	}
	c.mu.RUnlock()

	if activeExists {
		if isBuiltInSource(active.Source) {
			return PluginView{}, kernel.BadAuthRequest("内置插件不能覆盖，请使用新的协议标识")
		}
		var currentManifest protocol.Manifest
		if err := json.Unmarshal(active.Raw, &currentManifest); err != nil || !isEditableDeclarativeManifest(currentManifest) {
			return PluginView{}, kernel.BadAuthRequest("该标识已被其他类型插件占用，请更换协议标识")
		}
		if expectedSHA256 == "" {
			return PluginView{}, kernel.NewAppError(http.StatusConflict, "协议标识已存在，请更换标识或刷新后编辑")
		}
		if !strings.EqualFold(active.PackageSHA256, expectedSHA256) {
			return PluginView{}, kernel.NewAppError(http.StatusConflict, "协议已被其他管理员更新，请刷新后重新编辑")
		}
	} else if expectedSHA256 != "" {
		return PluginView{}, kernel.NewAppError(http.StatusConflict, "协议已被卸载或变更，请刷新后重试")
	}

	if err := ensureDeclarativeProviderIDAvailable(id, otherPlugins, stored); err != nil {
		return PluginView{}, err
	}
	nextVersion := nextDeclarativeProtocolVersion(existingStored)
	pkgBytes, err := prepare(nextVersion)
	if err != nil {
		return PluginView{}, err
	}
	result, err := c.installLocked(pkgBytes, id+".yingce-plugin")
	return result.Plugin, err
}

func isEditableDeclarativeManifest(manifest protocol.Manifest) bool {
	return len(manifest.Contributes.Providers) == 1 && manifest.Metadata.ID != "" &&
		manifest.Metadata.ID == manifest.Contributes.Providers[0].ID
}

func ensureDeclarativeProviderIDAvailable(id string, otherPlugins []record, stored []registryRecord) error {
	for _, other := range otherPlugins {
		if manifestClaimsProviderID(other.Raw, id) {
			return kernel.BadAuthRequest("协议标识已被其他插件占用，请更换标识")
		}
	}
	for _, rec := range stored {
		if rec.ID != id && manifestClaimsProviderID(rec.Raw, id) {
			return kernel.BadAuthRequest("协议标识已被其他插件占用，请更换标识")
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