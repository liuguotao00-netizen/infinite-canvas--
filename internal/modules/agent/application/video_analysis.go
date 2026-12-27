package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/agentbudget"
)

// 停止原因（analyze_video 结果稳定字段 stoppedReason/code）。
const (
	videoStopCompleted        = "completed"
	videoStopBudgetExhausted  = "budget_exhausted"
	videoStopBudgetUnverified = "budget_unavailable"
	videoStopUpstreamFailed   = "upstream_failed"
	videoStopFrameFailed      = "frame_extraction_failed"
	videoStopIncomplete       = "incomplete"
	videoStopCancelled        = "cancelled"
	videoStopTimeout          = "timeout"
)

type videoObservation struct {
	BatchIndex      int
	StartMs         int64
	EndMs           int64
	Text            string
	Frames          int
	DuplicateFrames int
}

// videoAnalysisRun 持有单次 analyze_video 调用的编排状态；全部状态在一次调用内有效，不跨工具调用复用。
type videoAnalysisRun struct {
	service        *Service
	req            agentdto.MediaAnalyzeRequest
	model          agentdto.ResolvedModelInfo
	session        agentdto.VideoAnalysisSession
	maxBatchFrames int

	observations    []videoObservation
	observed        []videoRange
	texts           []string
	rawReviews      []videoRange
	reviewResults   []map[string]any
	modelCalls      int
	mainCalls       int
	reviewCalls     int
	totalFrames     int
	duplicateFrames int
	ignoredReviews  int
}

// AnalyzeVideo 是 analyze_video 工具的完整业务用例：解析画布来源、选择并校验视觉模型、
// 按模型图片上限与轮次预算分批覆盖全片、去重并保留时间映射、合并合法 reviews 做有限复查，
// 返回请求区间/实际观察区间/未覆盖区间/部分结果与停止原因。不创建媒体生成任务或累计生成秒数。
func (s *Service) AnalyzeVideo(ctx context.Context, req agentdto.MediaAnalyzeRequest) (map[string]any, error) {
	if s.ports.Canvas == nil {
		return videoAnalysisFailure("canvas_not_found", "画布不存在或无权访问", nil), nil
	}
	project, err := s.ports.Canvas.GetProject(ctx, req.UserID, req.ProjectID)
	if err != nil {
		return videoAnalysisFailure("canvas_not_found", "画布不存在或无权访问", nil), nil
	}
	node := findVideoAnalysisNode(project.Nodes, req.NodeID)
	if node == nil {
		return videoAnalysisFailure("node_not_found", "找不到节点 "+req.NodeID, nil), nil
	}
	if stringValue(node["type"]) != "video" {
		return videoAnalysisFailure("invalid_node_type", "analyze_video 只能分析视频节点", nil), nil
	}
	metadata := mapFieldAny(node, "metadata")
	source := agentdto.VideoAnalysisSource{
		StorageKey: stringValue(metadata["storageKey"]),
		URL:        nonTemporaryVideoContent(stringValue(metadata["content"])),
	}
	if source.StorageKey == "" && source.URL == "" {
		return videoAnalysisFailure("video_source_missing", "视频节点没有可分析的视频内容", nil), nil
	}
	if s.ports.Video == nil {
		return videoAnalysisFailure("video_analysis_unavailable", "视频分析解码能力未就绪", nil), nil
	}
	model, failureCode, failureMessage := s.selectVideoVisionModel(ctx, req)
	if failureCode != "" {
		return videoAnalysisFailure(failureCode, failureMessage, nil), nil
	}
	session, err := s.ports.Video.Start(ctx, req.UserID, source)
	if err != nil {
		if stop := videoContextStopReason(ctx, err); stop != "" {
			return videoAnalysisFailure(stop, videoStopMessage(stop), nil), nil
		}
		code, message := videoAnalysisPortError(err)
		return videoAnalysisFailure(code, message, nil), nil
	}
	// 会话在返回前一定结束，释放临时目录/解码进程；取消、超时和异常同样经过 defer。
	defer s.ports.Video.End(req.UserID, session.ID)

	duration := session.DurationMs
	start := int64(req.StartMs)
	if start < 0 {
		start = 0
	}
	end := int64(req.EndMs)
	if end <= 0 || end > duration {
		end = duration
	}
	if duration <= 0 || start >= end {
		return videoAnalysisFailure("invalid_range", "所选视频区间不在有效范围内", nil), nil
	}
	requested := videoRange{StartMs: start, EndMs: end}
	maxFrames := model.MaxImages
	if maxFrames <= 0 {
		maxFrames = 1
	}
	if maxFrames > videoAnalysisMaxBatchFramesCap {
		maxFrames = videoAnalysisMaxBatchFramesCap
	}
	run := &videoAnalysisRun{
		service: s, req: req, model: model, session: session, maxBatchFrames: maxFrames,
		reviewResults: []map[string]any{},
	}
	stopReason, stopMessage := run.runMain(ctx, requested)
	if stopReason == videoStopCompleted {
		run.runReviews(ctx, requested)
	}
	return run.result(requested, stopReason, stopMessage), nil
}

