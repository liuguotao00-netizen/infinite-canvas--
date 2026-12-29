package archtest

import (
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
)

// TestAgentEventContractBidirectional 永久守卫 Agent 全部事件载荷、嵌套结构、快照与枚举的前后端 100% 双向一致：
// 1. 任何 Go DTO 新增/删除/改名 JSON 字段而未同步前端 Zod strictObject（或反之）立即失败；
// 2. 禁止出现“Go 标了 omitempty（可省略）而前端声明为必填”的松紧失配；
// 3. 全部协议枚举与 24 类事件类型在前后端保持精确集合相等。
func TestAgentEventContractBidirectional(t *testing.T) {
	schemasTS := readRepoFile(t, "web/src/features/canvas/services/api/agent-run/schemas.ts")
	canvasAgentTS := readRepoFile(t, "web/src/shared/types/canvas-agent.ts")

	// 1. 结构体字段与可选性双向对账（覆盖全部持久化事件、嵌套子结构、临时增量与快照投影）。
	structPairs := []struct {
		goType       reflect.Type
		tsSchemaName string
		inlineAnchor string // 非空时从指定锚点向后定位内嵌 z.strictObject
	}{
		{reflect.TypeOf(agentdto.RunStatusPayload{}), "runStatusPayloadSchema", ""},
		{reflect.TypeOf(agentdto.MessageStartPayload{}), "messageStartPayloadSchema", ""},
		{reflect.TypeOf(agentdto.MessageDeltaPayload{}), "messageDeltaPayloadSchema", ""},
		{reflect.TypeOf(agentdto.MessageEndPayload{}), "messageEndPayloadSchema", ""},
		{reflect.TypeOf(agentdto.ToolStartedPayload{}), "toolStartedPayloadSchema", ""},
		{reflect.TypeOf(agentdto.ToolPendingPayload{}), "toolPendingPayloadSchema", ""},
		{reflect.TypeOf(agentdto.ToolCompletedPayload{}), "toolCompletedPayloadSchema", ""},
		{reflect.TypeOf(agentdto.ToolFailedPayload{}), "toolFailedPayloadSchema", ""},
		{reflect.TypeOf(agentdto.ToolDeferredPayload{}), "toolDeferredPayloadSchema", ""},
		{reflect.TypeOf(agentdto.DeferredCompletedAction{}), "toolDeferredPayloadSchema.completedActions", "completedActions: z.array(z.strictObject({"},
		{reflect.TypeOf(agentdto.ThinkingAdjustedPayload{}), "thinkingAdjustedPayloadSchema", ""},
		{reflect.TypeOf(agentdto.ModelRetryPayload{}), "modelRetryPayloadSchema", ""},
		{reflect.TypeOf(agentdto.RouteChangedPayload{}), "routeChangedPayloadSchema", ""},
		{reflect.TypeOf(agentdto.CanvasChangedPayload{}), "canvasChangedPayloadSchema", ""},
		{reflect.TypeOf(agentdto.CanvasUndoReceipt{}), "canvasUndoReceiptSchema", ""},
		{reflect.TypeOf(agentdto.CanvasUndonePayload{}), "canvasUndonePayloadSchema", ""},
		{reflect.TypeOf(agentdto.WaitingCallPayload{}), "waitingCallPayloadSchema", ""},
		{reflect.TypeOf(agentdto.MediaBatchProgressPayload{}), "mediaBatchProgressPayloadSchema", ""},
		{reflect.TypeOf(agentdto.MediaBatchItemProgress{}), "mediaBatchItemSchema", ""},
		{reflect.TypeOf(agentdto.MemoryUpdatedPayload{}), "memoryUpdatedPayloadSchema", ""},
		{reflect.TypeOf(agentdto.MemoryChangeView{}), "memoryUpdatedPayloadSchema.changes", "changes: z.array(z.strictObject({"},
		{reflect.TypeOf(agentdto.RunCompletedPayload{}), "runCompletedPayloadSchema", ""},
		{reflect.TypeOf(agentdto.RunErrorPayload{}), "runErrorPayloadSchema", ""},
		{reflect.TypeOf(agentdto.EphemeralDelta{}), "ephemeralDeltaSchema", ""},
		{reflect.TypeOf(agentdto.RunSnapshot{}), "agentRunSnapshotSchema", ""},
		{reflect.TypeOf(agentdto.RunSnapshotProjection{}), "agentRunSnapshotProjectionSchema", ""},
		{reflect.TypeOf(agentdto.RunContextUsageProjection{}), "projectionContextUsageEntrySchema", ""},
		{reflect.TypeOf(agentdto.ContextBreakdownEntry{}), "contextBreakdownEntrySchema", ""},
		{reflect.TypeOf(agentdto.UndoCanvasStepResponse{}), "undoAgentCanvasStepResponseSchema", ""},
	}

	toolBaseFields := parseTSObjectFields(t, schemasTS, "const toolBaseShape = {")
	for _, pair := range structPairs {
		goFields := extractGoJSONFieldMeta(pair.goType)
		anchor := pair.inlineAnchor
		if anchor == "" {
			anchor = "const " + pair.tsSchemaName + " = z.strictObject({"
		}
		tsFields := parseTSObjectFields(t, schemasTS, anchor)
		if tsFields["...toolBaseShape"] != "" {
			delete(tsFields, "...toolBaseShape")
			for k, v := range toolBaseFields {
				tsFields[k] = v
			}
		}

		// 检查 Go 有但 TS 缺失的字段（会导致前端 strictObject 报 unknown_field）。
		for key := range goFields {
			if _, ok := tsFields[key]; !ok {
				t.Errorf("Agent 契约漂移：%s 包含 JSON 字段 %q，但前端 %s 未声明（将触发 unknown_field）", pair.goType.Name(), key, pair.tsSchemaName)
			}
		}
		// 检查 TS 有但 Go 不存在的冗余字段。
		for key := range tsFields {
			if _, ok := goFields[key]; !ok {
				t.Errorf("Agent 契约漂移：前端 %s 声明了多余字段 %q，但后端 %s 不存在该 JSON 字段", pair.tsSchemaName, key, pair.goType.Name())
			}
		}
		// 检查松紧失配：后端标了 omitempty（可省略），前端不能要求必填。
		for key, meta := range goFields {
			expr, ok := tsFields[key]
			if !ok {
				continue
			}
			if meta.omitempty && !isTSOptionalExpr(expr) {
				t.Errorf("Agent 契约松紧失配：%s.%s 标了 omitempty 可省略，但前端 %s 声明为必填 (%s)", pair.goType.Name(), key, pair.tsSchemaName, expr)
			}
		}
	}

	// 2. 24 类持久化事件类型与后端白名单 100% 双向一致。
	tsEventKinds := parseTSStringArrayConst(t, schemasTS, "AGENT_RUN_EVENT_KINDS")
	expectedEventKinds := []string{
		agentdto.EventRunStatus,
		agentdto.EventMessageStart,
		agentdto.EventMessageDelta,
		agentdto.EventMessageEnd,
		agentdto.EventReasoningDelta,
		agentdto.EventToolStarted,
		agentdto.EventToolPending,
		agentdto.EventToolCompleted,
		agentdto.EventToolFailed,
		agentdto.EventToolDeferred,
		agentdto.EventTaskFacts,
		agentdto.EventContextUsage,
		agentdto.EventThinkingAdjusted,
		agentdto.EventModelRetry,
		agentdto.EventRouteChanged,
		agentdto.EventCanvasChanged,
		agentdto.EventCanvasUndone,
		agentdto.EventCompaction,
		agentdto.EventWaitingCall,
		agentdto.EventMediaBatchProgress,
		agentdto.EventMemoryUpdated,
		agentdto.EventRunCompleted,
		agentdto.EventRunFailed,
		agentdto.EventRunCancelled,
	}
	assertStringSetEqual(t, "AGENT_RUN_EVENT_KINDS", expectedEventKinds, tsEventKinds)
	for _, kind := range tsEventKinds {
		if agentservice.NormalizeEventKind(kind) != kind {
			t.Errorf("前端 AGENT_RUN_EVENT_KINDS 包含后端 NormalizeEventKind 未认可的事件类型 %q", kind)
		}
	}

	// 3. 全部协议枚举集合双向对账。
	assertStringSetEqual(t, "AGENT_RUN_STATUSES", []string{
		agentdto.RunStatusQueued, agentdto.RunStatusRunning, agentdto.RunStatusWaitingInput,
		agentdto.RunStatusWaitingApproval, agentdto.RunStatusWaitingMedia,
		agentdto.RunStatusCompleted, agentdto.RunStatusFailed, agentdto.RunStatusCancelled,
	}, parseTSStringArrayConst(t, canvasAgentTS, "AGENT_RUN_STATUSES"))

	assertStringSetEqual(t, "CANVAS_AGENT_TOOL_OUTCOMES", []string{
		agentdto.ToolOutcomeCompleted, agentdto.ToolOutcomeExecuted, agentdto.ToolOutcomeDraftCreated,
		agentdto.ToolOutcomeSubmitted, agentdto.ToolOutcomeMaterialized, agentdto.ToolOutcomeAnswered,
	}, parseTSStringArrayConst(t, canvasAgentTS, "CANVAS_AGENT_TOOL_OUTCOMES"))

	assertStringSetEqual(t, "CANVAS_AGENT_TOOL_PENDING_CODES", []string{
		agentdto.ToolPendingWaitingApproval, agentdto.ToolPendingWaitingInput, agentdto.ToolPendingWaitingMedia,
		agentdto.ToolPendingNeedsReview, agentdto.ToolPendingInterrupted,
	}, parseTSStringArrayConst(t, canvasAgentTS, "CANVAS_AGENT_TOOL_PENDING_CODES"))

	assertStringSetEqual(t, "CANVAS_AGENT_TOOL_DEFERRED_CODES", []string{
		agentdto.ToolDeferredApprovalDeferred, agentdto.ToolDeferredApprovalRejected, agentdto.ToolDeferredApprovalExpired,
		agentdto.ToolDeferredApprovalInvalid, agentdto.ToolDeferredSupersededByNode,
		agentdto.ToolDeferredTimeout, agentdto.ToolDeferredCancelled,
	}, parseTSStringArrayConst(t, canvasAgentTS, "CANVAS_AGENT_TOOL_DEFERRED_CODES"))

	assertStringSetEqual(t, "CANVAS_AGENT_TOOL_CORRECTION_STATUSES", []string{
		agentdto.ToolCorrectionCorrecting, agentdto.ToolCorrectionExhausted, agentdto.ToolCorrectionRecovered,
	}, parseTSStringArrayConst(t, canvasAgentTS, "CANVAS_AGENT_TOOL_CORRECTION_STATUSES"))

	assertStringSetEqual(t, "ERROR_CLASSES", []string{
		agentdto.ErrorClassInvalidArguments, agentdto.ErrorClassStateConflict, agentdto.ErrorClassPermissionViolation,
		agentdto.ErrorClassUpstreamFailure, agentdto.ErrorClassAdmissionFailure, agentdto.ErrorClassContextBudget,
		agentdto.ErrorClassTimeout, agentdto.ErrorClassCancelled, agentdto.ErrorClassInternal, agentdto.ErrorClassUnknown,
	}, parseTSStringArrayConst(t, schemasTS, "ERROR_CLASSES"))

	assertStringSetEqual(t, "TOOL_FAILED_REQUIRED_ACTIONS", []string{
		agentdto.RequiredActionFixArguments, agentdto.RequiredActionRereadCanvas, agentdto.RequiredActionRetry,
		agentdto.RequiredActionAskUser, agentdto.RequiredActionReportToUser, agentdto.RequiredActionReview,
	}, parseTSStringArrayConst(t, schemasTS, "TOOL_FAILED_REQUIRED_ACTIONS"))

	assertStringSetEqual(t, "CANVAS_AGENT_WAITING_CALL_STATUSES", []string{
		agentdto.WaitingCallStatusWaiting, agentdto.WaitingCallStatusReady, agentdto.WaitingCallStatusResuming,
		agentdto.WaitingCallStatusResumed, agentdto.WaitingCallStatusExpired, agentdto.WaitingCallStatusCancelled,
	}, parseTSStringArrayConst(t, canvasAgentTS, "CANVAS_AGENT_WAITING_CALL_STATUSES"))

	assertStringSetEqual(t, "mediaBatchPhaseEnum", []string{
		agentdto.MediaBatchPhaseApproval, agentdto.MediaBatchPhaseCanary, agentdto.MediaBatchPhaseCanaryDone,
		agentdto.MediaBatchPhaseRunning, agentdto.MediaBatchPhaseDone,
	}, parseTSZodEnumValues(t, schemasTS, "mediaBatchPhaseEnum"))

	assertStringSetEqual(t, "mediaBatchItemStatusEnum", []string{
		agentdto.MediaBatchItemPending, agentdto.MediaBatchItemSubmitted, agentdto.MediaBatchItemSucceeded,
		agentdto.MediaBatchItemFailed, agentdto.MediaBatchItemCancelled,
	}, parseTSZodEnumValues(t, schemasTS, "mediaBatchItemStatusEnum"))
}

