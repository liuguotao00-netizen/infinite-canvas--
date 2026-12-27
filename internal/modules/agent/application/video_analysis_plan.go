package application

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

const (
	// videoAnalysisWindowMs 与 canvas 取帧窗口上限一致；每次会话取帧窗口最多 4 秒。
	videoAnalysisWindowMs = 4000
	// videoAnalysisOriginalMaxMs 是短区间原帧阈值：请求或复查区间不超过 250ms 时按 original 取帧。
	videoAnalysisOriginalMaxMs = 250
	// videoAnalysisMaxBatchFramesCap 是单批送入视觉模型的帧数硬上限；实际每批上限取视觉模型能力与硬上限的最小值。
	videoAnalysisMaxBatchFramesCap = 24
	// videoAnalysisMaxMainBatches 是全片覆盖的最大模型批次数，超出时返回未覆盖区间与 incomplete，不静默截断前 48 帧。
	videoAnalysisMaxMainBatches = 64
	// videoAnalysisMaxReviewRangeMs 是模型在 reviews 中申请复查的单段最大跨度。
	videoAnalysisMaxReviewRangeMs = 1000
	// videoAnalysisRawReviewLimitPerBatch 是单批模型输出最多接受的合法 reviews 数量。
	videoAnalysisRawReviewLimitPerBatch = 4
	// videoAnalysisMaxReviewRanges 是合并后最多执行复查的区间数；复查不递归产生新一轮 reviews。
	videoAnalysisMaxReviewRanges = 4
	// videoAnalysisMaxReviewBatches 是一次 analyze_video 调用中复查模型批次的硬上限。
	videoAnalysisMaxReviewBatches = 8
)

// videoRange 是请求/观察/未覆盖/复查使用的毫秒区间 [startMs, endMs)。
type videoRange struct {
	StartMs int64 `json:"startMs"`
	EndMs   int64 `json:"endMs"`
}

// mergeVideoRanges 合并重叠或相接的区间，保证输出按起点有序且无重叠。
func mergeVideoRanges(input []videoRange) []videoRange {
	if len(input) == 0 {
		return []videoRange{}
	}
	items := make([]videoRange, 0, len(input))
	for _, item := range input {
		if item.EndMs > item.StartMs {
			items = append(items, item)
		}
	}
	if len(items) == 0 {
		return []videoRange{}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].StartMs != items[j].StartMs {
			return items[i].StartMs < items[j].StartMs
		}
		return items[i].EndMs < items[j].EndMs
	})
	merged := []videoRange{items[0]}
	for _, item := range items[1:] {
		last := &merged[len(merged)-1]
		if item.StartMs <= last.EndMs {
			if item.EndMs > last.EndMs {
				last.EndMs = item.EndMs
			}
			continue
		}
		merged = append(merged, item)
	}
	return merged
}

// subtractVideoRange 计算请求区间内尚未观察到的补集，结果已合并。
func subtractVideoRange(base videoRange, covered []videoRange) []videoRange {
	if base.EndMs <= base.StartMs {
		return []videoRange{}
	}
	missing := make([]videoRange, 0)
	cursor := base.StartMs
	for _, item := range mergeVideoRanges(covered) {
		start, end := item.StartMs, item.EndMs
		if end <= cursor {
			continue
		}
		if start > base.EndMs {
			break
		}
		if start > cursor {
			missing = append(missing, videoRange{StartMs: cursor, EndMs: minInt64(start, base.EndMs)})
		}
		if end > cursor {
			cursor = end
		}
		if cursor >= base.EndMs {
			cursor = base.EndMs
			break
		}
	}
	if cursor < base.EndMs {
		missing = append(missing, videoRange{StartMs: cursor, EndMs: base.EndMs})
	}
	return missing
}

// splitVideoRange 按最大跨度切分区间（用于合并后的复查区间不超过取帧窗口上限）。
func splitVideoRange(r videoRange, maxSpan int64) []videoRange {
	if r.EndMs <= r.StartMs {
		return nil
	}
	if maxSpan <= 0 || r.EndMs-r.StartMs <= maxSpan {
		return []videoRange{r}
	}
	out := make([]videoRange, 0, (r.EndMs-r.StartMs+maxSpan-1)/maxSpan)
	for start := r.StartMs; start < r.EndMs; start += maxSpan {
		end := start + maxSpan
		if end > r.EndMs {
			end = r.EndMs
		}
		out = append(out, videoRange{StartMs: start, EndMs: end})
	}
	return out
}