func findVideoAnalysisNode(nodes []map[string]any, id string) map[string]any {
	for _, node := range nodes {
		if stringValue(node["id"]) == id {
			return node
		}
	}
	return nil
}

func nonTemporaryVideoContent(content string) string {
	if strings.HasPrefix(content, "data:") || strings.HasPrefix(content, "blob:") {
		return ""
	}
	return content
}

// selectVideoVisionModel 使用 Run 已选文本模型并校验图片能力；未指定时从服务端目录选首个可用视觉模型。
// 已选模型不支持图片时明确返回 vision_not_supported，绝不静默丢图或换模型后声称已分析。
func (s *Service) selectVideoVisionModel(ctx context.Context, req agentdto.MediaAnalyzeRequest) (agentdto.ResolvedModelInfo, string, string) {
	if s.ports.Catalog == nil {
		return agentdto.ResolvedModelInfo{}, "vision_model_unavailable", "模型目录能力未配置"
	}
	selection := req.Selection
	hasSelection := strings.TrimSpace(selection.LogicalModelID) != "" ||
		(strings.TrimSpace(selection.ChannelID) != "" && strings.TrimSpace(selection.ModelKey) != "") ||
		strings.TrimSpace(selection.TextModel) != ""
	if hasSelection {
		if strings.TrimSpace(selection.ModelKey) == "" {
			selection.ModelKey = strings.TrimSpace(selection.TextModel)
		}
		resolved, err := s.ports.Catalog.ResolveTextModel(ctx, req.UserID, selection, nil)
		if err != nil {
			return agentdto.ResolvedModelInfo{}, "vision_model_unavailable", "当前文本模型不可用：" + err.Error()
		}
		if !resolved.SupportsImages || resolved.MaxImages <= 0 {
			return agentdto.ResolvedModelInfo{}, "vision_not_supported", "当前文本模型不支持图片输入，请切换支持视觉的模型或仅使用文本/节点元数据"
		}
		return resolved, "", ""
	}
	models, err := s.ports.Catalog.ListTextModels(ctx, req.UserID)
	if err != nil {
		return agentdto.ResolvedModelInfo{}, "vision_model_unavailable", "读取模型目录失败：" + err.Error()
	}
	for _, model := range models {
		if model.SupportsImages && model.MaxImages > 0 {
			return model, "", ""
		}
	}
	return agentdto.ResolvedModelInfo{}, "vision_model_unavailable", "尚未配置支持图片输入的文本模型"
}

