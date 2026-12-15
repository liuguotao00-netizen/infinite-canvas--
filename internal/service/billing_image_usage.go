package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime"
	"mime/multipart"
	"strings"

	"mfncanvas/internal/model"
)

// CountImageInputs 统计请求中的参考/输入图数量（尽力解析）。
func CountImageInputs(body []byte, contentType string) int64 {
	contentType = strings.TrimSpace(contentType)
	if strings.HasPrefix(contentType, "multipart/form-data") {
		_, params, err := mime.ParseMediaType(contentType)
		if err != nil {
			return 0
		}
		form, err := multipart.NewReader(bytes.NewReader(body), params["boundary"]).ReadForm(32 << 20)
		if err != nil {
			return 0
		}
		defer form.RemoveAll()
		count := int64(0)
		for _, key := range []string{"image", "image[]", "images", "mask", "file", "files"} {
			count += int64(len(form.File[key]))
			count += int64(len(form.Value[key]))
		}
		return count
	}
	var payload map[string]any
	if json.Unmarshal(body, &payload) != nil {
		return 0
	}
	count := int64(0)
	for _, key := range []string{"image", "image_url", "mask", "input_image"} {
		if v, ok := payload[key]; ok && v != nil && fmt.Sprint(v) != "" {
			count++
		}
	}
	for _, key := range []string{"images", "image_urls", "reference_images", "input_images"} {
		switch v := payload[key].(type) {
		case []any:
			count += int64(len(v))
		}
	}
	// OpenAI edits / messages 风格
	if input, ok := payload["input"].([]any); ok {
		for _, item := range input {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if fmt.Sprint(m["type"]) == "input_image" || m["image_url"] != nil {
				count++
			}
		}
	}
	return count
}

// countBillingImageInputs 从已准入的创作输入统计参考图，不解析上游 body。
func countBillingImageInputs(input map[string]any) int64 {
	bill := generationInputForBilling(input)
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

func parseImageSize(size string) (width, height int64) {
	size = strings.ToLower(strings.TrimSpace(size))
	size = strings.ReplaceAll(size, "*", "x")
	var w, h int64
	if _, err := fmt.Sscanf(size, "%dx%d", &w, &h); err == nil && w > 0 && h > 0 {
		return w, h
	}
	return 0, 0
}

func readRequestImageSize(body []byte, contentType string) (int64, int64) {
	if strings.HasPrefix(strings.TrimSpace(contentType), "multipart/form-data") {
		_, params, err := mime.ParseMediaType(contentType)
		if err != nil {
			return 0, 0
		}
		form, err := multipart.NewReader(bytes.NewReader(body), params["boundary"]).ReadForm(8 << 20)
		if err != nil {
			return 0, 0
		}
		defer form.RemoveAll()
		if values := form.Value["size"]; len(values) > 0 {
			return parseImageSize(values[0])
		}
		return 0, 0
	}
	var payload struct {
		Size string `json:"size"`
	}
	_ = json.Unmarshal(body, &payload)
	return parseImageSize(payload.Size)
}

func countImageOutputsInResponse(responseBody string) int {
	responseBody = strings.TrimSpace(responseBody)
	if responseBody == "" || strings.HasPrefix(responseBody, "[redacted") {
		return 0
	}
	var payload struct {
		Data []json.RawMessage `json:"data"`
	}
	if json.Unmarshal([]byte(responseBody), &payload) == nil && len(payload.Data) > 0 {
		return len(payload.Data)
	}
	var gemini struct {
		Candidates []struct {
			Content struct {
				Parts []json.RawMessage `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if json.Unmarshal([]byte(responseBody), &gemini) == nil {
		count := 0
		for _, c := range gemini.Candidates {
			count += len(c.Content.Parts)
		}
		return count
	}
	return 0
}

// BuildImageBillingUsage 用请求尺寸与响应输出数构造 image_usage 结算用量。
func BuildImageBillingUsage(requestBody []byte, contentType, responseBody string, reservedOutputs int64) *model.ImageBillingUsage {
	inputs := CountImageInputs(requestBody, contentType)
	outputs := int64(countImageOutputsInResponse(responseBody))
	if outputs <= 0 {
		outputs = reservedOutputs
	}
	if outputs <= 0 {
		outputs = 1
	}
	w, h := readRequestImageSize(requestBody, contentType)
	items := make([]model.ImageOutputUsage, 0, outputs)
	for i := int64(0); i < outputs; i++ {
		items = append(items, model.ImageOutputUsage{Index: int(i), Width: w, Height: h})
	}
	return &model.ImageBillingUsage{
		InputImages: inputs,
		Outputs:     items,
		Source:      "ai_proxy",
	}
}

// BuildImageBillingUsageFromTask 从统一图片任务构造结算用量。
func BuildImageBillingUsageFromTask(task *model.Task, reservedOutputs int64) *model.ImageBillingUsage {
	if task == nil {
		return nil
	}
	exec := parseTaskExecEnvelope(task.InputJSON)
	responseBody := taskUpstreamBody(task)
	billInput := generationInputForBilling(parseTaskInputMap(task.InputJSON))
	// 硬切后 RequestBody 不再是出站合同；计费尺寸/参考图以 typed InputJSON 为准。
	usage := BuildImageBillingUsage(nil, "", responseBody, reservedOutputs)
	if usage == nil {
		return nil
	}
	if usage.InputImages == 0 {
		usage.InputImages = countBillingImageInputs(parseTaskInputMap(task.InputJSON))
	}
	if len(usage.Outputs) > 0 && usage.Outputs[0].Width == 0 {
		w, h := parseImageSize(fmt.Sprint(billInput["size"]))
		if w > 0 && h > 0 {
			for i := range usage.Outputs {
				usage.Outputs[i].Width = w
				usage.Outputs[i].Height = h
			}
		}
	}
	outputs := int64(len(workflowURLsFromResultJSON(task.ResultJSON)))
	if outputs <= 0 {
		outputs = int64(countImageOutputsInResponse(responseBody))
	}
	if outputs > 0 {
		w, h := parseImageSize(fmt.Sprint(billInput["size"]))
		if (w == 0 || h == 0) && strings.TrimSpace(exec.RequestBody) != "" && exec.RequestBody != "{}" {
			w, h = readRequestImageSize([]byte(exec.RequestBody), exec.ContentType)
		}
		items := make([]model.ImageOutputUsage, 0, outputs)
		for i := int64(0); i < outputs; i++ {
			items = append(items, model.ImageOutputUsage{Index: int(i), Width: w, Height: h})
		}
		usage.Outputs = items
	}
	usage.Source = "workflow"
	return usage
}
