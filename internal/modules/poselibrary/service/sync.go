package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"mfncanvas/internal/modules/poselibrary/dto"
	"mfncanvas/internal/modules/poselibrary/model"
	"mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/database"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/outbound"
	"mfncanvas/internal/shared/userprincipal"
)

// SyncImages 按批顺序拉取待同步条目的远端图片、解码校验并生成缩略图写入对象存储，并记录管理员审计。
// 为避免 goroutine 泄漏与请求超时，每批严格顺序执行（默认 12 张、上限 24 张、总时间预算 25 秒）。
func (s *Service) SyncImages(ctx context.Context, actor userprincipal.Actor, req dto.SyncRequest) (dto.SyncResult, error) {
	if err := requirePoseAdmin(actor); err != nil {
		return dto.SyncResult{}, err
	}
	if s.httpClient == nil {
		return dto.SyncResult{}, errors.New("姿势库出站 HTTP 客户端未初始化")
	}
	var out dto.SyncResult
	run := func(runCtx context.Context) error {
		res, err := s.syncImagesLocked(runCtx, req)
		if err != nil {
			return err
		}
		out = res
		return nil
	}
	if s.db != nil {
		acquired, err := database.TryWithAdvisoryLock(ctx, s.db, "poselibrary:sync", run)
		if err != nil {
			return dto.SyncResult{}, err
		}
		if !acquired {
			return dto.SyncResult{}, kernel.Conflict("姿势库正在同步中，请稍后再试")
		}
		// 同步落库已完成：事后审计使用脱离请求取消的 3s 短超时上下文，写审计失败仅降级告警不丢弃已提交同步统计。
		baseCtx := context.Background()
		if ctx != nil {
			baseCtx = context.WithoutCancel(ctx)
		}
		auditCtx, cancel := context.WithTimeout(baseCtx, 3*time.Second)
		defer cancel()
		if err := audit.AppendAdminAudit(s.db.WithContext(auditCtx), actor.ID, "pose_library.sync", string(audit.TargetTypePoseLibrarySource), "sync",
			fmt.Sprintf("同步姿势库图片：处理 %d，成功 %d，失败 %d", out.Processed, out.Succeeded, out.Failed),
			map[string]any{
				"processed":   out.Processed,
				"succeeded":   out.Succeeded,
				"failed":      out.Failed,
				"retryFailed": req.RetryFailed,
			}); err != nil {
			slog.Warn("姿势库同步完成后写入管理审计失败，保留已提交同步结果", "actor_id", actor.ID, "processed", out.Processed, "succeeded", out.Succeeded, "failed", out.Failed, "err", err)
		}
		return out, nil
	}
	if err := run(ctx); err != nil {
		return dto.SyncResult{}, err
	}
	return out, nil
}

func (s *Service) syncImagesLocked(ctx context.Context, req dto.SyncRequest) (dto.SyncResult, error) {
	limit := req.Limit
	if limit <= 0 {
		limit = defaultSyncSize
	}
	if limit > maxSyncSize {
		limit = maxSyncSize
	}
	if req.RetryFailed {
		if _, err := s.repo.RequeueFailedItems(ctx, time.Now().UTC()); err != nil {
			return dto.SyncResult{}, err
		}
	}
	items, err := s.repo.ListItemsForSync(ctx, limit)
	if err != nil {
		return dto.SyncResult{}, err
	}

	result := dto.SyncResult{}
	deadline := time.Now().Add(syncBudget)
	for _, item := range items {
		if ctx.Err() != nil || time.Now().After(deadline) {
			break
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			break
		}
		itemTimeout := min(syncDownloadTimeout, remaining)
		itemCtx, cancel := context.WithTimeout(ctx, itemTimeout)
		syncErr := s.syncSingleItem(itemCtx, item)
		cancel()

		result.Processed++
		if syncErr == nil {
			result.Succeeded++
		} else {
			result.Failed++
			if len(result.Failures) < 5 {
				result.Failures = append(result.Failures, dto.SyncFailure{
					ID:      item.ID,
					Name:    item.Name,
					Message: syncErr.Error(),
				})
			}
		}
	}

	stats, err := s.Stats(ctx)
	if err != nil {
		return dto.SyncResult{}, err
	}
	result.Stats = stats
	return result, nil
}

