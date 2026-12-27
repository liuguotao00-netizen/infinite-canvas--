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

// BuildImageBillingUsageFromTask 从统一图片任务构造结算用量（普通画布图片任务）。
func BuildImageBillingUsageFromTask(task *generationdto.Task, reservedOutputs int64) *billingdto.ImageBillingUsage {
	return buildImageBillingUsageFromTask(task, reservedOutputs, "canvas_image")
}

func buildImageBillingUsageFromTask(task *generationdto.Task, reservedOutputs int64, source string) *billingdto.ImageBillingUsage {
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
	resultMediaDims := imageOutputDimsFromResultJSON(task.ResultJSON)
	responseDims := imageOutputDimsFromResponseBody(responseBody)
	outputs := int64(len(resultMediaDims))
	if outputs <= 0 {
		outputs = int64(len(responseDims))
	}
	if outputs <= 0 {
		outputs = int64(billingsvc.CountImageOutputsInResponse(responseBody))
	}
	if outputs <= 0 {
		outputs = int64(len(usage.Outputs))
	}
	fallbackW, fallbackH := billingsvc.ParseImageSize(fmt.Sprint(billInput["size"]))
	if outputs > 0 {
		items := make([]billingdto.ImageOutputUsage, 0, outputs)
		for i := int64(0); i < outputs; i++ {
			idx := int(i)
			var w, h int64
			// 优先保留已解析出的真实出图宽高（结果产物媒体尺寸 > 上游响应明细尺寸 > 已有 usage 尺寸），
			// 仅在宽高仍为 0 时才尝试按合法 WxH 的 billInput["size"] 回退，严禁用比例串（如 16:9）抹零真实宽高。
			if idx < len(resultMediaDims) && resultMediaDims[idx].width > 0 && resultMediaDims[idx].height > 0 {
				w, h = resultMediaDims[idx].width, resultMediaDims[idx].height
			} else if idx < len(responseDims) && responseDims[idx].width > 0 && responseDims[idx].height > 0 {
				w, h = responseDims[idx].width, responseDims[idx].height
			} else if idx < len(usage.Outputs) && usage.Outputs[idx].Width > 0 && usage.Outputs[idx].Height > 0 {
				w, h = usage.Outputs[idx].Width, usage.Outputs[idx].Height
			} else if fallbackW > 0 && fallbackH > 0 {
				w, h = fallbackW, fallbackH
			}
			items = append(items, billingdto.ImageOutputUsage{Index: idx, Width: w, Height: h})
		}
		usage.Outputs = items
	}
	if strings.TrimSpace(source) == "" {
		source = "canvas_image"
	}
	usage.Source = source
	return usage
}

type imageOutputDim struct {
	width  int64
	height int64
}

func imageOutputDimsFromResultJSON(raw string) []imageOutputDim {
	var result struct {
		Media []map[string]any `json:"media"`
	}
	if json.Unmarshal([]byte(raw), &result) != nil || len(result.Media) == 0 {
		return nil
	}
	out := make([]imageOutputDim, 0, len(result.Media))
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
		if url == "" {
			continue
		}
		w, h := positiveInt64Field(entry, "width"), positiveInt64Field(entry, "height")
		if (w <= 0 || h <= 0) && entry["size"] != nil {
			w, h = billingsvc.ParseImageSize(fmt.Sprint(entry["size"]))
		}
		out = append(out, imageOutputDim{width: w, height: h})
	}
	return out
}

func imageOutputDimsFromResponseBody(responseBody string) []imageOutputDim {
	responseBody = strings.TrimSpace(responseBody)
	if responseBody == "" || strings.HasPrefix(responseBody, "[redacted") {
		return nil
	}
	var payload struct {
		Data []map[string]any `json:"data"`
	}
	if json.Unmarshal([]byte(responseBody), &payload) != nil || len(payload.Data) == 0 {
		return nil
	}
	out := make([]imageOutputDim, 0, len(payload.Data))
	for _, item := range payload.Data {
		var w, h int64
		if item != nil {
			w, h = positiveInt64Field(item, "width"), positiveInt64Field(item, "height")
			if (w <= 0 || h <= 0) && item["size"] != nil {
				w, h = billingsvc.ParseImageSize(fmt.Sprint(item["size"]))
			}
		}
		out = append(out, imageOutputDim{width: w, height: h})
	}
	return out
}

func positiveInt64Field(m map[string]any, key string) int64 {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case int:
		if v > 0 {
			return int64(v)
		}
	case int64:
		if v > 0 {
			return v
		}
	case float64:
		if v > 0 {
			return int64(v)
		}
	case json.Number:
		if n, err := v.Int64(); err == nil && n > 0 {
			return n
		}
	}
	return 0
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
	usage := buildImageBillingUsageFromTask(task, reservedOutputs, "workflow")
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
