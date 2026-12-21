package workflows

import (
	"context"
	"errors"
	workflowsdto "mfncanvas/internal/modules/workflows/dto"
	"net/http"
	"strings"

	workflowssvc "mfncanvas/internal/modules/workflows/service"
	"mfncanvas/internal/platform/httpx"
)

// ComfyBridge 路由请求体大小上限：能力心跳/检查上限较大，心跳能力 JSON 可到 16 MiB。
const (
	comfyBridgeNameBodyLimit      = 4096
	comfyBridgeInspectBodyLimit   = 1 << 20
	comfyBridgeHeartbeatBodyLimit = 16 << 20
	comfyBridgeLeaseBodyLimit     = 128 << 10
	comfyBridgeResultBodyLimit    = 129 << 20
)

// UserComfyBridges 当前用户查看/注册个人 Comfy Bridge。
func (endpoints Endpoints) UserComfyBridges(w http.ResponseWriter, r *http.Request) {
	endpoints.manageComfyBridges(w, r, "personal", "")
}

// AdminComfyBridges 管理端查看/注册系统 Comfy Bridge。
func (endpoints Endpoints) AdminComfyBridges(w http.ResponseWriter, r *http.Request) {
	endpoints.manageComfyBridges(w, r, "system", "system")
}

func (endpoints Endpoints) manageComfyBridges(w http.ResponseWriter, r *http.Request, scope, ownerID string) {
	if scope == "personal" {
		user, ok := endpoints.UserFromContext(r.Context())
		if !ok {
			httpx.FailWithStatus(w, http.StatusUnauthorized, "请先登录")
			return
		}
		ownerID = user.ID
	}
	if r.Method == http.MethodGet {
		items, err := endpoints.ComfyBridgeUseCases.ListComfyBridges(scope, ownerID)
		if err != nil {
			httpx.FailError(w, err)
			return
		}
		httpx.OK(w, items)
		return
	}
	var input struct {
		Name string `json:"name"`
	}
	if err := httpx.DecodeJSONWithLimit(w, r, &input, comfyBridgeNameBodyLimit); err != nil {
		return
	}
	registration, err := endpoints.ComfyBridgeUseCases.RegisterComfyBridge(scope, ownerID, strings.TrimSpace(input.Name))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, registration)
}

// UserComfyBridgeInspect 当前用户检查个人 Bridge 的工作流合同。
func (endpoints Endpoints) UserComfyBridgeInspect(w http.ResponseWriter, r *http.Request) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "请先登录")
		return
	}
	endpoints.inspectComfyBridge(w, r, "personal", user.ID)
}

// AdminComfyBridgeInspect 管理端检查系统 Bridge 的工作流合同。
func (endpoints Endpoints) AdminComfyBridgeInspect(w http.ResponseWriter, r *http.Request) {
	endpoints.inspectComfyBridge(w, r, "system", "system")
}

func (endpoints Endpoints) inspectComfyBridge(w http.ResponseWriter, r *http.Request, scope, ownerID string) {
	var input workflowssvc.ComfyBridgeInspectInput
	if err := httpx.DecodeJSONWithLimit(w, r, &input, comfyBridgeInspectBodyLimit); err != nil {
		return
	}
	result, err := endpoints.ComfyBridgeUseCases.InspectComfyBridge(r.Context(), scope, ownerID, input)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// UserDeleteComfyBridge 当前用户删除个人 Bridge。
func (endpoints Endpoints) UserDeleteComfyBridge(w http.ResponseWriter, r *http.Request, id string) {
	user, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "请先登录")
		return
	}
	endpoints.deleteComfyBridge(w, r, "personal", user.ID, id)
}

// AdminDeleteComfyBridge 管理端删除系统 Bridge。
func (endpoints Endpoints) AdminDeleteComfyBridge(w http.ResponseWriter, r *http.Request, id string) {
	endpoints.deleteComfyBridge(w, r, "system", "system", id)
}

func (endpoints Endpoints) deleteComfyBridge(w http.ResponseWriter, r *http.Request, scope, ownerID, id string) {
	if err := endpoints.ComfyBridgeUseCases.DeleteComfyBridge(r.Context(), scope, ownerID, strings.TrimSpace(id)); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, deletedResponse{Deleted: true})
}

// bridgeForRequest 从中间件写入的上下文读取已认证 Bridge；直接调用 handler 时回退到显式 Bearer 鉴权。
func (endpoints Endpoints) bridgeForRequest(w http.ResponseWriter, r *http.Request) (ComfyBridge, bool) {
	if identity, ok := httpx.BridgeIdentity(r.Context()); ok {
		if bridge, ok := identity.(ComfyBridge); ok {
			return bridge, true
		}
	}
	token := ""
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	const prefix = "bearer "
	if len(header) > len(prefix) && strings.EqualFold(header[:len(prefix)], prefix) {
		token = strings.TrimSpace(header[len(prefix):])
	}
	bridge, err := endpoints.ComfyBridgeUseCases.AuthenticateComfyBridge(token)
	if err != nil {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "Bridge Token 无效")
		return ComfyBridge{}, false
	}
	return bridge, true
}

