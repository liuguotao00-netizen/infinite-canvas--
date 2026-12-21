package service

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

func NormalizeManagementAppFields(raw any, capability string) []map[string]any {
	items, _ := raw.([]any)
	fields := make([]map[string]any, 0, len(items))
	for _, item := range items {
		original, ok := item.(map[string]any)
		if !ok {
			continue
		}
		field := make(map[string]any, len(original)+3)
		for key, value := range original {
			field[key] = value
		}
		nodeID := strings.TrimSpace(StringValue(field["nodeId"]))
		fieldName := strings.TrimSpace(StringValue(field["fieldName"]))
		if nodeID == "" || fieldName == "" {
			continue
		}
		if StringValue(field["id"]) == "" {
			field["id"] = nodeID + "::" + fieldName
		}
		if _, exists := field["enabled"]; !exists {
			field["enabled"] = true
		}
		fieldType := strings.ToUpper(strings.TrimSpace(StringValue(field["fieldType"])))
		if fieldType == "" {
			fieldType = managementWorkflowFieldType(fieldName, field["fieldValue"], "")
			field["fieldType"] = fieldType
		}
		if strings.TrimSpace(StringValue(field["source"])) == "" {
			if isWorkflowPromptFieldName(fieldName) {
				field["source"] = "prompt"
				field["sourceAutomatic"] = true
			} else if source := managementAutomaticInputSource(fieldName, fieldType); source != "" {
				field["source"] = source
				field["sourceAutomatic"] = true
			}
		}
		field["role"] = managementWorkflowFieldRole("", fieldName, fieldType, StringValue(field["source"]))
		field["safeToOverride"] = true
		fields = append(fields, field)
	}
	return applyManagementFieldDefaults(fields, capability)
}

func CollectManagementWorkflowFields(workflow map[string]any, capability string) []map[string]any {
	fields := make([]map[string]any, 0)
	promptNodeID := ""
	promptFieldName := ""
	if promptFields := runningHubPromptFallback(workflow, "prompt"); len(promptFields) > 0 {
		promptNodeID = strings.TrimSpace(StringValue(promptFields[0]["nodeId"]))
		promptFieldName = strings.TrimSpace(StringValue(promptFields[0]["fieldName"]))
	}
	nodeIDs := make([]string, 0, len(workflow))
	for nodeID := range workflow {
		nodeIDs = append(nodeIDs, nodeID)
	}
	sort.Slice(nodeIDs, func(i, j int) bool { return managementNodeIDLess(nodeIDs[i], nodeIDs[j]) })
	for _, nodeID := range nodeIDs {
		rawNode := workflow[nodeID]
		node, ok := rawNode.(map[string]any)
		if !ok {
			continue
		}
		inputs, ok := node["inputs"].(map[string]any)
		if !ok {
			continue
		}
		classType := strings.TrimSpace(StringValue(node["class_type"]))
		fieldNames := make([]string, 0, len(inputs))
		for fieldName := range inputs {
			fieldNames = append(fieldNames, fieldName)
		}
		sort.Strings(fieldNames)
		for _, fieldName := range fieldNames {
			value := inputs[fieldName]
			if IsWorkflowLinkValue(value) {
				continue
			}
			// 所有静态输入都保留在设置页，但内部参数默认关闭；危险数值字段
			// 额外标记为不可覆盖，并由提交端再次强制拦截。
			fieldType := managementWorkflowFieldType(fieldName, value, classType)
			label := fieldName
			if title := strings.TrimSpace(workflowNodeMetaTitle(node)); title != "" {
				label = title + " · " + fieldName
			}
			safeToOverride := ManagementWorkflowFieldSafeToOverride(classType, fieldName)
			role := managementWorkflowFieldRole(classType, fieldName, fieldType, "")
			field := map[string]any{"id": nodeID + "::" + fieldName, "nodeId": nodeID, "classType": classType, "fieldName": fieldName, "fieldValue": value, "fieldType": fieldType, "label": label, "role": role, "safeToOverride": safeToOverride, "enabled": safeToOverride && role != "internal"}
			if nodeID == promptNodeID && fieldName == promptFieldName {
				field["source"] = "prompt"
				field["sourceAutomatic"] = true
				field["required"] = true
				field["role"] = "prompt"
				field["enabled"] = true
			} else if source := managementAutomaticInputSource(fieldName, fieldType); source != "" {
				field["source"] = source
				field["sourceAutomatic"] = true
				field["role"] = "media"
				field["enabled"] = true
			}
			if IsManagementSeedField(fieldName) {
				field["randomEnabled"] = true
			}
			fields = append(fields, field)
		}
	}
	return applyManagementFieldDefaults(fields, capability)
}

