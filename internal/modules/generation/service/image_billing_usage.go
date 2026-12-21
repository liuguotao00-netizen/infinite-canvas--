package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	storageservice "mfncanvas/internal/modules/storage/service"
	kernel "mfncanvas/internal/platform/kernel"
)

// CountBillingImageInputs 从已准入的创作输入统计参考图，不解析上游 body。
func CountBillingImageInputs(input map[string]any) int64 {
	bill := GenerationInputForBilling(input)
	count := int64(0)
	switch images := bill["referenceImages"].(type) {
	case []any:
		count += int64(len(images))
	}
	if mask, ok := bill["mask"]; ok && mask != nil {
		if text, isString := mask.(string); !isString || strings.TrimSpace(text) != "" {
			count++
		}
	}
	return count
}

// BuildImageBillingUsageFromTask 从统一图片任务构造结算用量。
func BuildImageBillingUsageFromTask(task *generationdto.Task, reservedOutputs int64) *billingdto.ImageBillingUsage {
	if task == nil {
		return nil
	}
	responseBody := taskUpstreamBodyForBilling(task)
	input := ParseTaskInputMap(task.InputJSON)
	billInput := GenerationInputForBilling(input)
	usage := billingsvc.BuildImageBillingUsage(nil, "", responseBody, reservedOutputs)
	if usage == nil {
		return nil
	}
	if usage.InputImages == 0 {
		usage.InputImages = CountBillingImageInputs(input)
	}
	if len(usage.Outputs) > 0 && usage.Outputs[0].Width == 0 {
		w, h := billingsvc.ParseImageSize(fmt.Sprint(billInput["size"]))
		if w > 0 && h > 0 {
			for i := range usage.Outputs {
				usage.Outputs[i].Width = w
				usage.Outputs[i].Height = h
			}
		}
	}
	outputs := int64(len(workflowURLsFromResultJSON(task.ResultJSON)))
	if outputs <= 0 {
		outputs = int64(billingsvc.CountImageOutputsInResponse(responseBody))
	}
	if outputs > 0 {
		w, h := billingsvc.ParseImageSize(fmt.Sprint(billInput["size"]))
		items := make([]billingdto.ImageOutputUsage, 0, outputs)
		for i := int64(0); i < outputs; i++ {
			items = append(items, billingdto.ImageOutputUsage{Index: int(i), Width: w, Height: h})
		}
		usage.Outputs = items
	}
	usage.Source = "workflow"
	return usage
}

// RecordWorkflowImageBillingUsage 为工作流图片账单任务固化供应商用量证据。
func RecordWorkflowImageBillingUsage(store *gorm.DB, orderID, userID, taskID string, reservedOutputs int64) error {
	task, found, err := GetTaskForUser(store, userID, taskID)
	if err != nil {
		return err
	}
	if !found || task == nil {
		return errors.New("图片任务不存在")
	}
	usage := BuildImageBillingUsageFromTask(task, reservedOutputs)
	if usage == nil {
		return errors.New("无法构造图片用量")
	}
	return billingsvc.RecordImageBillingUsage(store, orderID, usage)
}

func taskUpstreamBodyForBilling(task *generationdto.Task) string {
	if task == nil {
		return ""
	}
	raw := strings.TrimSpace(task.ResultJSON)
	if raw == "" {
		return ""
	}
	var payload map[string]any
	if json.Unmarshal([]byte(raw), &payload) != nil || payload == nil {
		return raw
	}
	if resp, ok := payload["response"]; ok && resp != nil {
		switch typed := resp.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				return strings.TrimSpace(typed)
			}
		default:
			encoded, err := json.Marshal(typed)
			if err == nil && len(encoded) > 0 && string(encoded) != "null" {
				return string(encoded)
			}
		}
	}
	return raw
}

func workflowURLsFromResultJSON(raw string) []string {
	var result struct {
		Media []map[string]any `json:"media"`
	}
	if json.Unmarshal([]byte(raw), &result) != nil {
		return nil
	}
	out := make([]string, 0, len(result.Media))
	for _, entry := range result.Media {
		if entry == nil {
			continue
		}
		url := strings.TrimSpace(TaskResultString(entry, "dataUrl"))
		if url == "" {
			url = strings.TrimSpace(TaskResultString(entry, "url"))
		}
		storageKey := strings.TrimSpace(TaskResultString(entry, "storageKey"))
		if id := kernel.FirstNonBlankRaw(storageservice.ParseResourceID(storageKey), storageservice.ParseResourceID(url)); id != "" {
			if url == "" {
				url = storageservice.ResourceFileURL(id)
			}
		}
		if url == "" {
			url = storageKey
		}
		if url != "" {
			out = append(out, url)
		}
	}
	return out
}
