package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/platform/kernel"
)

// MaxToolCorrectionAttempts 是同一 Run 与同一工具的有界自动纠正上限。
const MaxToolCorrectionAttempts = 3

// MaxTotalToolCorrectionSteps 是单次 Run 累计含参数错误步数的硬上限（跨工具累计，不因穿插只读查询重置）。
const MaxTotalToolCorrectionSteps = 6

// ShouldResetConsecutiveInvalidArgumentSteps 判断新模型步是否应重置连续含参数错误计数：
// 仅当上一批无任何参数错误且至少有写工具成功或有曾报错工具成功恢复时才重置，
// 防止模型在两次参数报错之间穿插只读查询（如 get_canvas_summary）无限绕过纠偏上限。
func ShouldResetConsecutiveInvalidArgumentSteps(prevStepHadInvalidArgs, prevStepHadEffectiveProgress bool) bool {
	return !prevStepHadInvalidArgs && prevStepHadEffectiveProgress
}

// IsToolCorrectionBudgetExhausted 统一判定单工具连续失败、连续参数报错步或整轮累计纠偏是否已达上限。
func IsToolCorrectionBudgetExhausted(toolAttempt, consecutiveInvalidSteps, totalCorrectionSteps int) bool {
	return toolAttempt > MaxToolCorrectionAttempts ||
		consecutiveInvalidSteps > MaxToolCorrectionAttempts ||
		totalCorrectionSteps > MaxTotalToolCorrectionSteps
}

// 单步原生工具调用与参数的硬上限；超限无法可靠执行或配对时整步拒绝。
const (
	MaxToolCallsPerStep        = 32
	MaxToolArgumentBytes       = 32000
	MaxToolArgumentsTotalBytes = 128 * 1024
)

// ToolArgumentsIssue 判断原始参数文本能否构成 JSON 对象；空文本按合法空对象处理。
func ToolArgumentsIssue(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	var value any
	if err := json.Unmarshal([]byte(trimmed), &value); err != nil {
		return "invalid_json"
	}
	if _, ok := value.(map[string]any); !ok {
		return "not_object"
	}
	return ""
}

