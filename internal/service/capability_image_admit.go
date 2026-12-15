package service

import (
	"encoding/json"
	"strings"

	"mfncanvas/internal/generation"
)

func generationInputFromTaskMap(task map[string]any) (generation.Input, error) {
	if task == nil {
		return generation.Input{}, BadAuthRequest("任务输入不能为空")
	}
	encoded, err := json.Marshal(task)
	if err != nil {
		return generation.Input{}, BadAuthRequest("任务输入格式无效")
	}
	var input generation.Input
	if err := json.Unmarshal(encoded, &input); err != nil {
		return generation.Input{}, BadAuthRequest("任务输入格式无效")
	}
	hoistConfigImageParameters(&input, task)
	if mode, _ := task["mode"].(string); strings.TrimSpace(mode) != "" {
		input.Mode = strings.TrimSpace(mode)
	}
	return input, nil
}

func admitImageTaskInput(task map[string]any, protocolID string, profile *generation.ModelCapabilityConfig) error {
	if task == nil || profile == nil || profile.Image == nil {
		return nil
	}
	gen, err := generationInputFromTaskMap(task)
	if err != nil {
		return err
	}
	gen.Mode = "image"
	generation.AttachCapabilityToInput(&gen, profile)
	gen.Config.InterfaceType = strings.TrimSpace(protocolID)
	if err := applyImageParameterValues(&gen); err != nil {
		return err
	}
	if err := generation.AdmitImageRequest(&gen); err != nil {
		return BadAuthRequest(err.Error())
	}
	writeAdmittedImageConfig(task, gen)
	return nil
}

func writeAdmittedImageConfig(task map[string]any, gen generation.Input) {
	config, _ := task["config"].(map[string]any)
	if config == nil {
		config = map[string]any{}
		task["config"] = config
	}
	if len(gen.ImageParameters) > 0 {
		config["imageParameters"] = gen.ImageParameters
	} else {
		delete(config, "imageParameters")
	}
	config["size"] = gen.Config.Size
	config["quality"] = gen.Config.Quality
	config["imageResolution"] = gen.Config.ImageResolution
	config["count"] = gen.Config.Count
	config["transparentBackground"] = gen.Config.TransparentBackground
}

func admitVideoTaskInput(task map[string]any, protocolID string, profile *generation.ModelCapabilityConfig) error {
	if task == nil || profile == nil || profile.Video == nil {
		return nil
	}
	gen, err := generationInputFromTaskMap(task)
	if err != nil {
		return err
	}
	gen.Mode = "video"
	generation.AttachCapabilityToInput(&gen, profile)
	gen.Config.InterfaceType = strings.TrimSpace(protocolID)
	generation.ApplyDraftRequestResolution(&gen)
	if err := generation.AdmitVideoRequest(&gen); err != nil {
		return BadAuthRequest(err.Error())
	}
	writeAdmittedVideoConfig(task, gen)
	return nil
}

func writeAdmittedVideoConfig(task map[string]any, gen generation.Input) {
	config, _ := task["config"].(map[string]any)
	if config == nil {
		config = map[string]any{}
		task["config"] = config
	}
	config["size"] = gen.Config.Size
	config["vquality"] = gen.Config.VQuality
	config["videoSeconds"] = gen.Config.VideoSeconds
}
