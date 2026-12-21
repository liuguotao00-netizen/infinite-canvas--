package application

import (
	kernel "mfncanvas/internal/platform/kernel"

	"encoding/json"
	"fmt"
	generationsvc "mfncanvas/internal/modules/generation/service"

	channelsservice "mfncanvas/internal/modules/channels/service"
	"strings"
)

// 图片生成把 metadata.styleProfileJson 合成进提示词。
// mfn 画布项目没有独立画风列，这里只用任务里带的快照，不回读项目。

func ApplyGenerationStyleProfile(input *channelsservice.Input) error {
	if input == nil || input.Mode != "image" {
		return nil
	}
	styleProfileJSON := generationsvc.MetadataString(input.Metadata, "styleProfileJson")
	if strings.TrimSpace(styleProfileJSON) == "" {
		return nil
	}
	if _, err := generationsvc.ValidateStyleProfileJSON(styleProfileJSON); err != nil {
		return fmt.Errorf("项目画风执行配置无效：%w", err)
	}
	var profile generationsvc.StyleProfileDocument
	if err := json.Unmarshal([]byte(styleProfileJSON), &profile); err != nil {
		return fmt.Errorf("项目画风执行配置解析失败：%w", err)
	}
	plan, _ := generationsvc.DecodeStyleExecutionPlan(nil)
	if input.Metadata != nil {
		plan, _ = generationsvc.DecodeStyleExecutionPlan(input.Metadata["styleExecutionPlan"])
	}
	stylePrompt, expectedStatus, warnings := resolveGenerationStyleExecution(profile, input.Config.Model, kernel.FirstNonBlankRaw(input.Config.InterfaceType, input.Config.APIFormat))
	input.Prompt = generationsvc.ReconcileGenerationStylePrompt(input.Prompt, plan.Prompt, stylePrompt)
	if expectedStatus == "blocked" {
		return fmt.Errorf("当前图片模型无法完整执行项目画风：%s。请切换图片模型，或在项目设置中停用对应画风资产", strings.Join(warnings, "；"))
	}
	return nil
}

func resolveGenerationStyleExecution(profile generationsvc.StyleProfileDocument, generationModel string, interfaceType string) (string, string, []string) {
	fragments := []string{strings.TrimSpace(profile.Prompt)}
	if negative := strings.TrimSpace(profile.NegativePrompt); negative != "" {
		fragments = append(fragments, "【全局负面 Prompt】\n"+negative)
	}
	warnings := make([]string, 0)
	for _, asset := range profile.Assets {
		if asset.Enabled != nil && !*asset.Enabled {
			continue
		}
		if asset.Status != "validated" {
			reason := "资产尚未验证"
			if asset.Status == "unavailable" {
				reason = "资产当前不可用"
			}
			warnings = append(warnings, asset.Title+"："+reason)
			continue
		}
		if len(asset.BaseModels) > 0 && !generationsvc.StyleAssetSupportsModel(asset.BaseModels, generationModel) {
			warnings = append(warnings, asset.Title+"：仅兼容 "+strings.Join(asset.BaseModels, "、"))
			continue
		}
		switch asset.Kind {
		case "prompt", "template":
			fragments = append(fragments, strings.TrimSpace(asset.PromptFragment))
			fragments = append(fragments, generationsvc.NonEmptyStyleStrings(asset.TriggerWords)...)
		case "reference":
			warnings = append(warnings, asset.Title+"：项目参考图自动注入适配器尚未启用")
		case "lora":
			warnings = append(warnings, asset.Title+"：当前 "+kernel.FirstNonBlankRaw(interfaceType, "图片")+" 协议未启用 LoRA 适配器")
		}
	}
	status := "ready"
	if len(warnings) > 0 {
		status = "degraded"
		if profile.ExecutionPolicy == "strict-assets" {
			status = "blocked"
		}
	}
	return strings.Join(generationsvc.NonEmptyStyleStrings(fragments), "\n"), status, warnings
}