func ManagementWorkflowFieldSafeToOverride(classType string, fieldName string) bool {
	classKey := normalizeManagementFieldName(classType)
	fieldKey := normalizeManagementFieldName(fieldName)
	if classKey == "int" && fieldKey == "value" {
		return false
	}
	return classKey != "imageresize+" || (fieldKey != "width" && fieldKey != "height" && fieldKey != "multipleof")
}

func managementWorkflowFieldRole(classType string, fieldName string, fieldType string, source string) string {
	normalizedSource := normalizeManagementFieldName(source)
	if normalizedSource == "prompt" || normalizedSource == "text" || normalizedSource == "positiveprompt" || normalizedSource == "positive" {
		return "prompt"
	}
	if normalizedSource == "referenceimage" || normalizedSource == "image" || normalizedSource == "referencevideo" || normalizedSource == "video" || normalizedSource == "referenceaudio" || normalizedSource == "audio" || normalizedSource == "mask" {
		return "media"
	}
	if fieldType == "IMAGE" || fieldType == "VIDEO" || fieldType == "AUDIO" {
		return "media"
	}
	if !ManagementWorkflowFieldSafeToOverride(classType, fieldName) {
		return "internal"
	}
	key := normalizeManagementFieldName(fieldName)
	for _, candidate := range []string{"aspectratio", "ratio", "duration", "durationseconds", "seconds", "videoseconds", "quality", "resolution", "seed", "noiseseed", "steps", "step", "sigmapoints", "cfg", "cfgscale", "guidance", "guidancescale", "sampler", "samplername", "scheduler", "fps", "count", "batch", "batchsize", "generateaudio", "watermark", "negativeprompt", "systemprompt"} {
		if key == candidate {
			return "business"
		}
	}
	if strings.TrimSpace(classType) == "" {
		// AI App 返回的是公开参数列表，没有内部节点类型。
		return "business"
	}
	return "internal"
}

func applyManagementFieldDefaults(fields []map[string]any, capability string) []map[string]any {
	sort.SliceStable(fields, func(i, j int) bool {
		leftNode := strings.TrimSpace(StringValue(fields[i]["nodeId"]))
		rightNode := strings.TrimSpace(StringValue(fields[j]["nodeId"]))
		if leftNode != rightNode {
			return managementNodeIDLess(leftNode, rightNode)
		}
		return strings.TrimSpace(StringValue(fields[i]["fieldName"])) < strings.TrimSpace(StringValue(fields[j]["fieldName"]))
	})
	imageOrder := 0
	videoOrder := 0
	audioOrder := 0
	for _, field := range fields {
		fieldName := strings.TrimSpace(StringValue(field["fieldName"]))
		fieldType := strings.ToUpper(strings.TrimSpace(StringValue(field["fieldType"])))
		source := strings.TrimSpace(StringValue(field["source"]))
		sourceAutomatic, sourceAutomaticConfigured := field["sourceAutomatic"].(bool)
		if source == "" && (!sourceAutomaticConfigured || sourceAutomatic) {
			source = workflowDynamicSourceForMode(fieldName, fieldType, capability)
			if source != "" {
				field["source"] = source
				field["sourceAutomatic"] = true
			}
		}
		switch normalizeManagementFieldName(source) {
		case "prompt", "text", "positiveprompt", "positive":
			if _, exists := field["required"]; !exists {
				field["required"] = true
			}
		case "referenceimage", "image":
			configuredOrder := managementIntValue(field["imageOrder"], 0)
			if configuredOrder <= 0 {
				imageOrder++
				configuredOrder = imageOrder
				field["imageOrder"] = configuredOrder
			} else if configuredOrder > imageOrder {
				imageOrder = configuredOrder
			}
			if _, exists := field["sourceIndex"]; !exists {
				field["sourceIndex"] = configuredOrder - 1
			}
			if _, exists := field["required"]; !exists {
				field["required"] = configuredOrder == 1
			}
		case "referencevideo", "video":
			configuredIndex, exists := field["sourceIndex"]
			index := managementIntValue(configuredIndex, videoOrder)
			if !exists {
				field["sourceIndex"] = index
			}
			if index >= videoOrder {
				videoOrder = index + 1
			}
			if _, exists := field["required"]; !exists {
				field["required"] = index == 0
			}
		case "referenceaudio", "audio":
			configuredIndex, exists := field["sourceIndex"]
			index := managementIntValue(configuredIndex, audioOrder)
			if !exists {
				field["sourceIndex"] = index
			}
			if index >= audioOrder {
				audioOrder = index + 1
			}
			if _, exists := field["required"]; !exists {
				field["required"] = index == 0
			}
		case "mask":
			if _, exists := field["required"]; !exists {
				field["required"] = false
			}
		}
		if IsManagementSeedField(fieldName) {
			field["randomEnabled"] = true
		}
	}
	return fields
}

