package application

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	bridgedto "mfncanvas/internal/modules/bridge/dto"
	bridgemodel "mfncanvas/internal/modules/bridge/model"
	bridgesvc "mfncanvas/internal/modules/bridge/service"
	storagesvc "mfncanvas/internal/modules/storage/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/userprincipal"
)

func resolveArtifactPublicOrigin(publicOrigin string) string {
	origin := strings.TrimRight(strings.TrimSpace(publicOrigin), "/")
	if origin == "" {
		origin = strings.TrimRight(strings.TrimSpace(config.Cfg.PublicBaseURL), "/")
	}
	return origin
}

// CreateArtifactUploadIntent 为配对设备预留 15 分钟有效期的 mbup_ 产物上传槽位。
func (s *Service) CreateArtifactUploadIntent(
	ctx context.Context,
	userID string,
	req bridgedto.ArtifactUploadIntentRequest,
	publicOrigin string,
) (bridgedto.ArtifactView, bridgedto.ArtifactRef, error) {
	if err := s.requireLocalBridgeEnabled(ctx); err != nil {
		return bridgedto.ArtifactView{}, bridgedto.ArtifactRef{}, err
	}
	safeName := bridgesvc.SanitizeArtifactFilename(req.Filename)
	id := bridgesvc.NewPrefixedID(bridgedto.IDPrefixArtifact)
	rawToken, err := bridgesvc.GenerateOpaqueToken(bridgedto.TokenPrefixArtifactUpload, 24)
	if err != nil {
		return bridgedto.ArtifactView{}, bridgedto.ArtifactRef{}, err
	}
	now := time.Now().UTC()
	exp := now.Add(bridgedto.ArtifactTokenTTL)
	row := &bridgemodel.BridgeArtifact{
		ID:             id,
		UserID:         userID,
		SourceDeviceID: strings.TrimSpace(req.DeviceID),
		JobID:          strings.TrimSpace(req.JobID),
		Filename:       safeName,
		MimeType:       strings.TrimSpace(req.MimeType),
		StorageKey:     path.Join("bridge-artifacts", userID, id),
		Status:         "pending_upload",
		UploadHash:     bridgesvc.HashToken(rawToken),
		UploadExpires:  &exp,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := s.repo.WithContext(ctx).CreateArtifact(row); err != nil {
		return bridgedto.ArtifactView{}, bridgedto.ArtifactRef{}, err
	}
	origin := resolveArtifactPublicOrigin(publicOrigin)
	uploadURL := fmt.Sprintf("%s/api/bridge/v1/artifacts/%s/upload?token=%s",
		origin, url.PathEscape(id), url.QueryEscape(rawToken))
	return buildArtifactView(row), bridgedto.ArtifactRef{
		ArtifactID: id,
		Filename:   safeName,
		MimeType:   row.MimeType,
		UploadURL:  uploadURL,
	}, nil
}

// UploadArtifactByToken 校验短时效 mbup_ 令牌与可选 SHA-256，
// 将产物 100% 通过 storage 模块落入 server_s3 / 权威存储并在同事务登记 bridge_artifact 资源引用。
func (s *Service) UploadArtifactByToken(
	ctx context.Context,
	artifactID, rawToken string,
	body io.Reader,
	expectedSHA256, contentType string,
) (bridgedto.ArtifactView, error) {
	if err := s.requireLocalBridgeEnabled(ctx); err != nil {
		return bridgedto.ArtifactView{}, err
	}
	if err := s.checkWritable(ctx); err != nil {
		return bridgedto.ArtifactView{}, err
	}
	if s.deps.StorageService == nil {
		return bridgedto.ArtifactView{}, kernel.NewBusinessError(kernel.ReasonUnavailable, "对象存储服务未初始化")
	}
	trimmedToken := strings.TrimSpace(rawToken)
	if !strings.HasPrefix(trimmedToken, bridgedto.TokenPrefixArtifactUpload) {
		return bridgedto.ArtifactView{}, kernel.Forbidden("上传令牌无效")
	}
	repo := s.repo.WithContext(ctx)
	row, err := repo.ArtifactByID(strings.TrimSpace(artifactID))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return bridgedto.ArtifactView{}, kernel.NotFound("产物槽位不存在")
	}
	if err != nil {
		return bridgedto.ArtifactView{}, err
	}
	if row.Status == "deleted" {
		return bridgedto.ArtifactView{}, kernel.NotFound("产物已删除")
	}
	now := time.Now().UTC()
	if row.UploadExpires == nil || now.After(*row.UploadExpires) {
		return bridgedto.ArtifactView{}, kernel.Forbidden("上传令牌已过期")
	}
	incomingHash := bridgesvc.HashToken(trimmedToken)
	if row.UploadHash == "" || subtle.ConstantTimeCompare([]byte(incomingHash), []byte(row.UploadHash)) != 1 {
		return bridgedto.ArtifactView{}, kernel.Forbidden("上传令牌无效")
	}
	if srcDevID := strings.TrimSpace(row.SourceDeviceID); srcDevID != "" {
		dev, devErr := repo.DeviceByID(srcDevID)
		if errors.Is(devErr, gorm.ErrRecordNotFound) || (devErr == nil && (dev == nil || dev.Status != bridgedto.DeviceStatusActive)) {
			return bridgedto.ArtifactView{}, kernel.Forbidden("上传来源设备已撤销或无效")
		}
		if devErr != nil {
			return bridgedto.ArtifactView{}, devErr
		}
	}
	claimed, claimErr := repo.ClaimArtifactUploadCAS(row.ID, row.UploadHash, now)
	if claimErr != nil {
		return bridgedto.ArtifactView{}, claimErr
	}
	if !claimed {
		return bridgedto.ArtifactView{}, kernel.Conflict("产物正在上传或已完成，请勿重复提交")
	}
	uploadSucceeded := false
	defer func() {
		if !uploadSucceeded {
			_ = repo.RevertArtifactUploading(row.ID, time.Now().UTC())
		}
	}()

	tmpDir := config.DataPath("upload-tmp")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return bridgedto.ArtifactView{}, err
	}
	tmpFile, err := os.CreateTemp(tmpDir, "bridge-artifact-*.part")
	if err != nil {
		return bridgedto.ArtifactView{}, err
	}
	tmpPath := tmpFile.Name()
	defer func() { _ = os.Remove(tmpPath) }()

	hasher := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(tmpFile, hasher), io.LimitReader(body, bridgedto.MaxArtifactBytes+1))
	closeErr := tmpFile.Close()
	if copyErr != nil {
		return bridgedto.ArtifactView{}, copyErr
	}
	if closeErr != nil {
		return bridgedto.ArtifactView{}, closeErr
	}
	if written <= 0 {
		return bridgedto.ArtifactView{}, kernel.BadRequest("上传产物内容不能为空")
	}
	if written > bridgedto.MaxArtifactBytes {
		return bridgedto.ArtifactView{}, kernel.NewBusinessError(kernel.ReasonUploadFileTooLarge, "产物文件超过 256MB 上限")
	}
	sumHex := hex.EncodeToString(hasher.Sum(nil))
	if exp := strings.ToLower(strings.TrimSpace(expectedSHA256)); exp != "" && exp != sumHex {
		return bridgedto.ArtifactView{}, kernel.BadRequest("产物 SHA-256 校验失败")
	}

	mt := strings.TrimSpace(strings.Split(contentType, ";")[0])
	if mt == "" {
		mt = row.MimeType
	}
	if mt == "" {
		mt = mime.TypeByExtension(filepath.Ext(row.Filename))
	}
	if mt == "" {
		mt = "application/octet-stream"
	}
	width, height := 0, 0
	if strings.HasPrefix(strings.ToLower(mt), "image/") {
		width, height = storagesvc.ImageDimensionsFromFile(tmpPath)
	}

	readerFile, err := os.Open(tmpPath)
	if err != nil {
		return bridgedto.ArtifactView{}, err
	}
	defer readerFile.Close()

	actor := usersdto.AuthUser(userprincipal.AuthUser{ID: row.UserID, Role: usersdto.UserRoleUser})
	uploadCtx := storagesvc.WithIdempotencyKey(userssvc.WithUser(ctx, actor), "bridge-artifact:"+row.ID)
	uploaded, err := s.deps.StorageService.WithContext(uploadCtx).UploadStorageObjectFromReader(
		uploadCtx,
		row.Filename,
		mt,
		written,
		readerFile,
		storagesvc.UploadMediaMeta{Width: width, Height: height},
	)
	if err != nil {
		return bridgedto.ArtifactView{}, err
	}

	now = time.Now().UTC()
	var updated *bridgemodel.BridgeArtifact
	var staleDeleted bool
	bindFn := func() error {
		var bindErr error
		updated, staleDeleted, bindErr = repo.CompleteArtifactUpload(
			row.ID,
			uploaded.ID,
			uploaded.StorageKey,
			uploaded.MimeType,
			sumHex,
			uploaded.Bytes,
			now,
		)
		return bindErr
	}
	if s.deps.StorageRuntime != nil {
		err = s.deps.StorageRuntime.WithQuota(row.UserID, bindFn)
	} else {
		err = bindFn()
	}
	if err != nil {
		_, _ = s.deps.StorageService.ReleaseUnreferencedResource(ctx, row.UserID, uploaded.ID)
		return bridgedto.ArtifactView{}, err
	}
	if staleDeleted {
		_, _ = s.deps.StorageService.ReleaseUnreferencedResource(ctx, row.UserID, uploaded.ID)
		return bridgedto.ArtifactView{}, kernel.NotFound("产物已删除")
	}
	uploadSucceeded = true
	return buildArtifactView(updated), nil
}

