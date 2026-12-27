package deliveryreceipt

import (
	"strconv"
	"strings"
	"time"
)

// Receipt 是画布交付回执的跨端合同；字段与前端 CanvasDeliveryReceipt 对齐。
type Receipt struct {
	ReceiptKey  string `json:"receiptKey"`
	SourceKind  string `json:"sourceKind"`
	TaskID      string `json:"taskId,omitempty"`
	StepID      string `json:"stepId,omitempty"`
	OutputIndex int    `json:"outputIndex"`
	TargetNode  string `json:"targetNodeId"`
	Intent      string `json:"intent"`
	ResourceKey string `json:"resourceKey,omitempty"`
	VersionID   string `json:"versionId,omitempty"`
	CreatedAt   string `json:"createdAt"`
}

// Input 是生成稳定回执键所需的全部信息；临时签名地址和时间不参与身份。
type Input struct {
	SourceKind  string
	TaskID      string
	StepID      string
	OutputIndex int
	TargetNode  string
	Intent      string
	ResourceKey string
	VersionID   string
	Now         string
}

// stableResourceIdentity 与前端 stableResourceIdentity 保持同一规则：临时签名与 data URL 不构成稳定身份。
func stableResourceIdentity(value string) string {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return ""
	}
	base := strings.SplitN(raw, "?", 2)[0]
	if strings.HasPrefix(base, "resource:") {
		return base
	}
	if strings.HasPrefix(strings.ToLower(base), "http://") || strings.HasPrefix(strings.ToLower(base), "https://") || strings.HasPrefix(base, "data:") {
		return ""
	}
	return raw
}

// Key 计算与前端 deliveryReceiptKey 完全一致的稳定回执键。
func Key(input Input) string {
	sourceID := input.TaskID
	if input.SourceKind != "task" {
		sourceID = input.StepID
		if sourceID == "" {
			sourceID = input.TaskID
		}
	}
	resource := stableResourceIdentity(input.ResourceKey)
	if resource == "" {
		resource = strings.SplitN(input.ResourceKey, "?", 2)[0]
	}
	return strings.Join([]string{
		input.SourceKind,
		sourceID,
		strconv.Itoa(input.OutputIndex),
		input.Intent,
		input.TargetNode,
		input.VersionID,
		resource,
	}, "|")
}

// New 构造交付回执，写前与写后均使用同一稳定键。
func New(input Input) Receipt {
	createdAt := input.Now
	if createdAt == "" {
		createdAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	return Receipt{
		ReceiptKey:  Key(input),
		SourceKind:  input.SourceKind,
		TaskID:      input.TaskID,
		StepID:      input.StepID,
		OutputIndex: input.OutputIndex,
		TargetNode:  input.TargetNode,
		Intent:      input.Intent,
		ResourceKey: input.ResourceKey,
		VersionID:   input.VersionID,
		CreatedAt:   createdAt,
	}
}

// AlreadyDelivered 写前核对目标：已有同键回执，或目标已持有同一资源身份时视为已交付。
func AlreadyDelivered(metadata map[string]any, receipt Receipt) bool {
	if metadata == nil {
		return false
	}
	if raw, ok := metadata["deliveryReceipt"].(map[string]any); ok {
		if key, _ := raw["receiptKey"].(string); key == receipt.ReceiptKey {
			return true
		}
	}
	resourceKey := receipt.ResourceKey
	if strings.TrimSpace(resourceKey) == "" {
		return metadataHasMedia(metadata)
	}
	target := stableResourceIdentity(resourceKey)
	if target == "" {
		target = strings.SplitN(resourceKey, "?", 2)[0]
	}
	if target == "" {
		return metadataHasMedia(metadata)
	}
	storageKey, _ := metadata["storageKey"].(string)
	content, _ := metadata["content"].(string)
	return storageKey == target || content == target || content == resourceKey
}

// ReceiptKeyFromMetadata 提取已落盘回执键，供写前幂等直接比较。
func ReceiptKeyFromMetadata(metadata map[string]any) string {
	if metadata == nil {
		return ""
	}
	raw, ok := metadata["deliveryReceipt"].(map[string]any)
	if !ok {
		return ""
	}
	key, _ := raw["receiptKey"].(string)
	return key
}

func metadataHasMedia(metadata map[string]any) bool {
	content, _ := metadata["content"].(string)
	storageKey, _ := metadata["storageKey"].(string)
	return strings.TrimSpace(content) != "" || strings.TrimSpace(storageKey) != ""
}
