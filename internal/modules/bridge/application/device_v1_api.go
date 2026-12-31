package application

import (
	"context"
	"encoding/json"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime"
	"mime/multipart"
	"path"
	"path/filepath"
	"strings"
	"time"

	bridgedto "mfncanvas/internal/modules/bridge/dto"
	bridgesvc "mfncanvas/internal/modules/bridge/service"
	"mfncanvas/internal/modules/canvas/document"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	settingssvc "mfncanvas/internal/modules/settings/service"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagesvc "mfncanvas/internal/modules/storage/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/userprincipal"
)

func (s *Service) requireActiveDevice(ctx context.Context, dev bridgedto.AuthenticatedDevice) error {
	if err := s.requireLocalBridgeEnabled(ctx); err != nil {
		return err
	}
	if strings.TrimSpace(dev.ID) == "" || strings.TrimSpace(dev.UserID) == "" || dev.Status != bridgedto.DeviceStatusActive {
		return kernel.Unauthorized("设备未授权")
	}
	return nil
}

func withDeviceUserContext(ctx context.Context, userID string) context.Context {
	return userssvc.WithUser(ctx, usersdto.AuthUser(userprincipal.AuthUser{
		ID:   userID,
		Role: usersdto.UserRoleUser,
	}))
}

// DeviceWhoAmI 返回当前绑定设备与所属账号摘要、钱包余额及功能开关。
func (s *Service) DeviceWhoAmI(ctx context.Context, dev bridgedto.AuthenticatedDevice) (bridgedto.WhoAmIResponse, error) {
	if err := s.requireActiveDevice(ctx, dev); err != nil {
		return bridgedto.WhoAmIResponse{}, err
	}
	res := bridgedto.WhoAmIResponse{
		UserID:        dev.UserID,
		DeviceID:      dev.ID,
		DeviceName:    dev.Name,
		GrantRevision: dev.GrantRevision,
	}
	if u, ok := s.lookupUserSummary(ctx, dev.UserID); ok {
		res.Username = u.Username
		res.UserDisplayName = u.DisplayName
		res.Role = u.Role
	}
	if wallet, err := s.loadWalletBalance(ctx, dev.UserID); err == nil {
		res.Wallet = &wallet
	}
	localEnabled, _ := s.deps.SettingsApp.FeatureEnabled(settingssvc.FeatureLocalBridge)
	res.Features = map[string]bool{
		"localBridge": localEnabled,
	}
	return res, nil
}

// DeviceWalletBalance 查询绑定账号的算力积分余额与冻结额度。
func (s *Service) DeviceWalletBalance(ctx context.Context, dev bridgedto.AuthenticatedDevice) (bridgedto.WalletBalance, error) {
	if err := s.requireActiveDevice(ctx, dev); err != nil {
		return bridgedto.WalletBalance{}, err
	}
	return s.loadWalletBalance(ctx, dev.UserID)
}

func (s *Service) loadWalletBalance(ctx context.Context, userID string) (bridgedto.WalletBalance, error) {
	if s.deps.CreditBalance == nil {
		return bridgedto.WalletBalance{}, kernel.NewBusinessError(kernel.ReasonUnavailable, "算力账本未初始化")
	}
	return s.deps.CreditBalance.GetCreditBalance(ctx, userID)
}

// DeviceListCanvases 分页检索当前绑定账号的在线画布列表。
func (s *Service) DeviceListCanvases(ctx context.Context, dev bridgedto.AuthenticatedDevice, page, limit int, search string) (bridgedto.CanvasListResponse, error) {
	if err := s.requireActiveDevice(ctx, dev); err != nil {
		return bridgedto.CanvasListResponse{}, err
	}
	return s.listCanvasesForUser(ctx, dev.UserID, page, limit, search)
}

