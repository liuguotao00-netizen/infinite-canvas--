package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/shared/agentbudget"
)

const (
	DefaultMaxCredits = agentbudget.DefaultMaxCredits
	// DefaultMaxSteps 为 0，表示默认不限制模型调用步数（执行期受 MaxAllowedSteps 安全硬上限保护）。
	DefaultMaxSteps = 0
	// MaxAllowedSteps 是防止死循环的模型调用安全硬上限。
	MaxAllowedSteps = 9999
)

func IsTerminalStatus(status string) bool {
	switch status {
	case agentdto.RunStatusCompleted, agentdto.RunStatusFailed, agentdto.RunStatusCancelled:
		return true
	default:
		return false
	}
}

func IsActiveStatus(status string) bool {
	return status == agentdto.RunStatusQueued || status == agentdto.RunStatusRunning
}

// IsWaitingStatus 表示等待用户输入、审批或异步媒体生成暂停的 Run，可释放执行进程并在得到决定或成品后恢复。
func IsWaitingStatus(status string) bool {
	return status == agentdto.RunStatusWaitingInput || status == agentdto.RunStatusWaitingApproval || status == agentdto.RunStatusWaitingMedia
}

// CanTransition 校验 Run 状态机的合法迁移。终态不可再迁移。
func CanTransition(from, to string) bool {
	if from == to {
		return true
	}
	switch from {
	case agentdto.RunStatusQueued:
		return to == agentdto.RunStatusRunning || to == agentdto.RunStatusCancelled || to == agentdto.RunStatusFailed
	case agentdto.RunStatusRunning:
		return to == agentdto.RunStatusCompleted || to == agentdto.RunStatusFailed || to == agentdto.RunStatusCancelled ||
			to == agentdto.RunStatusWaitingInput || to == agentdto.RunStatusWaitingApproval || to == agentdto.RunStatusWaitingMedia
	case agentdto.RunStatusWaitingInput, agentdto.RunStatusWaitingApproval:
		return to == agentdto.RunStatusQueued || to == agentdto.RunStatusWaitingMedia || to == agentdto.RunStatusCancelled || to == agentdto.RunStatusFailed || to == agentdto.RunStatusCompleted
	case agentdto.RunStatusWaitingMedia:
		return to == agentdto.RunStatusQueued || to == agentdto.RunStatusCancelled || to == agentdto.RunStatusFailed || to == agentdto.RunStatusCompleted
	default:
		return false
	}
}

// NormalizeMaxCredits 校验本轮积分上限：必填且严格 > 0 且不超过 1,000,000（最多 6 位小数）。
// 不再把 0 当作“退回人工审批”的隐晦魔法值；每次审批由显式权限模式 request_approval 负责。
func NormalizeMaxCredits(value float64) (float64, error) {
	if math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 || value > agentbudget.MaxCredits {
		return 0, errors.New("本轮积分上限（maxCredits）必须大于 0 且不超过 1000000")
	}
	micro, err := agentbudget.CreditsToMicrocredits(value)
	if err != nil {
		return 0, err
	}
	if micro <= 0 {
		return 0, errors.New("本轮积分上限（maxCredits）必须大于 0 且不超过 1000000")
	}
	return value, nil
}

// NormalizeMaxSteps 规范化最大模型调用步数：
//   - 负数拒绝；
//   - 0 统一表示不限制步数（执行期受安全硬上限 MaxAllowedSteps=9999 保护以防死循环）；
//   - 正数夹到安全硬上限 MaxAllowedSteps（9999）。
func NormalizeMaxSteps(value int) (int, error) {
	if value < 0 {
		return 0, errors.New("maxSteps 不能为负数")
	}
	if value == 0 {
		return 0, nil
	}
	if value > MaxAllowedSteps {
		return MaxAllowedSteps, nil
	}
	return value, nil
}

