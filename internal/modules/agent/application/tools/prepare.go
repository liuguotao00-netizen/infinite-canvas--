package tools

import (
	"context"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

// ImagePreparer 是应用层 KindPrepare 视觉与图像准备用例端口；工具层仅做参数解包与转发。
type ImagePreparer interface {
	InspectCanvasImages(ctx context.Context, req agentdto.ImageInspectRequest) (map[string]any, []agentdto.StagedImageInspection, error)
	PrepareImageTextDetect(ctx context.Context, req agentdto.ImageTextDetectRequest) (map[string]any, error)
	RenderImageAnnotation(ctx context.Context, req agentdto.ImageAnnotationRenderRequest) (map[string]any, error)
}

func (r *Registry) executePrepare(ctx context.Context, execCtx *ExecContext, name string, args map[string]any) (map[string]any, bool, error) {
	if r.deps.prepare == nil {
		return map[string]any{
			"ok":             false,
			"code":           "prepare_unavailable",
			"message":        "准备类工具能力未配置",
			"errorClass":     "internal",
			"retryable":      false,
			"requiredAction": "report_to_user",
		}, false, nil
	}
	switch name {
	case "canvas_inspect_image":
		refresh, _ := boolArg(args, "refresh")
		result, staged, err := r.deps.prepare.InspectCanvasImages(ctx, agentdto.ImageInspectRequest{
			UserID:            execCtx.UserID,
			ProjectID:         execCtx.ProjectID,
			RunID:             execCtx.RunID,
			CallID:            execCtx.CallID,
			NodeIDs:           rawStringSliceArg(args, "nodeIds"),
			Purpose:           stringArg(args, "purpose"),
			Refresh:           refresh,
			Model:             execCtx.Model,
			Snapshot:          execCtx.ReadSnapshot,
			PendingCount:      execCtx.PendingImageCount,
			AlreadyUsedCalls:  execCtx.ImageInspectCalls,
			AlreadyNodeCounts: execCtx.ImageInspectCounts,
		})
		if err != nil {
			return nil, false, err
		}
		if len(staged) > 0 && execCtx.OnStageInspectedImages != nil {
			execCtx.OnStageInspectedImages(staged)
		}
		return result, false, nil
	case "image_text_detect":
		result, err := r.deps.prepare.PrepareImageTextDetect(ctx, agentdto.ImageTextDetectRequest{
			UserID:    execCtx.UserID,
			ProjectID: execCtx.ProjectID,
			NodeID:    stringArg(args, "nodeId"),
			Snapshot:  execCtx.ReadSnapshot,
		})
		return result, false, err
	case "image_annotation_render":
		points := parseAnnotationPoints(args["annotations"])
		result, err := r.deps.prepare.RenderImageAnnotation(ctx, agentdto.ImageAnnotationRenderRequest{
			UserID:      execCtx.UserID,
			ProjectID:   execCtx.ProjectID,
			RunID:       execCtx.RunID,
			CallID:      execCtx.CallID,
			NodeID:      stringArg(args, "nodeId"),
			Annotations: points,
			Snapshot:    execCtx.ReadSnapshot,
		})
		return result, false, err
	default:
		return errorResult("unsupported_tool", "未实现准备工具 "+name), false, nil
	}
}

// rawStringSliceArg 保留原始列表顺序与重复项，交由用例层显式拒绝重复节点而非静默去重。
func rawStringSliceArg(args map[string]any, key string) []string {
	if raw, ok := args[key].([]any); ok {
		out := make([]string, 0, len(raw))
		for _, item := range raw {
			if text, ok := item.(string); ok {
				out = append(out, text)
			}
		}
		return out
	}
	if direct, ok := args[key].([]string); ok {
		return append([]string(nil), direct...)
	}
	return nil
}

func parseAnnotationPoints(raw any) []agentdto.ImageAnnotationPoint {
	items, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]agentdto.ImageAnnotationPoint, 0, len(items))
	for _, entry := range items {
		obj, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		x, _ := directFloat(obj["x"])
		y, _ := directFloat(obj["y"])
		out = append(out, agentdto.ImageAnnotationPoint{
			Label: stringValue(obj["label"]),
			X:     x,
			Y:     y,
		})
	}
	return out
}