func (s *Service) listCanvasesForUser(ctx context.Context, userID string, page, limit int, search string) (bridgedto.CanvasListResponse, error) {
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	res, err := s.deps.CanvasDocs.CurrentUserCanvasProjectsPage(withDeviceUserContext(ctx, userID), page, limit, strings.TrimSpace(search), "updated")
	if err != nil {
		return bridgedto.CanvasListResponse{}, err
	}
	items := make([]bridgedto.CanvasSummary, 0, len(res.Projects))
	for _, p := range res.Projects {
		title := strings.TrimSpace(p.Title)
		if title == "" {
			title = p.ID
		}
		items = append(items, bridgedto.CanvasSummary{
			ID:        p.ID,
			Title:     title,
			Revision:  p.Revision,
			NodeCount: p.NodeCount,
			UpdatedAt: p.UpdatedAt,
		})
	}
	return bridgedto.CanvasListResponse{
		Canvases: items,
		Page:     res.Page,
		PageSize: res.PageSize,
		Total:    res.Total,
	}, nil
}

// DeviceCreateCanvas 为当前绑定账号新建空白在线画布。
func (s *Service) DeviceCreateCanvas(ctx context.Context, dev bridgedto.AuthenticatedDevice, req bridgedto.CreateCanvasRequest) (bridgedto.CreateCanvasResponse, error) {
	if err := s.requireActiveDevice(ctx, dev); err != nil {
		return bridgedto.CreateCanvasResponse{}, err
	}
	return s.createCanvasForUser(ctx, dev.UserID, req)
}

func (s *Service) createCanvasForUser(ctx context.Context, userID string, req bridgedto.CreateCanvasRequest) (bridgedto.CreateCanvasResponse, error) {
	title := bridgesvc.SanitizeText(req.Title, 200, "未命名画布")
	canvasID := bridgesvc.NewPrefixedID("canvas_")
	titleJSON, _ := json.Marshal(title)
	opRes, err := s.deps.CanvasDocs.ApplyCanvasOperations(withDeviceUserContext(ctx, userID), canvasID, canvassvc.CanvasOperationsRequest{
		MutationID: bridgesvc.NewPrefixedID("bridge_create_"),
		Operations: []document.Operation{{
			Type:  "create_canvas",
			ID:    canvasID,
			Patch: map[string]json.RawMessage{"title": titleJSON},
		}},
	})
	if err != nil {
		return bridgedto.CreateCanvasResponse{}, err
	}
	return bridgedto.CreateCanvasResponse{
		ID:        canvasID,
		Title:     title,
		Revision:  opRes.Revision,
		NodeCount: 0,
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
	}, nil
}

// DeviceGetCanvas 按 summary、full 或单 nodeId 粒度读取在线画布。
func (s *Service) DeviceGetCanvas(ctx context.Context, dev bridgedto.AuthenticatedDevice, canvasID string, opts bridgedto.GetCanvasOptions) (bridgedto.CanvasReadResponse, error) {
	if err := s.requireActiveDevice(ctx, dev); err != nil {
		return bridgedto.CanvasReadResponse{}, err
	}
	return s.getCanvasForUser(ctx, dev.UserID, canvasID, opts)
}

func (s *Service) getCanvasForUser(ctx context.Context, userID, canvasID string, opts bridgedto.GetCanvasOptions) (bridgedto.CanvasReadResponse, error) {
	raw, meta, err := s.deps.CanvasDocs.CurrentUserCanvasProject(withDeviceUserContext(ctx, userID), strings.TrimSpace(canvasID))
	if err != nil {
		return bridgedto.CanvasReadResponse{}, err
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return bridgedto.CanvasReadResponse{}, kernel.BadRequest("画布内容无法解析")
	}
	return bridgesvc.ProjectCanvasRead(meta.ID, meta.Title, "", meta.UpdatedAt, meta.Revision, doc, opts)
}

// DeviceApplyCanvasOps 校验并执行面向 13 类内置节点的原子批量画布操作（自动完成媒体资源归属核验与素材库幂等对齐）。
func (s *Service) DeviceApplyCanvasOps(ctx context.Context, dev bridgedto.AuthenticatedDevice, canvasID string, req bridgedto.CanvasOpRequest) (bridgedto.CanvasOpResponse, error) {
	if err := s.requireActiveDevice(ctx, dev); err != nil {
		return bridgedto.CanvasOpResponse{}, err
	}
	return s.applyCanvasOpsForUser(ctx, dev.UserID, canvasID, req)
}

