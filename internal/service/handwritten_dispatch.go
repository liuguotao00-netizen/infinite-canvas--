package service

import (
	"context"
	"strings"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
)

// submitHandwrittenGeneration 在声明式适配器缺失时执行手写协议。
// 官方视频 fail-closed；音频仅 openai-audio / async-audio；文本走 runHandwrittenTextTask。
func submitHandwrittenGeneration(ctx context.Context, mode string, input generation.Input) (map[string]interface{}, error) {
	protocolID := strings.TrimSpace(input.Config.InterfaceType)
	mode = strings.TrimSpace(mode)
	if mode == "" {
		mode = strings.TrimSpace(input.Mode)
	}
	switch mode {
	case "image":
		return runImageTask(ctx, input)
	case "video":
		if label, ok := generation.OfficialDeclarativeVideoInterface(protocolID); ok {
			return nil, BadAuthRequest(label + " 视频插件未安装")
		}
		return runVideoTask(ctx, input)
	case "audio":
		if !handwrittenAudioProtocolAllowed(protocolID) {
			return nil, BadAuthRequest("音频插件未安装，不支持手写回退：" + firstNonEmpty(protocolID, "未声明协议"))
		}
		return runAudioTask(ctx, input)
	case "text":
		return runHandwrittenTextTask(ctx, input)
	default:
		if protocolID == "" {
			return nil, BadAuthRequest("模型协议不可执行")
		}
		return nil, BadAuthRequest("手写协议未移植: " + protocolID)
	}
}

func handwrittenAudioProtocolAllowed(protocolID string) bool {
	switch model.ChannelInterfaceType(strings.TrimSpace(protocolID)) {
	case model.ChannelInterfaceOpenAIAudio, model.ChannelInterfaceAsyncAudio:
		return true
	default:
		// minimax-speech、evolink-*、doubao-streaming-tts 等必须走插件；空协议也不许打到 /audio/speech。
		return false
	}
}

func isDeclarativeAdapterMissing(err error) bool {
	if err == nil {
		return false
	}
	message := err.Error()
	return strings.Contains(message, "请求协议 ") && strings.Contains(message, "未安装")
}

func handwrittenUpstreamTaskID(out map[string]interface{}) string {
	if out == nil {
		return ""
	}
	if id, err := firstJSONString(out, "id", "task_id", "request_id", "upstreamTaskId"); err == nil {
		return id
	}
	for _, key := range []string{"data", "result", "output", "video", "audio"} {
		if nested, ok := out[key].(map[string]interface{}); ok {
			if id, err := firstJSONString(nested, "id", "task_id", "request_id"); err == nil {
				return id
			}
		}
	}
	return ""
}

func handwrittenResultReady(mode string, out map[string]interface{}) bool {
	mode = strings.TrimSpace(mode)
	if mode == "video" {
		_, err := videoURLFromDeclarativeResult(out)
		return err == nil
	}
	if declarativeResultReady(mode, out) {
		return true
	}
	// 手写结果有时只带 url，没有 images/audio 容器。
	switch mode {
	case "image":
		_, _, _, err := imageURLsFromDeclarativeResult(out)
		return err == nil
	case "audio":
		_, _, _, err := audioURLFromDeclarativeResult(out)
		return err == nil
	default:
		return out != nil
	}
}
