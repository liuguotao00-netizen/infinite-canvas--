package application

import (
	"fmt"
	kernel "mfncanvas/internal/platform/kernel"

	generationservice "mfncanvas/internal/modules/generation/service"
)

func ImageURLsFromDeclarativeResult(result map[string]interface{}) ([]string, string, int64, error) {
	collect := func(key string) ([]string, string, int64, error) {
		raw, ok := result[key]
		if !ok {
			return nil, "", 0, fmt.Errorf("声明式结果缺少 %s", key)
		}
		switch items := raw.(type) {
		case []string:
			if len(items) == 0 {
				return nil, "", 0, fmt.Errorf("声明式结果没有图片地址")
			}
			return items, "", 0, nil
		case []interface{}:
			urls := make([]string, 0, len(items))
			var mimeType string
			var size int64
			for _, item := range items {
				m, ok := item.(map[string]interface{})
				if !ok {
					continue
				}
				u := kernel.FirstNonBlankRaw(generationservice.MapString(m, "dataUrl"), generationservice.MapString(m, "url"))
				if u == "" {
					continue
				}
				urls = append(urls, u)
				if mimeType == "" {
					mimeType = generationservice.MapString(m, "mimeType")
				}
				if v, ok := m["bytes"].(int); ok {
					size += int64(v)
				}
				if v, ok := m["bytes"].(float64); ok {
					size += int64(v)
				}
			}
			if len(urls) == 0 {
				return nil, "", 0, fmt.Errorf("声明式结果没有图片地址")
			}
			return urls, mimeType, size, nil
		}
		return nil, "", 0, fmt.Errorf("声明式图片结果格式无效")
	}
	if urls, mime, size, err := collect("images"); err == nil {
		return urls, mime, size, nil
	} else if u := generationservice.MapString(result, "url"); u != "" {
		return []string{u}, generationservice.MapString(result, "mimeType"), 0, nil
	} else {
		return nil, "", 0, err
	}
}

func AudioURLFromDeclarativeResult(result map[string]interface{}) (string, string, int64, error) {
	if item, ok := result["audio"].(map[string]interface{}); ok {
		u := kernel.FirstNonBlankRaw(generationservice.MapString(item, "dataUrl"), generationservice.MapString(item, "url"))
		if u != "" {
			return u, generationservice.MapString(item, "mimeType"), 0, nil
		}
	}
	if urls, ok := result["audios"].([]interface{}); ok && len(urls) > 0 {
		if m, ok := urls[0].(map[string]interface{}); ok {
			u := kernel.FirstNonBlankRaw(generationservice.MapString(m, "dataUrl"), generationservice.MapString(m, "url"))
			if u != "" {
				return u, generationservice.MapString(m, "mimeType"), 0, nil
			}
		}
	}
	if u := generationservice.MapString(result, "url"); u != "" {
		return u, generationservice.MapString(result, "mimeType"), 0, nil
	}
	return "", "", 0, fmt.Errorf("声明式结果没有音频地址")
}
