package application

import (
	channelssvc "mfncanvas/internal/modules/channels/service"

	"fmt"
	"strings"
)

// applyImageParameterValues 把尺寸、质量、数量和透明背景并入已声明参数并校验。
// 未声明的键（包括 admission 信封）会失败，不会进入出站 ImageParameters。
func ApplyImageParameterValues(input *channelssvc.Input) error {
	if input == nil || strings.TrimSpace(input.Mode) != "image" {
		return nil
	}
	profile := input.ImageCapability
	if profile == nil && input.Config.CapabilityConfig != nil {
		profile = input.Config.CapabilityConfig.Image
	}
	if profile == nil || profile.Parameters == nil {
		return nil
	}
	parameters := channelssvc.GenerationImageParametersToProtocol(profile.Parameters)
	values := channelssvc.DeclaredImageParameterValues(map[string]any{
		"size": input.Config.Size, "imageResolution": input.Config.ImageResolution, "quality": input.Config.Quality,
		"count": input.Config.Count, "transparentBackground": input.Config.TransparentBackground,
		"imageParameters": input.ImageParameters,
	}, parameters)
	protocolID := strings.TrimSpace(input.Config.InterfaceType)
	for _, field := range profile.Parameters {
		if field.Name == "size" && channelssvc.ImageProtocolParameterAccepts(field, values["size"]) {
			continue
		}
		if field.Name != "size" {
			continue
		}
		sizeText := fmt.Sprint(values["size"])
		if pixels := channelssvc.ResolveImageTaskSizeForContract(profile, protocolID, sizeText, input.Config.ImageResolution); field.Encoding == "pixels" && channelssvc.ImageProtocolParameterAccepts(field, pixels) {
			values["size"] = pixels
		} else if ratio := channelssvc.ImageSizeRatioForContract(profile, sizeText, input.Config.ImageResolution); ratio != "" && channelssvc.ImageProtocolParameterAccepts(field, ratio) {
			values["size"] = ratio
		}
	}
	resolved, err := channelssvc.ResolveImageParameterValues(parameters, values)
	if err != nil {
		return err
	}
	input.ImageParameters = resolved
	assignResolvedImageField := func(name string, dest *string) {
		value, ok := resolved[name]
		if !ok || value == nil {
			return
		}
		text := strings.TrimSpace(fmt.Sprint(value))
		if text == "" || text == "<nil>" {
			return
		}
		*dest = text
	}
	assignResolvedImageField("size", &input.Config.Size)
	assignResolvedImageField("imageResolution", &input.Config.ImageResolution)
	assignResolvedImageField("quality", &input.Config.Quality)
	assignResolvedImageField("count", &input.Config.Count)
	assignResolvedImageField("transparentBackground", &input.Config.TransparentBackground)
	if channelssvc.ImageSizePixelOutboundForContract(profile, protocolID) {
		pixels := channelssvc.ResolveImageTaskSizeForContract(profile, protocolID, input.Config.Size, input.Config.ImageResolution)
		input.Config.Size = pixels
		if strings.Contains(pixels, ":") {
			return fmt.Errorf("当前比例与分辨率缺少明确的像素尺寸映射")
		}
		for _, field := range profile.Parameters {
			if field.Name == "size" && channelssvc.ImageProtocolParameterAccepts(field, input.Config.Size) {
				input.ImageParameters["size"] = input.Config.Size
			}
		}
	} else {
		for _, field := range profile.Parameters {
			if field.Name == "size" && channelssvc.ImageProtocolParameterEnabled(field) && field.Encoding == "ratio" && strings.Contains(input.Config.Size, "x") {
				ratio := channelssvc.ImageSizeRatioForContract(profile, input.Config.Size, input.Config.ImageResolution)
				if ratio == "" {
					return fmt.Errorf("当前像素尺寸缺少明确的比例映射")
				}
				input.Config.Size = ratio
			}
		}
	}
	return nil
}
