package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/poselibrary/dto"
	"mfncanvas/internal/modules/poselibrary/model"
	"mfncanvas/internal/modules/poselibrary/repository"
	storagesvc "mfncanvas/internal/modules/storage/service"
	"mfncanvas/internal/platform/kernel"
)

// Catalog 返回登录用户可见的姿势分页目录与三层逐级收窄筛选计数（隐藏来源署名）。
func (s *Service) Catalog(ctx context.Context, query dto.CatalogQuery) (dto.CatalogPage, error) {
	page, pageSize := normalizePage(query.Page, query.PageSize, maxPageSize)
	filter := repository.Filter{
		VisibleOnly: true,
		Keyword:     clip(query.Keyword, 80),
		System:      clip(query.System, 120),
		Category:    clip(query.Category, 120),
		Angle:       clip(query.Angle, 40),
	}

	groupKeys, total, err := s.repo.CatalogGroupPage(ctx, filter, pageSize, (page-1)*pageSize)
	if err != nil {
		return dto.CatalogPage{}, err
	}
	items, err := s.repo.VisibleItemsByGroups(ctx, groupKeys)
	if err != nil {
		return dto.CatalogPage{}, err
	}

	byGroup := make(map[string][]model.PoseLibraryItem, len(groupKeys))
	for _, item := range items {
		byGroup[item.GroupKey] = append(byGroup[item.GroupKey], item)
	}

	poses := make([]dto.CatalogPose, 0, len(groupKeys))
	for _, key := range groupKeys {
		group := byGroup[key]
		if len(group) == 0 {
			continue
		}
		sort.SliceStable(group, func(i, j int) bool {
			rankI, rankJ := angleOrderRank(group[i].Angle), angleOrderRank(group[j].Angle)
			if rankI != rankJ {
				return rankI < rankJ
			}
			return group[i].SortOrder < group[j].SortOrder
		})
		head := group[0]
		poseItems := make([]dto.CatalogItem, 0, len(group))
		for _, item := range group {
			poseItems = append(poseItems, dto.CatalogItem{
				ID:      item.ID,
				Angle:   item.Angle,
				Width:   item.Width,
				Height:  item.Height,
				Version: itemVersion(item),
			})
		}
		poses = append(poses, dto.CatalogPose{
			Key:      key,
			Code:     head.Code,
			Name:     head.Name,
			System:   head.SystemName,
			Category: head.Category,
			Items:    poseItems,
		})
	}

	facets, err := s.catalogFacets(ctx, filter)
	if err != nil {
		return dto.CatalogPage{}, err
	}
	return dto.CatalogPage{
		Poses:    poses,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
		Facets:   facets,
	}, nil
}

// catalogFacets 严格逐级收窄：systems 看全局可见，categories 看所选 system，angles 看所选 system+category。
func (s *Service) catalogFacets(ctx context.Context, filter repository.Filter) (dto.CatalogFacets, error) {
	systems, err := s.repo.GroupFacets(ctx, "system", repository.Filter{VisibleOnly: true})
	if err != nil {
		return dto.CatalogFacets{}, err
	}
	categories, err := s.repo.GroupFacets(ctx, "category", repository.Filter{
		VisibleOnly: true,
		System:      filter.System,
	})
	if err != nil {
		return dto.CatalogFacets{}, err
	}
	angles, err := s.repo.GroupFacets(ctx, "angle", repository.Filter{
		VisibleOnly: true,
		System:      filter.System,
		Category:    filter.Category,
	})
	if err != nil {
		return dto.CatalogFacets{}, err
	}
	sort.SliceStable(angles, func(i, j int) bool {
		return angleOrderRank(angles[i].Name) < angleOrderRank(angles[j].Name)
	})
	return dto.CatalogFacets{
		Systems:    systems,
		Categories: categories,
		Angles:     angles,
	}, nil
}

