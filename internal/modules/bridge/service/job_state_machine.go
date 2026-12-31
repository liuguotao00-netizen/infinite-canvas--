package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	bridgedto "mfncanvas/internal/modules/bridge/dto"
)

// IsAllowedCommand 校验命令是否属于 8 类受控本机执行白名单（已彻底移除远程 Shell 命令）。
func IsAllowedCommand(cmd string) bool {
	switch strings.TrimSpace(cmd) {
	case bridgedto.CmdProbeSystem,
		bridgedto.CmdMCPListTools,
		bridgedto.CmdMCPCallTool,
		bridgedto.CmdJianyingCreateDraft,
		bridgedto.CmdRAGSearch,
		bridgedto.CmdRAGIngest,
		bridgedto.CmdComfyUIRun,
		bridgedto.CmdMediaInspect:
		return true
	default:
		return false
	}
}

// CommandRecoveryClass 返回命令的副作用恢复属性分类。
func CommandRecoveryClass(cmd string) string {
	switch strings.TrimSpace(cmd) {
	case bridgedto.CmdProbeSystem, bridgedto.CmdMCPListTools, bridgedto.CmdRAGSearch, bridgedto.CmdMediaInspect:
		return bridgedto.RecoveryReadOnly
	default:
		return bridgedto.RecoveryOpaque
	}
}

// DeriveConnectionState 根据设备状态、是否持有在线会话（本机或 Redis 租约）及最后心跳时间计算连接状态。
func DeriveConnectionState(status string, lastSeenAt *time.Time, connected bool, now time.Time) string {
	if status != bridgedto.DeviceStatusActive {
		return bridgedto.ConnOffline
	}
	if lastSeenAt == nil {
		if connected {
			return bridgedto.ConnOnline
		}
		return bridgedto.ConnOffline
	}
	age := now.Sub(*lastSeenAt)
	if !connected && age > bridgedto.SuspectAfter {
		return bridgedto.ConnOffline
	}
	if age <= bridgedto.SuspectAfter && connected {
		return bridgedto.ConnOnline
	}
	if age <= bridgedto.OfflineAfter {
		return bridgedto.ConnSuspect
	}
	return bridgedto.ConnOffline
}

// IsTerminalPhase 判断任务执行阶段是否已进入不可逆终态。
func IsTerminalPhase(phase string) bool {
	switch phase {
	case bridgedto.PhaseSucceeded, bridgedto.PhaseFailed, bridgedto.PhaseCancelled, bridgedto.PhaseRejected:
		return true
	default:
		return false
	}
}

// CanTransitionPhase 校验任务执行阶段的单向状态机迁移是否合法。
func CanTransitionPhase(from, to string) bool {
	if from == to {
		return true
	}
	if IsTerminalPhase(from) {
		return false
	}
	switch from {
	case bridgedto.PhaseQueued:
		return slices.Contains([]string{bridgedto.PhaseOffered, bridgedto.PhaseCancelled, bridgedto.PhaseRejected, bridgedto.PhaseFailed}, to)
	case bridgedto.PhaseOffered:
		return slices.Contains([]string{bridgedto.PhasePrepared, bridgedto.PhaseAwaitingLocalElevation, bridgedto.PhaseRejected, bridgedto.PhaseCancelled, bridgedto.PhaseFailed}, to)
	case bridgedto.PhaseAwaitingLocalElevation:
		return slices.Contains([]string{bridgedto.PhasePrepared, bridgedto.PhaseRejected, bridgedto.PhaseCancelled, bridgedto.PhaseFailed}, to)
	case bridgedto.PhasePrepared:
		return slices.Contains([]string{bridgedto.PhaseStartAuthorized, bridgedto.PhaseRejected, bridgedto.PhaseCancelled, bridgedto.PhaseFailed}, to)
	case bridgedto.PhaseStartAuthorized:
		return slices.Contains([]string{bridgedto.PhaseStarting, bridgedto.PhaseSubmitted, bridgedto.PhaseRunning, bridgedto.PhaseSucceeded, bridgedto.PhaseFailed, bridgedto.PhaseCancelled, bridgedto.PhaseRejected}, to)
	case bridgedto.PhaseStarting, bridgedto.PhaseSubmitted, bridgedto.PhaseRunning:
		return slices.Contains([]string{bridgedto.PhaseSubmitted, bridgedto.PhaseRunning, bridgedto.PhaseSucceeded, bridgedto.PhaseFailed, bridgedto.PhaseCancelled}, to)
	default:
		return false
	}
}

// ComputeCallHash 基于规范化 JSON 参数、命令名、能力版本与信任版本生成确定性 SHA-256 指纹。
func ComputeCallHash(command string, capabilityRev, grantRev int64, arguments json.RawMessage) string {
	var normalized any
	if len(arguments) > 0 && json.Unmarshal(arguments, &normalized) == nil {
		if re, err := json.Marshal(normalized); err == nil {
			arguments = re
		}
	}
	msg := "mfn-bridge-call/v1\x00" +
		strings.TrimSpace(command) + "\x00" +
		strconv.FormatInt(capabilityRev, 10) + "\x00" +
		strconv.FormatInt(grantRev, 10) + "\x00" +
		string(arguments)
	sum := sha256.Sum256([]byte(msg))
	return hex.EncodeToString(sum[:])
}

// ComputeReceiptDigest 计算不可变执行回执摘要，支持断线幂等重放与分歧回执隔离。
func ComputeReceiptDigest(r bridgedto.JobReceiptPayload) string {
	r.ReceiptDigest = ""
	raw, _ := json.Marshal(r)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// SummarizeCommand 为本机任务生成面向用户与审计日志的简明中文摘要。
func SummarizeCommand(cmd string, args json.RawMessage) string {
	switch strings.TrimSpace(cmd) {
	case bridgedto.CmdProbeSystem:
		return "探测本机环境与已安装工具"
	case bridgedto.CmdMCPListTools:
		return "读取本地 MCP 工具列表"
	case bridgedto.CmdMCPCallTool:
		var m struct {
			ServerAlias string `json:"serverAlias"`
			ToolName    string `json:"toolName"`
		}
		_ = json.Unmarshal(args, &m)
		if m.ToolName != "" {
			return SanitizeText(fmt.Sprintf("MCP: %s / %s", m.ServerAlias, m.ToolName), 160, "调用本地 MCP 工具")
		}
		return "调用本地 MCP 工具"
	case bridgedto.CmdJianyingCreateDraft:
		var m struct {
			DraftName string `json:"draftName"`
		}
		_ = json.Unmarshal(args, &m)
		return SanitizeText("剪映草稿: "+m.DraftName, 160, "生成剪映草稿工程")
	case bridgedto.CmdRAGSearch:
		var m struct {
			Query string `json:"query"`
		}
		_ = json.Unmarshal(args, &m)
		return SanitizeText("RAG 检索: "+m.Query, 160, "检索本地知识库")
	case bridgedto.CmdRAGIngest:
		var m struct {
			Title string `json:"title"`
		}
		_ = json.Unmarshal(args, &m)
		return SanitizeText("RAG 入库: "+m.Title, 160, "写入本地知识库")
	case bridgedto.CmdComfyUIRun:
		return "运行本地 ComfyUI 工作流"
	case bridgedto.CmdMediaInspect:
		return "媒体文件质检分析 (ffprobe)"
	default:
		return SanitizeText(cmd, 120, "本地任务")
	}
}
