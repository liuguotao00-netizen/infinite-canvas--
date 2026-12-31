package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
)

const (
	BridgeCmdProbeSystem         = "probe.system"
	BridgeCmdMCPCallTool         = "mcp.call_tool"
	BridgeCmdJianyingCreateDraft = "jianying.create_draft"
	BridgeCmdRAGSearch           = "rag.search"
	BridgeCmdRAGIngest           = "rag.ingest"
	BridgeCmdComfyUIRunWorkflow  = "comfyui.run_workflow"
	BridgeCmdMediaInspect        = "media.inspect"
)

// BridgeFrozenCommand 持久化在 ActionIntent.Command(Stage="bridge") 中的不可变本地操作快照。
type BridgeFrozenCommand struct {
	Action     string                         `json:"action"` // "submit" | "cancel"
	CallHash   string                         `json:"callHash"`
	JobInput   *agentdto.LocalBridgeJobInput  `json:"jobInput,omitempty"`
	JobID      string                         `json:"jobId,omitempty"`
	Reason     string                         `json:"reason,omitempty"`
	Preview    agentdto.LocalBridgeJobPreview `json:"preview"`
	LeaseOwner string                         `json:"leaseOwner,omitempty"`
	LeaseEpoch int64                          `json:"leaseEpoch,omitempty"`
}

// IsBridgeWriteTool 判断是否为走 Stage="bridge" 审批通道的本地设备写操作工具。
func IsBridgeWriteTool(name string) bool {
	switch strings.TrimSpace(name) {
	case "bridge_submit_job", "bridge_cancel_job":
		return true
	default:
		return false
	}
}

// BridgeCallHash 计算本地设备工具调用参数的确定性 SHA-256 指纹，用于审批绑定与防篡改核对。
func BridgeCallHash(toolName string, args map[string]any) string {
	normalized := args
	if normalized == nil {
		normalized = map[string]any{}
	}
	raw, _ := json.Marshal(map[string]any{
		"tool":      strings.TrimSpace(toolName),
		"arguments": normalized,
	})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func bridgeUnavailableResult() map[string]any {
	return agentservice.ToolErrorResult(
		"bridge_unavailable",
		"本地连接服务不可用",
		agentdto.ErrorClassAdmissionFailure,
		agentdto.RequiredActionReportToUser,
	)
}

// WrapBridgeToolPayload 将 LocalBridgePort 返回的任意结构规范化为带 ok=true 与 untrustedData=true 的工具结果。
func WrapBridgeToolPayload(defaultKey string, payload any) map[string]any {
	if m, ok := payload.(map[string]any); ok && m != nil {
		out := jsonCloneMap(m)
		if _, exists := out["ok"]; !exists {
			out["ok"] = true
		}
		out["untrustedData"] = true
		return out
	}
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err == nil {
			var decoded map[string]any
			if json.Unmarshal(raw, &decoded) == nil && decoded != nil && defaultKey == "" {
				if _, exists := decoded["ok"]; !exists {
					decoded["ok"] = true
				}
				decoded["untrustedData"] = true
				return decoded
			}
		}
	}
	key := strings.TrimSpace(defaultKey)
	if key == "" {
		key = "data"
	}
	return map[string]any{
		"ok":            true,
		key:             payload,
		"untrustedData": true,
	}
}

func (r *Registry) executeBridgeRead(ctx context.Context, execCtx *ExecContext, name string, args map[string]any) (map[string]any, bool, error) {
	port := r.deps.localBridge
	if port == nil {
		return bridgeUnavailableResult(), false, nil
	}
	switch name {
	case "bridge_list_devices":
		res, err := port.ListDevices(ctx, execCtx.UserID)
		if err != nil {
			return nil, false, err
		}
		return WrapBridgeToolPayload("devices", res), false, nil
	case "bridge_list_capabilities":
		deviceID := stringArg(args, "deviceId")
		if deviceID == "" {
			return errorResult("invalid_arguments", "deviceId 不能为空"), false, nil
		}
		res, err := port.ListCapabilities(ctx, execCtx.UserID, deviceID, stringArg(args, "serverAlias"), stringArg(args, "toolName"))
		if err != nil {
			return nil, false, err
		}
		return WrapBridgeToolPayload("", res), false, nil
	case "bridge_get_job":
		jobID := stringArg(args, "jobId")
		if jobID == "" {
			return errorResult("invalid_arguments", "jobId 不能为空"), false, nil
		}
		waitSec, _ := intArg(args, "waitSec")
		if waitSec < 0 {
			waitSec = 0
		}
		if waitSec > 45 {
			waitSec = 45
		}
		res, err := port.GetJob(ctx, execCtx.UserID, jobID, waitSec)
		if err != nil {
			return nil, false, err
		}
		return WrapBridgeToolPayload("job", res), false, nil
	default:
		return errorResult("unsupported_tool", "未实现工具 "+name), false, nil
	}
}

