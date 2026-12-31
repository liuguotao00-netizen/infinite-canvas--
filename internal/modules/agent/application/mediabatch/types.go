package mediabatch

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
)

const (
	MaxItems                = 40
	MinConcurrency          = 1
	MaxConcurrency          = 10
	DefaultConcurrency      = 2
	MaxRetriesLimit         = 2
	DefaultMaxRetries       = 1
	DefaultRetryBackoffBase = 2500 * time.Millisecond
)

// PrepareItemInput 是 generate_media_batch 中单条媒体条目的输入规格（支持复用已有 nodeId 或省略 nodeId 直接新建节点）。
type PrepareItemInput struct {
	NodeID          string   `json:"nodeId,omitempty"`
	Title           string   `json:"title,omitempty"`
	Prompt          string   `json:"prompt,omitempty"`
	SourceNodeIDs   []string `json:"sourceNodeIds,omitempty"`
	Size            string   `json:"size,omitempty"`
	DurationSeconds int      `json:"durationSeconds,omitempty"`
	PromptExtend    *bool    `json:"promptExtend,omitempty"`
	OutputFormat    string   `json:"outputFormat,omitempty"`
	CameraFixed     *bool    `json:"cameraFixed,omitempty"`
	ReturnLastFrame *bool    `json:"returnLastFrame,omitempty"`
}

// PrepareInput 是批量并发媒体生成准备阶段的完整输入。
type PrepareInput struct {
	UserID                  string
	ProjectID               string
	ConversationID          string
	RunID                   string
	CallID                  string
	ApprovalID              string
	Mode                    string
	GroupTitle              string
	Items                   []PrepareItemInput
	Concurrency             int
	Canary                  bool
	MaxRetriesPerItem       *int
	Selection               agentdto.ModelSelection
	Options                 map[string]any
	AgentTurnID             string
	MaxCreditsMicrocredits  int64
	UsedCreditsMicrocredits int64
	MaxGenerationTasks      int
	UsedGenerationTasks     int
	MaxVideoSeconds         int
	UsedVideoSeconds        int
}

// PrepareResult 是批量媒体准备落库后的权威返回。
type PrepareResult struct {
	Batch            *agentmodel.MediaBatch
	Items            []BatchItem
	CapMicrocredits  int64
	BaseMicrocredits int64
	TotalVideoSecs   int
}

// ReviseBatchInput 是批量审批卡改模/改规格重报价输入。
type ReviseBatchInput struct {
	BatchID                 string
	ApprovalID              string
	NextApprovalID          string
	UserID                  string
	ProjectID               string
	Selection               *agentdto.ModelSelection
	Patch                   map[string]any
	MaxCreditsMicrocredits  int64
	UsedCreditsMicrocredits int64
	MaxGenerationTasks      int
	UsedGenerationTasks     int
	MaxVideoSeconds         int
	UsedVideoSeconds        int
}

// ControlItemInput 是 media_batch_control retry 动作的单条定位与可选提示词微调。
type ControlItemInput struct {
	Index  *int   `json:"index,omitempty"`
	NodeID string `json:"nodeId,omitempty"`
	Prompt string `json:"prompt,omitempty"`
}

// ControlInput 是 media_batch_control 工具输入。
type ControlInput struct {
	UserID    string
	ProjectID string
	RunID     string
	BatchID   string
	Action    string
	Items     []ControlItemInput
}

// ControlResult 是 media_batch_control 返回给模型的结构化回执。
// ShouldStartRunner 仅供编排层在完成 WaitingCall 事务提交后再显式启动 Runner，避免先 Start 后建等待的竞态。
type ControlResult struct {
	BatchID           string                            `json:"batchId"`
	Mode              string                            `json:"mode"`
	Phase             string                            `json:"phase"`
	Concurrency       int                               `json:"concurrency"`
	Total             int                               `json:"total"`
	Pending           int                               `json:"pending"`
	Submitted         int                               `json:"submitted"`
	Succeeded         int                               `json:"succeeded"`
	Failed            int                               `json:"failed"`
	Cancelled         int                               `json:"cancelled"`
	Items             []agentdto.MediaBatchItemProgress `json:"items"`
	CreatedNodes      []string                          `json:"createdNodes,omitempty"`
	Message           string                            `json:"message,omitempty"`
	ShouldStartRunner bool                              `json:"-"`
}