func clampVideoRange(input videoRange, base videoRange) videoRange {
	if input.StartMs < base.StartMs {
		input.StartMs = base.StartMs
	}
	if input.EndMs > base.EndMs {
		input.EndMs = base.EndMs
	}
	return input
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

// videoBatchFrame 是同一批内按画面摘要去重后的代表帧，TimestampsMs 保留首次与后续重复出现时间。
type videoBatchFrame struct {
	TimestampMs  int64
	JPEG         []byte
	Digest       string
	TimestampsMs []int64
}

func (f *videoBatchFrame) duplicateCount() int {
	if len(f.TimestampsMs) <= 1 {
		return 0
	}
	return len(f.TimestampsMs) - 1
}

// videoPendingBatch 是已确定覆盖区间、等待提交给视觉模型的一批去重帧。
type videoPendingBatch struct {
	frames  []*videoBatchFrame
	startMs int64
	endMs   int64
}

func (b *videoPendingBatch) duplicateCount() int {
	if b == nil {
		return 0
	}
	total := 0
	for _, frame := range b.frames {
		total += frame.duplicateCount()
	}
	return total
}

// videoBatchAccumulator 按画面摘要去重并累积批次；达到模型图片上限遇到新画面时切批，
// 重复静帧只保留一张代表图并扩展时间映射，继续覆盖后续时间。
type videoBatchAccumulator struct {
	maxFrames  int
	frames     []*videoBatchFrame
	byDigest   map[string]*videoBatchFrame
	started    bool
	coverStart int64
	coverEnd   int64
}

func newVideoBatchAccumulator(maxFrames int) *videoBatchAccumulator {
	if maxFrames <= 0 {
		maxFrames = 1
	}
	return &videoBatchAccumulator{maxFrames: maxFrames, byDigest: map[string]*videoBatchFrame{}}
}

func (a *videoBatchAccumulator) appendFrame(timestampMs int64, jpeg []byte, digest string) {
	frame := &videoBatchFrame{
		TimestampMs: timestampMs, JPEG: jpeg, Digest: digest,
		TimestampsMs: []int64{timestampMs},
	}
	a.frames = append(a.frames, frame)
	a.byDigest[digest] = frame
	a.coverEnd = timestampMs
}

// add 加入一帧。若批已满且新帧画面不同，返回需先提交的旧批并把新帧放入新批。
func (a *videoBatchAccumulator) add(timestampMs int64, jpeg []byte, digest string) *videoPendingBatch {
	if strings.TrimSpace(digest) == "" {
		sum := sha256.Sum256(jpeg)
		digest = hex.EncodeToString(sum[:])
	}
	if !a.started {
		a.started = true
		a.coverStart = timestampMs
		a.coverEnd = timestampMs
	}
	if existing := a.byDigest[digest]; existing != nil {
		if last := existing.TimestampsMs[len(existing.TimestampsMs)-1]; last != timestampMs {
			existing.TimestampsMs = append(existing.TimestampsMs, timestampMs)
		}
		a.coverEnd = timestampMs
		return nil
	}
	if len(a.frames) >= a.maxFrames {
		flushed := &videoPendingBatch{frames: a.frames, startMs: a.coverStart, endMs: timestampMs}
		a.frames = nil
		a.byDigest = map[string]*videoBatchFrame{}
		a.coverStart = timestampMs
		a.coverEnd = timestampMs
		a.appendFrame(timestampMs, jpeg, digest)
		return flushed
	}
	a.appendFrame(timestampMs, jpeg, digest)
	return nil
}

// finish 在窗口结束时提交当前批，覆盖末端延伸到窗口末尾，避免把静帧后的时间误判为未覆盖。
func (a *videoBatchAccumulator) finish(windowEnd int64) *videoPendingBatch {
	if !a.started || len(a.frames) == 0 {
		return nil
	}
	end := windowEnd
	if end < a.coverEnd {
		end = a.coverEnd
	}
	flushed := &videoPendingBatch{frames: a.frames, startMs: a.coverStart, endMs: end}
	a.frames = nil
	a.byDigest = map[string]*videoBatchFrame{}
	a.started = false
	return flushed
}

// parsedVideoObservation 是模型返回的业务结果：text 观察正文与经区间规则校验的 reviews。
// 顶层及其他字段（包括伪装成工具调用的键）一律忽略，不进入任何工具派发。
type parsedVideoObservation struct {
	Text           string
	Reviews        []videoRange
	IgnoredReviews int
}

func parseVideoObservation(raw string, coverStart, coverEnd int64, allowReviews bool) parsedVideoObservation {
	trimmed := strings.TrimSpace(raw)
	result := parsedVideoObservation{Text: trimmed}
	if trimmed == "" {
		return result
	}
	var decoded map[string]any
	if json.Unmarshal([]byte(trimmed), &decoded) != nil || decoded == nil {
		return result
	}
	if text, ok := decoded["text"].(string); ok && strings.TrimSpace(text) != "" {
		result.Text = strings.TrimSpace(text)
	}
	if !allowReviews {
		return result
	}
	rawReviews, _ := decoded["reviews"].([]any)
	accepted := 0
	for _, item := range rawReviews {
		object, ok := item.(map[string]any)
		if !ok {
			result.IgnoredReviews++
			continue
		}
		start, startOK := videoJSONInt64(object["startMs"])
		end, endOK := videoJSONInt64(object["endMs"])
		if !startOK || !endOK || end <= start ||
			start < coverStart || end > coverEnd ||
			end-start > videoAnalysisMaxReviewRangeMs ||
			accepted >= videoAnalysisRawReviewLimitPerBatch {
			result.IgnoredReviews++
			continue
		}
		accepted++
		result.Reviews = append(result.Reviews, videoRange{StartMs: start, EndMs: end})
	}
	return result
}

func videoJSONInt64(value any) (int64, bool) {
	switch typed := value.(type) {
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) || typed != math.Trunc(typed) || typed < 0 || typed > 1e15 {
			return 0, false
		}
		return int64(typed), true
	case int:
		if typed < 0 {
			return 0, false
		}
		return int64(typed), true
	case int64:
		if typed < 0 {
			return 0, false
		}
		return typed, true
	case json.Number:
		parsed, err := typed.Int64()
		if err != nil || parsed < 0 {
			return 0, false
		}
		return parsed, true
	default:
		return 0, false
	}
}

