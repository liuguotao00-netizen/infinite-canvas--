package generation

import (
	"strconv"
	"strings"
)

// BuildProtocolImageParameters 按 capabilityConfig 默认值、Config 字段与客户端覆盖合并 imageParameters。
func BuildProtocolImageParameters(input Input) map[string]any {
	if strings.ToLower(strings.TrimSpace(input.Mode)) != "image" {
		return cloneAnyMap(input.ImageParameters)
	}
	out := map[string]any{}
	profile := input.Config.CapabilityConfig
	if profile != nil && profile.Image != nil {
		img := profile.Image
		for _, param := range img.Parameters {
			if param.Enabled != nil && !*param.Enabled {
				continue
			}
			if param.Default != nil {
				out[param.Name] = param.Default
			}
		}
		sizeKey := strings.TrimSpace(img.Size.Parameter)
		if sizeKey == "" {
			sizeKey = "size"
		}
		if v := strings.TrimSpace(input.Config.Size); v != "" {
			out[sizeKey] = v
		}
		if img.Quality.Supported {
			if v := strings.TrimSpace(input.Config.Quality); v != "" {
				if key := imageParameterNameForBinding(img.Parameters, "quality"); key != "" {
					out[key] = v
				} else {
					out["quality"] = v
				}
			}
		}
		if img.Resolution.Supported {
			if key := imageParameterNameForBinding(img.Parameters, "imageResolution"); key != "" {
				if v := strings.TrimSpace(input.Config.ImageResolution); v != "" {
					out[key] = v
				} else if v := strings.TrimSpace(img.Resolution.Default); v != "" {
					out[key] = v
				}
			}
		}
		if img.TransparentBackground.Supported {
			key := imageParameterNameForBinding(img.Parameters, "transparentBackground")
			if key == "" {
				key = "transparentBackground"
			}
			if v := strings.TrimSpace(input.Config.TransparentBackground); v != "" {
				if parsed, ok := parseBoolish(v); ok {
					out[key] = parsed
				}
			} else {
				out[key] = img.TransparentBackground.Default
			}
		}
		if count := imageCountFromConfig(input.Config.Count); count > 0 {
			key := imageCountParameterName(img.Parameters)
			out[key] = count
		}
	}
	for key, value := range input.ImageParameters {
		out[key] = value
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func imageCountFromConfig(count string) int {
	count = strings.TrimSpace(count)
	if count == "" {
		return 0
	}
	n, err := strconv.Atoi(count)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

func imageCountParameterName(params []ImageProtocolParameter) string {
	if key := imageParameterNameForBinding(params, "imageCount"); key != "" {
		return key
	}
	for _, param := range params {
		if param.Name == "count" {
			return param.Name
		}
	}
	return "count"
}

func imageParameterNameForBinding(params []ImageProtocolParameter, binding string) string {
	binding = strings.TrimSpace(binding)
	for _, param := range params {
		if strings.TrimSpace(param.Binding) == binding {
			return param.Name
		}
	}
	for _, param := range params {
		if param.Name == binding {
			return param.Name
		}
	}
	return ""
}

func parseBoolish(value string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true, true
	case "0", "false", "no", "off":
		return false, true
	default:
		return false, false
	}
}

func cloneAnyMap(values map[string]any) map[string]any {
	if len(values) == 0 {
		return nil
	}
	out := make(map[string]any, len(values))
	for key, value := range values {
		out[key] = value
	}
	return out
}