// EffectiveMaxSteps 统一模型网关/运行时入口的生效步数上限：
//   - 0 表示不限制步数，返回系统防死循环安全硬上限 MaxAllowedSteps（9999）；
//   - 正数返回 min(value, MaxAllowedSteps)；
//   - 非法负值回落到正数 fallback（若有效）或安全硬上限 MaxAllowedSteps。
func EffectiveMaxSteps(value, fallback int) int {
	if value < 0 {
		if fallback > 0 {
			value = fallback
		} else {
			return MaxAllowedSteps
		}
	}
	if value == 0 {
		return MaxAllowedSteps
	}
	if value > MaxAllowedSteps {
		return MaxAllowedSteps
	}
	return value
}

func NormalizeCreateRequest(req *agentdto.CreateRunRequest) error {
	if req == nil {
		return errors.New("请求不能为空")
	}
	req.ConversationID = strings.TrimSpace(req.ConversationID)
	req.ProjectID = strings.TrimSpace(req.ProjectID)
	req.Prompt = strings.TrimSpace(req.Prompt)
	req.IdempotencyKey = strings.TrimSpace(req.IdempotencyKey)
	if req.ProjectID == "" {
		return errors.New("缺少 projectId")
	}
	if req.ConversationID == "" {
		return errors.New("缺少 conversationId")
	}
	if req.Prompt == "" {
		return errors.New("prompt 不能为空")
	}
	if len([]rune(req.Prompt)) > 60_000 {
		return errors.New("prompt 过长")
	}
	credits, err := NormalizeMaxCredits(req.MaxCredits)
	if err != nil {
		return err
	}
	req.MaxCredits = credits
	if req.MaxGenerationTasks < 0 || req.MaxVideoSeconds < 0 {
		return errors.New("生成任务数与视频秒数上限不能为负数")
	}
	if req.MaxGenerationTasks > MaxSessionGenerationTasks {
		req.MaxGenerationTasks = MaxSessionGenerationTasks
	}
	if req.MaxVideoSeconds > MaxSessionVideoSeconds {
		req.MaxVideoSeconds = MaxSessionVideoSeconds
	}
	steps, err := NormalizeMaxSteps(req.MaxSteps)
	if err != nil {
		return err
	}
	req.MaxSteps = steps
	if req.IdempotencyKey == "" {
		return errors.New("缺少 idempotencyKey")
	}
	if len(req.IdempotencyKey) > 180 {
		return errors.New("idempotencyKey 过长")
	}
	if req.ModelSelection.LogicalModelID == "" {
		req.ModelSelection.LogicalModelID = strings.TrimSpace(req.LogicalModelID)
	}
	if req.ModelSelection.TextModel == "" {
		req.ModelSelection.TextModel = strings.TrimSpace(req.TextModel)
	}
	if req.ModelSelection.TextChannelID == "" {
		req.ModelSelection.TextChannelID = strings.TrimSpace(req.TextChannelID)
	}
	req.LogicalModelID = strings.TrimSpace(req.LogicalModelID)
	req.TextModel = strings.TrimSpace(req.TextModel)
	req.TextChannelID = strings.TrimSpace(req.TextChannelID)
	req.TextThinkingLevel = strings.TrimSpace(req.TextThinkingLevel)
	if req.PinnedSkillIDs == nil {
		req.PinnedSkillIDs = []string{}
	} else {
		seen := make(map[string]struct{}, len(req.PinnedSkillIDs))
		normalized := make([]string, 0, len(req.PinnedSkillIDs))
		for _, id := range req.PinnedSkillIDs {
			trimmed := strings.TrimSpace(id)
			if trimmed == "" {
				continue
			}
			if _, ok := seen[trimmed]; ok {
				continue
			}
			seen[trimmed] = struct{}{}
			normalized = append(normalized, trimmed)
		}
		req.PinnedSkillIDs = normalized
	}
	if req.Knowledge != nil && len(req.Knowledge.Presets) > 0 {
		seen := make(map[string]struct{}, len(req.Knowledge.Presets))
		normalized := make([]string, 0, len(req.Knowledge.Presets))
		for _, item := range req.Knowledge.Presets {
			trimmed := strings.ToLower(strings.TrimSpace(item))
			switch trimmed {
			case "ecommerce_main", "ecommerce_detail", "short_drama":
				if _, ok := seen[trimmed]; !ok {
					seen[trimmed] = struct{}{}
					normalized = append(normalized, trimmed)
				}
			}
		}
		sort.Strings(normalized)
		if len(normalized) == 0 {
			req.Knowledge.Presets = nil
		} else {
			req.Knowledge.Presets = normalized
		}
	}
	return nil
}

