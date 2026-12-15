package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/kernel"
	"mfncanvas/internal/model"
	"mfncanvas/internal/outbound"
	"mfncanvas/internal/repository"
)

const promptOperationStoryboardFirstFrame = "storyboard_first_frame"

type canvasPromptPrecreateKey struct{}

func withCanvasPromptPrecreate(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, canvasPromptPrecreateKey{}, true)
}

func canvasPromptPrecreateEnabled(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	enabled, _ := ctx.Value(canvasPromptPrecreateKey{}).(bool)
	return enabled
}

var toolMentionPattern = regexp.MustCompile(`@\[tool:(style|motion|nine_grid|effect):(\d+):[^:\]]+:[^\]]+\]`)

// applyCanvasPromptPrecreate 在出网前编译提示词并展开工具标签。
// mfn 没有影策 prompt_templates 表：只把 promptTemplateVariables 填进现有 prompt，视频跳过。
func applyCanvasPromptPrecreate(userID string, input *generation.Input) error {
	if input == nil {
		return nil
	}
	if err := compileCanvasPrompt(input); err != nil {
		return err
	}
	resolved, err := ResolveToolMentionTokens(userID, input.Mode, input.Prompt)
	if err != nil {
		return err
	}
	input.Prompt = resolved
	return nil
}

func compileCanvasPrompt(input *generation.Input) error {
	if input == nil || input.Mode == "video" {
		return nil
	}
	operation := metadataString(input.Metadata, "promptTemplateOperation")
	if operation == "" {
		return nil
	}
	values := metadataStringValues(input.Metadata["promptTemplateVariables"])
	input.Prompt = renderPromptPlaceholders(input.Prompt, values)
	if input.Mode == "image" && operation == promptOperationStoryboardFirstFrame {
		input.Prompt = appendStoryboardContinuity(input.Prompt, values["continuityFromPreviousShot"])
	}
	return nil
}

func renderPromptPlaceholders(content string, values map[string]string) string {
	rendered := content
	for key, value := range values {
		rendered = strings.ReplaceAll(rendered, "{{"+key+"}}", strings.TrimSpace(value))
	}
	return strings.TrimSpace(rendered)
}

func metadataStringValues(value any) map[string]string {
	values := map[string]string{}
	raw, ok := value.(map[string]interface{})
	if !ok {
		return values
	}
	for key, item := range raw {
		values[key] = strings.TrimSpace(fmt.Sprint(item))
	}
	return values
}

func appendStoryboardContinuity(prompt, previousExit string) string {
	previousExit = strings.TrimSpace(previousExit)
	if previousExit == "" || strings.TrimSpace(prompt) == "" {
		return prompt
	}
	block := "承接上镜：" + previousExit
	if strings.Contains("\n"+prompt+"\n", "\n"+block+"\n") {
		return prompt
	}
	return prompt + "\n" + block
}

// ResolveToolMentionTokens 将 @[tool:type:ID:label:icon] 换成工具提示词。
func ResolveToolMentionTokens(userID, mode, prompt string) (string, error) {
	if !strings.Contains(prompt, "@[tool:") {
		return prompt, nil
	}
	if strings.TrimSpace(userID) == "" {
		return "", kernel.Unauthorized("请先登录")
	}
	if strings.Contains(toolMentionPattern.ReplaceAllString(prompt, ""), "@[tool:") {
		return "", kernel.BadAuthRequest("工具标签无效，请重新选择工具")
	}
	prompts := make(map[string]string)
	for _, match := range toolMentionPattern.FindAllStringSubmatch(prompt, -1) {
		if _, ok := prompts[match[0]]; ok {
			continue
		}
		id, err := strconv.ParseInt(match[2], 10, 64)
		if err != nil || id <= 0 {
			return "", kernel.BadAuthRequest("工具 ID 无效")
		}
		tool, err := repository.ToolForUser(userID, id)
		if err != nil {
			return "", err
		}
		if !tool.Enabled || tool.Type != match[1] {
			return "", kernel.BadAuthRequest("工具已停用或类型不匹配")
		}
		imageTool := tool.Type == "style" || tool.Type == "nine_grid"
		if (imageTool && mode != "image") || (!imageTool && mode != "video") {
			return "", kernel.BadAuthRequest("工具不适用于当前生成类型")
		}
		if strings.TrimSpace(tool.Prompt) == "" || strings.Contains(tool.Prompt, "@[tool:") {
			return "", kernel.BadAuthRequest("工具提示词为空或包含嵌套工具标签")
		}
		prompts[match[0]] = tool.Prompt
	}
	return toolMentionPattern.ReplaceAllStringFunc(prompt, func(token string) string { return prompts[token] }), nil
}

func validateWorkflowProviderConfig(mode string, config generation.Config) error {
	if mode != "image" && mode != "video" && mode != "audio" {
		return fmt.Errorf("工作流协议暂不支持%s生成", mode)
	}
	interfaceType := strings.ToLower(strings.TrimSpace(config.InterfaceType))
	if model.WorkflowProviderProtocolCapability(interfaceType) != mode {
		return fmt.Errorf("接口类型 %s 不支持%s生成", config.InterfaceType, mode)
	}
	switch workflowProviderFromProtocol(interfaceType) {
	case "runninghub":
		if strings.TrimSpace(config.APIKey) == "" {
			return errors.New("RunningHub 工作流缺少积分 API Key")
		}
		root := strings.TrimSpace(config.BaseURL)
		if root == "" {
			root = "https://www.runninghub.cn"
		}
		if _, err := outbound.ValidateOutboundURL(root); err != nil {
			return err
		}
		if strings.TrimSpace(config.WorkflowID) == "" && strings.TrimSpace(config.WebappID) == "" && strings.TrimSpace(config.Model) == "" {
			return errors.New("RunningHub 缺少 workflowId 或 webappId")
		}
		return nil
	case "comfyui":
		// ComfyUI 在创建任务时同步执行。队列里只确认协议和模式匹配。
		return nil
	default:
		return errors.New("未知工作流协议")
	}
}

func prepareArkPrivateAssetReferences(ctx context.Context, userID string, input *generation.Input) error {
	if input == nil || input.Mode != "video" || !isArkPrivateAssetVideoConfig(input.Config) {
		return nil
	}
	if !parseBool(input.Config.ArkPrivateAssetUpload, false) {
		return nil
	}
	// 硬切：显式打开可信素材上传时不得静默降级为公网 URL。
	// CreateAsset / 素材组 / 审核轮询依赖方舟 IAM 与绑定表，当前仓未接入控制面。
	_ = ctx
	_ = userID
	return errors.New("方舟可信素材上传未接入：请关闭 videoArkPrivateAssetUpload，或先配置 IAM 与素材绑定")
}

func isArkPrivateAssetVideoConfig(config generation.Config) bool {
	switch model.ChannelInterfaceType(strings.TrimSpace(config.InterfaceType)) {
	case model.ChannelInterfaceVolcengineArkImage, model.ChannelInterfaceVolcengineArkAgentPlanImage:
		return false
	case model.ChannelInterfaceVolcengineArkVideo, model.ChannelInterfaceVolcengineArkSeedance25, model.ChannelInterfaceVolcengineArkAgentPlanVideo:
		return true
	default:
		return false
	}
}