// AuthenticateBridgeForMiddleware 供 router 桥接中间件复用的鉴权器。
func (endpoints Endpoints) AuthenticateBridgeForMiddleware(_ context.Context, token string) (any, error) {
	bridge, err := endpoints.ComfyBridgeUseCases.AuthenticateComfyBridge(token)
	if err != nil {
		return nil, err
	}
	return bridge, nil
}

type comfyBridgeHeartbeatRequest struct {
	Capabilities map[string]any `json:"capabilities"`
}

// BridgeComfyHeartbeat 桥接客户端能力心跳（16 MiB DTO 上限）。
func (endpoints Endpoints) BridgeComfyHeartbeat(w http.ResponseWriter, r *http.Request) {
	bridge, ok := endpoints.bridgeForRequest(w, r)
	if !ok {
		return
	}
	var input comfyBridgeHeartbeatRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &input, comfyBridgeHeartbeatBodyLimit); err != nil {
		return
	}
	if err := endpoints.ComfyBridgeUseCases.HeartbeatComfyBridge(bridge, input.Capabilities); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, okResponse{OK: true})
}

// BridgeComfyPoll 桥接客户端领取任务；同请求可确认上一结果清理。
func (endpoints Endpoints) BridgeComfyPoll(w http.ResponseWriter, r *http.Request) {
	bridge, ok := endpoints.bridgeForRequest(w, r)
	if !ok {
		return
	}
	query := r.URL.Query()
	queue := strings.TrimSpace(query.Get("queue"))
	job, err := endpoints.ComfyBridgeUseCases.PollComfyBridge(r.Context(), bridge, queue)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	cleanupAcknowledged := false
	cleanupID := strings.TrimSpace(query.Get("cleanupRequestId"))
	cleanupToken := strings.TrimSpace(query.Get("cleanupLeaseToken"))
	if cleanupID != "" && cleanupToken != "" {
		acknowledged, cleanupErr := endpoints.ComfyBridgeUseCases.ConfirmComfyBridgeResultCleanup(bridge, cleanupID, cleanupToken)
		if cleanupErr != nil {
			httpx.FailError(w, cleanupErr)
			return
		}
		cleanupAcknowledged = acknowledged
	}
	httpx.OK(w, comfyBridgePollResponse{Request: job, CleanupAcknowledged: cleanupAcknowledged})
}

type comfyBridgeLeaseRequest struct {
	RequestID  string         `json:"requestId"`
	LeaseToken string         `json:"leaseToken"`
	Checkpoint map[string]any `json:"checkpoint,omitempty"`
}

// BridgeComfyLease 桥接客户端续期任务租约并上报检查点（128 KiB 上限）。
func (endpoints Endpoints) BridgeComfyLease(w http.ResponseWriter, r *http.Request) {
	bridge, ok := endpoints.bridgeForRequest(w, r)
	if !ok {
		return
	}
	var input comfyBridgeLeaseRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &input, comfyBridgeLeaseBodyLimit); err != nil {
		return
	}
	expiresAt, accepted, err := endpoints.ComfyBridgeUseCases.RenewComfyBridgeLease(bridge, input.RequestID, input.LeaseToken, input.Checkpoint)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, comfyBridgeLeaseResponse{Accepted: accepted, LeaseExpiresAt: expiresAt})
}

type comfyBridgeResultRequest struct {
	RequestID  string         `json:"requestId"`
	LeaseToken string         `json:"leaseToken"`
	Status     string         `json:"status"`
	Result     map[string]any `json:"result,omitempty"`
	Error      string         `json:"error,omitempty"`
}

// BridgeComfyResult 桥接客户端回传任务结果（大结果保留 129 MiB 显式上限）。
func (endpoints Endpoints) BridgeComfyResult(w http.ResponseWriter, r *http.Request) {
	bridge, ok := endpoints.bridgeForRequest(w, r)
	if !ok {
		return
	}
	var input comfyBridgeResultRequest
	if err := httpx.DecodeJSONWithLimit(w, r, &input, comfyBridgeResultBodyLimit); err != nil {
		return
	}
	acknowledged, err := endpoints.ComfyBridgeUseCases.CompleteComfyBridge(
		r.Context(),
		bridge,
		input.RequestID,
		input.LeaseToken,
		input.Status,
		input.Result,
		input.Error,
	)
	if err != nil {
		if errors.Is(err, workflowsdto.ErrComfyBridgeLeaseLost) {
			httpx.FailWithStatus(w, http.StatusConflict, err.Error())
			return
		}
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, acknowledgedResponse{Acknowledged: acknowledged})
}