// BatchItem 是持久化在 agent_media_batches.items_json 中的单条媒体规格与运行态投影。
// 三金额口径与 application/payment 单源保持一致：
//   - QuotedAmountMicrocredits：报价预计金额；
//   - ReservedAmountMicrocredits：实际冻结需求（含视频 Token 10% 缓冲），批量总封顶按此汇总；
//   - ChargeLimitMicrocredits：单条允许实扣上限，提交前复核实时报价不得超过该值。
type BatchItem struct {
	Index                      int                     `json:"index"`
	NodeID                     string                  `json:"nodeId"`
	CreateNode                 bool                    `json:"createNode,omitempty"`
	GroupTitle                 string                  `json:"groupTitle,omitempty"`
	Title                      string                  `json:"title,omitempty"`
	Prompt                     string                  `json:"prompt"`
	DurationSeconds            int                     `json:"durationSeconds,omitempty"`
	SourceNodeIDs              []string                `json:"sourceNodeIds,omitempty"`
	ReferenceImages            []agentdto.MediaRefInfo `json:"referenceImages,omitempty"`
	ReferenceVideos            []agentdto.MediaRefInfo `json:"referenceVideos,omitempty"`
	ReferenceAudios            []agentdto.MediaRefInfo `json:"referenceAudios,omitempty"`
	Selection                  agentdto.ModelSelection `json:"selection"`
	Options                    map[string]any          `json:"options,omitempty"`
	ResolvedHash               string                  `json:"resolvedHash"`
	SpecHash                   string                  `json:"specHash"`
	AmountMicrocredits         int64                   `json:"amountMicrocredits"`
	QuotedAmountMicrocredits   int64                   `json:"quotedAmountMicrocredits"`
	ReservedAmountMicrocredits int64                   `json:"reservedAmountMicrocredits"`
	ChargeLimitMicrocredits    int64                   `json:"chargeLimitMicrocredits"`
	Price                      agentdto.MediaPrice     `json:"price"`
	Status                     string                  `json:"status"`
	TaskID                     string                  `json:"taskId,omitempty"`
	ClientTaskID               string                  `json:"clientTaskId,omitempty"`
	Attempts                   int                     `json:"attempts,omitempty"`
	RetryCount                 int                     `json:"retryCount,omitempty"`
	NextRetryAt                *time.Time              `json:"nextRetryAt,omitempty"`
	Error                      string                  `json:"error,omitempty"`
	UpdatedAt                  time.Time               `json:"updatedAt,omitempty"`
	CanAutoRetry               bool                    `json:"-"`
	ForbidAutoRetry            bool                    `json:"-"`
}

// ExternalItemStatus 将后端内部过渡态 submitting 映射为对外稳定的 submitted 态，保持跨端 5 态契约不变。
func ExternalItemStatus(status string) string {
	if status == agentdto.MediaBatchItemSubmitting {
		return agentdto.MediaBatchItemSubmitted
	}
	return status
}

// DecodeItems 解析 agent_media_batches.items_json。
func DecodeItems(raw string) ([]BatchItem, error) {
	items := []BatchItem{}
	if strings.TrimSpace(raw) == "" {
		return items, nil
	}
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil, err
	}
	if items == nil {
		items = []BatchItem{}
	}
	return items, nil
}

