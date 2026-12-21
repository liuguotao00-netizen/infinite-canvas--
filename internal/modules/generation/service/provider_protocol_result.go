package service

import (
	"errors"

	"mfncanvas/internal/shared/protocol"
	"strings"
)

// errProtocolResultNotReady 表示上游已报告完成，但内联结果或独立结果清单里还没有媒体。
// 能继续回查时，调用方应把它和“完成但没有媒体地址”同样处理，而不是立刻失败。
var ErrProtocolResultNotReady = errors.New("声明式协议已完成但媒体地址尚未就绪")

const ProtocolLateResultStage = "上游已完成，等待结果地址"

func RetryableMediaDownload(err error) bool {
	if retryableMediaRecovery(err) {
		return true
	}
	if err == nil {
		return false
	}
	message := err.Error()
	for _, code := range []string{"HTTP 408", "HTTP 429", "HTTP 500", "HTTP 502", "HTTP 503", "HTTP 504"} {
		if strings.Contains(message, code) {
			return true
		}
	}
	return false
}

func WrapDeclarativeMediaOutput(mode string, out map[string]interface{}) map[string]interface{} {
	if out == nil {
		return nil
	}
	items, _ := out["images"].([]interface{})
	switch strings.TrimSpace(mode) {
	case "video":
		if len(items) > 0 {
			return map[string]interface{}{"mode": "video", "video": items[0], "videos": items}
		}
	case "audio":
		if len(items) > 0 {
			return map[string]interface{}{"mode": "audio", "audio": items[0], "audios": items}
		}
	}
	return out
}

func ProtocolResultEndpoint(adapter protocol.Adapter) (protocol.ResultAdapter, bool) {
	if adapter == nil {
		return nil, false
	}
	resultAdapter, ok := adapter.(protocol.ResultAdapter)
	capability, hasCapability := adapter.(protocol.ResultCapability)
	return resultAdapter, ok && hasCapability && capability.ResultAvailable()
}

// protocolResultReady：媒体任务要么已带输出，要么有独立结果接口可下载。
func ProtocolResultReady(mode string, result *protocol.Result, adapter protocol.Adapter) bool {
	mode = strings.TrimSpace(mode)
	if mode != "video" && mode != "audio" && mode != "image" {
		return true
	}
	if ProtocolResultHasOutput(mode, result) {
		return true
	}
	_, ok := ProtocolResultEndpoint(adapter)
	return ok
}

func ProtocolResultHasOutput(mode string, result *protocol.Result) bool {
	if result == nil {
		return false
	}
	switch strings.TrimSpace(mode) {
	case "text":
		return strings.TrimSpace(result.Text) != ""
	case "image":
		return len(result.Images) > 0
	case "video":
		return len(result.Videos) > 0
	case "audio":
		return len(result.Audios) > 0
	default:
		return false
	}
}