// videoAnalysisBudgetStop 在每批模型步前按同一轮次的已占用积分检查必填正数预算上限；
// 当属于 Agent 轮次（AgentTurnID 非空）时，本轮积分上限必须严格 > 0，且用量无法核实或上限已满时停止并保留已有观察。
func (s *Service) videoAnalysisBudgetStop(ctx context.Context, req agentdto.MediaAnalyzeRequest) (string, string) {
	if strings.TrimSpace(req.AgentTurnID) == "" {
		return "", ""
	}
	if math.IsNaN(req.MaxCredits) || math.IsInf(req.MaxCredits, 0) || req.MaxCredits <= 0 {
		return videoStopBudgetUnverified, "本轮积分上限必须大于 0"
	}
	maxMicro, err := agentbudget.CreditsToMicrocredits(req.MaxCredits)
	if err != nil || maxMicro <= 0 {
		return videoStopBudgetUnverified, "本轮预算无效"
	}
	if s.ports.Usage == nil {
		return videoStopBudgetUnverified, "无法核实本轮预算占用"
	}
	usage, err := s.ports.Usage.TurnUsage(ctx, req.UserID, req.AgentTurnID)
	if err != nil {
		return videoStopBudgetUnverified, "无法核实本轮预算占用"
	}
	if usage.HeldCreditsMicrocredits < 0 {
		return videoStopBudgetUnverified, "本轮预算占用异常"
	}
	if usage.HeldCreditsMicrocredits >= maxMicro {
		return videoStopBudgetExhausted, "本轮 Agent 积分预算已用尽"
	}
	return "", ""
}

func (r *videoAnalysisRun) runMain(ctx context.Context, requested videoRange) (string, string) {
	if stop, message := r.service.videoAnalysisBudgetStop(ctx, r.req); stop != "" {
		return stop, message
	}
	return r.runSegment(ctx, requested.StartMs, requested.EndMs, r.req.Detailed, false, func(startMs, endMs int64, text string, frames, duplicates int) {
		r.observations = append(r.observations, videoObservation{
			BatchIndex: len(r.observations) + 1, StartMs: startMs, EndMs: endMs, Text: text,
			Frames: frames, DuplicateFrames: duplicates,
		})
		r.observed = append(r.observed, videoRange{StartMs: startMs, EndMs: endMs})
		r.texts = append(r.texts, formatVideoObservationText(startMs, endMs, text))
		r.totalFrames += frames
		r.duplicateFrames += duplicates
	})
}

// runSegment 对一个连续区间按 4 秒窗口取帧、批内去重并逐批调用视觉模型；遇到停止条件立即返回。
func (r *videoAnalysisRun) runSegment(
	ctx context.Context, segStart, segEnd int64, detailed, review bool,
	onObservation func(startMs, endMs int64, text string, frames, duplicates int),
) (string, string) {
	if segEnd <= segStart {
		return videoStopIncomplete, "视频区间无效"
	}
	useOriginal := segEnd-segStart <= videoAnalysisOriginalMaxMs
	windowStart := segStart
	for windowStart < segEnd {
		if stop := videoContextStopReason(ctx, nil); stop != "" {
			return stop, videoStopMessage(stop)
		}
		windowEnd := windowStart + videoAnalysisWindowMs
		if windowEnd > segEnd {
			windowEnd = segEnd
		}
		accumulator := newVideoBatchAccumulator(r.maxBatchFrames)
		cursor := windowStart
		var previousFrameUs *int64
		framesInWindow := 0
		for cursor < windowEnd {
			if stop := videoContextStopReason(ctx, nil); stop != "" {
				return stop, videoStopMessage(stop)
			}
			batch, err := r.service.ports.Video.Frames(ctx, r.req.UserID, r.session.ID, agentdto.VideoFrameWindow{
				StartMs: cursor, EndMs: windowEnd, Detailed: detailed, Original: useOriginal,
				PreviousFrameUs: previousFrameUs,
			})
			if err != nil {
				if stop := videoContextStopReason(ctx, err); stop != "" {
					return stop, videoStopMessage(stop)
				}
				return videoStopFrameFailed, "视频取帧失败"
			}
			if batch.NextMs != nil && (*batch.NextMs <= cursor || *batch.NextMs >= windowEnd) {
				return videoStopIncomplete, "视频取帧游标未前进"
			}
			for _, frame := range batch.Frames {
				timestamp := frame.TimestampMs
				if timestamp < windowStart || timestamp > windowEnd || timestamp < segStart || timestamp > segEnd {
					return videoStopIncomplete, "视频帧时间戳超出请求区间"
				}
				framesInWindow++
				if pending := accumulator.add(timestamp, frame.JPEG, frame.Digest); pending != nil {
					if stop, message := r.submitBatch(ctx, pending, detailed, review, onObservation); stop != "" {
						return stop, message
					}
				}
			}
			if batch.NextMs == nil {
				break
			}
			previousFrameUs = batch.LastFrameUs
			cursor = *batch.NextMs
		}
		if framesInWindow == 0 {
			return videoStopIncomplete, fmt.Sprintf("视频 %d–%dms 未提取到画面帧", windowStart, windowEnd)
		}
		if pending := accumulator.finish(windowEnd); pending != nil {
			if stop, message := r.submitBatch(ctx, pending, detailed, review, onObservation); stop != "" {
				return stop, message
			}
		}
		windowStart = windowEnd
	}
	return videoStopCompleted, ""
}