func (s *Service) applyCanvasOpsForUser(ctx context.Context, userID, canvasID string, req bridgedto.CanvasOpRequest) (bridgedto.CanvasOpResponse, error) {
	if req.ExpectedRevision < 0 {
		return bridgedto.CanvasOpResponse{}, kernel.BadRequest("画布版本不能为负数")
	}
	userCtx := withDeviceUserContext(ctx, userID)
	cid := strings.TrimSpace(canvasID)
	raw, meta, err := s.deps.CanvasDocs.CurrentUserCanvasProject(userCtx, cid)
	if err != nil {
		return bridgedto.CanvasOpResponse{}, err
	}
	if req.ExpectedRevision > 0 && meta.Revision != req.ExpectedRevision {
		return bridgedto.CanvasOpResponse{}, kernel.NewBusinessError(kernel.ReasonCanvasRevisionConflict, "画布版本已更新，请先重新读取画布状态再提交修改")
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return bridgedto.CanvasOpResponse{}, kernel.BadRequest("画布内容无法解析")
	}

	refResourceIDs := bridgesvc.ExtractReferencedResourceIDs(req.Ops)
	bindings := make(map[string]bridgesvc.ResourceBinding, len(refResourceIDs))
	for _, resID := range refResourceIDs {
		b, bErr := s.prepareCanvasResourceBinding(ctx, userID, resID)
		if bErr != nil {
			return bridgedto.CanvasOpResponse{}, bErr
		}
		bindings[resID] = b
	}

	docOps, applied, finalNodeCount, err := bridgesvc.BuildCanvasDocumentOperations(doc, req.Ops, bindings)
	if err != nil {
		return bridgedto.CanvasOpResponse{}, err
	}
	mutationID := strings.TrimSpace(req.MutationID)
	if mutationID == "" {
		mutationID = bridgesvc.NewPrefixedID("bridge_ops_")
	}
	rev := meta.Revision
	if len(docOps) > 0 {
		applyRes, applyErr := s.deps.CanvasDocs.ApplyCanvasOperations(userCtx, cid, canvassvc.CanvasOperationsRequest{
			MutationID:   mutationID,
			BaseRevision: meta.Revision,
			Operations:   docOps,
		})
		if applyErr != nil {
			return bridgedto.CanvasOpResponse{}, applyErr
		}
		rev = applyRes.Revision
		mutationID = applyRes.MutationID
	}
	title := strings.TrimSpace(meta.Title)
	if title == "" {
		title = cid
	}
	return bridgedto.CanvasOpResponse{
		CanvasID:   cid,
		MutationID: mutationID,
		Applied:    applied,
		Revision:   rev,
		Summary: bridgedto.CanvasOpSummary{
			ID:        cid,
			Title:     title,
			Revision:  rev,
			NodeCount: finalNodeCount,
			UpdatedAt: time.Now().UTC().Format(time.RFC3339),
		},
	}, nil
}

func (s *Service) prepareCanvasResourceBinding(ctx context.Context, userID, resourceID string) (bridgesvc.ResourceBinding, error) {
	if s.deps.StorageService == nil {
		return bridgesvc.ResourceBinding{}, kernel.NewBusinessError(kernel.ReasonUnavailable, "对象存储服务未初始化")
	}
	res, err := s.deps.StorageService.WithContext(ctx).GetReadyResource(userID, resourceID)
	if err != nil {
		return bridgesvc.ResourceBinding{}, err
	}
	assetID, err := s.ensureMediaAssetForCanvas(userID, res)
	if err != nil {
		return bridgesvc.ResourceBinding{}, err
	}
	return bridgesvc.ResourceBinding{
		ResourceID: res.ID,
		AssetID:    assetID,
		Kind:       res.Kind,
		MimeType:   res.MimeType,
		SizeBytes:  res.Size,
		Width:      res.Width,
		Height:     res.Height,
		DurationMs: res.DurationMs,
	}, nil
}