type goJSONFieldMeta struct {
	omitempty bool
}

func extractGoJSONFieldMeta(typ reflect.Type) map[string]goJSONFieldMeta {
	out := map[string]goJSONFieldMeta{}
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		if !field.IsExported() {
			continue
		}
		tag := field.Tag.Get("json")
		if tag == "" || tag == "-" {
			continue
		}
		parts := strings.Split(tag, ",")
		name := parts[0]
		if name == "" || name == "-" {
			continue
		}
		omitempty := false
		for _, opt := range parts[1:] {
			if opt == "omitempty" {
				omitempty = true
				break
			}
		}
		out[name] = goJSONFieldMeta{omitempty: omitempty}
	}
	return out
}

// parseTSObjectFields 按括号深度提取 TS 对象字面量的顶层键与值表达式（忽略注释与嵌套字段）。
func parseTSObjectFields(t *testing.T, source, anchor string) map[string]string {
	t.Helper()
	idx := strings.Index(source, anchor)
	if idx < 0 {
		t.Fatalf("未在 schemas.ts 中找到契约锚点 %q", anchor)
	}
	start := idx + len(anchor)
	depth := 1
	var body strings.Builder
	inString := byte(0)
	escaped := false
	for i := start; i < len(source) && depth > 0; i++ {
		ch := source[i]
		if inString != 0 {
			body.WriteByte(ch)
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == inString {
				inString = 0
			}
			continue
		}
		if ch == '/' && i+1 < len(source) && source[i+1] == '/' {
			for i < len(source) && source[i] != '\n' {
				i++
			}
			continue
		}
		if ch == '"' || ch == '\'' || ch == '`' {
			inString = ch
			body.WriteByte(ch)
			continue
		}
		switch ch {
		case '{', '(', '[':
			depth++
			body.WriteByte(ch)
		case '}', ')', ']':
			depth--
			if depth > 0 {
				body.WriteByte(ch)
			}
		default:
			body.WriteByte(ch)
		}
	}

	out := map[string]string{}
	text := body.String()
	var parts []string
	depth = 0
	inString = 0
	escaped = false
	segStart := 0
	for i := 0; i < len(text); i++ {
		ch := text[i]
		if inString != 0 {
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == inString {
				inString = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' || ch == '`' {
			inString = ch
			continue
		}
		switch ch {
		case '{', '(', '[':
			depth++
		case '}', ')', ']':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, text[segStart:i])
				segStart = i + 1
			}
		}
	}
	if segStart < len(text) {
		parts = append(parts, text[segStart:])
	}

	fieldRe := regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\s*:\s*(.+)$`)
	for _, rawPart := range parts {
		part := strings.TrimSpace(rawPart)
		if part == "" {
			continue
		}
		if strings.HasPrefix(part, "...") {
			out[part] = part
			continue
		}
		compact := strings.Join(strings.Fields(part), " ")
		if m := fieldRe.FindStringSubmatch(compact); len(m) == 3 {
			out[m[1]] = m[2]
		}
	}
	return out
}

func isTSOptionalExpr(expr string) bool {
	return strings.HasPrefix(expr, "opt") ||
		strings.Contains(expr, ".optional()") ||
		strings.Contains(expr, "normalizedSuggestionsSchema")
}

func parseTSStringArrayConst(t *testing.T, source, constName string) []string {
	t.Helper()
	re := regexp.MustCompile(`(?s)(?:export\s+)?const\s+` + regexp.QuoteMeta(constName) + `\s*=\s*\[(.*?)\]`)
	m := re.FindStringSubmatch(source)
	if len(m) < 2 {
		t.Fatalf("未找到前端常量数组 %s", constName)
	}
	return extractQuotedStrings(m[1])
}

func parseTSZodEnumValues(t *testing.T, source, constName string) []string {
	t.Helper()
	re := regexp.MustCompile(`(?s)const\s+` + regexp.QuoteMeta(constName) + `\s*=\s*z\.enum\(\[(.*?)\]\)`)
	m := re.FindStringSubmatch(source)
	if len(m) < 2 {
		t.Fatalf("未找到前端 Zod 枚举 %s", constName)
	}
	return extractQuotedStrings(m[1])
}

func extractQuotedStrings(block string) []string {
	strRe := regexp.MustCompile(`"([^"]+)"`)
	matches := strRe.FindAllStringSubmatch(block, -1)
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		out = append(out, m[1])
	}
	return out
}

func assertStringSetEqual(t *testing.T, label string, goValues, tsValues []string) {
	t.Helper()
	goSet := map[string]bool{}
	tsSet := map[string]bool{}
	for _, v := range goValues {
		goSet[v] = true
	}
	for _, v := range tsValues {
		tsSet[v] = true
	}
	var onlyGo, onlyTS []string
	for v := range goSet {
		if !tsSet[v] {
			onlyGo = append(onlyGo, v)
		}
	}
	for v := range tsSet {
		if !goSet[v] {
			onlyTS = append(onlyTS, v)
		}
	}
	sort.Strings(onlyGo)
	sort.Strings(onlyTS)
	if len(onlyGo) > 0 || len(onlyTS) > 0 {
		t.Errorf("协议枚举 %s 漂移：仅后端=%v，仅前端=%v", label, onlyGo, onlyTS)
	}
}
