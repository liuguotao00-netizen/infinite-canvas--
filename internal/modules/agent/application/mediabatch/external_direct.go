package mediabatch

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/platform/kernel"
)

// ExternalDirectBatchInput 描述外部平台通道发起批量媒体生成（generate_media_batch）的准备输入。
// 外部通道无内部 Pi AgentRun，强制 RunID=""、Canary=false，并与单媒共享同一外部 TurnBudget/TurnUsage 累计账本。
type ExternalDirectBatchInput struct {
	UserID                  string
	ProjectID               string
	ConversationID          string
	CallID                  string
	Args                    map[string]any
	Selection               agentdto.ModelSelection
	AgentTurnID             string
	MaxCreditsMicrocredits  int64
	UsedCreditsMicrocredits int64
	MaxGenerationTasks      int
	UsedGenerationTasks     int
	MaxVideoSeconds         int
	UsedVideoSeconds        int
}

// ExternalDirectBatchPrepared 聚合外部批量媒体准备结果与规范化后的模型/选项信息。
type ExternalDirectBatchPrepared struct {
	ApprovalID string
	Prepared   *PrepareResult
	Selection  agentdto.ModelSelection
	CleanOpts  map[string]any
}

// PrepareExternalDirectBatch 解析外部 generate_media_batch 参数并完成无金丝雀、无内部 Run 的批量报价落盘。
func (s *Service) PrepareExternalDirectBatch(
	ctx context.Context,
	catalog agentdto.CatalogPort,
	input ExternalDirectBatchInput,
) (*ExternalDirectBatchPrepared, error) {
	if s == nil {
		return nil, kernel.NewAppError(503, "批量媒体服务未就绪")
	}
	rawArgs, err := json.Marshal(input.Args)
	if err != nil {
		return nil, kernel.BadRequest("generate_media_batch 参数无效")
	}
	var decoded struct {
		Mode              string             `json:"mode"`
		GroupTitle        string             `json:"groupTitle"`
		Items             []PrepareItemInput `json:"items"`
		Concurrency       int                `json:"concurrency"`
		MaxRetriesPerItem *int               `json:"maxRetriesPerItem"`
		LogicalModelID    string             `json:"logicalModelId"`
		ChannelID         string             `json:"channelId"`
		ModelKey          string             `json:"modelKey"`
	}
	if err := json.Unmarshal(rawArgs, &decoded); err != nil {
		return nil, kernel.BadRequest("generate_media_batch 参数无效")
	}
	cleanOpts := CleanMediaOptions(input.Args)
	ApplyVideoPreferenceDefaults(decoded.Mode, cleanOpts, input.Selection.Media)

	explicitSel := agentdto.ModelSelection{
		LogicalModelID: kernel.FirstNonEmpty(strings.TrimSpace(decoded.LogicalModelID), strings.TrimSpace(input.Selection.LogicalModelID)),
		ChannelID:      kernel.FirstNonEmpty(strings.TrimSpace(decoded.ChannelID), strings.TrimSpace(input.Selection.ChannelID)),
		ModelKey:       kernel.FirstNonEmpty(strings.TrimSpace(decoded.ModelKey), strings.TrimSpace(input.Selection.ModelKey)),
	}
	selection := ResolveBatchModelSelection(ctx, catalog, input.UserID, decoded.Mode, input.Selection.Media, explicitSel, cleanOpts)

	approvalID := "apv-" + uuid.NewString()
	prepared, prepErr := s.Prepare(ctx, PrepareInput{
		UserID:                  input.UserID,
		ProjectID:               input.ProjectID,
		ConversationID:          input.ConversationID,
		RunID:                   "",
		CallID:                  input.CallID,
		ApprovalID:              approvalID,
		Mode:                    decoded.Mode,
		GroupTitle:              decoded.GroupTitle,
		Items:                   decoded.Items,
		Concurrency:             decoded.Concurrency,
		Canary:                  false,
		MaxRetriesPerItem:       decoded.MaxRetriesPerItem,
		Selection:               selection,
		Options:                 cleanOpts,
		AgentTurnID:             strings.TrimSpace(input.AgentTurnID),
		MaxCreditsMicrocredits:  input.MaxCreditsMicrocredits,
		UsedCreditsMicrocredits: input.UsedCreditsMicrocredits,
		MaxGenerationTasks:      input.MaxGenerationTasks,
		UsedGenerationTasks:     input.UsedGenerationTasks,
		MaxVideoSeconds:         input.MaxVideoSeconds,
		UsedVideoSeconds:        input.UsedVideoSeconds,
	})
	if prepErr != nil {
		return nil, prepErr
	}
	return &ExternalDirectBatchPrepared{
		ApprovalID: approvalID,
		Prepared:   prepared,
		Selection:  selection,
		CleanOpts:  cleanOpts,
	}, nil
}

// CollectBatchNodeIDs 提取批次中全部条目的确定性画布节点 ID 列表（按原序）。
func CollectBatchNodeIDs(items []BatchItem) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		if id := strings.TrimSpace(it.NodeID); id != "" {
			out = append(out, id)
		}
	}
	return out
}

// ResolveBatchGroupNodeID 核对当前批次是否在画布上物化了自动编组容器，存在时返回确定性 groupId。
func ResolveBatchGroupNodeID(ctx context.Context, canvas agentdto.CanvasPort, userID, projectID, batchID string) string {
	if canvas == nil || strings.TrimSpace(batchID) == "" {
		return ""
	}
	expectedGroupID := "group-batch-" + sha256Hex(batchID + ":group")[:12]
	project, err := canvas.GetProject(ctx, userID, projectID)
	if err != nil {
		return ""
	}
	for _, node := range project.Nodes {
		if stringVal(node["id"]) == expectedGroupID {
			return expectedGroupID
		}
	}
	return ""
}