func (r *videoAnalysisRun) submitBatch(
	ctx context.Context, pending *videoPendingBatch, detailed, review bool,
	onObservation func(startMs, endMs int64, text string, frames, duplicates int),
) (string, string) {
	if pending == nil || len(pending.frames) == 0 {
		return "", ""
	}
	text, stop, message := r.callModel(ctx, pending, detailed, review)
	if stop != "" {
		return stop, message
	}
	if onObservation != nil {
		onObservation(pending.startMs, pending.endMs, text, len(pending.frames), pending.duplicateCount())
	}
	return "", ""
}

// callModel 发起单批视觉模型步：关联原 Run/Call/AgentTurnID/MaxCredits 与轮次预算，使用稳定批次幂等键。
func (r *videoAnalysisRun) callModel(
	ctx context.Context, pending *videoPendingBatch, detailed, review bool,
) (text string, stopReason string, stopMessage string) {
	if stop, message := r.service.videoAnalysisBudgetStop(ctx, r.req); stop != "" {
		return "", stop, message
	}
	if stop := videoContextStopReason(ctx, nil); stop != "" {
		return "", stop, videoStopMessage(stop)
	}
	if review {
		if r.reviewCalls >= videoAnalysisMaxReviewBatches {
			return "", videoStopIncomplete, "细节复查批次已达上限"
		}
	} else if r.mainCalls >= videoAnalysisMaxMainBatches {
		return "", videoStopIncomplete, "视频分析批次已达上限，结果不完整"
	}
	r.modelCalls++
	if review {
		r.reviewCalls++
	} else {
		r.mainCalls++
	}
	batchIndex := r.modelCalls
	runID := strings.TrimSpace(r.req.RunID)
	if runID == "" {
		runID = "video-analysis"
	}
	maxCreditsMicro, _ := agentbudget.CreditsToMicrocredits(r.req.MaxCredits)
	input := agentdto.ModelStepInput{
		UserID: r.req.UserID, RunID: runID, ConversationID: r.req.ConversationID, ProjectID: r.req.ProjectID,
		Step: batchIndex, Attempt: 1,
		IdempotencyKey:         r.batchIdempotencyKey(batchIndex, pending.startMs, pending.endMs, review),
		ClientTaskID:           r.batchClientTaskID(batchIndex, pending.startMs, pending.endMs, review),
		AgentTurnID:            r.req.AgentTurnID,
		MaxCredits:             r.req.MaxCredits,
		MaxCreditsMicrocredits: maxCreditsMicro,
		Model:                  r.model, ThinkingLevel: "off",
		SystemPrompt: videoAnalysisSystemPrompt(review),
		Messages: []map[string]any{{
			"role": "user", "content": buildVideoBatchContent(r.req.Question, pending, review),
		}},
		Metadata: map[string]any{
			"source": "video_analysis", "agentRunId": runID, "agentCallId": r.req.CallID,
			"videoAnalysis": true, "videoAnalysisReview": review, "videoAnalysisBatch": batchIndex,
			"videoAnalysisStartMs": pending.startMs, "videoAnalysisEndMs": pending.endMs,
		},
	}
	result, err := r.service.ports.ModelStep.ExecuteTextStep(ctx, input, nil)
	if err != nil {
		if stop := videoContextStopReason(ctx, err); stop != "" {
			return "", stop, videoStopMessage(stop)
		}
		return "", videoStopUpstreamFailed, sanitizeVideoAnalysisError(err)
	}
	if result.ErrorCode != "" || strings.TrimSpace(result.Error) != "" {
		code := strings.ToLower(strings.TrimSpace(result.ErrorCode))
		switch code {
		case string(kernel.ReasonAgentBudgetExceeded), string(kernel.ReasonInsufficientPoolCredits):
			return "", videoStopBudgetExhausted, kernel.FirstNonEmpty(result.Error, "本轮 Agent 积分预算不足")
		case "cancelled":
			if stop := videoContextStopReason(ctx, nil); stop != "" {
				return "", stop, videoStopMessage(stop)
			}
			return "", videoStopCancelled, kernel.FirstNonEmpty(result.Error, videoStopMessage(videoStopCancelled))
		}
		if stop := videoContextStopReason(ctx, nil); stop != "" {
			return "", stop, videoStopMessage(stop)
		}
		return "", videoStopUpstreamFailed, kernel.FirstNonEmpty(sanitizeVideoAnalysisText(result.Error), "视觉模型调用失败")
	}
	raw := strings.TrimSpace(result.Text)
	if raw == "" {
		return "", videoStopUpstreamFailed, "视觉模型未返回视频分析结果"
	}
	parsed := parseVideoObservation(raw, pending.startMs, pending.endMs, !review)
	if !review {
		r.ignoredReviews += parsed.IgnoredReviews
		r.rawReviews = append(r.rawReviews, parsed.Reviews...)
	}
	if strings.TrimSpace(parsed.Text) == "" {
		return "", videoStopUpstreamFailed, "视觉模型未返回视频分析结果"
	}
	return strings.TrimSpace(parsed.Text), "", ""
}

