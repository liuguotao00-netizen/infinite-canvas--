package pluginruntime

import (
	"encoding/json"

	"mfncanvas/internal/shared/protocol"
)

// packageManifestEnabled 读取官方包 manifest.json 的 enabled 字段；磁盘为 true 时应用作运行时启用基准，避免历史 invalid 状态把支付插件永久禁用。
func packageManifestEnabled(raw []byte, manifest protocol.Manifest) bool {
	if manifest.Metadata.Enabled {
		return true
	}
	var wire struct {
		Enabled *bool `json:"enabled"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return false
	}
	return wire.Enabled != nil && *wire.Enabled
}
