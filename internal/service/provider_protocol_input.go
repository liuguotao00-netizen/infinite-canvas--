package service

import (
	"strconv"
	"strings"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/protocol"
)

func generationInputToRequest(input generation.Input) protocol.GenerationRequest {
	cap := protocol.Capability(strings.TrimSpace(input.Mode))
	resolution := strings.TrimSpace(input.Config.VQuality)
	if cap == protocol.CapabilityImage {
		resolution = strings.TrimSpace(input.Config.Quality)
	}
	req := protocol.GenerationRequest{
		Capability:    cap,
		Model:         strings.TrimSpace(input.Config.Model),
		Prompt:        strings.TrimSpace(input.Prompt),
		Instructions:  strings.TrimSpace(input.Config.SystemPrompt),
		Images:        generationMediaRefs(input.ReferenceImages, "image"),
		Videos:        generationMediaRefs(input.ReferenceVideos, "video"),
		Audios:        generationMediaRefs(input.ReferenceAudios, "audio"),
		AspectRatio:   strings.TrimSpace(input.Config.Size),
		Resolution:    resolution,
		Quality:       strings.TrimSpace(input.Config.Quality),
		InterfaceType: strings.TrimSpace(input.Config.InterfaceType),
		BaseURL:       strings.TrimSpace(input.Config.BaseURL),
		Extra: map[string]any{
			"videoSeconds":       input.Config.VideoSeconds,
			"audioVoice":         input.Config.AudioVoice,
			"audioFormat":        input.Config.AudioFormat,
			"count":              input.Config.Count,
			"videoGenerateAudio": input.Config.VideoGenerateAudio,
			"videoWatermark":     input.Config.VideoWatermark,
		},
	}
	if cap == protocol.CapabilityImage {
		req.ImageParameters = generation.BuildProtocolImageParameters(input)
		if req.ImageCount <= 0 {
			if count, err := strconv.Atoi(strings.TrimSpace(input.Config.Count)); err == nil && count > 0 {
				req.ImageCount = count
			} else if req.ImageParameters != nil {
				if raw, ok := req.ImageParameters["count"]; ok {
					switch n := raw.(type) {
					case int:
						req.ImageCount = n
					case float64:
						req.ImageCount = int(n)
					}
				}
			}
		}
	}
	if cap == protocol.CapabilityVideo {
		if sec, err := strconv.Atoi(strings.TrimSpace(input.Config.VideoSeconds)); err == nil && sec > 0 {
			req.Duration = sec
		}
		if v := strings.TrimSpace(input.Config.VQuality); v != "" {
			req.Resolution = v
		}
		if v := strings.TrimSpace(input.Config.VideoGenerateAudio); v != "" {
			if parsed, ok := parseBoolishConfig(v); ok {
				req.GenerateAudio = parsed
			}
		}
		if v := strings.TrimSpace(input.Config.VideoWatermark); v != "" {
			if parsed, ok := parseBoolishConfig(v); ok {
				req.Watermark = parsed
			}
		}
		req.VideoDraft = generation.VideoDraftFromInput(&input)
	}
	if cap == protocol.CapabilityText {
		req.Instructions = strings.TrimSpace(input.Config.SystemPrompt)
		if messages := protocolMessagesFromHistory(input.TextHistory); len(messages) > 0 {
			req.Messages = messages
			// 历史里已经包含本轮用户输入。再保留 Prompt 会由清单再追加一条 user 消息。
			req.Prompt = ""
			req.Images = nil
			req.Videos = nil
			req.Audios = nil
		}
	}
	return req
}

func protocolMessagesFromHistory(history []generation.TextMessage) []protocol.Message {
	out := make([]protocol.Message, 0, len(history))
	for _, message := range history {
		role := strings.TrimSpace(message.Role)
		if role == "" || message.Content == nil {
			continue
		}
		if text, ok := message.Content.(string); ok && strings.TrimSpace(text) == "" {
			continue
		}
		out = append(out, protocol.Message{Role: role, Content: message.Content})
	}
	return out
}

func parseBoolishConfig(value string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true, true
	case "0", "false", "no", "off":
		return false, true
	default:
		return false, false
	}
}

func generationMediaRefs(items []generation.Media, kind string) []protocol.MediaReference {
	out := make([]protocol.MediaReference, 0, len(items))
	for i, item := range items {
		url := strings.TrimSpace(item.URL)
		data := strings.TrimSpace(item.DataURL)
		if url == "" && data == "" {
			continue
		}
		out = append(out, protocol.MediaReference{
			ID:       item.ID,
			URL:      url,
			DataURL:  data,
			Kind:     kind,
			MIMEType: item.MimeType,
			Name:     item.Name,
			Order:    i,
		})
	}
	return out
}

func protocolTransportFromInput(input generation.Input) protocolTransportConfig {
	return protocolTransportConfig{
		BaseURL:   strings.TrimSpace(input.Config.BaseURL),
		APIKey:    strings.TrimSpace(input.Config.APIKey),
		SecretKey: strings.TrimSpace(input.Config.SecretKey),
		Headers:   input.Config.Headers,
	}
}
