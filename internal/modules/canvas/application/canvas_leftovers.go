package application

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/canvas"
	generationsvc "mfncanvas/internal/modules/generation/service"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/workspace"
)

// VideoSourceResource 是视频分析源资源读取所需的窄投影。
type VideoSourceResource struct {
	ID string
}

// VideoSourceDeps 是 canvas 读取视频分析来源的跨模块窄端口。
type VideoSourceDeps struct {
	ReadyResource func(userID, resourceID string) (VideoSourceResource, error)
	OpenResource  func(ctx context.Context, store *gorm.DB, resource VideoSourceResource) (io.ReadCloser, error)
	// OpenResourceByID 允许装配层直接以 (userID, resourceID) 打开就绪资源流，避免暴露存储模型。
	OpenResourceByID    func(ctx context.Context, store *gorm.DB, userID, resourceID string) (io.ReadCloser, error)
	SafeProxyHTTPClient func() *http.Client
}

// OpenCanvasVideoAnalysisURL 打开视频分析来源：站内资源校验归属，外部地址只允许 HTTP(S)。
func OpenCanvasVideoAnalysisURL(store *gorm.DB, ctx context.Context, userID, raw string, deps VideoSourceDeps) (io.ReadCloser, error) {
	if match := generationsvc.CanvasVideoResourcePath.FindStringSubmatch(raw); match != nil {
		// 资源引用必须校验归属，禁止借视频分析接口读取其他用户的资源。
		if deps.OpenResourceByID != nil {
			stream, err := deps.OpenResourceByID(ctx, store, userID, match[1])
			if err != nil || stream == nil {
				return nil, canvas.ErrCanvasVideoSourceUnavailable
			}
			return stream, nil
		}
		if deps.ReadyResource == nil || deps.OpenResource == nil {
			return nil, canvas.ErrCanvasVideoSourceUnavailable
		}
		resource, err := deps.ReadyResource(userID, match[1])
		if err != nil {
			return nil, canvas.ErrCanvasVideoSourceUnavailable
		}
		stream, err := deps.OpenResource(ctx, store, resource)
		if err != nil || stream == nil {
			return nil, canvas.ErrCanvasVideoSourceUnavailable
		}
		return stream, nil
	}

	address, err := url.Parse(raw)
	if err != nil || address.Host == "" || address.User != nil ||
		(address.Scheme != "http" && address.Scheme != "https") {
		return nil, errors.New("仅支持有效的 HTTP(S) 视频地址")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address.String(), nil)
	if err != nil {
		return nil, canvas.ErrCanvasVideoSourceUnavailable
	}
	if deps.SafeProxyHTTPClient == nil {
		return nil, canvas.ErrCanvasVideoSourceUnavailable
	}
	response, err := deps.SafeProxyHTTPClient().Do(request)
	if err != nil {
		return nil, canvas.ErrCanvasVideoSourceUnavailable
	}
	if response.StatusCode != http.StatusOK {
		_ = response.Body.Close()
		return nil, canvas.ErrCanvasVideoSourceUnavailable
	}
	if response.ContentLength > canvas.MaxCanvasAnalysisVideoBytes {
		_ = response.Body.Close()
		return nil, canvas.ErrCanvasVideoTooLarge
	}
	return response.Body, nil
}

// CanvasOwnerKeyFromContext 返回当前请求的画布归属键。
// 本期只支持个人空间，值等于用户 ID；团队路由与团队 scope 已删除，
// 未来接入团队时在此委托 shared/workspace 的扩展解析器，不改调用方。
func CanvasOwnerKeyFromContext(ctx context.Context, userIDFromContext func(context.Context) (string, bool)) (string, error) {
	if userIDFromContext == nil {
		return "", errors.New(kernel.MsgLoginRequired)
	}
	userID, ok := userIDFromContext(ctx)
	if !ok || userID == "" {
		return "", errors.New(kernel.MsgLoginRequired)
	}
	key := workspace.Resolve(workspace.WithUserID(ctx, userID))
	if key.IsZero() {
		return "", kernel.Unauthorized("登录状态无效")
	}
	return key.String(), nil
}