// BuildArtifactDownloadRef 为已就绪产物签发无状态 HMAC-SHA256 短时效下载凭证（受 localBridgeEnabled 门禁保护）。
func (s *Service) BuildArtifactDownloadRef(
	ctx context.Context,
	userID, artifactID, targetDeviceID, publicOrigin string,
) (bridgedto.ArtifactRef, error) {
	if err := s.requireLocalBridgeEnabled(ctx); err != nil {
		return bridgedto.ArtifactRef{}, err
	}
	row, err := s.repo.WithContext(ctx).ArtifactForUser(userID, strings.TrimSpace(artifactID))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return bridgedto.ArtifactRef{}, kernel.NotFound("跨设备产物不存在")
	}
	if err != nil {
		return bridgedto.ArtifactRef{}, err
	}
	if row.Status != "ready" || strings.TrimSpace(row.ResourceID) == "" {
		return bridgedto.ArtifactRef{}, kernel.Conflict("产物尚未上传完成")
	}
	hmacKey, err := bridgesvc.DeriveArtifactHMACKey(config.Cfg.DataEncryptKey, config.Cfg.JWTSecret)
	if err != nil {
		return bridgedto.ArtifactRef{}, err
	}
	exp := time.Now().UTC().Add(bridgedto.ArtifactTokenTTL).Unix()
	target := strings.TrimSpace(targetDeviceID)
	sig, err := bridgesvc.SignArtifactDownload(hmacKey, row.ID, target, exp)
	if err != nil {
		return bridgedto.ArtifactRef{}, err
	}
	origin := resolveArtifactPublicOrigin(publicOrigin)
	dlURL := fmt.Sprintf("%s/api/bridge/v1/artifacts/%s/download?device=%s&exp=%d&sig=%s",
		origin, url.PathEscape(row.ID), url.QueryEscape(target), exp, url.QueryEscape(sig))
	return bridgedto.ArtifactRef{
		ArtifactID:  row.ID,
		Filename:    row.Filename,
		MimeType:    row.MimeType,
		SizeBytes:   row.SizeBytes,
		SHA256:      row.SHA256,
		DownloadURL: dlURL,
		ResourceID:  row.ResourceID,
	}, nil
}

