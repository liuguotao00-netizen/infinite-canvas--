package generation

import (
	_ "embed"
	"encoding/json"
	"slices"
	"strings"
)

//go:embed video_model_presets.json
var videoModelPresetsJSON []byte

var videoModelPresets = func() map[[2]string]VideoCapabilityConfig {
	var presets []struct {
		Provider string
		Models   []string
		Video    VideoCapabilityConfig
	}
	if err := json.Unmarshal(videoModelPresetsJSON, &presets); err != nil {
		panic(err)
	}
	profiles := make(map[[2]string]VideoCapabilityConfig)
	for _, preset := range presets {
		for _, name := range preset.Models {
			profiles[[2]string{preset.Provider, name}] = preset.Video
		}
	}
	return profiles
}()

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