// ToolArgumentsDigest 计算原始参数文本的稳定摘要（与 Pi 运行时 sha256 十六进制一致）。
func ToolArgumentsDigest(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// InvalidArgumentsCanonical 为无法解析为 JSON 对象的参数生成稳定调用身份，避免原键异参重放或重复计数。
func InvalidArgumentsCanonical(errorKind, digest string) string {
	return "invalid:" + strings.TrimSpace(errorKind) + ":" + strings.TrimSpace(digest)
}

// ToolClassification 是工具结果到终态/错误契约的确定性分类。
type ToolClassification struct {
	Status            string
	Outcome           string
	Code              string
	Message           string
	ErrorClass        string
	ErrorClassLabel   string
	Retryable         bool
	RequiredAction    string
	Field             string
	Issue             string
	Expected          string
	Guidance          string
	ExampleArguments  map[string]any
	DiagnosticID      string
	PendingCode       string
	DeferredCode      string
	Correctable       bool
	ExecutedOrUnknown bool
}

func isDeferredToolCode(code string) bool {
	switch code {
	case agentdto.ToolDeferredApprovalDeferred, agentdto.ToolDeferredApprovalRejected,
		agentdto.ToolDeferredApprovalExpired, agentdto.ToolDeferredApprovalInvalid,
		agentdto.ToolDeferredSupersededByNode, agentdto.ToolDeferredCancelled:
		return true
	default:
		return false
	}
}

func isCorrectableToolCode(code string) bool {
	switch code {
	case "invalid_arguments", "invalid_tool_arguments", "tool_validation_failed", "preflight_failed",
		"invalid_model_selection", "invalid_node_type", "not_media_node",
		"image_reference_required", "unsupported_duration", "unsupported_model_option":
		return true
	default:
		return false
	}
}

// ClassifyToolResult 只依据结果中的真实字段分类；缺少明确结果时按内部错误处理，绝不默认成功。
func ClassifyToolResult(result map[string]any) ToolClassification {
	out := ToolClassification{Status: agentdto.ToolStatusFailed, ErrorClass: agentdto.ErrorClassInternal, RequiredAction: agentdto.RequiredActionReportToUser}
	if result == nil {
		out.Code = "tool_result_missing"
		out.Message = "工具没有返回明确结果"
		out.ErrorClassLabel = agentdto.ErrorClassLabel(out.ErrorClass)
		return out
	}
	out.Code = stringValue(result["code"])
	out.Message = kernel.FirstNonBlankRaw(stringValue(result["message"]), stringValue(result["error"]))
	out.Field = stringValue(result["field"])
	out.Issue = stringValue(result["issue"])
	out.Expected = stringValue(result["expected"])
	out.Guidance = stringValue(result["guidance"])
	out.DiagnosticID = stringValue(result["diagnosticId"])
	if example, ok := result["exampleArguments"].(map[string]any); ok {
		out.ExampleArguments = example
	}
	if class := stringValue(result["errorClass"]); class != "" {
		out.ErrorClass = normalizeErrorClass(class)
	}
	if action := stringValue(result["requiredAction"]); action != "" {
		out.RequiredAction = action
	}
	if retryable, ok := result["retryable"].(bool); ok {
		out.Retryable = retryable
	}
	if outcome := stringValue(result["outcome"]); outcome != "" {
		out.Outcome = outcome
	}

	// 非终态等待 / 待核对。
	switch {
	case out.Code == "waiting_approval" || result["waitingApproval"] == true:
		out.Status = agentdto.ToolStatusPending
		out.PendingCode = agentdto.ToolPendingWaitingApproval
		out.ErrorClass = ""
		out.Retryable = false
		out.RequiredAction = ""
		return out
	case out.Code == "waiting_input" || result["waitingInput"] == true:
		out.Status = agentdto.ToolStatusPending
		out.PendingCode = agentdto.ToolPendingWaitingInput
		out.ErrorClass = ""
		out.Retryable = false
		out.RequiredAction = ""
		return out
	case out.Code == "tool_interrupted" || out.Code == "interrupted" || out.Code == agentdto.ToolPendingInterrupted:
		out.Status = agentdto.ToolStatusPending
		out.PendingCode = agentdto.ToolPendingInterrupted
		out.ErrorClass = agentdto.ErrorClassStateConflict
		out.ErrorClassLabel = agentdto.ErrorClassLabel(out.ErrorClass)
		out.Retryable = false
		out.RequiredAction = agentdto.RequiredActionReview
		return out
	case out.Code == "generation_uncertain" || out.Code == "task_unconfirmed" || out.Code == agentdto.ToolPendingNeedsReview || out.Code == "result_unknown":
		out.Status = agentdto.ToolStatusPending
		out.PendingCode = agentdto.ToolPendingNeedsReview
		out.ErrorClass = agentdto.ErrorClassUnknown
		out.ErrorClassLabel = agentdto.ErrorClassLabel(out.ErrorClass)
		out.Retryable = false
		out.RequiredAction = agentdto.RequiredActionReview
		out.ExecutedOrUnknown = true
		return out
	}

	// 确定未执行的 deferred 终态。
	if isDeferredToolCode(out.Code) {
		out.Status = agentdto.ToolStatusDeferred
		out.DeferredCode = out.Code
		out.Outcome = "deferred"
		out.ErrorClass = ""
		out.Retryable = false
		out.RequiredAction = NormalizeDeferredRequiredAction(out.RequiredAction, out.DeferredCode)
		return out
	}
	if out.Code == agentdto.ToolDeferredTimeout && result["ok"] != true {
		out.Status = agentdto.ToolStatusDeferred
		out.DeferredCode = agentdto.ToolDeferredTimeout
		out.Outcome = "deferred"
		out.ErrorClass = ""
		out.Retryable = false
		out.RequiredAction = NormalizeDeferredRequiredAction(out.RequiredAction, out.DeferredCode)
		return out
	}

	okValue, hasOK := result["ok"].(bool)
	if okValue && hasOK {
		out.Status = agentdto.ToolStatusCompleted
		out.ErrorClass = ""
		out.RequiredAction = ""
		out.Retryable = false
		if out.Outcome == "" {
			out.Outcome = inferToolOutcome(result)
		}
		return out
	}

	// 明确失败或缺少 ok 的损坏结果；不因字段缺失默认成功。
	if out.Code == "" {
		out.Code = "tool_error"
	}
	if out.Code == "approval_deferred" {
		out.Status = agentdto.ToolStatusDeferred
		out.DeferredCode = agentdto.ToolDeferredApprovalDeferred
		out.Outcome = "deferred"
		out.ErrorClass = ""
		out.Retryable = false
		out.RequiredAction = NormalizeDeferredRequiredAction(out.RequiredAction, out.DeferredCode)
		return out
	}
	if out.ErrorClass == agentdto.ErrorClassInternal {
		out.ErrorClass = classifyErrorCode(out.Code, out.Message, out.ErrorClass, result)
	}
	out.ErrorClassLabel = agentdto.ErrorClassLabel(out.ErrorClass)
	if out.RequiredAction == "" || out.RequiredAction == agentdto.RequiredActionReportToUser && out.ErrorClass == agentdto.ErrorClassInvalidArguments {
		out.RequiredAction = defaultRequiredAction(out.ErrorClass, out.Code, out.Retryable)
	}
	// 统一经权威白名单收敛，杜绝任何未注册字符串或 deferred 专用值（resend）落入 tool_failed。
	out.RequiredAction = NormalizeFailedRequiredAction(out.RequiredAction, out.ErrorClass)
	out.Correctable = isCorrectableToolError(out.Code, out.ErrorClass, result)
	out.Status = agentdto.ToolStatusFailed
	return out
}

// NormalizeFailedRequiredAction 是 tool_failed 事件 requiredAction 的唯一权威白名单收敛函数。
// 与前端 Zod schema TOOL_FAILED_REQUIRED_ACTIONS 保持严格一致：仅允许 6 项稳定枚举值。
func NormalizeFailedRequiredAction(action, errorClass string) string {
	switch strings.TrimSpace(action) {
	case agentdto.RequiredActionFixArguments, agentdto.RequiredActionRereadCanvas, agentdto.RequiredActionRetry,
		agentdto.RequiredActionAskUser, agentdto.RequiredActionReportToUser, agentdto.RequiredActionReview:
		return strings.TrimSpace(action)
	case agentdto.RequiredActionResend:
		return agentdto.RequiredActionReview
	}
	switch normalizeErrorClass(errorClass) {
	case agentdto.ErrorClassInvalidArguments:
		return agentdto.RequiredActionFixArguments
	case agentdto.ErrorClassStateConflict:
		return agentdto.RequiredActionRereadCanvas
	case agentdto.ErrorClassPermissionViolation:
		return agentdto.RequiredActionAskUser
	default:
		return agentdto.RequiredActionReportToUser
	}
}

// NormalizeDeferredRequiredAction 是 tool_deferred 事件 requiredAction 的唯一权威白名单收敛函数。
// approval_deferred 强制收敛为 resend；其余动作必须落在 7 项受支持枚举内，防止未知动作穿透前端严格校验。
func NormalizeDeferredRequiredAction(action, deferredCode string) string {
	if strings.TrimSpace(deferredCode) == agentdto.ToolDeferredApprovalDeferred {
		return agentdto.RequiredActionResend
	}
	switch strings.TrimSpace(action) {
	case agentdto.RequiredActionFixArguments, agentdto.RequiredActionRereadCanvas, agentdto.RequiredActionRetry,
		agentdto.RequiredActionAskUser, agentdto.RequiredActionReportToUser, agentdto.RequiredActionReview,
		agentdto.RequiredActionResend:
		return strings.TrimSpace(action)
	}
	switch strings.TrimSpace(deferredCode) {
	case agentdto.ToolDeferredSupersededByNode:
		return agentdto.RequiredActionResend
	case agentdto.ToolDeferredCancelled, agentdto.ToolDeferredTimeout:
		return agentdto.RequiredActionReportToUser
	default:
		return agentdto.RequiredActionReview
	}
}

// NormalizeToolCorrectionStatus 将工具参数纠偏状态收敛到 3 项稳定枚举（correcting/exhausted/recovered）。
func NormalizeToolCorrectionStatus(status string) string {
	switch strings.TrimSpace(status) {
	case agentdto.ToolCorrectionCorrecting, agentdto.ToolCorrectionExhausted, agentdto.ToolCorrectionRecovered:
		return strings.TrimSpace(status)
	default:
		return ""
	}
}

func normalizeErrorClass(class string) string {
	switch class {
	case agentdto.ErrorClassInvalidArguments, agentdto.ErrorClassStateConflict, agentdto.ErrorClassPermissionViolation,
		agentdto.ErrorClassUpstreamFailure, agentdto.ErrorClassAdmissionFailure, agentdto.ErrorClassContextBudget,
		agentdto.ErrorClassTimeout, agentdto.ErrorClassCancelled, agentdto.ErrorClassInternal:
		return class
	default:
		return agentdto.ErrorClassUnknown
	}
}

func classifyErrorCode(code, message, explicit string, result map[string]any) string {
	if explicit != "" && explicit != agentdto.ErrorClassInternal && explicit != agentdto.ErrorClassUnknown {
		return normalizeErrorClass(explicit)
	}
	lower := strings.ToLower(code + " " + message)
	switch {
	case code == "context_budget_exceeded":
		return agentdto.ErrorClassContextBudget
	case strings.Contains(code, "budget") || (strings.Contains(lower, "insufficient") || strings.Contains(lower, "quota")) && !strings.Contains(code, "context"):
		return agentdto.ErrorClassAdmissionFailure
	case code == "step_timeout" || code == "tool_timeout" || strings.Contains(code, "timeout"):
		return agentdto.ErrorClassTimeout
	case code == "aborted" || code == "cancelled" || code == "tool_cancelled":
		return agentdto.ErrorClassCancelled
	case code == "read_only" || code == "forbidden" || code == "unauthorized" || strings.Contains(code, "permission"):
		return agentdto.ErrorClassPermissionViolation
	case code == "tool_policy_unavailable" || code == "tool_call_in_progress" || code == "lease_lost" || code == "run_closed":
		return agentdto.ErrorClassStateConflict
	case strings.Contains(code, "not_found") || strings.Contains(code, "conflict") || strings.Contains(code, "stale") || code == "step_blocked" || code == "ownership_changed":
		return agentdto.ErrorClassStateConflict
	case strings.Contains(code, "generation_failed") || strings.Contains(code, "upstream") || strings.Contains(code, "canvas_write") || strings.Contains(code, "canvas_read"):
		return agentdto.ErrorClassUpstreamFailure
	case code == "unsupported_tool" || strings.Contains(lower, "model_not_configured") || strings.Contains(lower, "not_configured") || strings.Contains(lower, "disabled") || strings.Contains(lower, "unavailable") || strings.Contains(lower, "skill_not_available") || strings.Contains(lower, "vision_not_supported"):
		return agentdto.ErrorClassAdmissionFailure
	case strings.Contains(code, "invalid") || strings.Contains(code, "unsupported") || strings.Contains(code, "preflight") || code == "tool_error":
		return agentdto.ErrorClassInvalidArguments
	default:
		return agentdto.ErrorClassUnknown
	}
}

func defaultRequiredAction(class, code string, retryable bool) string {
	switch class {
	case agentdto.ErrorClassInvalidArguments:
		return agentdto.RequiredActionFixArguments
	case agentdto.ErrorClassStateConflict:
		return agentdto.RequiredActionRereadCanvas
	case agentdto.ErrorClassPermissionViolation:
		return agentdto.RequiredActionAskUser
	case agentdto.ErrorClassAdmissionFailure, agentdto.ErrorClassContextBudget:
		if strings.Contains(code, "model_not_configured") || strings.Contains(code, "not_configured") {
			return agentdto.RequiredActionAskUser
		}
		return agentdto.RequiredActionReportToUser
	case agentdto.ErrorClassUpstreamFailure:
		if retryable {
			return agentdto.RequiredActionRetry
		}
		return agentdto.RequiredActionReportToUser
	case agentdto.ErrorClassTimeout, agentdto.ErrorClassCancelled:
		return agentdto.RequiredActionReportToUser
	default:
		return agentdto.RequiredActionReportToUser
	}
}

func isCorrectableToolError(code, class string, result map[string]any) bool {
	if result != nil {
		if submitted, _ := result["submitted"].(bool); submitted || result["taskId"] != nil && stringValue(result["taskId"]) != "" {
			return false
		}
		if result["executed"] == true || result["paid"] == true || result["inProgress"] == true {
			return false
		}
		if deferred, ok := result["deferred"].(bool); ok && deferred {
			return false
		}
	}
	if isCorrectableToolCode(code) {
		return true
	}
	return class == agentdto.ErrorClassInvalidArguments
}

func inferToolOutcome(result map[string]any) string {
	if submitted, _ := result["submitted"].(bool); submitted {
		if status := strings.ToLower(stringValue(result["status"])); status == "success" || status == "succeeded" || status == "completed" {
			if result["assetId"] != nil || result["storageKey"] != nil || result["content"] != nil {
				return agentdto.ToolOutcomeMaterialized
			}
		}
		return agentdto.ToolOutcomeSubmitted
	}
	if result["draft"] == true || result["status"] == "idle" && result["nodeId"] != nil {
		return agentdto.ToolOutcomeDraftCreated
	}
	if result["nodeId"] != nil || result["revision"] != nil {
		return agentdto.ToolOutcomeExecuted
	}
	return agentdto.ToolOutcomeCompleted
}

// ApplyToolErrorContract 补齐统一错误字段（不改变已有明确值，不无条件写入 ok:true）。
func ApplyToolErrorContract(result map[string]any) ToolClassification {
	class := ClassifyToolResult(result)
	if class.Status == agentdto.ToolStatusCompleted {
		return class
	}
	if result == nil {
		return class
	}
	if _, exists := result["code"]; !exists && class.Code != "" {
		result["code"] = class.Code
	}
	if class.Status == agentdto.ToolStatusFailed || class.ErrorClass != "" {
		if class.ErrorClass == "" {
			class.ErrorClass = agentdto.ErrorClassUnknown
		}
		result["errorClass"] = class.ErrorClass
		result["errorClassLabel"] = agentdto.ErrorClassLabel(class.ErrorClass)
		if _, exists := result["retryable"]; !exists {
			result["retryable"] = class.Retryable
		}
		if class.RequiredAction != "" {
			result["requiredAction"] = class.RequiredAction
		}
	}
	if class.Status == agentdto.ToolStatusFailed {
		result["ok"] = false
	}
	for key, value := range map[string]string{
		"field": class.Field, "issue": class.Issue, "expected": class.Expected, "guidance": class.Guidance,
	} {
		if value != "" {
			if _, exists := result[key]; !exists {
				result[key] = value
			}
		}
	}
	if class.ExampleArguments != nil {
		result["exampleArguments"] = class.ExampleArguments
	}
	if class.PendingCode != "" {
		if _, exists := result["pendingCode"]; !exists {
			result["pendingCode"] = class.PendingCode
		}
	}
	if class.DeferredCode != "" {
		if _, exists := result["deferredCode"]; !exists {
			result["deferredCode"] = class.DeferredCode
		}
	}
	return class
}

// ToolErrorResult 构造统一结构化错误结果；errorClass 有稳定中文标签与纠正动作。
func ToolErrorResult(code, message, errorClass, requiredAction string) map[string]any {
	if errorClass == "" {
		errorClass = classifyErrorCode(code, message, "", nil)
	}
	errorClass = normalizeErrorClass(errorClass)
	if requiredAction == "" {
		requiredAction = defaultRequiredAction(errorClass, code, false)
	}
	requiredAction = NormalizeFailedRequiredAction(requiredAction, errorClass)
	result := map[string]any{
		"ok": false, "code": code, "message": message,
		"errorClass": errorClass, "errorClassLabel": agentdto.ErrorClassLabel(errorClass),
		"retryable": false, "requiredAction": requiredAction,
	}
	return result
}

// ToolCorrectionGroupID 生成同一 Run+工具 的稳定纠正组标识（低基数、可持久化）。
func ToolCorrectionGroupID(runID, toolName string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(runID) + "\x00" + strings.TrimSpace(toolName)))
	return "corr-" + hex.EncodeToString(sum[:6])
}

