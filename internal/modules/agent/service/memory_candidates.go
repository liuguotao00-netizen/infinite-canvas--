package service

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"unicode/utf8"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

const (
	MemoryCandidateMaxPerRun      = 4
	MemoryCandidatePendingMax     = 12
	MemoryCandidateTextMaxRunes   = 200
	MemoryCandidateReasonMaxRunes = 200
)

// SanitizedMemoryCandidate 是经安全校验与去重规范化后的记忆候选纯值结构。
type SanitizedMemoryCandidate struct {
	Text        string
	Fingerprint string
	Scope       string
	Section     string
	Reason      string
}

// NormalizeCandidateScope 将候选作用域收敛为 canvas 或 global（默认 canvas）。
func NormalizeCandidateScope(scope string) string {
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case agentdto.MemoryCandidateScopeGlobal:
		return agentdto.MemoryCandidateScopeGlobal
	default:
		return agentdto.MemoryCandidateScopeCanvas
	}
}

// CandidateFingerprint 计算定长稳定去重指纹（基于 MemoryFingerprint 的 SHA-256 截断 32 字节十六进制）。
func CandidateFingerprint(text string) string {
	base := MemoryFingerprint(text)
	if base == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(base))
	return hex.EncodeToString(sum[:])
}

// FilterMemoryCandidates 对模型尾部提炼出的原始记忆候选执行严格安全校验、长度裁剪与多源去重：
//   - 复用 ValidateMemoryText 拦截 URL、UUID、节点/任务 ID、凭据与越权指令；
//   - 过滤已存在于全局长期记忆、当前画布偏好档案以及同画布历史 pending/dismissed 集合中的同义条目；
//   - 单轮最多输出 MemoryCandidateMaxPerRun 条。
func FilterMemoryCandidates(
	drafts []agentdto.MemoryCandidateDraft,
	existingGlobal []agentdto.AgentMemoryEntry,
	existingCanvasProfile string,
	existingFingerprints map[string]bool,
) []SanitizedMemoryCandidate {
	if len(drafts) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(existingGlobal)+len(existingFingerprints)+8)
	for fp, ok := range existingFingerprints {
		if ok && strings.TrimSpace(fp) != "" {
			seen[strings.TrimSpace(fp)] = true
		}
	}
	for _, entry := range existingGlobal {
		if fp := CandidateFingerprint(entry.Text); fp != "" {
			seen[fp] = true
		}
	}
	for _, line := range splitProfileLines(existingCanvasProfile) {
		if fp := CandidateFingerprint(line); fp != "" {
			seen[fp] = true
		}
	}

	out := make([]SanitizedMemoryCandidate, 0, MemoryCandidateMaxPerRun)
	for _, draft := range drafts {
		validated, err := ValidateMemoryText(draft.Text, "记忆候选")
		if err != nil {
			continue
		}
		if utf8.RuneCountInString(validated) < 4 || utf8.RuneCountInString(validated) > MemoryCandidateTextMaxRunes {
			continue
		}
		fp := CandidateFingerprint(validated)
		if fp == "" || seen[fp] {
			continue
		}
		reason := ""
		if trimmed := strings.TrimSpace(draft.Reason); trimmed != "" {
			if cleaned, reasonErr := ValidateMemoryText(trimmed, "候选依据"); reasonErr == nil {
				if utf8.RuneCountInString(cleaned) > MemoryCandidateReasonMaxRunes {
					runes := []rune(cleaned)
					cleaned = string(runes[:MemoryCandidateReasonMaxRunes])
				}
				reason = cleaned
			}
		}
		seen[fp] = true
		out = append(out, SanitizedMemoryCandidate{
			Text:        validated,
			Fingerprint: fp,
			Scope:       NormalizeCandidateScope(draft.Scope),
			Section:     NormalizeMemorySection(draft.Section),
			Reason:      reason,
		})
		if len(out) >= MemoryCandidateMaxPerRun {
			break
		}
	}
	return out
}

func splitProfileLines(content string) []string {
	if strings.TrimSpace(content) == "" {
		return nil
	}
	rawLines := strings.Split(content, "\n")
	out := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		trimmed := strings.TrimSpace(line)
		trimmed = strings.TrimLeft(trimmed, "-*• ")
		trimmed = strings.TrimSpace(trimmed)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// MergeCanvasProfileLines 将用户确认的画布级记忆候选按行去重合并至当前画布 agent_profiles 正文，
// 并复用 ValidateProfileContent 执行统一容量与安全校验。
func MergeCanvasProfileLines(existingContent string, additions []string) (string, int, error) {
	seen := make(map[string]bool, 16)
	for _, line := range splitProfileLines(existingContent) {
		if fp := CandidateFingerprint(line); fp != "" {
			seen[fp] = true
		}
	}
	var toAppend []string
	for _, raw := range additions {
		cleaned, err := ValidateMemoryText(raw, "画布偏好")
		if err != nil {
			return "", 0, err
		}
		fp := CandidateFingerprint(cleaned)
		if fp == "" || seen[fp] {
			continue
		}
		seen[fp] = true
		toAppend = append(toAppend, "- "+cleaned)
	}
	if len(toAppend) == 0 {
		return strings.TrimSpace(existingContent), 0, nil
	}
	base := strings.TrimSpace(existingContent)
	merged := strings.Join(toAppend, "\n")
	if base != "" {
		merged = base + "\n" + merged
	}
	if err := ValidateProfileContent(merged); err != nil {
		return "", 0, err
	}
	return merged, len(toAppend), nil
}
