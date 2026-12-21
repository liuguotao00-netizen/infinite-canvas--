package application

import (
	"encoding/json"

	"context"
	"errors"
	"mfncanvas/internal/modules/canvas"
	canvasrepository "mfncanvas/internal/modules/canvas/repository"
	"mfncanvas/internal/platform/kernel"
	"net/http"

	gorm "gorm.io/gorm"
)

type CanvasProjects struct {
	// OwnerKey 通过登录身份解析个人空间，所有画布读写沿用同一归属键。
	OwnerKey            func(context.Context) (string, error)
	RequireWritable     func(string) error
	ContainsInlineMedia func(json.RawMessage) bool
	// 在画布变更事务中读取素材、容量和策略，不另开连接。
	ActiveAssets func(*gorm.DB, string, []string) (map[string]string, error)
	AssetBytes   func(*gorm.DB, string) (int64, error)
	Limits       func(*gorm.DB) (int64, int64, error)
	WithQuota    func(string, func() error) error
	Store        *gorm.DB
	Realtime     *canvas.RealtimeHub
}

func (projects CanvasProjects) changed(ownerKey, canvasID string) {
	if projects.Realtime != nil {
		projects.Realtime.Changed(ownerKey, canvasID)
	}
}

func (projects CanvasProjects) OpenCanvasRealtime(ctx context.Context, ownerKey, canvasID string) (*canvas.RealtimeSession, []canvas.CanvasPresence, error) {
	project, found, err := canvasrepository.NewStore(projects.Store).FindUserCanvasProject(ownerKey, canvasID)
	if err != nil {
		return nil, nil, err
	}
	if !found || project.DeletedAt != "" {
		return nil, nil, kernel.NewAppError(http.StatusNotFound, "画布不存在或无权访问")
	}
	if projects.Realtime == nil {
		return nil, nil, kernel.NewAppError(http.StatusServiceUnavailable, "画布实时服务尚未就绪")
	}
	session, peers, err := projects.Realtime.Open(ctx, ownerKey, canvasID)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, nil, err
		}
		return nil, nil, kernel.NewAppError(http.StatusServiceUnavailable, "画布实时连接暂不可用，请稍后重试")
	}
	return session, peers, nil
}