// EncodeItems 序列化批次条目列表。
func EncodeItems(items []BatchItem) (string, error) {
	if items == nil {
		items = []BatchItem{}
	}
	raw, err := json.Marshal(items)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// BuildProgressPayload 构造全量 media_batch_progress 载荷（阶段切换时发送）。
func BuildProgressPayload(batch *agentmodel.MediaBatch, items []BatchItem) agentdto.MediaBatchProgressPayload {
	out := make([]agentdto.MediaBatchItemProgress, 0, len(items))
	for _, it := range items {
		out = append(out, agentdto.MediaBatchItemProgress{
			Index:    it.Index,
			NodeID:   it.NodeID,
			Title:    it.Title,
			Status:   ExternalItemStatus(it.Status),
			Error:    it.Error,
			Attempts: it.Attempts,
		})
	}
	return agentdto.MediaBatchProgressPayload{
		BatchID:     batch.ID,
		Mode:        batch.Mode,
		Phase:       batch.Phase,
		Concurrency: batch.Concurrency,
		Total:       len(items),
		Delta:       false,
		Items:       out,
	}
}

// BuildDeltaProgressPayload 构造增量 media_batch_progress 载荷（单条状态变化时发送）。
func BuildDeltaProgressPayload(batch *agentmodel.MediaBatch, total int, changed ...BatchItem) agentdto.MediaBatchProgressPayload {
	out := make([]agentdto.MediaBatchItemProgress, 0, len(changed))
	for _, it := range changed {
		out = append(out, agentdto.MediaBatchItemProgress{
			Index:    it.Index,
			NodeID:   it.NodeID,
			Title:    it.Title,
			Status:   ExternalItemStatus(it.Status),
			Error:    it.Error,
			Attempts: it.Attempts,
		})
	}
	return agentdto.MediaBatchProgressPayload{
		BatchID:     batch.ID,
		Mode:        batch.Mode,
		Phase:       batch.Phase,
		Concurrency: batch.Concurrency,
		Total:       total,
		Delta:       true,
		Items:       out,
	}
}

func sha256Hex(v any) string {
	raw, _ := json.Marshal(v)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func stringVal(v any) string {
	s, ok := v.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(s)
}

func boolVal(v any) bool {
	b, ok := v.(bool)
	return ok && b
}

func intVal(v any) int {
	switch t := v.(type) {
	case int:
		return t
	case int64:
		return int(t)
	case float64:
		return int(t)
	default:
		return 0
	}
}

// CleanMediaOptions 剥离批量顶层控制与选模字段，只保留可安全传给底层单媒工具的规格参数。
func CleanMediaOptions(src map[string]any) map[string]any {
	if len(src) == 0 {
		return map[string]any{}
	}
	out := make(map[string]any, len(src))
	for k, v := range src {
		switch k {
		case "items", "mode", "groupTitle", "concurrency", "canary", "maxRetriesPerItem", "maxRetries",
			"logicalModelId", "channelId", "modelKey":
			continue
		default:
			out[k] = v
		}
	}
	return out
}

func nodeMeta(node map[string]any) map[string]any {
	if node == nil {
		return nil
	}
	meta, _ := node["metadata"].(map[string]any)
	return meta
}

// nodeMetaString 严格仅从规范画布结构的 node["metadata"] 读取非空字符串（硬切移除旧顶层键兜底）。
func nodeMetaString(node map[string]any, keys ...string) string {
	meta := nodeMeta(node)
	if meta == nil {
		return ""
	}
	for _, key := range keys {
		if val := stringVal(meta[key]); val != "" {
			return val
		}
	}
	return ""
}

// nodeMetaBool 严格仅从规范画布结构的 node["metadata"] 读取布尔值（硬切移除旧顶层键兜底）。
func nodeMetaBool(node map[string]any, key string) bool {
	meta := nodeMeta(node)
	if meta == nil {
		return false
	}
	return boolVal(meta[key])
}

// nodePos 严格仅从规范画布结构的 node["position"]["x"/"y"] 读取坐标（硬切移除旧顶层 x/y 兜底）。
func nodePos(node map[string]any) (float64, float64) {
	if node == nil {
		return 0, 0
	}
	if pos, ok := node["position"].(map[string]any); ok && pos != nil {
		return floatVal(pos["x"]), floatVal(pos["y"])
	}
	return 0, 0
}

func existingMetaVal(meta map[string]any, key string) any {
	if meta == nil {
		return nil
	}
	if v, ok := meta[key]; ok {
		return v
	}
	return nil
}

func nonDataMediaURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	lower := strings.ToLower(trimmed)
	if trimmed == "" || strings.HasPrefix(lower, "data:") || strings.HasPrefix(lower, "blob:") {
		return ""
	}
	return trimmed
}

func countBatchStatus(items []BatchItem) (inFlight, pending int) {
	for _, it := range items {
		if it.Status == agentdto.MediaBatchItemSubmitted || it.Status == agentdto.MediaBatchItemSubmitting {
			inFlight++
		} else if it.Status == agentdto.MediaBatchItemPending {
			pending++
		}
	}
	return inFlight, pending
}

func isItemTerminal(status string) bool {
	return status == agentdto.MediaBatchItemSucceeded || status == agentdto.MediaBatchItemFailed || status == agentdto.MediaBatchItemCancelled
}

func signalWake(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func resetRunnerTimer(timer *time.Timer, d time.Duration) {
	if !timer.Stop() {
		select {
		case <-timer.C:
		default:
		}
	}
	timer.Reset(d)
}