func (s *Service) ensureMediaAssetForCanvas(userID string, res storagedto.Resource) (string, error) {
	kind := storagesvc.NormalizeResourceKind(res.Kind, res.MimeType)
	if kind != "image" && kind != "video" && kind != "audio" {
		extMime := mime.TypeByExtension(strings.ToLower(path.Ext(res.ObjectKey)))
		kind = storagesvc.NormalizeResourceKind("", extMime)
	}
	if kind != "image" && kind != "video" && kind != "audio" {
		kind = "image"
	}
	storageKey := "resource:" + res.ID
	contentURL := "/api/resources/" + res.ID + "/file"
	dataField := map[string]any{
		"storageKey": storageKey,
		"bytes":      res.Size,
		"mimeType":   res.MimeType,
	}
	coverURL := ""
	switch kind {
	case "image":
		w, h := res.Width, res.Height
		if w <= 0 {
			w = 1024
		}
		if h <= 0 {
			h = 1024
		}
		dataField["dataUrl"] = contentURL
		dataField["width"] = w
		dataField["height"] = h
		coverURL = contentURL
	case "video":
		dataField["url"] = contentURL
		dataField["width"] = max(res.Width, 0)
		dataField["height"] = max(res.Height, 0)
		if res.DurationMs > 0 {
			dataField["durationMs"] = res.DurationMs
		}
	case "audio":
		dataField["url"] = contentURL
		if res.DurationMs > 0 {
			dataField["durationMs"] = res.DurationMs
		}
	}
	title := strings.TrimSpace(path.Base(res.ObjectKey))
	if title == "" || title == "." || title == "/" {
		title = "Bridge 上传媒体"
	}
	raw, err := json.Marshal(map[string]any{
		"kind":     kind,
		"title":    bridgesvc.SanitizeText(title, 120, "Bridge 上传媒体"),
		"coverUrl": coverURL,
		"tags":     []string{"Bridge"},
		"category": "material",
		"source":   "本地连接",
		"status":   usersdto.AssetStatusConfirmed,
		"data":     dataField,
		"metadata": map[string]any{
			"resourceKey": storageKey,
			"source":      "mfn-bridge",
		},
	})
	if err != nil {
		return "", err
	}
	asset, err := s.deps.UsersApp.UpsertCurrentAssetJSON(usersdto.AuthUser(userprincipal.AuthUser{ID: userID, Role: usersdto.UserRoleUser}), "", raw)
	if err != nil {
		return "", err
	}
	if asset == nil {
		return "", nil
	}
	return asset.ID, nil
}

// DeviceListAssets 列出绑定账号素材库摘要。
func (s *Service) DeviceListAssets(ctx context.Context, dev bridgedto.AuthenticatedDevice, limit int) (bridgedto.AssetListResponse, error) {
	if err := s.requireActiveDevice(ctx, dev); err != nil {
		return bridgedto.AssetListResponse{}, err
	}
	return s.listAssetsForUser(ctx, dev.UserID, limit)
}

func (s *Service) listAssetsForUser(ctx context.Context, userID string, limit int) (bridgedto.AssetListResponse, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	if s.deps.AssetList == nil {
		return bridgedto.AssetListResponse{Assets: []bridgedto.AssetItemView{}}, nil
	}
	items, err := s.deps.AssetList.ListUserAssets(ctx, userID, limit)
	if err != nil {
		return bridgedto.AssetListResponse{}, err
	}
	if items == nil {
		items = []bridgedto.AssetItemView{}
	}
	return bridgedto.AssetListResponse{Assets: items}, nil
}

// DeviceGetTask 查询绑定账号的单个云端生成任务状态与结果。
func (s *Service) DeviceGetTask(ctx context.Context, dev bridgedto.AuthenticatedDevice, taskID string) (bridgedto.TaskView, error) {
	if err := s.requireActiveDevice(ctx, dev); err != nil {
		return bridgedto.TaskView{}, err
	}
	return s.getTaskForUser(ctx, dev.UserID, taskID)
}

