// Package handler 是 bridge 模块的 HTTP / WSS 传输适配层：统一经 httpx 解码请求、输出显式 DTO 信封（零 GORM / 零 repository / 零 model 依赖）。
package handler

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	bridgeapp "mfncanvas/internal/modules/bridge/application"
	bridgedto "mfncanvas/internal/modules/bridge/dto"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/httpx"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/userprincipal"
)

// Endpoints 聚合 bridge 模块 HTTP 与 WSS 路由所需的显式依赖。
type Endpoints struct {
	App             *bridgeapp.Service
	ExternalGateway *bridgeapp.ExternalToolGateway
	UserFromContext func(ctx context.Context) (userprincipal.AuthUser, bool)
	RequireWritable func(userID string) error
	ShutdownCh      <-chan struct{}
	Logger          *slog.Logger
}

func (e Endpoints) requireApp() (*bridgeapp.Service, error) {
	if e.App == nil {
		return nil, kernel.NewBusinessError(kernel.ReasonUnavailable, "本地连接服务未初始化")
	}
	return e.App, nil
}

func (e Endpoints) requireExternalGateway() (*bridgeapp.ExternalToolGateway, error) {
	if e.ExternalGateway == nil {
		return nil, kernel.NewBusinessError(kernel.ReasonUnavailable, "外部平台工具网关未初始化")
	}
	return e.ExternalGateway, nil
}

func (e Endpoints) requireWebUser(ctx context.Context) (userprincipal.AuthUser, error) {
	if e.UserFromContext == nil {
		return userprincipal.AuthUser{}, kernel.Unauthorized("请先登录")
	}
	user, ok := e.UserFromContext(ctx)
	if !ok || strings.TrimSpace(user.ID) == "" {
		return userprincipal.AuthUser{}, kernel.Unauthorized("请先登录")
	}
	return user, nil
}

// AuthenticateBearerToken 供路由中间件 ComfyBridgeAuth 校验无 Cookie Bearer mfba_ 设备令牌。
func (e Endpoints) AuthenticateBearerToken(ctx context.Context, token string) (any, error) {
	app, err := e.requireApp()
	if err != nil {
		return nil, err
	}
	dev, err := app.AuthenticateDevice(ctx, token)
	if err != nil {
		return nil, err
	}
	return dev, nil
}

// requireDeviceFromRequest 提取已由中间件鉴权或直传无 Cookie Bearer 头鉴权的设备身份。
// 任何携带浏览器 Cookie 的请求一律拒绝，防止跨站请求借浏览器会话访问机器桥接端点。
func (e Endpoints) requireDeviceFromRequest(r *http.Request) (bridgedto.AuthenticatedDevice, string, error) {
	if r == nil || len(r.Cookies()) > 0 {
		return bridgedto.AuthenticatedDevice{}, "", kernel.Unauthorized("设备接口拒绝携带浏览器 Cookie 的请求")
	}
	rawToken, ok := extractStrictBearerToken(r.Header.Get("Authorization"))
	if !ok {
		return bridgedto.AuthenticatedDevice{}, "", kernel.Unauthorized("缺少有效的设备 Bearer 访问令牌")
	}
	if cached, hasCached := httpx.BridgeIdentity(r.Context()); hasCached {
		if dev, castOK := cached.(bridgedto.AuthenticatedDevice); castOK && dev.ID != "" {
			return dev, rawToken, nil
		}
	}
	app, err := e.requireApp()
	if err != nil {
		return bridgedto.AuthenticatedDevice{}, "", err
	}
	dev, err := app.AuthenticateDevice(r.Context(), rawToken)
	if err != nil {
		return bridgedto.AuthenticatedDevice{}, "", err
	}
	return dev, rawToken, nil
}

func extractStrictBearerToken(header string) (string, bool) {
	trimmed := strings.TrimSpace(header)
	const prefix = "bearer "
	if len(trimmed) <= len(prefix) || !strings.EqualFold(trimmed[:len(prefix)], prefix) {
		return "", false
	}
	token := strings.TrimSpace(trimmed[len(prefix):])
	if token == "" || len(token) > 256 {
		return "", false
	}
	return token, true
}

func requestPublicOrigin(r *http.Request) string {
	if configured := strings.TrimRight(strings.TrimSpace(config.Cfg.PublicBaseURL), "/"); configured != "" {
		return configured
	}
	if r == nil {
		return ""
	}
	host := strings.TrimSpace(r.Host)
	if host == "" {
		return ""
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	} else if httpx.IsTrustedProxyRemoteAddr(r.RemoteAddr) {
		firstProto := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0])
		if strings.EqualFold(firstProto, "https") || strings.EqualFold(firstProto, "wss") {
			scheme = "https"
		}
	}
	return scheme + "://" + host
}

func parseBoundedLimit(r *http.Request, defaultLimit, maxLimit int) (int, error) {
	if r == nil {
		return defaultLimit, nil
	}
	raw := strings.TrimSpace(r.URL.Query().Get("limit"))
	if raw == "" {
		return defaultLimit, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0, kernel.BadRequest("limit 参数必须是正整数")
	}
	if n > maxLimit {
		n = maxLimit
	}
	return n, nil
}

func writeAttachmentStream(w http.ResponseWriter, filename, mimeType, sha256Hex string, sizeBytes int64, stream io.Reader) {
	safeName := strings.ReplaceAll(strings.TrimSpace(filename), `"`, "")
	if safeName == "" {
		safeName = "download.bin"
	}
	ct := strings.TrimSpace(mimeType)
	if ct == "" {
		ct = "application/octet-stream"
	}
	h := w.Header()
	h.Set("Content-Type", ct)
	h.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, safeName))
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	if sha256Hex != "" {
		h.Set("X-Artifact-SHA256", sha256Hex)
	}
	if sizeBytes > 0 {
		h.Set("Content-Length", strconv.FormatInt(sizeBytes, 10))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, stream)
}
