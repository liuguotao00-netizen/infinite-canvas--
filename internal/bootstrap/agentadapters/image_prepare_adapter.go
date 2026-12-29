package agentadapters

import (
	"context"
	"errors"
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
	storagesvc "mfncanvas/internal/modules/storage/service"
)

// ImagePrepareAdapter 适配 storage/service.Service 实现 Agent 的 KindPrepare 资源查询与标注覆层上传端口。
type ImagePrepareAdapter struct {
	Storage *storagesvc.Service
}

var _ agentdto.ImagePreparePort = ImagePrepareAdapter{}

// InspectResource 按账号归属校验并读取图片资源元信息。
func (a ImagePrepareAdapter) InspectResource(ctx context.Context, userID, resourceID string) (agentdto.ResourceMeta, error) {
	if a.Storage == nil {
		return agentdto.ResourceMeta{}, errors.New("存储服务未配置")
	}
	res, err := a.Storage.GetUserResourceContext(ctx, userID, resourceID)
	if err != nil {
		return agentdto.ResourceMeta{}, err
	}
	return agentdto.ResourceMeta{
		ID:         res.ID,
		StorageKey: "resource:" + res.ID,
		MimeType:   res.MimeType,
		Bytes:      res.Size,
		Width:      res.Width,
		Height:     res.Height,
		Status:     string(res.Status),
	}, nil
}

// UploadAnnotationPNG 将服务端生成的红白标注覆层 PNG 按幂等键落盘为当前账号的资源。
func (a ImagePrepareAdapter) UploadAnnotationPNG(
	ctx context.Context,
	userID, fileName string,
	data []byte,
	width, height int,
	idempotencyKey string,
) (agentdto.ResourceMeta, error) {
	if a.Storage == nil {
		return agentdto.ResourceMeta{}, errors.New("存储服务未配置")
	}
	stored, err := a.Storage.UploadUserResourceContext(ctx, userID, fileName, "image/png", data, idempotencyKey, width, height, 0)
	if err != nil {
		return agentdto.ResourceMeta{}, err
	}
	storageKey := strings.TrimSpace(stored.StorageKey)
	if storageKey == "" && strings.TrimSpace(stored.ID) != "" {
		storageKey = "resource:" + strings.TrimSpace(stored.ID)
	}
	return agentdto.ResourceMeta{
		ID:         stored.ID,
		StorageKey: storageKey,
		URL:        stored.URL,
		MimeType:   stored.MimeType,
		Bytes:      stored.Bytes,
		Width:      stored.Width,
		Height:     stored.Height,
		Status:     "ready",
	}, nil
}