// RequestHash 计算不含幂等键的稳定请求指纹，用于幂等键复用冲突检测。
func RequestHash(req agentdto.CreateRunRequest) string {
	clone := req
	clone.IdempotencyKey = ""
	raw, _ := json.Marshal(clone)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// ResolveThinkingLevel 按模型能力（levels/default）解析请求的思考档位。
// 不支持 thinking 的模型固定 off；不支持的层级回退模型默认，再回退 off。
func ResolveThinkingLevel(requested, modelDefault string, levels []string, supportsThinking bool) string {
	if !supportsThinking || len(levels) == 0 {
		return "off"
	}
	allowed := map[string]bool{}
	for _, level := range levels {
		trimmed := strings.ToLower(strings.TrimSpace(level))
		if trimmed != "" {
			allowed[trimmed] = true
		}
	}
	requested = strings.ToLower(strings.TrimSpace(requested))
	if requested != "" && allowed[requested] {
		return requested
	}
	modelDefault = strings.ToLower(strings.TrimSpace(modelDefault))
	if modelDefault != "" && allowed[modelDefault] {
		return modelDefault
	}
	if allowed["off"] {
		return "off"
	}
	// 模型没有 off 档时使用最轻档位，保持稳定顺序。
	for _, candidate := range []string{"minimal", "low", "medium", "high", "max"} {
		if allowed[candidate] {
			return candidate
		}
	}
	sorted := make([]string, 0, len(allowed))
	for level := range allowed {
		sorted = append(sorted, level)
	}
	sort.Strings(sorted)
	if len(sorted) > 0 {
		return sorted[0]
	}
	return "off"
}

// RetryableModelError 判断模型步错误是否属于可重试类别（429/5xx/网络/超时/空输出/截断）。
func RetryableModelError(code string, retryable bool, message string) bool {
	if retryable {
		return true
	}
	lower := strings.ToLower(strings.TrimSpace(code + " " + message))
	for _, token := range []string{
		"step_timeout", "output_incomplete", "empty_output", "rate_limit", "too_many_requests",
		"429", "500", "502", "503", "504", "timeout", "timed out", "network", "temporarily unavailable", "空输出", "超时",
	} {
		if strings.Contains(lower, token) {
			return true
		}
	}
	return false
}

// ModelRetryDecision 描述模型步可重试失败后的降级与输出预算策略。
type ModelRetryDecision struct {
	DowngradeThinking bool
	BoostOutputBudget bool
	Reason            string
}

// ClassifyModelRetryPolicy 明确区分空输出与单步超时两类退化根因：
//   - step_timeout / 超时：仅在当前开启思考时降级关闭思考，显式禁止放宽输出预算（避免再次撞墙钟超时）；
//   - empty_output / output_incomplete / 截断：降级关闭思考的同时允许放宽本步输出 Token 预算。
func ClassifyModelRetryPolicy(code, message, currentThinking string) ModelRetryDecision {
	lower := strings.ToLower(strings.TrimSpace(code + " " + message))
	thinkingOn := strings.ToLower(strings.TrimSpace(currentThinking)) != "off"
	for _, token := range []string{"step_timeout", "timeout", "timed out", "deadline exceeded", "超时"} {
		if strings.Contains(lower, token) {
			return ModelRetryDecision{
				DowngradeThinking: thinkingOn,
				BoostOutputBudget: false,
				Reason:            "step_timeout",
			}
		}
	}
	for _, token := range []string{"empty_output", "output_incomplete", "空输出", "截断"} {
		if strings.Contains(lower, token) {
			return ModelRetryDecision{
				DowngradeThinking: thinkingOn,
				BoostOutputBudget: true,
				Reason:            "empty_output",
			}
		}
	}
	return ModelRetryDecision{}
}

// ThinkingFallbackError 判断是否应把单次重试临时降级为 thinkingLevel=off（空输出/超时/截断）。
func ThinkingFallbackError(code string, message string) bool {
	decision := ClassifyModelRetryPolicy(code, message, "high")
	return decision.DowngradeThinking
}