func (s *Service) getTaskForUser(ctx context.Context, userID, taskID string) (bridgedto.TaskView, error) {
	res, err := s.deps.GenerationApp.WithContext(ctx).GetTask(ctx, userprincipal.Actor{ID: userID, Role: "user"}, strings.TrimSpace(taskID))
	if err != nil {
		return bridgedto.TaskView{}, err
	}
	if res == nil {
		return bridgedto.TaskView{}, kernel.NotFound("任务不存在或无权访问")
	}
	t := res.Task
	stage := t.MediaStage
	if stage == "" {
		stage = t.Stage
	}
	out := bridgedto.TaskView{
		ID:       t.ID,
		Type:     t.Type,
		Status:   string(t.Status),
		Stage:    stage,
		Progress: t.Progress,
		Error:    t.Error,
	}
	if strings.TrimSpace(t.ResultJSON) != "" {
		var parsed any
		if json.Unmarshal([]byte(t.ResultJSON), &parsed) == nil {
			out.Result = parsed
		}
	}
	return out, nil
}

// DeviceListResources 列出绑定账号已就绪的云端媒体资源。
func (s *Service) DeviceListResources(ctx context.Context, dev bridgedto.AuthenticatedDevice, kind string, limit int) (bridgedto.ResourceListResponse, error) {
	if err := s.requireActiveDevice(ctx, dev); err != nil {
		return bridgedto.ResourceListResponse{}, err
	}
	return s.listResourcesForUser(ctx, dev.UserID, kind, limit)
}

func (s *Service) listResourcesForUser(ctx context.Context, userID, kind string, limit int) (bridgedto.ResourceListResponse, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	rows, err := s.repo.WithContext(ctx).ListReadyResourcesForUser(userID, strings.TrimSpace(kind), limit)
	if err != nil {
		return bridgedto.ResourceListResponse{}, err
	}
	items := make([]bridgedto.ResourceItemView, 0, len(rows))
	for _, r := range rows {
		items = append(items, toResourceItemView(r))
	}
	return bridgedto.ResourceListResponse{Resources: items, Total: len(items)}, nil
}

// DeviceGetResource 查询单个云端媒体资源元数据。
func (s *Service) DeviceGetResource(ctx context.Context, dev bridgedto.AuthenticatedDevice, resourceID string) (bridgedto.ResourceItemView, error) {
	if err := s.requireActiveDevice(ctx, dev); err != nil {
		return bridgedto.ResourceItemView{}, err
	}
	return s.getResourceForUser(ctx, dev.UserID, resourceID)
}

func (s *Service) getResourceForUser(ctx context.Context, userID, resourceID string) (bridgedto.ResourceItemView, error) {
	if s.deps.StorageService == nil {
		return bridgedto.ResourceItemView{}, kernel.NewBusinessError(kernel.ReasonUnavailable, "对象存储服务未初始化")
	}
	r, err := s.deps.StorageService.WithContext(ctx).GetReadyResource(userID, strings.TrimSpace(resourceID))
	if err != nil {
		return bridgedto.ResourceItemView{}, err
	}
	return toResourceItemView(r), nil
}

// DeviceOpenResource 打开单个云端媒体资源数据流以供 CLI 下载。
func (s *Service) DeviceOpenResource(ctx context.Context, dev bridgedto.AuthenticatedDevice, resourceID string) (bridgedto.ResourceItemView, io.ReadCloser, error) {
	if err := s.requireActiveDevice(ctx, dev); err != nil {
		return bridgedto.ResourceItemView{}, nil, err
	}
	if s.deps.StorageService == nil {
		return bridgedto.ResourceItemView{}, nil, kernel.NewBusinessError(kernel.ReasonUnavailable, "对象存储服务未初始化")
	}
	r, err := s.deps.StorageService.WithContext(ctx).GetReadyResource(dev.UserID, strings.TrimSpace(resourceID))
	if err != nil {
		return bridgedto.ResourceItemView{}, nil, err
	}
	stream, err := s.deps.StorageService.WithContext(ctx).OpenResourceFileContext(ctx, r, "", "")
	if err != nil {
		return bridgedto.ResourceItemView{}, nil, err
	}
	return toResourceItemView(r), stream.Body, nil
}