func (s *Service) syncSingleItem(ctx context.Context, item model.PoseLibraryItem) error {
	original, thumb, err := s.fetchItemImages(ctx, item)
	if err != nil {
		if ctx.Err() != nil {
			// 请求取消或整体预算耗尽时保留 pending 状态，等待下批继续同步。
			return ctx.Err()
		}
		_, saveErr := s.repo.UpdateItemFields(ctx, item.ID, map[string]any{
			"status":        dto.StatusFailed,
			"error_message": clip(err.Error(), 300),
			"updated_at":    time.Now().UTC(),
		})
		if saveErr != nil {
			return errors.Join(err, saveErr)
		}
		return err
	}

	imageKey, thumbKey, err := s.putPoseObjects(ctx, item.ID, original, thumb)
	if err != nil {
		return err
	}

	now := time.Now().UTC()
	affected, err := s.repo.UpdateItemFields(ctx, item.ID, map[string]any{
		"status":            dto.StatusReady,
		"error_message":     "",
		"image_storage_key": imageKey,
		"thumb_storage_key": thumbKey,
		"width":             original.width,
		"height":            original.height,
		"mime_type":         original.mime,
		"size_bytes":        int64(len(original.data)),
		"synced_at":         now,
		"updated_at":        now,
	})
	if err != nil {
		s.deletePoseObjectsBestEffort(ctx, imageKey, thumbKey)
		return err
	}
	if affected == 0 {
		// 同步期间条目已被管理员删除：回收刚写入的新对象。
		s.deletePoseObjectsBestEffort(ctx, imageKey, thumbKey)
		return nil
	}
	// 重新同步且图片格式变化导致对象键变化时，顺手清理旧键。
	if item.ImageStorageKey != "" && item.ImageStorageKey != imageKey {
		s.deletePoseObjectsBestEffort(ctx, item.ImageStorageKey)
	}
	if item.ThumbStorageKey != "" && item.ThumbStorageKey != thumbKey {
		s.deletePoseObjectsBestEffort(ctx, item.ThumbStorageKey)
	}
	return nil
}

func (s *Service) fetchItemImages(ctx context.Context, item model.PoseLibraryItem) (validatedImage, validatedImage, error) {
	data, err := s.downloadRemoteImage(ctx, item.SourceImageURL, MaxImageBytes)
	if err != nil {
		return validatedImage{}, validatedImage{}, fmt.Errorf("原图：%w", err)
	}
	if contentType := http.DetectContentType(data); !strings.HasPrefix(contentType, "image/") {
		return validatedImage{}, validatedImage{}, fmt.Errorf("原图：来源返回的不是图片（%s），请检查来源地址和图片路径", strings.Split(contentType, ";")[0])
	}
	original, err := inspectImage(data)
	if err != nil {
		return validatedImage{}, validatedImage{}, fmt.Errorf("原图：%w", err)
	}

	if strings.TrimSpace(item.SourceThumbURL) != "" {
		if thumbData, dlErr := s.downloadRemoteImage(ctx, item.SourceThumbURL, maxThumbBytes); dlErr == nil {
			if thumb, inspectErr := inspectImage(thumbData); inspectErr == nil && max(thumb.width, thumb.height) <= thumbEdge {
				return original, thumb, nil
			}
		} else if ctx.Err() != nil {
			return validatedImage{}, validatedImage{}, ctx.Err()
		}
	}

	thumb, err := makeThumbnail(original)
	if err != nil {
		return validatedImage{}, validatedImage{}, fmt.Errorf("生成缩略图：%w", err)
	}
	return original, thumb, nil
}

func (s *Service) downloadRemoteImage(ctx context.Context, rawURL string, maxBytes int64) ([]byte, error) {
	parsed, err := s.validateOutboundURL(rawURL)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, err
	}
	outbound.ApplyDefaultOutboundHeaders(req)
	resp, err := s.httpClient.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, errors.New("下载超时")
		}
		var invalid *outbound.BadRequestError
		if errors.As(err, &invalid) {
			return nil, kernel.BadRequest(invalid.Message)
		}
		return nil, errors.New("下载失败，请确认服务器能访问图片来源地址")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("来源返回 %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, errors.New("读取图片失败")
	}
	if int64(len(data)) > maxBytes {
		return nil, kernel.BadRequest(fmt.Sprintf("图片超过 %d MB", maxBytes>>20))
	}
	return data, nil
}
