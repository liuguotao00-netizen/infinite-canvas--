package application

import (
	kernel "mfncanvas/internal/platform/kernel"

	generationsvc "mfncanvas/internal/modules/generation/service"
)

func TaskResultMediaURLs(result map[string]any, kind string) ([]string, string) {
	if urls := generationsvc.UniqueTaskStrings(generationsvc.TaskStringList(result["image_urls"])); len(urls) > 0 {
		return urls, kernel.FirstNonBlankRaw(kind, "image")
	}
	if urls := generationsvc.UniqueTaskStrings(generationsvc.TaskStringList(result["urls"])); len(urls) > 0 {
		return urls, kind
	}
	if url := generationsvc.TaskResultString(result, "url"); url != "" {
		return []string{url}, kind
	}
	for _, candidate := range []struct{ key, media string }{
		{"video_url", "video"},
		{"audio_url", "audio"},
		{"image_url", "image"},
	} {
		if url := generationsvc.TaskResultString(result, candidate.key); url != "" {
			return []string{url}, kernel.FirstNonBlankRaw(kind, candidate.media)
		}
	}
	return nil, kind
}