func (s *Service) visibleItem(ctx context.Context, isAdmin bool, id string) (*model.PoseLibraryItem, error) {
	id = strings.TrimSpace(id)
	if !validItemID(id) {
		return nil, kernel.NotFound("姿势不存在")
	}
	item, err := s.repo.GetItem(ctx, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, kernel.NotFound("姿势不存在")
		}
		return nil, err
	}
	if item.Status != dto.StatusReady {
		return nil, kernel.NotFound("姿势图片尚未同步")
	}
	if !item.Enabled && !isAdmin {
		return nil, kernel.NotFound("姿势不存在")
	}
	return item, nil
}

// ReadItemFile 按访问权限与变体读取姿势图片字节，非管理员访问停用条目返回 404。
func (s *Service) ReadItemFile(ctx context.Context, isAdmin bool, id, variant string) (dto.ItemFileData, error) {
	return s.ReadItemFileWithETag(ctx, isAdmin, id, variant, "")
}

// ReadItemFileWithETag 在打开对象存储流前先比对 If-None-Match，命中 304 直接短路零对象存储 IO。
func (s *Service) ReadItemFileWithETag(ctx context.Context, isAdmin bool, id, variant, ifNoneMatch string) (dto.ItemFileData, error) {
	variant = strings.TrimSpace(variant)
	if variant == "" {
		variant = dto.FileVariantThumb
	}
	if variant != dto.FileVariantThumb && variant != dto.FileVariantImage {
		return dto.ItemFileData{}, kernel.BadRequest("variant 参数只支持 thumb 或 image")
	}
	item, err := s.visibleItem(ctx, isAdmin, id)
	if err != nil {
		return dto.ItemFileData{}, err
	}
	if s.objects == nil {
		return dto.ItemFileData{}, errors.New("姿势库对象存储未初始化")
	}
	objectKey := item.ThumbStorageKey
	fallbackMime := "image/jpeg"
	if variant == dto.FileVariantImage || objectKey == "" {
		objectKey = item.ImageStorageKey
		fallbackMime = item.MimeType
	}
	if objectKey == "" {
		return dto.ItemFileData{}, kernel.NotFound("姿势图片文件缺失，请在后台重新同步")
	}
	etag := fmt.Sprintf(`W/"pose-%s-%s-%d"`, item.ID, variant, item.UpdatedAt.Unix())
	if trimmed := strings.TrimSpace(ifNoneMatch); trimmed != "" && trimmed == etag {
		return dto.ItemFileData{ETag: etag, NotModified: true}, nil
	}

	// 优先走流式对象读取，避免 20MB 整图堆分配；测试替身仅实现 ReadSystemObject 时自动回退。
	type systemObjectStreamOpener interface {
		OpenSystemObjectStream(ctx context.Context, objectKey string) (storagesvc.SystemObjectStream, error)
	}
	if opener, ok := s.objects.(systemObjectStreamOpener); ok {
		stream, err := opener.OpenSystemObjectStream(ctx, objectKey)
		if err != nil {
			if errors.Is(err, storagesvc.ErrSystemObjectNotFound) {
				return dto.ItemFileData{}, kernel.NotFound("姿势图片文件缺失，请在后台重新同步")
			}
			return dto.ItemFileData{}, err
		}
		mimeType := strings.TrimSpace(stream.MimeType)
		if mimeType == "" || mimeType == "application/octet-stream" {
			mimeType = fallbackMime
		}
		if mimeType == "" {
			mimeType = "image/jpeg"
		}
		return dto.ItemFileData{
			Body:          stream.Body,
			ContentLength: stream.Size,
			MimeType:      mimeType,
			ETag:          etag,
		}, nil
	}

	data, detectedMime, err := s.objects.ReadSystemObject(ctx, objectKey, MaxImageBytes)
	if err != nil {
		if errors.Is(err, storagesvc.ErrSystemObjectNotFound) {
			return dto.ItemFileData{}, kernel.NotFound("姿势图片文件缺失，请在后台重新同步")
		}
		return dto.ItemFileData{}, err
	}
	mimeType := strings.TrimSpace(detectedMime)
	if mimeType == "" || mimeType == "application/octet-stream" {
		mimeType = fallbackMime
	}
	if mimeType == "" {
		mimeType = "image/jpeg"
	}
	return dto.ItemFileData{Data: data, ContentLength: int64(len(data)), MimeType: mimeType, ETag: etag}, nil
}

