package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"

	settingssvc "mfncanvas/internal/modules/settings/service"
	kernel "mfncanvas/internal/platform/kernel"
)

const maxIdempotencyKeyLen = 190

// NormalizeIdempotencyKey 校验并规范化任务/草稿操作键。
func NormalizeIdempotencyKey(raw string) (string, error) {
	key := strings.TrimSpace(raw)
	if key == "" {
		return "", settingssvc.BadRequest("缺少 idempotencyKey")
	}
	if len(key) > maxIdempotencyKeyLen {
		return "", settingssvc.BadRequest("idempotencyKey 过长")
	}
	return key, nil
}

// IdempotencyKeyConflict 表示同键不同请求指纹。
func IdempotencyKeyConflict() error {
	return kernel.NewBusinessError(kernel.ReasonIdempotencyKeyConflict, "同一操作键已用于不同请求")
}

// TaskRequestHash 计算任务内容指纹：类型、操作、模型意图、项目/节点、提示词、影响结果的配置与引用顺序。
func TaskRequestHash(req CreateTaskRequest) string {
	payload := map[string]any{
		"type":           strings.TrimSpace(req.Type),
		"operation":      strings.TrimSpace(req.Operation),
		"logicalModelId": strings.TrimSpace(req.LogicalModelID),
		"prompt":         req.Prompt,
		"source":         strings.TrimSpace(req.Source),
		"sourceId":       strings.TrimSpace(req.SourceID),
		"nodeId":         strings.TrimSpace(req.NodeID),
		"clientTaskId":   strings.TrimSpace(req.ClientTaskID),
		"input":          canonicalJSONValue(req.Input),
	}
	return hashCanonical(payload)
}

// DraftRequestHash 计算工作流草稿请求指纹。
func DraftRequestHash(prompt, model, channelID, protocol string, references []string) string {
	refs := make([]string, 0, len(references))
	for _, item := range references {
		refs = append(refs, item)
	}
	return hashCanonical(map[string]any{
		"prompt":     strings.TrimSpace(prompt),
		"model":      strings.TrimSpace(model),
		"channelId":  strings.TrimSpace(channelID),
		"protocol":   strings.TrimSpace(protocol),
		"references": refs,
	})
}

func hashCanonical(value any) string {
	encoded, err := json.Marshal(canonicalJSONValue(value))
	if err != nil {
		encoded = []byte("{}")
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func canonicalJSONValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			if skipHashKey(key) {
				continue
			}
			keys = append(keys, key)
		}
		sort.Strings(keys)
		out := make(map[string]any, len(keys))
		for _, key := range keys {
			out[key] = canonicalJSONValue(typed[key])
		}
		return out
	case []any:
		out := make([]any, 0, len(typed))
		for _, item := range typed {
			out = append(out, canonicalJSONValue(item))
		}
		return out
	case []string:
		out := make([]any, 0, len(typed))
		for _, item := range typed {
			out = append(out, item)
		}
		return out
	default:
		return typed
	}
}

func skipHashKey(key string) bool {
	switch strings.TrimSpace(key) {
	case "idempotencyKey", "traceId", "requestId", "quote", "price", "signature", "_exec":
		return true
	default:
		return false
	}
}
