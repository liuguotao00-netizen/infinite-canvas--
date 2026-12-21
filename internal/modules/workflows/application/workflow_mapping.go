package application

import (
	"errors"
	"fmt"
	"strings"

	workflowsservice "mfncanvas/internal/modules/workflows/service"
)

// ResolveWorkflowFields 把工作流字段映射与输入解析为上游覆盖值。
func ResolveWorkflowFields(entry WorkflowEntry, input workflowsservice.WorkflowRunInput) ([]workflowsservice.WorkflowOverride, error) {
	result := make([]workflowsservice.WorkflowOverride, 0, len(entry.Fields))
	seen := map[string]bool{}
	mappedMedia := map[string]bool{}
	for _, field := range entry.Fields {
		if field.Enabled != nil && !*field.Enabled || field.SafeToOverride != nil && !*field.SafeToOverride {
			continue
		}
		if entry.Provider == "runninghub" {
			classType := field.ClassType
			if node, ok := entry.WorkflowJSON[field.NodeID].(map[string]any); ok {
				if current, ok := node["class_type"].(string); ok {
					classType = current
				}
			}
			if !workflowsservice.ManagementWorkflowFieldSafeToOverride(classType, field.FieldName) {
				continue
			}
		}
		identity := strings.TrimSpace(field.NodeID) + "::" + strings.TrimSpace(field.FieldName)
		if strings.TrimSpace(field.NodeID) == "" || strings.TrimSpace(field.FieldName) == "" || seen[identity] {
			return nil, fmt.Errorf("工作流字段身份无效或重复：%s", identity)
		}
		seen[identity] = true
		if len(entry.WorkflowJSON) > 0 {
			node, ok := entry.WorkflowJSON[field.NodeID].(map[string]any)
			if !ok {
				return nil, fmt.Errorf("工作流缺少节点 %s", field.NodeID)
			}
			inputs, ok := node["inputs"].(map[string]any)
			if !ok {
				return nil, fmt.Errorf("工作流节点 %s 没有 inputs", field.NodeID)
			}
			original, ok := inputs[field.FieldName]
			if !ok {
				return nil, fmt.Errorf("工作流缺少输入 %s.%s", field.NodeID, field.FieldName)
			}
			if workflowsservice.IsWorkflowLinkValue(original) {
				continue
			}
		}
		value, present, err := workflowsservice.WorkflowFieldValue(field, input, entry.Capability)
		if err != nil {
			return nil, fmt.Errorf("字段 %s：%w", identity, err)
		}
		if !present {
			if field.Required {
				return nil, fmt.Errorf("必填字段 %s 缺少值", identity)
			}
			continue
		}
		if media, ok := value.(map[string]any); ok {
			mediaID, _ := media["mediaId"].(string)
			raw, err := workflowsservice.WorkflowMediaSource(input, mediaID)
			if err != nil {
				return nil, err
			}
			if err := workflowsservice.ValidateWorkflowMedia(raw, mediaID, entry.Provider == "comfyui" && strings.HasPrefix(mediaID, "video:")); err != nil {
				return nil, err
			}
			mappedMedia[mediaID] = true
		}
		value, err = workflowsservice.ValidateWorkflowFieldValue(field, value)
		if err != nil {
			return nil, fmt.Errorf("字段 %s：%w", identity, err)
		}
		result = append(result, workflowsservice.WorkflowOverride{NodeID: field.NodeID, FieldName: field.FieldName, Value: value})
	}
	for kind, items := range map[string][]string{"image": input.ReferenceImages, "video": input.ReferenceVideos, "audio": input.ReferenceAudios} {
		for index, item := range items {
			if strings.TrimSpace(item) != "" && !mappedMedia[fmt.Sprintf("%s:%d", kind, index)] {
				return nil, fmt.Errorf("第 %d 个%s素材没有对应的工作流字段映射", index+1, kind)
			}
		}
	}
	if input.Mask != "" && !mappedMedia["mask"] {
		return nil, errors.New("蒙版没有对应的工作流字段映射")
	}
	return result, nil
}
