package generation

import (
	_ "embed"
	"encoding/json"
	"slices"
	"strings"
)

//go:embed video_model_presets.json
var videoModelPresetsJSON []byte

// OfficialVideoPresetEntry 是官方视频能力预设的原始条目（供管理端查询）。
type OfficialVideoPresetEntry struct {
	Provider string                `json:"provider"`
	Models   []string              `json:"models"`
	Video    VideoCapabilityConfig `json:"video"`
}

var officialVideoPresetEntries = func() []OfficialVideoPresetEntry {
	var presets []OfficialVideoPresetEntry
	if err := json.Unmarshal(videoModelPresetsJSON, &presets); err != nil {
		panic(err)
	}
	return presets
}()

var videoModelPresets = func() map[[2]string]VideoCapabilityConfig {
	profiles := make(map[[2]string]VideoCapabilityConfig)
	for _, preset := range officialVideoPresetEntries {
		for _, name := range preset.Models {
			profiles[[2]string{preset.Provider, name}] = preset.Video
		}
	}
	return profiles
}()

// OfficialVideoPresets 返回全部官方视频能力预设条目副本。
func OfficialVideoPresets() []OfficialVideoPresetEntry {
	out := make([]OfficialVideoPresetEntry, len(officialVideoPresetEntries))
	for i, entry := range officialVideoPresetEntries {
		out[i] = OfficialVideoPresetEntry{Provider: entry.Provider, Models: slices.Clone(entry.Models), Video: entry.Video}
	}
	return out
}

func OfficialVideoPreset(provider, modelName string) *VideoCapabilityConfig {
	lookupProvider := strings.TrimSpace(provider)
	profile, ok := videoModelPresets[[2]string{lookupProvider, strings.TrimSpace(modelName)}]
	if !ok {
		profile, ok = videoModelPresets[[2]string{lookupProvider, "*"}]
	}
	if !ok {
		profile, ok = videoModelPresets[[2]string{lookupProvider, ""}]
	}
	if !ok {
		return nil
	}
	profile.Ratios = slices.Clone(profile.Ratios)
	profile.Resolutions = slices.Clone(profile.Resolutions)
	profile.Operations = slices.Clone(profile.Operations)
	profile.Duration.Values = slices.Clone(profile.Duration.Values)
	if profile.References.MaxTotalVideoDuration != nil {
		copied := *profile.References.MaxTotalVideoDuration
		profile.References.MaxTotalVideoDuration = &copied
	}
	if profile.References.MaxTotalAudioDuration != nil {
		copied := *profile.References.MaxTotalAudioDuration
		profile.References.MaxTotalAudioDuration = &copied
	}
	return &profile
}