// OpenArtifactForUser 为已登录 Web 用户打开本人产物的数据流（经 storage 模块流式读取）。
func (s *Service) OpenArtifactForUser(ctx context.Context, userID, artifactID string) (bridgedto.ArtifactView, io.ReadCloser, error) {
	if err := s.requireLocalBridgeEnabled(ctx); err != nil {
		return bridgedto.ArtifactView{}, nil, err
	}
	row, err := s.repo.WithContext(ctx).ArtifactForUser(userID, strings.TrimSpace(artifactID))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return bridgedto.ArtifactView{}, nil, kernel.NotFound("产物不存在")
	}
	if err != nil {
		return bridgedto.ArtifactView{}, nil, err
	}
	return s.openReadyArtifactStream(ctx, row)
}

// OpenArtifactBySignedDownload 校验无状态 HMAC 签名后为目标配对设备打开产物数据流。
func (s *Service) OpenArtifactBySignedDownload(ctx context.Context, artifactID, targetDeviceID, expRaw, sig string) (bridgedto.ArtifactView, io.ReadCloser, error) {
	if err := s.requireLocalBridgeEnabled(ctx); err != nil {
		return bridgedto.ArtifactView{}, nil, err
	}
	expUnix, err := strconv.ParseInt(strings.TrimSpace(expRaw), 10, 64)
	if err != nil {
		return bridgedto.ArtifactView{}, nil, kernel.Forbidden("下载链接参数无效")
	}
	hmacKey, err := bridgesvc.DeriveArtifactHMACKey(config.Cfg.DataEncryptKey, config.Cfg.JWTSecret)
	if err != nil {
		return bridgedto.ArtifactView{}, nil, err
	}
	now := time.Now().UTC()
	if err := bridgesvc.VerifyArtifactDownload(hmacKey, strings.TrimSpace(artifactID), strings.TrimSpace(targetDeviceID), sig, expUnix, now); err != nil {
		return bridgedto.ArtifactView{}, nil, err
	}
	row, err := s.repo.WithContext(ctx).ArtifactByID(strings.TrimSpace(artifactID))
	if err != nil || row == nil || row.Status != "ready" {
		return bridgedto.ArtifactView{}, nil, kernel.NotFound("产物不存在或未就绪")
	}
	return s.openReadyArtifactStream(ctx, row)
}

