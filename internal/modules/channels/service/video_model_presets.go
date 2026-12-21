package service

import (
	"embed"
	"encoding/json"
	"slices"
	"strings"
)

//go:embed video_model_presets.json
var videoModelPresetsFS embed.FS

// OfficialVideoPresetEntry 是官方视频能力预设的原始条目（供管理端查询）。
type OfficialVideoPresetEntry struct {
	Provider string                `json:"provider"`
	Models   []string              `json:"models"`
	Video    VideoCapabilityConfig `json:"video"`
}

// PresetCatalog 是嵌入视频能力预设表的一次性解析结果。
// 由 bootstrap 构造一次并注入；所有查询返回深拷贝，调用方修改不会污染实例数据。
type PresetCatalog struct {
	entries  []OfficialVideoPresetEntry
	profiles map[[2]string]VideoCapabilityConfig
}

// NewPresetCatalog 解析嵌入的官方视频能力预设表并构建查找索引。
func NewPresetCatalog() (*PresetCatalog, error) {
	raw, err := videoModelPresetsFS.ReadFile("video_model_presets.json")
	if err != nil {
		return nil, err
	}
	var entries []OfficialVideoPresetEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, err
	}
	profiles := make(map[[2]string]VideoCapabilityConfig)
	for _, preset := range entries {
		for _, name := range preset.Models {
			profiles[[2]string{preset.Provider, name}] = preset.Video
		}
	}
	return &PresetCatalog{entries: entries, profiles: profiles}, nil
}

// Entries 返回全部官方视频能力预设条目的深拷贝。
func (c *PresetCatalog) Entries() []OfficialVideoPresetEntry {
	if c == nil {
		return nil
	}
	out := make([]OfficialVideoPresetEntry, len(c.entries))
	for i, entry := range c.entries {
		out[i] = OfficialVideoPresetEntry{
			Provider: entry.Provider,
			Models:   slices.Clone(entry.Models),
			Video:    cloneVideoCapabilityConfig(entry.Video),
		}
	}
	return out
}

// Lookup 按协议与模型名查询视频能力预设，返回深拷贝；未命中返回 nil。
func (c *PresetCatalog) Lookup(provider, modelName string) *VideoCapabilityConfig {
	if c == nil {
		return nil
	}
	lookupProvider := strings.TrimSpace(provider)
	lookupModel := strings.TrimSpace(modelName)
	profile, ok := c.profiles[[2]string{lookupProvider, lookupModel}]
	if !ok {
		profile, ok = c.profiles[[2]string{lookupProvider, "*"}]
	}
	if !ok {
		profile, ok = c.profiles[[2]string{lookupProvider, ""}]
	}
	if !ok {
		return nil
	}
	cloned := cloneVideoCapabilityConfig(profile)
	return &cloned
}

// cloneVideoCapabilityConfig 深拷贝视频能力预设的全部切片、指针与 map，
// 防止调用方修改返回配置时污染预设注册表。
func cloneVideoCapabilityConfig(in VideoCapabilityConfig) VideoCapabilityConfig {
	out := in
	out.Ratios = slices.Clone(in.Ratios)
	out.Resolutions = slices.Clone(in.Resolutions)
	out.Operations = slices.Clone(in.Operations)
	out.Duration.Values = slices.Clone(in.Duration.Values)
	if in.DurationSupported != nil {
		v := *in.DurationSupported
		out.DurationSupported = &v
	}
	if in.References.MaxTotalVideoDuration != nil {
		v := *in.References.MaxTotalVideoDuration
		out.References.MaxTotalVideoDuration = &v
	}
	if in.References.MaxTotalAudioDuration != nil {
		v := *in.References.MaxTotalAudioDuration
		out.References.MaxTotalAudioDuration = &v
	}
	if in.FixedScreenSpec != nil {
		spec := *in.FixedScreenSpec
		spec.Ratios = slices.Clone(in.FixedScreenSpec.Ratios)
		spec.Resolutions = slices.Clone(in.FixedScreenSpec.Resolutions)
		out.FixedScreenSpec = &spec
	}
	if in.Draft != nil {
		draft := *in.Draft
		draft.FinalResolutions = slices.Clone(in.Draft.FinalResolutions)
		out.Draft = &draft
	}
	if in.Processing != nil {
		processing := *in.Processing
		processing.FPSOptions = slices.Clone(in.Processing.FPSOptions)
		out.Processing = &processing
	}
	if in.ModeLimits != nil {
		limits := make(map[string]VideoModeLimit, len(in.ModeLimits))
		for key, limit := range in.ModeLimits {
			limit.InputRoles = slices.Clone(limit.InputRoles)
			limit.Ratios = slices.Clone(limit.Ratios)
			limits[key] = limit
		}
		out.ModeLimits = limits
	}
	return out
}
