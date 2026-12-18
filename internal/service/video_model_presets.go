package service

import "mfncanvas/internal/generation"

// OfficialVideoModelPresets 返回官方视频能力预设（单一真相源在后端内嵌 JSON）。
func OfficialVideoModelPresets() []generation.OfficialVideoPresetEntry {
	return generation.OfficialVideoPresets()
}