func (s *Service) openReadyArtifactStream(ctx context.Context, row *bridgemodel.BridgeArtifact) (bridgedto.ArtifactView, io.ReadCloser, error) {
	if s.deps.StorageService == nil {
		return bridgedto.ArtifactView{}, nil, kernel.NewBusinessError(kernel.ReasonUnavailable, "对象存储服务未初始化")
	}
	if row.Status != "ready" || strings.TrimSpace(row.ResourceID) == "" {
		return bridgedto.ArtifactView{}, nil, kernel.Conflict("产物尚未上传完成")
	}
	resource, err := s.deps.StorageService.WithContext(ctx).GetReadyResource(row.UserID, row.ResourceID)
	if err != nil {
		return bridgedto.ArtifactView{}, nil, err
	}
	stream, err := s.deps.StorageService.WithContext(ctx).OpenResourceFileContext(ctx, resource, "", "")
	if err != nil {
		return bridgedto.ArtifactView{}, nil, err
	}
	view := buildArtifactView(row)
	if view.MimeType == "" {
		view.MimeType = stream.MimeType
	}
	if view.SizeBytes <= 0 && stream.ContentLength > 0 {
		view.SizeBytes = stream.ContentLength
	}
	return view, stream.Body, nil
}

func buildArtifactView(row *bridgemodel.BridgeArtifact) bridgedto.ArtifactView {
	dl := ""
	if row.Status == "ready" {
		dl = "/api/bridge/artifacts/" + url.PathEscape(row.ID) + "/download"
	}
	return bridgedto.ArtifactView{
		ID:             row.ID,
		UserID:         row.UserID,
		SourceDeviceID: row.SourceDeviceID,
		JobID:          row.JobID,
		Filename:       row.Filename,
		MimeType:       row.MimeType,
		SizeBytes:      row.SizeBytes,
		SHA256:         row.SHA256,
		ResourceID:     row.ResourceID,
		Status:         row.Status,
		DownloadURL:    dl,
		CompletedAt:    row.CompletedAt,
		CreatedAt:      row.CreatedAt,
		UpdatedAt:      row.UpdatedAt,
	}
}