// DeviceUploadResource 将本机 multipart 文件经 storage 模块上传至云端资源库。
func (s *Service) DeviceUploadResource(ctx context.Context, dev bridgedto.AuthenticatedDevice, header *multipart.FileHeader) (bridgedto.ResourceItemView, error) {
	if err := s.requireActiveDevice(ctx, dev); err != nil {
		return bridgedto.ResourceItemView{}, err
	}
	if s.deps.StorageService == nil {
		return bridgedto.ResourceItemView{}, kernel.NewBusinessError(kernel.ReasonUnavailable, "对象存储服务未初始化")
	}
	if header == nil || header.Size <= 0 {
		return bridgedto.ResourceItemView{}, kernel.BadRequest("缺少有效上传文件")
	}
	mt := strings.TrimSpace(strings.Split(header.Header.Get("Content-Type"), ";")[0])
	if mt == "" || strings.EqualFold(mt, "application/octet-stream") {
		if inferred := mime.TypeByExtension(strings.ToLower(filepath.Ext(header.Filename))); inferred != "" {
			mt = strings.TrimSpace(strings.Split(inferred, ";")[0])
		}
	}
	if mt == "" {
		mt = "application/octet-stream"
	}
	var width, height int
	if strings.HasPrefix(strings.ToLower(mt), "image/") {
		if f, err := header.Open(); err == nil {
			if cfg, _, decErr := image.DecodeConfig(io.LimitReader(f, 4<<20)); decErr == nil {
				width, height = cfg.Width, cfg.Height
			}
			_ = f.Close()
		}
	}
	src, err := header.Open()
	if err != nil {
		return bridgedto.ResourceItemView{}, err
	}
	defer src.Close()

	uploadCtx := withDeviceUserContext(ctx, dev.UserID)
	uploaded, err := s.deps.StorageService.WithContext(uploadCtx).UploadStorageObjectFromReader(
		uploadCtx,
		header.Filename,
		mt,
		header.Size,
		src,
		storagesvc.UploadMediaMeta{Width: width, Height: height},
	)
	if err != nil {
		return bridgedto.ResourceItemView{}, err
	}
	res, err := s.deps.StorageService.WithContext(ctx).GetReadyResource(dev.UserID, uploaded.ID)
	if err != nil {
		return bridgedto.ResourceItemView{
			ID:        uploaded.ID,
			Kind:      storagesvc.NormalizeResourceKind("", uploaded.MimeType),
			Filename:  bridgesvc.SanitizeArtifactFilename(header.Filename),
			MimeType:  uploaded.MimeType,
			SizeBytes: uploaded.Bytes,
			Width:     uploaded.Width,
			Height:    uploaded.Height,
			Status:    string(storagedto.ResourceStatusReady),
			CreatedAt: time.Now().UTC().Format(time.RFC3339),
		}, nil
	}
	return toResourceItemView(res), nil
}

func toResourceItemView(r storagedto.Resource) bridgedto.ResourceItemView {
	filename := strings.TrimSpace(path.Base(strings.TrimSpace(r.ObjectKey)))
	if filename == "" || filename == "." || filename == "/" {
		filename = r.ID
	}
	return bridgedto.ResourceItemView{
		ID:         r.ID,
		Kind:       r.Kind,
		Filename:   filename,
		ObjectKey:  r.ObjectKey,
		MimeType:   r.MimeType,
		SizeBytes:  r.Size,
		Width:      r.Width,
		Height:     r.Height,
		DurationMs: r.DurationMs,
		Status:     string(r.Status),
		CreatedAt:  r.CreatedAt.UTC().Format(time.RFC3339),
	}
}