// ToolValidationFailureResult 把 Pi/服务端 Schema 校验失败转换为统一结构化结果。
// taskSubmitted 固定为 false：参数错误项不写画布、不建收费任务、不预占。
func ToolValidationFailureResult(toolName, code, message, field, issue, expected, guidance string, example map[string]any) map[string]any {
	if code == "" {
		code = "invalid_arguments"
	}
	result := ToolErrorResult(code, message, agentdto.ErrorClassInvalidArguments, agentdto.RequiredActionFixArguments)
	result["reason"] = agentdto.InvalidArgumentsReason
	result["taskSubmitted"] = false
	if field != "" {
		result["field"] = field
	}
	if issue != "" {
		result["issue"] = issue
	}
	if expected != "" {
		result["expected"] = expected
	}
	if guidance != "" {
		result["guidance"] = guidance
	}
	if example != nil {
		result["exampleArguments"] = example
	}
	if toolName != "" {
		result["tool"] = toolName
	}
	return result
}

// EncodeToolResult 生成落库的稳定 JSON（保留业务关联字段）。
func EncodeToolResult(result map[string]any) string {
	raw, err := json.Marshal(result)
	if err != nil {
		return `{"ok":false,"code":"tool_result_encode_failed","errorClass":"internal","errorClassLabel":"内部错误","retryable":false,"requiredAction":"report_to_user"}`
	}
	return string(raw)
}