// batchIdempotencyKey 只依赖 Run/Call、请求区间、视觉模型与批次范围，不含临时会话 ID 或随机值，
// 使重启/并发恢复重放同一批次时复用原模型任务与预占，不重复提交。
func (r *videoAnalysisRun) batchIdempotencyKey(batchIndex int, startMs, endMs int64, review bool) string {
	modelIdentity := strings.TrimSpace(r.model.LogicalModelID)
	if modelIdentity == "" {
		modelIdentity = strings.TrimSpace(r.model.ChannelID) + "/" + strings.TrimSpace(r.model.ModelKey)
	}
	parts := []string{
		r.req.UserID, r.req.RunID, r.req.CallID, r.req.ProjectID, r.req.NodeID, r.req.Question,
		strconv.FormatBool(r.req.Detailed), strconv.Itoa(r.req.StartMs), strconv.Itoa(r.req.EndMs),
		modelIdentity, strconv.FormatBool(review), strconv.Itoa(batchIndex),
		strconv.FormatInt(startMs, 10), strconv.FormatInt(endMs, 10),
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return "video-analysis:" + hex.EncodeToString(sum[:20])
}

func (r *videoAnalysisRun) batchClientTaskID(batchIndex int, startMs, endMs int64, review bool) string {
	key := r.batchIdempotencyKey(batchIndex, startMs, endMs, review)
	sum := sha256.Sum256([]byte(key))
	return "va-" + hex.EncodeToString(sum[:16])
}

// runReviews 合并所有合法 reviews（重叠或相接合并），每个区间最多复查一次且复查结果不递归触发新复查，
// 受复查区间数、复查批次与轮次预算共同限制；复查失败保留已观察结果与复查状态。
func (r *videoAnalysisRun) runReviews(ctx context.Context, requested videoRange) {
	if len(r.rawReviews) == 0 {
		return
	}
	targets := make([]videoRange, 0, len(r.rawReviews))
	for _, merged := range mergeVideoRanges(r.rawReviews) {
		clamped := clampVideoRange(merged, requested)
		if clamped.EndMs <= clamped.StartMs {
			continue
		}
		for _, part := range splitVideoRange(clamped, videoAnalysisWindowMs) {
			if part.EndMs > part.StartMs {
				targets = append(targets, part)
			}
		}
	}
	budgetStopped := false
	for index, target := range targets {
		entry := map[string]any{"startMs": target.StartMs, "endMs": target.EndMs}
		if budgetStopped {
			entry["status"] = "skipped_budget"
			r.reviewResults = append(r.reviewResults, entry)
			continue
		}
		if index >= videoAnalysisMaxReviewRanges || r.reviewCalls >= videoAnalysisMaxReviewBatches {
			entry["status"] = "skipped_limit"
			r.reviewResults = append(r.reviewResults, entry)
			continue
		}
		texts := make([]string, 0, 1)
		stop, message := r.runSegment(ctx, target.StartMs, target.EndMs, true, true, func(startMs, endMs int64, text string, _, _ int) {
			texts = append(texts, formatVideoObservationText(startMs, endMs, text))
		})
		switch stop {
		case videoStopCompleted:
			entry["status"] = "reviewed"
			entry["text"] = strings.Join(texts, "\n")
		case videoStopBudgetExhausted, videoStopBudgetUnverified:
			budgetStopped = true
			entry["status"] = "skipped_budget"
			if len(texts) > 0 {
				entry["status"] = "partial"
				entry["text"] = strings.Join(texts, "\n")
			}
			if message != "" {
				entry["message"] = message
			}
		default:
			entry["status"] = "failed"
			if len(texts) > 0 {
				entry["status"] = "partial"
				entry["text"] = strings.Join(texts, "\n")
			}
			if message != "" {
				entry["message"] = message
			}
		}
		r.reviewResults = append(r.reviewResults, entry)
	}
}

func (r *videoAnalysisRun) result(requested videoRange, stopReason, stopMessage string) map[string]any {
	if stopReason == "" {
		stopReason = videoStopCompleted
	}
	observed := mergeVideoRanges(clampAllVideoRanges(r.observed, requested))
	uncovered := subtractVideoRange(requested, observed)
	partial := len(uncovered) > 0
	observations := make([]map[string]any, 0, len(r.observations))
	for _, item := range r.observations {
		observations = append(observations, map[string]any{
			"batchIndex": item.BatchIndex, "startMs": item.StartMs, "endMs": item.EndMs,
			"text": item.Text, "frames": item.Frames, "duplicateFrames": item.DuplicateFrames,
		})
	}
	textParts := append([]string{}, r.texts...)
	for _, review := range r.reviewResults {
		if text, _ := review["text"].(string); strings.TrimSpace(text) != "" {
			textParts = append(textParts, fmt.Sprintf("细节复查[%vms–%vms] %s", review["startMs"], review["endMs"], text))
		}
	}
	result := map[string]any{
		"ok": len(r.observations) > 0, "durationMs": r.session.DurationMs,
		"requestedRange": requested, "observedRanges": observed, "uncoveredRanges": uncovered,
		"partial": partial, "stoppedReason": stopReason,
		"frames": r.totalFrames, "duplicateFrames": r.duplicateFrames,
		"modelCalls": r.modelCalls, "ignoredReviews": r.ignoredReviews,
		"observations": observations, "reviews": r.reviewResults,
		"text": strings.Join(textParts, "\n"),
	}
	if stopMessage != "" {
		result["stoppedMessage"] = sanitizeVideoAnalysisText(stopMessage)
	}
	if len(r.observations) == 0 {
		stoppedMessage := sanitizeVideoAnalysisText(stopMessage)
		result["ok"] = false
		result["code"] = stopReason
		result["message"] = kernel.FirstNonEmpty(stoppedMessage, videoStopMessage(stopReason))
		result["errorClass"] = videoStopErrorClass(stopReason)
		result["retryable"] = false
		result["requiredAction"] = "report_to_user"
	}
	return result
}

func clampAllVideoRanges(ranges []videoRange, base videoRange) []videoRange {
	out := make([]videoRange, 0, len(ranges))
	for _, item := range ranges {
		clamped := clampVideoRange(item, base)
		if clamped.EndMs > clamped.StartMs {
			out = append(out, clamped)
		}
	}
	return out
}

func videoAnalysisFailure(code, message string, requested *videoRange) map[string]any {
	result := map[string]any{
		"ok": false, "code": code, "message": message,
		"errorClass": videoFailureErrorClass(code), "retryable": false, "requiredAction": "report_to_user",
		"partial": false, "stoppedReason": code, "observedRanges": []videoRange{},
	}
	if requested != nil && requested.EndMs > requested.StartMs {
		result["requestedRange"] = *requested
		result["uncoveredRanges"] = []videoRange{*requested}
	} else {
		result["uncoveredRanges"] = []videoRange{}
	}
	return result
}

func videoAnalysisPortError(err error) (string, string) {
	if err == nil {
		return "video_analysis_failed", "视频分析准备失败"
	}
	var appErr *kernel.AppError
	if errors.As(err, &appErr) && appErr != nil {
		code := string(appErr.Reason)
		if code == "" {
			code = "video_analysis_failed"
		}
		message := strings.TrimSpace(appErr.Error())
		if message == "" {
			message = "视频分析准备失败"
		}
		return code, sanitizeVideoAnalysisText(message)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return videoStopTimeout, videoStopMessage(videoStopTimeout)
	}
	return "video_analysis_failed", "视频分析准备失败"
}

// videoContextStopReason 只根据标准上下文错误或 ctx 状态分类取消/超时，不吞掉其他业务错误。
func videoContextStopReason(ctx context.Context, err error) string {
	if ctx != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return videoStopTimeout
		}
		if errors.Is(ctx.Err(), context.Canceled) {
			return videoStopCancelled
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return videoStopTimeout
	}
	if errors.Is(err, context.Canceled) {
		return videoStopCancelled
	}
	return ""
}

