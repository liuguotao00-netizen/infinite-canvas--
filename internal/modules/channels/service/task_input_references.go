package service

import (
	"fmt"
	"strings"

	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/effectiveinput"
)

type taskReferenceSource struct {
	array string
	index int
	raw   map[string]any
}

func taskReferenceRole(value any) (string, error) {
	raw := strings.ToLower(strings.TrimSpace(fmt.Sprint(value)))
	if raw == "<nil>" {
		raw = ""
	}
	switch raw {
	case "", "reference", "reference_image", "edit_source":
		return "reference", nil
	case "first_frame", "first-frame":
		return "first-frame", nil
	case "last_frame", "last-frame":
		return "last-frame", nil
	case "mask":
		return "mask", nil
	default:
		return "", kernel.BadRequest("任务引用包含未知角色")
	}
}

func taskMediaMap(raw any) (map[string]any, bool) {
	item, ok := raw.(map[string]any)
	return item, ok
}

func taskStringValue(value any) string {
	if value == nil {
		return ""
	}
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}

func readTaskRefCandidate(item map[string]any, kind, role string, order int, sourceIndex int) effectiveinput.Candidate {
	return effectiveinput.Candidate{
		NodeID:      taskStringValue(item["id"]),
		ResourceID:  taskStringValue(item["resourceId"]),
		Kind:        kind,
		Role:        role,
		Order:       &order,
		StorageKey:  taskStringValue(item["storageKey"]),
		URL:         taskStringValue(item["url"]),
		DataURL:     taskStringValue(item["dataUrl"]),
		SourceIndex: sourceIndex,
	}
}

// NormalizeTaskInputReferences 用统一有效输入规则规范化任务引用：角色、顺序、去重、首尾帧、蒙版与视频模式。
// 只调整引用角色与重复项，不修改素材内容；非法角色、重复首尾帧或模式冲突在副作用前拒绝。
func NormalizeTaskInputReferences(input map[string]any) error {
	if input == nil {
		return nil
	}
	mode := strings.ToLower(taskStringValue(input["mode"]))
	operation := strings.ToLower(taskStringValue(input["operation"]))
	sources := []taskReferenceSource{}
	candidates := []effectiveinput.Candidate{}
	seenArrays := map[string]bool{}
	for _, spec := range []struct {
		key  string
		kind string
	}{
		{"referenceImages", "image"},
		{"referenceVideos", "video"},
		{"referenceAudios", "audio"},
	} {
		rawList, exists := input[spec.key]
		if !exists || rawList == nil {
			continue
		}
		items, ok := rawList.([]any)
		if !ok {
			if typed, okSlice := rawList.([]map[string]any); okSlice {
				items = make([]any, len(typed))
				for index := range typed {
					items[index] = typed[index]
				}
			} else {
				return kernel.BadRequest("任务引用列表格式无效")
			}
		}
		seenArrays[spec.key] = true
		for _, raw := range items {
			item, ok := taskMediaMap(raw)
			if !ok {
				return kernel.BadRequest("任务引用项格式无效")
			}
			role, err := taskReferenceRole(item["role"])
			if err != nil {
				return err
			}
			if spec.kind != "image" && role != "reference" {
				return kernel.BadRequest("首尾帧或蒙版角色只能用于图片引用")
			}
			index := len(sources)
			sources = append(sources, taskReferenceSource{array: spec.key, index: index, raw: item})
			candidates = append(candidates, readTaskRefCandidate(item, spec.kind, role, index, index))
		}
	}
	hasValidStringMask := false
	if maskRaw, exists := input["mask"]; exists {
		switch typed := maskRaw.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				hasValidStringMask = true
			} else {
				delete(input, "mask")
			}
		default:
			if item, ok := taskMediaMap(maskRaw); ok && hasEffectiveTaskMask(item) {
				index := len(sources)
				sources = append(sources, taskReferenceSource{array: "mask", index: index, raw: item})
				candidates = append(candidates, readTaskRefCandidate(item, "image", "mask", index, index))
			} else {
				delete(input, "mask")
			}
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	videoMode := ""
	metadata, _ := input["metadata"].(map[string]any)
	hasExplicitFrameMetadata := taskStringValue(metadata["videoStartFrameNodeId"]) != "" || taskStringValue(metadata["videoEndFrameNodeId"]) != ""
	if mode == "video" {
		if operation == "text_to_video" {
			videoMode = "text"
		} else if hasExplicitFrameMetadata {
			videoMode = "frames"
		}
	}
	resolved := effectiveinput.Resolve(effectiveinput.Request{
		Prompt: "", Candidates: candidates, VideoReferenceMode: videoMode,
	})
	if len(resolved.Issues) > 0 {
		return kernel.BadRequest(resolved.Issues[0].Message)
	}
	frameCounts := map[string]int{}
	for _, reference := range resolved.References {
		if reference.Role == "first-frame" || reference.Role == "last-frame" || reference.Role == "mask" {
			frameCounts[reference.Role]++
		}
	}
	if frameCounts["first-frame"] > 1 || frameCounts["last-frame"] > 1 || frameCounts["mask"] > 1 {
		return kernel.BadRequest("首帧、尾帧与蒙版角色各最多只能有一个引用")
	}
	groups := map[string][]any{"referenceImages": {}, "referenceVideos": {}, "referenceAudios": {}}
	var maskItem map[string]any
	hasMask := false
	for _, reference := range resolved.References {
		if reference.Role == "source-text" {
			continue
		}
		if reference.SourceIndex < 0 || reference.SourceIndex >= len(sources) {
			continue
		}
		source := sources[reference.SourceIndex]
		cloned := map[string]any{}
		for key, value := range source.raw {
			cloned[key] = value
		}
		switch reference.Role {
		case "first-frame":
			cloned["role"] = "first_frame"
		case "last-frame":
			cloned["role"] = "last_frame"
		case "mask":
			maskItem = cloned
			hasMask = true
			continue
		default:
			delete(cloned, "role")
		}
		if _, ok := groups[source.array]; ok {
			groups[source.array] = append(groups[source.array], cloned)
		}
	}
	for key, seen := range seenArrays {
		if seen {
			input[key] = groups[key]
		}
	}
	if hasMask {
		input["mask"] = maskItem
	} else if !hasValidStringMask {
		delete(input, "mask")
	}
	return nil
}