// CopyToUserResources 将用户选中的 1..6 张姿势原图复制为当前用户自己的持久化资源，
// 使画布与生图只依赖用户私有资源，与姿势库后续删除解耦。
func (s *Service) CopyToUserResources(ctx context.Context, userID string, isAdmin bool, req dto.CopyRequest) (dto.CopyResponse, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return dto.CopyResponse{}, kernel.Unauthorized("未登录")
	}
	if s.objects == nil || s.resources == nil {
		return dto.CopyResponse{}, errors.New("姿势库存储服务未初始化")
	}
	uniqueIDs := make([]string, 0, len(req.ItemIDs))
	seen := make(map[string]bool, len(req.ItemIDs))
	for _, rawID := range req.ItemIDs {
		id := strings.TrimSpace(rawID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		uniqueIDs = append(uniqueIDs, id)
	}
	if len(uniqueIDs) == 0 {
		return dto.CopyResponse{}, kernel.BadRequest("请至少选择 1 张姿势图")
	}
	if len(uniqueIDs) > MaxCopyItems {
		return dto.CopyResponse{}, kernel.BadRequest(fmt.Sprintf("单次最多复制 %d 张姿势图", MaxCopyItems))
	}

	// 先统一校验所有条目可见性并读取原图字节，避免部分条目 404 时已提前写入部分用户资源。
	type preparedCopy struct {
		item *model.PoseLibraryItem
		data []byte
		mime string
	}
	prepared := make([]preparedCopy, 0, len(uniqueIDs))
	for _, id := range uniqueIDs {
		item, err := s.visibleItem(ctx, isAdmin, id)
		if err != nil {
			return dto.CopyResponse{}, err
		}
		if item.ImageStorageKey == "" {
			return dto.CopyResponse{}, kernel.NotFound("姿势图片文件缺失，请在后台重新同步")
		}
		data, detectedMime, err := s.objects.ReadSystemObject(ctx, item.ImageStorageKey, MaxImageBytes)
		if err != nil {
			return dto.CopyResponse{}, err
		}
		mimeType := strings.TrimSpace(item.MimeType)
		if mimeType == "" {
			mimeType = strings.TrimSpace(detectedMime)
		}
		if mimeType == "" {
			mimeType = "image/jpeg"
		}
		prepared = append(prepared, preparedCopy{item: item, data: data, mime: mimeType})
	}

	out := make([]dto.CopiedItemView, 0, len(prepared))
	for _, entry := range prepared {
		fileName := copyResourceFileName(*entry.item, entry.mime)
		resView, err := s.resources.CreateUserImageResource(ctx, userID, fileName, entry.mime, entry.data, entry.item.Width, entry.item.Height)
		if err != nil {
			return dto.CopyResponse{}, err
		}
		out = append(out, dto.CopiedItemView{
			ItemID:   entry.item.ID,
			Name:     entry.item.Name,
			Angle:    entry.item.Angle,
			Resource: resView,
		})
	}
	return dto.CopyResponse{Items: out}, nil
}

func copyResourceFileName(item model.PoseLibraryItem, mimeType string) string {
	cleaned := strings.Map(func(ch rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, ch) {
			return '-'
		}
		return ch
	}, clip(item.Name+"-"+item.Angle, 60))
	if cleaned == "" {
		cleaned = item.ID
	}
	return "pose-" + cleaned + imageExtension(mimeType)
}
