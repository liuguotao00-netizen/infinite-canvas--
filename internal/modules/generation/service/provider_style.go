package service

import (
	"encoding/json"
	"errors"
	"strings"
)

// 图片生成把 metadata.styleProfileJson 合成进提示词。
// mfn 画布项目没有独立画风列，这里只用任务里带的快照，不回读项目。

type styleExecutionPlanDocument struct {
	Prompt string `json:"prompt"`
}

type StyleProfileDocument struct {
	SchemaVersion   int                 `json:"schemaVersion"`
	PresetID        string              `json:"presetId"`
	Title           string              `json:"title"`
	Prompt          string              `json:"prompt"`
	NegativePrompt  string              `json:"negativePrompt"`
	Assets          []styleProfileAsset `json:"assets"`
	ExecutionPolicy string              `json:"executionPolicy"`
}

type styleProfileAsset struct {
	Title          string   `json:"title"`
	Kind           string   `json:"kind"`
	Enabled        *bool    `json:"enabled"`
	BaseModels     []string `json:"baseModels"`
	TriggerWords   []string `json:"triggerWords"`
	PromptFragment string   `json:"promptFragment"`
	Status         string   `json:"status"`
}

func ValidateStyleProfileJSON(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", nil
	}
	if len(trimmed) > 256*1024 {
		return "", errors.New("项目画风资产配置过大")
	}
	var profile StyleProfileDocument
	if err := json.Unmarshal([]byte(trimmed), &profile); err != nil {
		return "", errors.New("项目画风资产配置不是合法 JSON")
	}
	if profile.SchemaVersion != 1 || strings.TrimSpace(profile.PresetID) == "" || strings.TrimSpace(profile.Title) == "" || strings.TrimSpace(profile.Prompt) == "" {
		return "", errors.New("项目画风资产配置缺少必要字段")
	}
	if profile.Assets == nil {
		return "", errors.New("项目画风资产配置缺少 assets 数组")
	}
	if profile.ExecutionPolicy != "" && profile.ExecutionPolicy != "compatible-fallback" && profile.ExecutionPolicy != "strict-assets" {
		return "", errors.New("项目画风执行策略不支持")
	}
	return trimmed, nil
}

func ReconcileGenerationStylePrompt(prompt string, previousStylePrompt string, currentStylePrompt string) string {
	content := strings.TrimSpace(prompt)
	previous := strings.TrimSpace(previousStylePrompt)
	if previous != "" {
		previousBlock := "【项目画风执行规范】\n" + previous
		if strings.HasSuffix(content, previousBlock) {
			content = strings.TrimSpace(strings.TrimSuffix(content, previousBlock))
		}
	}
	current := strings.TrimSpace(currentStylePrompt)
	if current == "" || strings.HasSuffix(content, "【项目画风执行规范】\n"+current) {
		return content
	}
	return strings.TrimSpace(content + "\n\n【项目画风执行规范】\n" + current)
}

func DecodeStyleExecutionPlan(value interface{}) (styleExecutionPlanDocument, error) {
	if value == nil {
		return styleExecutionPlanDocument{}, errors.New("项目画风执行计划缺失")
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return styleExecutionPlanDocument{}, errors.New("项目画风执行计划格式无效")
	}
	var plan styleExecutionPlanDocument
	if err := json.Unmarshal(raw, &plan); err != nil {
		return styleExecutionPlanDocument{}, errors.New("项目画风执行计划格式无效")
	}
	return plan, nil
}

func StyleAssetSupportsModel(baseModels []string, generationModel string) bool {
	for _, baseModel := range baseModels {
		if strings.EqualFold(strings.TrimSpace(baseModel), strings.TrimSpace(generationModel)) {
			return true
		}
	}
	return false
}

func NonEmptyStyleStrings(values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}
