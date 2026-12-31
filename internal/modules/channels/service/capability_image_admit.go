package service

import (
	"mfncanvas/internal/platform/kernel"

	"encoding/json"
	"strings"
)

func GenerationInputFromTaskMap(task map[string]any) (Input, error) {
	if task == nil {
		return Input{}, kernel.BadRequest("任务输入不能为空")
	}
	encoded, err := json.Marshal(task)
	if err != nil {
		return Input{}, kernel.BadRequest("任务输入格式无效")
	}
	var input Input
	if err := json.Unmarshal(encoded, &input); err != nil {
		return Input{}, kernel.BadRequest("任务输入格式无效")
	}
	HoistConfigImageParameters(&input, task)
	if mode, _ := task["mode"].(string); strings.TrimSpace(mode) != "" {
		input.Mode = strings.TrimSpace(mode)
	}
	return input, nil
}

func AdmitImageTaskInputWithOptions(task map[string]any, protocolID string, profile *ModelCapabilityConfig, opts CapabilityValidationOptions) error {
	if task == nil || profile == nil || profile.Image == nil {
		return nil
	}
	gen, err := GenerationInputFromTaskMap(task)
	if err != nil {
		return err
	}
	gen.Mode = "image"
	AttachCapabilityToInput(&gen, profile)
	gen.Config.InterfaceType = strings.TrimSpace(protocolID)
	if err := ImageSizePresetReadyError(profile.Image, gen.Config.InterfaceType); err != nil {
		return kernel.BadRequest(err.Error())
	}
	if err := ValidateImageTaskWithResolvedSizeWithOptions(task, &gen, profile.Image, opts); err != nil {
		return kernel.BadRequest(err.Error())
	}
	return nil
}

func AdmitVideoTaskInput(task map[string]any, protocolID string, profile *ModelCapabilityConfig) error {
	return AdmitVideoTaskInputWithOptions(task, protocolID, profile, CapabilityValidationOptions{})
}

func AdmitVideoTaskInputWithOptions(task map[string]any, protocolID string, profile *ModelCapabilityConfig, opts CapabilityValidationOptions) error {
	if task == nil || profile == nil || profile.Video == nil {
		return nil
	}
	gen, err := GenerationInputFromTaskMap(task)
	if err != nil {
		return err
	}
	gen.Mode = "video"
	AttachCapabilityToInput(&gen, profile)
	gen.Config.InterfaceType = strings.TrimSpace(protocolID)
	ApplyAutoDLVideoScreenSpec(&gen, profile.Video)
	if channelID := strings.TrimSpace(gen.Config.ChannelID); channelID != "" && !strings.EqualFold(channelID, "custom") {
		ApplyFixedVideoResolution(&gen, profile.Video)
	}
	if config, ok := task["config"].(map[string]any); ok {
		config["size"] = gen.Config.Size
		config["vquality"] = gen.Config.VQuality
	}
	if err := ValidateVideoTaskWithOptions(profile.Video, &gen, opts); err != nil {
		return kernel.BadRequest(err.Error())
	}
	writeAdmittedVideoConfig(task, gen)
	return nil
}

func writeAdmittedVideoConfig(task map[string]any, gen Input) {
	config, _ := task["config"].(map[string]any)
	if config == nil {
		config = map[string]any{}
		task["config"] = config
	}
	config["size"] = gen.Config.Size
	config["vquality"] = gen.Config.VQuality
	config["videoSeconds"] = gen.Config.VideoSeconds
}