func managementAutomaticInputSource(fieldName string, fieldType string) string {
	if strings.Contains(normalizeManagementFieldName(fieldName), "mask") {
		return "mask"
	}
	switch strings.ToUpper(strings.TrimSpace(fieldType)) {
	case "IMAGE":
		return "referenceImage"
	case "VIDEO":
		return "referenceVideo"
	case "AUDIO":
		return "referenceAudio"
	default:
		return ""
	}
}

func managementNodeIDLess(left string, right string) bool {
	leftNumber, leftErr := strconv.ParseInt(strings.TrimSpace(left), 10, 64)
	rightNumber, rightErr := strconv.ParseInt(strings.TrimSpace(right), 10, 64)
	if leftErr == nil && rightErr == nil {
		return leftNumber < rightNumber
	}
	return left < right
}

func managementIntValue(value any, fallback int) int {
	parsed, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(value)))
	if err != nil {
		return fallback
	}
	return parsed
}

func workflowDynamicSourceForMode(name string, fieldType string, mode string) string {
	if source := workflowNamedDynamicSource(name, mode); source != "" {
		return source
	}
	normalizedFieldType := strings.ToUpper(strings.TrimSpace(fieldType))
	switch normalizedFieldType {
	case "IMAGE":
		return "referenceImage"
	case "VIDEO":
		return "referenceVideo"
	case "AUDIO":
		return "referenceAudio"
	default:
		return ""
	}
}

func workflowNamedDynamicSource(name string, mode string) string {
	key := normalizeManagementFieldName(name)
	switch {
	case strings.Contains(key, "mask"):
		return "mask"
	case workflowDimensionNameSource(key) != "":
		return workflowDimensionNameSource(key)
	case key == "ratio" || key == "aspectratio" || key == "imageaspectratio" || key == "imageratio" || key == "videoaspectratio" || key == "videoratio":
		return "aspectRatio"
	case key == "videoresolution" || key == "videoquality" || key == "vquality":
		return "vquality"
	case key == "size" || key == "imagesize" || key == "imageresolution":
		return "size"
	case key == "resolution" && strings.EqualFold(strings.TrimSpace(mode), "video"):
		return "vquality"
	case key == "resolution" && strings.EqualFold(strings.TrimSpace(mode), "image"):
		return "size"
	case key == "batch" || key == "batchsize" || key == "count" || key == "numimages" || key == "numberofimages" || key == "imagecount" || key == "imagescount":
		return "count"
	case key == "quality":
		return "quality"
	case key == "duration" || key == "seconds" || key == "durationseconds" || key == "videoseconds" || key == "videoduration" || key == "videodurationseconds" || key == "videolength" || key == "clipduration":
		return "videoSeconds"
	case key == "generateaudio" || key == "videogenerateaudio":
		return "videoGenerateAudio"
	case key == "watermark" || key == "videowatermark":
		return "videoWatermark"
	case key == "audioformat":
		return "audioFormat"
	case key == "voice" || key == "audiovoice":
		return "audioVoice"
	case key == "audiospeed":
		return "audioSpeed"
	case key == "audioinstructions":
		return "audioInstructions"
	case key == "transparentbackground" || key == "transparent":
		return "transparentBackground"
	default:
		return ""
	}
}

func workflowDimensionNameSource(key string) string {
	prefixes := []string{"", "image", "video", "size", "output", "target", "latent", "frame", "canvas", "source", "resolution", "final"}
	for _, prefix := range prefixes {
		if key == prefix+"width" {
			return "width"
		}
		if key == prefix+"height" {
			return "height"
		}
	}
	if key == "pixelwidth" || key == "widthpixels" {
		return "width"
	}
	if key == "pixelheight" || key == "heightpixels" {
		return "height"
	}
	return ""
}