func videoAnalysisSystemPrompt(review bool) string {
	if review {
		return "你在复查视频片段的细节。仅依据带时间戳的画面回答，不要猜测未出现的画面。只输出一个 JSON 对象：{\"text\":\"细节观察\"}；不要输出工具调用、不要请求新的复查或其他操作。"
	}
	return "你在分析视频画面。仅依据带时间戳的画面回答，不要猜测未出现的画面。输出一个 JSON 对象：{\"text\":\"按时间描述观察结果\",\"reviews\":[{\"startMs\":区间起点毫秒,\"endMs\":区间终点毫秒}]}。reviews 仅在确需补查更细画面时提供，区间必须在本批观察片段内、每段不超过 1000 毫秒、最多 4 段；text 与 reviews 是业务结果，不得输出或请求工具调用或其他操作。"
}

// buildVideoBatchContent 构造视觉模型输入：每张去重帧带时间戳与重复画面时间映射。
func buildVideoBatchContent(question string, batch *videoPendingBatch, review bool) []map[string]any {
	parts := make([]map[string]any, 0, len(batch.frames)*2+1)
	header := fmt.Sprintf("问题：%s\n本批观察片段：%dms–%dms（时间单位毫秒，%d 张去重画面）。",
		strings.TrimSpace(question), batch.startMs, batch.endMs, len(batch.frames))
	if review {
		header += "\n本次为细节复查，仅描述该区间内的画面细节。"
	}
	parts = append(parts, map[string]any{"type": "text", "text": header})
	for index, frame := range batch.frames {
		mapping := fmt.Sprintf("画面 %d：首次出现 %dms", index+1, frame.TimestampsMs[0])
		if len(frame.TimestampsMs) > 1 {
			mapping += "；相同画面还出现在 " + formatVideoTimestamps(frame.TimestampsMs[1:])
		}
		parts = append(parts, map[string]any{"type": "text", "text": mapping})
		parts = append(parts, map[string]any{
			"type": "image_url",
			"image_url": map[string]any{
				"url": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(frame.JPEG),
			},
		})
	}
	return parts
}

func formatVideoTimestamps(timestamps []int64) string {
	const limit = 8
	parts := make([]string, 0, min(len(timestamps), limit))
	for index, value := range timestamps {
		if index >= limit {
			break
		}
		parts = append(parts, strconv.FormatInt(value, 10)+"ms")
	}
	text := strings.Join(parts, "、")
	if len(timestamps) > limit {
		text += fmt.Sprintf(" 等共 %d 次重复", len(timestamps)+1)
	}
	return text
}

func formatVideoObservationText(startMs, endMs int64, text string) string {
	return fmt.Sprintf("[%dms–%dms] %s", startMs, endMs, strings.TrimSpace(text))
}
