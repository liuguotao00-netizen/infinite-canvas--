package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"regexp"
	"strconv"
	"strings"
)

const (
	MaxGenerationSnapshotBytes = 256 << 10
	MaxGenerationReferences    = 100
)

type ApiLogGenerationSnapshot struct {
	Version    int                         `json:"version"`
	Prompt     string                      `json:"prompt"`
	References []ApiLogGenerationReference `json:"references"`
	Incomplete bool                        `json:"incomplete,omitempty"`
}

type ApiLogGenerationReference struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Label      string `json:"label"`
	Name       string `json:"name"`
	ResourceID string `json:"resourceId,omitempty"`
	Role       string `json:"role,omitempty"`
	SlotKey    string `json:"slotKey,omitempty"`
}

var (
	GenerationLinkPattern    = regexp.MustCompile(`(?i)(?:https?://|data:|asset://)[^\s<>"'` + "`" + `]+`)
	GenerationSecretPattern  = regexp.MustCompile(`(?i)(?:authorization|cookie|set-cookie|x-api-key|x-goog-api-key|api[_-]?key|secret[_-]?key|access[_-]?token|pass[w]ord|token|signature)\s*[:=]\s*(?:"[^"]*"|'[^']*'|[^\s,;}]+)`)
	GenerationBearerPattern  = regexp.MustCompile(`(?i)\bBearer\s+[^\s,;"'}]+`)
	generationMentionPattern = regexp.MustCompile(`@(图片|参考图|视频|音频)([1-9][0-9]*)`)
)

func GenerationReferenceID(seed, kind string, index int) string {
	sum := sha256.Sum256([]byte(seed + "\n" + kind + "\n" + strconv.Itoa(index)))
	return hex.EncodeToString(sum[:16])
}

type GenerationSnapshotInput struct {
	Prompt          string
	ReferenceImages []string
	ReferenceVideos []string
	ReferenceAudios []string
}

func GenerationInputFromRequestBody(body string) (GenerationSnapshotInput, bool) {
	input := GenerationSnapshotInput{}
	body = strings.TrimSpace(body)
	if body == "" || len(body) > 1<<20 || !strings.HasPrefix(body, "{") {
		return input, false
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal([]byte(body), &raw) != nil {
		return input, false
	}
	_ = json.Unmarshal(raw["prompt"], &input.Prompt)
	var content []map[string]any
	_ = json.Unmarshal(raw["content"], &content)
	for _, part := range content {
		partType, _ := part["type"].(string)
		switch partType {
		case "text":
			if text, _ := part["text"].(string); text != "" {
				if input.Prompt == "" {
					input.Prompt = text
				} else {
					input.Prompt += "\n" + text
				}
			}
		case "image_url":
			input.ReferenceImages = append(input.ReferenceImages, contentMediaURL(part["image_url"]))
		case "video_url":
			input.ReferenceVideos = append(input.ReferenceVideos, contentMediaURL(part["video_url"]))
		case "audio_url":
			input.ReferenceAudios = append(input.ReferenceAudios, contentMediaURL(part["audio_url"]))
		case "image", "input_image":
			input.ReferenceImages = append(input.ReferenceImages, contentMediaURL(part["image_url"]))
		}
	}
	if images, ok := raw["images"]; ok {
		input.ReferenceImages = append(input.ReferenceImages, jsonStringList(images)...)
	}
	if videos, ok := raw["videos"]; ok {
		input.ReferenceVideos = append(input.ReferenceVideos, jsonStringList(videos)...)
	}
	if audios, ok := raw["audios"]; ok {
		input.ReferenceAudios = append(input.ReferenceAudios, jsonStringList(audios)...)
	}
	if input.Prompt == "" {
		if inputRaw, ok := raw["input"]; ok {
			var nested struct {
				Prompt string `json:"prompt"`
			}
			if json.Unmarshal(inputRaw, &nested) == nil {
				input.Prompt = nested.Prompt
			}
		}
	}
	if input.Prompt == "" {
		if messages, ok := raw["messages"]; ok {
			var msgs []struct {
				Content any `json:"content"`
			}
			if json.Unmarshal(messages, &msgs) == nil {
				for _, msg := range msgs {
					switch typed := msg.Content.(type) {
					case string:
						if input.Prompt == "" {
							input.Prompt = typed
						}
					case []any:
						for _, part := range typed {
							item, _ := part.(map[string]any)
							if text, _ := item["text"].(string); text != "" {
								if input.Prompt == "" {
									input.Prompt = text
								} else {
									input.Prompt += "\n" + text
								}
							}
						}
					}
				}
			}
		}
	}
	return input, input.Prompt != "" || len(input.ReferenceImages)+len(input.ReferenceVideos)+len(input.ReferenceAudios) > 0
}

func contentMediaURL(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case map[string]any:
		for _, key := range []string{"url", "storageKey", "resourceId", "id"} {
			if text, _ := typed[key].(string); strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	return ""
}

func jsonStringList(raw json.RawMessage) []string {
	var values []any
	if json.Unmarshal(raw, &values) != nil {
		return nil
	}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if ref := contentMediaURL(value); ref != "" {
			out = append(out, ref)
		}
	}
	return out
}

func AddMissingGenerationMentions(snapshot *ApiLogGenerationSnapshot, seed string) {
	labels := map[string]bool{}
	for _, ref := range snapshot.References {
		labels[ref.Label] = true
	}
	for _, match := range generationMentionPattern.FindAllStringSubmatch(snapshot.Prompt, -1) {
		prefix := match[1]
		if prefix == "参考图" {
			prefix = "图片"
		}
		label := prefix + match[2]
		if labels[label] {
			continue
		}
		if len(snapshot.References) >= MaxGenerationReferences {
			snapshot.Incomplete = true
			break
		}
		index, err := strconv.Atoi(match[2])
		if err != nil {
			snapshot.Incomplete = true
			continue
		}
		kind := map[string]string{"图片": "image", "视频": "video", "音频": "audio"}[prefix]
		snapshot.References = append(snapshot.References, ApiLogGenerationReference{ID: GenerationReferenceID(seed, kind, index), Kind: kind, Label: label, Name: label})
		labels[label] = true
		snapshot.Incomplete = true
	}
}

func EncodeGenerationSnapshot(snapshot ApiLogGenerationSnapshot) string {
	for {
		encoded, err := json.Marshal(snapshot)
		if err != nil {
			return ""
		}
		if len(encoded) <= MaxGenerationSnapshotBytes {
			return string(encoded)
		}
		snapshot.Incomplete = true
		prompt := []rune(snapshot.Prompt)
		if len(prompt) == 0 {
			return ""
		}
		snapshot.Prompt = string(prompt[:len(prompt)/2])
	}
}