func (r *Registry) executeBridgeWrite(ctx context.Context, execCtx *ExecContext, name string, args map[string]any) (map[string]any, bool, error) {
	port := r.deps.localBridge
	if port == nil {
		return bridgeUnavailableResult(), false, nil
	}
	callHash := BridgeCallHash(name, args)
	switch name {
	case "bridge_submit_job":
		deviceID := stringArg(args, "deviceId")
		command := stringArg(args, "command")
		if deviceID == "" || command == "" {
			return errorResult("invalid_arguments", "deviceId 与 command 不能为空"), false, nil
		}
		timeoutSec, ok := intArg(args, "timeoutSec")
		if !ok || timeoutSec <= 0 {
			timeoutSec = 60
		}
		cmdArgs := mapField(args, "arguments")
		if cmdArgs == nil {
			cmdArgs = map[string]any{}
		}
		input := agentdto.LocalBridgeJobInput{
			OperationID:      fmt.Sprintf("agent:%s:%s", execCtx.RunID, execCtx.CallID),
			DeviceID:         deviceID,
			ProjectID:        execCtx.ProjectID,
			CanvasID:         execCtx.ProjectID,
			AgentRunID:       execCtx.RunID,
			Command:          command,
			TimeoutSec:       timeoutSec,
			Summary:          stringArg(args, "summary"),
			Arguments:        jsonCloneMap(cmdArgs),
			InputArtifactIDs: stringListArg(args, "inputArtifactIds"),
			OutputFilename:   stringArg(args, "outputFilename"),
		}
		preview, err := port.PreviewJob(ctx, execCtx.UserID, input)
		if err != nil {
			return nil, false, err
		}
		if strings.TrimSpace(preview.CallHash) == "" {
			preview.CallHash = callHash
		} else {
			callHash = strings.TrimSpace(preview.CallHash)
		}
		// 会话权限模式为 auto 时，受控本地创作命令直接放行派发（本机端仍有安全门保护）；
		// request_approval 模式走人工审批卡流程。
		if strings.EqualFold(strings.TrimSpace(execCtx.PermissionMode), "auto") {
			job, submitErr := port.SubmitJob(ctx, execCtx.UserID, input)
			if submitErr != nil {
				return nil, false, submitErr
			}
			return map[string]any{
				"ok":            true,
				"submitted":     true,
				"job":           job,
				"untrustedData": true,
				"note":          "当前会话处于自动模式，受控本地创作命令已直接派发至本机（本机端仍受本地安全门保护）。可调用 bridge_get_job(jobId, waitSec=20) 等待完成或查看进度；若返回 awaiting_local_elevation，请提醒用户在电脑端桌面弹窗确认。",
			}, false, nil
		}
		if execCtx.PreviewBridge == nil {
			return agentservice.ToolErrorResult(
				"approval_required",
				"本地设备操作必须经用户人工审批确认",
				agentdto.ErrorClassPermissionViolation,
				agentdto.RequiredActionAskUser,
			), false, nil
		}
		frozen := BridgeFrozenCommand{
			Action:   "submit",
			CallHash: callHash,
			JobInput: &input,
			Preview:  preview,
		}
		if err := execCtx.PreviewBridge(frozen); err != nil {
			return nil, false, err
		}
		return map[string]any{
			"ok":        true,
			"submitted": false,
			"preview":   preview,
		}, false, nil

	case "bridge_cancel_job":
		jobID := stringArg(args, "jobId")
		if jobID == "" {
			return errorResult("invalid_arguments", "jobId 不能为空"), false, nil
		}
		reason := stringArg(args, "reason")
		preview := agentdto.LocalBridgeJobPreview{
			Kind:        "bridge_cancel",
			Title:       "确认请求取消本地任务",
			Description: fmt.Sprintf("将向本地设备发送取消意图：%s", jobID),
			CallHash:    callHash,
			Items: []agentdto.LocalBridgePreviewItem{{
				Operation: "bridge_cancel",
				Summary:   jobID,
				Details:   []string{"已启动的外部进程将尽力按进程组终止，已发生的本机副作用无法自动撤回"},
			}},
		}
		if execCtx.PreviewBridge == nil {
			return agentservice.ToolErrorResult(
				"approval_required",
				"取消本地设备任务必须经用户人工审批确认",
				agentdto.ErrorClassPermissionViolation,
				agentdto.RequiredActionAskUser,
			), false, nil
		}
		frozen := BridgeFrozenCommand{
			Action:   "cancel",
			CallHash: callHash,
			JobID:    jobID,
			Reason:   reason,
			Preview:  preview,
		}
		if err := execCtx.PreviewBridge(frozen); err != nil {
			return nil, false, err
		}
		return map[string]any{
			"ok":        true,
			"submitted": false,
			"preview":   preview,
		}, false, nil

	default:
		return errorResult("unsupported_tool", "未实现工具 "+name), false, nil
	}
}

// ExecuteApprovedBridgeCommand 在用户人工批准 Stage="bridge" 审批卡后，在检查点事务外执行冻结的本地任务派发或取消。
func ExecuteApprovedBridgeCommand(ctx context.Context, port agentdto.LocalBridgePort, userID string, cmd BridgeFrozenCommand) (map[string]any, error) {
	if port == nil {
		return nil, kernel.BadRequest("本地连接服务不可用")
	}
	switch cmd.Action {
	case "submit":
		if cmd.JobInput == nil {
			return nil, kernel.BadRequest("本地任务快照已损坏")
		}
		job, err := port.SubmitJob(ctx, userID, *cmd.JobInput)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"ok":            true,
			"submitted":     true,
			"job":           job,
			"untrustedData": true,
			"note":          "任务已派发至本机。可调用 bridge_get_job(jobId, waitSec=20) 等待完成或查看进度；若返回 awaiting_local_elevation，请提醒用户在电脑端桌面弹窗确认。",
		}, nil
	case "cancel":
		jobID := strings.TrimSpace(cmd.JobID)
		if jobID == "" {
			return nil, kernel.BadRequest("本地任务标识缺失")
		}
		res, err := port.CancelJob(ctx, userID, jobID, cmd.Reason)
		if err != nil {
			return nil, err
		}
		out := WrapBridgeToolPayload("job", res)
		out["cancelled"] = true
		return out, nil
	default:
		return nil, kernel.BadRequest("不支持的本地审批动作类型")
	}
}
