package service

import (
	"context"
	"errors"
	"net/http"
	"sync"

	"mfncanvas/internal/canvas"
	"mfncanvas/internal/kernel"
	"mfncanvas/internal/repository"
)

type CanvasRealtimeSession = canvas.RealtimeSession
type CanvasPresence = canvas.CanvasPresence
type CanvasPresencePoint = canvas.PresencePoint
type CanvasPresenceNode = canvas.PresenceNode

var (
	canvasRealtimeHub  *canvas.RealtimeHub
	canvasRealtimeOnce sync.Once
)

func InitCanvasRealtime() error {
	var initErr error
	canvasRealtimeOnce.Do(func() {
		client, err := repository.Redis()
		if err != nil {
			initErr = err
			return
		}
		canvasRealtimeHub = canvas.NewRealtimeHub(client)
	})
	return initErr
}

func CanvasRealtimeChanged(ownerKey, canvasID string) {
	if canvasRealtimeHub == nil {
		return
	}
	canvasRealtimeHub.Changed(ownerKey, canvasID)
}

func OpenCanvasRealtime(ctx context.Context, ownerKey, canvasID string) (*CanvasRealtimeSession, []CanvasPresence, error) {
	project, found, err := repository.FindUserCanvasProject(ownerKey, canvasID)
	if err != nil {
		return nil, nil, err
	}
	if !found || project.DeletedAt != "" {
		return nil, nil, kernel.NewAppError(http.StatusNotFound, "画布不存在或无权访问")
	}
	if canvasRealtimeHub == nil {
		return nil, nil, kernel.NewAppError(http.StatusServiceUnavailable, "画布实时服务尚未就绪")
	}
	session, peers, err := canvasRealtimeHub.Open(ctx, ownerKey, canvasID)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, nil, err
		}
		return nil, nil, kernel.NewAppError(http.StatusServiceUnavailable, "画布实时连接暂不可用，请稍后重试")
	}
	return session, peers, nil
}

func CanvasProjectExists(ownerKey, canvasID string) error {
	project, found, err := repository.FindUserCanvasProject(ownerKey, canvasID)
	if err != nil {
		return err
	}
	if !found || project.DeletedAt != "" {
		return kernel.NewAppError(http.StatusNotFound, "画布不存在或无权访问")
	}
	return nil
}
