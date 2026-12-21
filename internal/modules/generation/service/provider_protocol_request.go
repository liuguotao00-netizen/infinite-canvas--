package service

func ProtocolImageParameterValues(values map[string]any) map[string]any {
	if values == nil {
		return nil
	}
	result := make(map[string]any, len(values))
	for name, value := range values {
		// size 走 AspectRatio，保留路由上已经换算好的像素尺寸。
		if name == "size" {
			continue
		}
		result[name] = value
	}
	return result
}
