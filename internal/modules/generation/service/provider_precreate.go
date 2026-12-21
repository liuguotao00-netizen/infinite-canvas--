package service

import (
	"context"
	"fmt"
	channelsservice "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/kernel"

	"regexp"
	"strings"
)

const promptOperationStoryboardFirstFrame = "storyboard_first_frame"

type canvasPromptPrecreateKey struct{}

func WithCanvasPromptPrecreate(ctx context.Context) context.Context {
	return context.WithValue(kernel.EnsureContext(ctx), canvasPromptPrecreateKey{}, true)
}

func CanvasPromptPrecreateEnabled(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	enabled, _ := ctx.Value(canvasPromptPrecreateKey{}).(bool)
	return enabled
}

var ToolMentionPattern = regexp.MustCompile(`@\[tool:(style|motion|nine_grid|effect):(\d+):[^:\]]+:[^\]]+\]`)

func CompileCanvasPrompt(input *channelsservice.Input) error {
	if input == nil || input.Mode == "video" {
		return nil
	}
	operation := MetadataString(input.Metadata, "promptTemplateOperation")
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
