package bootstrap

import (
	"context"
	"io"
	"net/http"
	"time"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/canvas"
	canvasapp "mfncanvas/internal/modules/canvas/application"
	storageapp "mfncanvas/internal/modules/storage/application"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/kernel"
)

// newCanvasVideoAnalyses 构造共享视频分析会话服务：
// 独立 HTTP 接口与 Agent analyze_video 适配器复用同一实例，资源归属由 canvas 应用层按当前用户校验。
func newCanvasVideoAnalyses(store *gorm.DB, mediaClient storageapp.MediaClient, storageService storagesvc.Service) *canvas.VideoAnalyses {
	return canvas.NewVideoAnalyses(mediaClient.PrepareCanvasVideoFFmpeg, func(openCtx context.Context, userID, raw string) (io.ReadCloser, error) {
		return canvasapp.OpenCanvasVideoAnalysisURL(store, openCtx, userID, raw, canvasapp.VideoSourceDeps{
			SafeProxyHTTPClient: func() *http.Client {
				return mediaClient.Pool.OutboundHTTPClient(5 * time.Minute)
			},
			OpenResourceByID: func(openCtx context.Context, db *gorm.DB, userID, resourceID string) (io.ReadCloser, error) {
				scopedStorage := storageService.WithStore(db)
				resource, err := scopedStorage.GetReadyResource(userID, resourceID)
				if err != nil {
					return nil, err
				}
				stream, err := scopedStorage.OpenResourceRangeContext(kernel.EnsureContext(openCtx), resource, "")
				if err != nil || stream.Body == nil {
					return nil, err
				}
				return stream.Body, nil
			},
		})
	})
}