func videoStopMessage(stopReason string) string {
	switch stopReason {
	case videoStopBudgetExhausted:
		return "本轮 Agent 积分预算已用尽"
	case videoStopBudgetUnverified:
		return "无法核实本轮预算占用"
	case videoStopUpstreamFailed:
		return "视觉模型调用失败"
	case videoStopFrameFailed:
		return "视频取帧失败"
	case videoStopIncomplete:
		return "视频分析未完整覆盖请求区间"
	case videoStopCancelled:
		return "视频分析已取消"
	case videoStopTimeout:
		return "视频分析超时"
	default:
		return "视频分析已完成"
	}
}

func videoStopErrorClass(stopReason string) string {
	switch stopReason {
	case videoStopBudgetExhausted, videoStopBudgetUnverified:
		return "admission_failure"
	case videoStopUpstreamFailed, videoStopFrameFailed, videoStopIncomplete:
		return "upstream_failure"
	case videoStopCancelled, videoStopTimeout:
		return "timeout"
	default:
		return "admission_failure"
	}
}

func videoFailureErrorClass(code string) string {
	switch code {
	case videoStopCancelled, videoStopTimeout:
		return "timeout"
	case videoStopUpstreamFailed, videoStopFrameFailed, videoStopIncomplete, string(kernel.ReasonCanvasVideoExtractionFailed):
		return "upstream_failure"
	default:
		return "admission_failure"
	}
}

func sanitizeVideoAnalysisError(err error) string {
	if err == nil {
		return videoStopMessage(videoStopUpstreamFailed)
	}
	var appErr *kernel.AppError
	if errors.As(err, &appErr) && appErr != nil && strings.TrimSpace(appErr.Error()) != "" {
		return sanitizeVideoAnalysisText(appErr.Error())
	}
	if message := sanitizeVideoAnalysisText(err.Error()); message != "" {
		return message
	}
	return videoStopMessage(videoStopUpstreamFailed)
}

func sanitizeVideoAnalysisText(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	runes := []rune(text)
	if len(runes) > 300 {
		text = string(runes[:300])
	}
	return text
}
