package application

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	bridgedto "mfncanvas/internal/modules/bridge/dto"
	bridgemodel "mfncanvas/internal/modules/bridge/model"
	bridgerepo "mfncanvas/internal/modules/bridge/repository"
	bridgesvc "mfncanvas/internal/modules/bridge/service"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/kernel"
)

// refreshTokenGraceWindow 允许守护进程与兄弟 CLI/MCP 进程在并发刷新时使用前一把旧令牌返回 409 重试而不触发吊销。
const refreshTokenGraceWindow = 5 * time.Second

// LatestRelease 返回当前站点的 mfn-bridge 客户端安装包清单（配置由 bootstrap 从统一配置注入，受 localBridgeEnabled 门禁保护）。
func (s *Service) LatestRelease(ctx context.Context) (bridgedto.ReleaseManifest, error) {
	if err := s.requireLocalBridgeEnabled(ctx); err != nil {
		return bridgedto.ReleaseManifest{}, err
	}
	version := strings.TrimSpace(s.deps.BridgeVersion)
	if version == "" {
		version = bridgesvc.BridgeSkillVersion
	}
	baseURL := strings.TrimRight(strings.TrimSpace(s.deps.BridgeDownloadBaseURL), "/")
	downloadReady := baseURL != ""
	if baseURL == "" {
		baseURL = "https://releases.meifannao.cn/mfn-bridge/v" + version
	}
	unsignedNotice := ""
	if !s.deps.BridgeBinarySigned {
		unsignedNotice = "内测阶段安装包尚未配置商业代码签名，首次打开时 macOS Gatekeeper / Windows SmartScreen 可能提示确认，请核对 SHA256SUMS 后运行。"
	}
	return bridgedto.ReleaseManifest{
		Version:        version,
		BaseURL:        baseURL,
		InstallScript:  fmt.Sprintf("%s/install.sh", baseURL),
		WindowsScript:  fmt.Sprintf("%s/install.ps1", baseURL),
		ChecksumsURL:   fmt.Sprintf("%s/SHA256SUMS", baseURL),
		DownloadReady:  downloadReady,
		UnsignedNotice: unsignedNotice,
		Artifacts: []bridgedto.ReleaseArtifact{
			{
				Platform:  "windows",
				Arch:      "amd64",
				Label:     "Windows 安装包 (64 位)",
				Format:    "NSIS .exe",
				Filename:  fmt.Sprintf("Mfn-Bridge_%s_x64-setup.exe", version),
				URL:       fmt.Sprintf("%s/Mfn-Bridge_%s_x64-setup.exe", baseURL, version),
				SizeLabel: "约 18 MB",
			},
			{
				Platform:  "darwin",
				Arch:      "arm64",
				Label:     "macOS Apple 芯片 (M1–M4)",
				Format:    ".dmg",
				Filename:  fmt.Sprintf("Mfn-Bridge_%s_aarch64.dmg", version),
				URL:       fmt.Sprintf("%s/Mfn-Bridge_%s_aarch64.dmg", baseURL, version),
				SizeLabel: "约 16 MB",
			},
			{
				Platform:  "darwin",
				Arch:      "amd64",
				Label:     "macOS Intel 芯片",
				Format:    ".dmg",
				Filename:  fmt.Sprintf("Mfn-Bridge_%s_x64.dmg", version),
				URL:       fmt.Sprintf("%s/Mfn-Bridge_%s_x64.dmg", baseURL, version),
				SizeLabel: "约 17 MB",
			},
			{
				Platform:  "linux",
				Arch:      "amd64",
				Label:     "Linux 无头版 / GPU 算力机",
				Format:    ".tar.gz",
				Filename:  fmt.Sprintf("mfn-bridge_%s_linux_amd64.tar.gz", version),
				URL:       fmt.Sprintf("%s/mfn-bridge_%s_linux_amd64.tar.gz", baseURL, version),
				SizeLabel: "约 12 MB",
			},
		},
	}, nil
}

// CreateDeviceAuth 创建短时效浏览器 OAuth 授权会话（免 Cookie，支持可选纯 IP Loopback 回调与单 IP 10 分钟 20 次限流）。
func (s *Service) CreateDeviceAuth(ctx context.Context, req bridgedto.DeviceAuthRequest, remoteIP, serverOrigin string) (bridgedto.DeviceAuthResponse, error) {
	if err := s.requireLocalBridgeEnabled(ctx); err != nil {
		return bridgedto.DeviceAuthResponse{}, err
	}
	pub := strings.TrimSpace(req.PublicKey)
	thumb, err := bridgesvc.KeyThumbprint(pub)
	if err != nil {
		return bridgedto.DeviceAuthResponse{}, kernel.BadRequest("设备 Ed25519 公钥无效")
	}
	instanceID := bridgesvc.SanitizeText(req.DeviceInstanceID, 80, "")
	if len(instanceID) < 8 {
		return bridgedto.DeviceAuthResponse{}, kernel.BadRequest("设备实例标识无效")
	}
	callbackURL, callbackState, cbErr := bridgesvc.ValidateLoopbackCallback(req.CallbackURL, req.CallbackState)
	if cbErr != nil {
		return bridgedto.DeviceAuthResponse{}, cbErr
	}
	now := time.Now().UTC()
	ipHash := bridgesvc.HashRemoteIP(remoteIP)
	repo := s.repo.WithContext(ctx)
	recent, err := repo.CountRecentPairingsByIP(ipHash, now.Add(-bridgesvc.PairingRateWindow))
	if err != nil {
		return bridgedto.DeviceAuthResponse{}, err
	}
	if recent >= bridgesvc.PairingRateLimitPerWindow {
		return bridgedto.DeviceAuthResponse{}, kernel.NewBusinessError(kernel.ReasonRateLimited, "授权请求过于频繁，请稍后重试")
	}
	deviceCode, err := bridgesvc.GenerateOpaqueToken(bridgedto.TokenPrefixDeviceCode, 32)
	if err != nil {
		return bridgedto.DeviceAuthResponse{}, err
	}
	authorizeToken, err := bridgesvc.GenerateOpaqueToken(bridgedto.TokenPrefixAuthorize, 32)
	if err != nil {
		return bridgedto.DeviceAuthResponse{}, err
	}
	origin := strings.TrimRight(strings.TrimSpace(req.ServerInstance), "/")
	if origin == "" {
		origin = strings.TrimRight(strings.TrimSpace(serverOrigin), "/")
	}
	if origin == "" {
		origin = strings.TrimRight(strings.TrimSpace(config.Cfg.PublicBaseURL), "/")
	}
	session := &bridgemodel.BridgePairingSession{
		ID:                 bridgesvc.NewPrefixedID(bridgedto.IDPrefixPairing),
		DeviceCodeHash:     bridgesvc.HashToken(deviceCode),
		AuthorizeTokenHash: bridgesvc.HashToken(authorizeToken),
		DeviceInstanceID:   instanceID,
		DeviceName:         bridgesvc.SanitizeText(req.DeviceName, 120, "我的电脑"),
		Platform:           bridgesvc.SanitizeText(strings.ToLower(req.Platform), 32, "unknown"),
		Arch:               bridgesvc.SanitizeText(strings.ToLower(req.Arch), 32, "unknown"),
		ClientVersion:      bridgesvc.SanitizeText(req.ClientVersion, 32, "0.1.0"),
		PublicKey:          pub,
		KeyThumbprint:      thumb,
		ServerInstance:     origin,
		CallbackURL:        callbackURL,
		CallbackState:      callbackState,
		RemoteIPHash:       ipHash,
		ExpiresAt:          now.Add(bridgedto.PairingSessionTTL),
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := repo.CreatePairingSession(session); err != nil {
		return bridgedto.DeviceAuthResponse{}, err
	}
	authorizeURL := "/bridge/authorize?token=" + authorizeToken
	if origin != "" {
		authorizeURL = origin + authorizeURL
	}
	return bridgedto.DeviceAuthResponse{
		DeviceCode:    deviceCode,
		AuthorizeURL:  authorizeURL,
		ExpiresIn:     int(bridgedto.PairingSessionTTL.Seconds()),
		Interval:      3,
		KeyThumbprint: thumb,
	}, nil
}

// PreviewPairing 供 Web 已登录用户在独立授权页按高熵一次性授权令牌预览待绑定设备信息与公钥指纹。
func (s *Service) PreviewPairing(ctx context.Context, userID, rawToken string) (bridgedto.PairingPreview, error) {
	if err := s.requireLocalBridgeEnabled(ctx); err != nil {
		return bridgedto.PairingPreview{}, err
	}
	if strings.TrimSpace(userID) == "" {
		return bridgedto.PairingPreview{}, kernel.Unauthorized("请先登录账号")
	}
	token, err := bridgesvc.ValidateAuthorizeToken(rawToken)
	if err != nil {
		return bridgedto.PairingPreview{}, err
	}
	session, err := s.repo.WithContext(ctx).PairingByAuthorizeTokenHash(bridgesvc.HashToken(token))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return bridgedto.PairingPreview{}, kernel.NotFound("授权请求不存在或已失效，请从客户端重新发起连接")
	}
	if err != nil {
		return bridgedto.PairingPreview{}, err
	}
	status := "pending"
	now := time.Now().UTC()
	switch {
	case session.ConsumedAt != nil:
		status = "consumed"
	case session.DeniedAt != nil:
		status = "denied"
	case session.ApprovedAt != nil:
		status = "approved"
	case !now.Before(session.ExpiresAt):
		status = "expired"
	}
	return bridgedto.PairingPreview{
		DeviceName:     session.DeviceName,
		Platform:       session.Platform,
		Arch:           session.Arch,
		ClientVersion:  session.ClientVersion,
		KeyThumbprint:  session.KeyThumbprint,
		ServerInstance: session.ServerInstance,
		Status:         status,
		HasCallback:    session.CallbackURL != "",
		ExpiresAt:      session.ExpiresAt,
	}, nil
}

// DecidePairing 在单个事务内加锁处理用户在独立授权页的批准（approve）或拒绝（deny）决定；
// 若会话登记了纯 IP Loopback 回调地址，则签发一次性短时效 authCode 并返回权威回调重定向地址。
func (s *Service) DecidePairing(ctx context.Context, userID string, req bridgedto.PairingDecisionRequest) (bridgedto.PairingPreview, error) {
	if err := s.requireLocalBridgeEnabled(ctx); err != nil {
		return bridgedto.PairingPreview{}, err
	}
	if strings.TrimSpace(userID) == "" {
		return bridgedto.PairingPreview{}, kernel.Unauthorized("请先登录账号")
	}
	token, err := bridgesvc.ValidateAuthorizeToken(req.Token)
	if err != nil {
		return bridgedto.PairingPreview{}, err
	}
	decision := strings.ToLower(strings.TrimSpace(req.Decision))
	if decision != "approve" && decision != "deny" {
		return bridgedto.PairingPreview{}, kernel.BadRequest("decision 必须为 approve 或 deny")
	}
	now := time.Now().UTC()
	var updated *bridgemodel.BridgePairingSession
	var callbackRedirectURL string
	err = s.repo.Transaction(ctx, func(tx *bridgerepo.Store) error {
		session, err := tx.PairingByAuthorizeTokenHashForUpdate(bridgesvc.HashToken(token))
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return kernel.NotFound("授权请求不存在或已失效")
		}
		if err != nil {
			return err
		}
		if session.ConsumedAt != nil || session.ApprovedAt != nil || session.DeniedAt != nil {
			return kernel.Conflict("该授权请求已处理，请勿重复提交")
		}
		if !now.Before(session.ExpiresAt) {
			return kernel.Conflict("授权链接已过期，请在客户端重新发起绑定")
		}
		if decision == "deny" {
			session.UserID = userID
			session.DeniedAt = &now
			session.UpdatedAt = now
			if err := tx.SavePairingSession(session); err != nil {
				return err
			}
			updated = session
			callbackRedirectURL = bridgesvc.BuildLoopbackRedirectURL(session.CallbackURL, session.CallbackState, "", "access_denied")
			return nil
		}
		finalName := session.DeviceName
		existing, findErr := tx.DeviceByUserAndInstanceForUpdate(userID, session.DeviceInstanceID)
		switch {
		case findErr == nil:
			existing.PublicKey = session.PublicKey
			existing.KeyThumbprint = session.KeyThumbprint
			existing.Name = finalName
			existing.Platform = session.Platform
			existing.Arch = session.Arch
			existing.ClientVersion = session.ClientVersion
			existing.ProtocolVersion = bridgedto.ControlProtocolVersion
			existing.Status = bridgedto.DeviceStatusActive
			existing.Paused = false
			existing.RevokedAt = nil
			existing.RevokeReason = ""
			existing.UpdatedAt = now
			if err := tx.SaveDevice(existing); err != nil {
				return err
			}
			session.ApprovedDeviceID = existing.ID
		case errors.Is(findErr, gorm.ErrRecordNotFound):
			dev := &bridgemodel.BridgeDevice{
				ID:               bridgesvc.NewPrefixedID(bridgedto.IDPrefixDevice),
				UserID:           userID,
				DeviceInstanceID: session.DeviceInstanceID,
				KeyThumbprint:    session.KeyThumbprint,
				PublicKey:        session.PublicKey,
				Name:             finalName,
				Platform:         session.Platform,
				Arch:             session.Arch,
				ClientVersion:    session.ClientVersion,
				ProtocolVersion:  bridgedto.ControlProtocolVersion,
				Status:           bridgedto.DeviceStatusActive,
				MaxConcurrency:   2,
				CreatedAt:        now,
				UpdatedAt:        now,
			}
			if err := tx.CreateDevice(dev); err != nil {
				return err
			}
			session.ApprovedDeviceID = dev.ID
		default:
			return findErr
		}
		if session.CallbackURL != "" {
			authCode, codeErr := bridgesvc.GenerateOpaqueToken(bridgedto.TokenPrefixAuthCode, 24)
			if codeErr != nil {
				return codeErr
			}
			codeExp := now.Add(bridgedto.AuthCodeTTL)
			session.AuthCodeHash = bridgesvc.HashToken(authCode)
			session.AuthCodeExpiresAt = &codeExp
			callbackRedirectURL = bridgesvc.BuildLoopbackRedirectURL(session.CallbackURL, session.CallbackState, authCode, "")
		}
		session.UserID = userID
		session.DeviceName = finalName
		session.ApprovedAt = &now
		session.UpdatedAt = now
		if err := tx.SavePairingSession(session); err != nil {
			return err
		}
		updated = session
		return nil
	})
	if err != nil {
		return bridgedto.PairingPreview{}, err
	}
	status := "denied"
	if decision == "approve" {
		status = "approved"
	}
	return bridgedto.PairingPreview{
		DeviceName:          updated.DeviceName,
		Platform:            updated.Platform,
		Arch:                updated.Arch,
		ClientVersion:       updated.ClientVersion,
		KeyThumbprint:       updated.KeyThumbprint,
		ServerInstance:      updated.ServerInstance,
		Status:              status,
		HasCallback:         updated.CallbackURL != "",
		CallbackRedirectURL: callbackRedirectURL,
		ExpiresAt:           updated.ExpiresAt,
	}, nil
}

// ExchangeDeviceToken 校验客户端 Ed25519 配对签名并兑换首对 mfba_ 访问令牌（24h）与 mfbr_ 刷新令牌（30d）。
func (s *Service) ExchangeDeviceToken(ctx context.Context, req bridgedto.TokenExchangeRequest) (bridgedto.TokenResponse, error) {
	if err := s.requireLocalBridgeEnabled(ctx); err != nil {
		return bridgedto.TokenResponse{}, err
	}
	if strings.TrimSpace(req.DeviceCode) == "" || strings.TrimSpace(req.PublicKey) == "" || strings.TrimSpace(req.Signature) == "" {
		return bridgedto.TokenResponse{}, kernel.BadRequest("缺少设备码或签名证明")
	}
	now := time.Now().UTC()
	if !bridgesvc.ValidateProofTimestamp(req.Timestamp, now) {
		return bridgedto.TokenResponse{}, kernel.Unauthorized("设备签名时间戳已过期，请校准系统时钟")
	}
	var resp bridgedto.TokenResponse
	var approvedUserID string
	err := s.repo.Transaction(ctx, func(tx *bridgerepo.Store) error {
		session, err := tx.PairingByDeviceCodeHashForUpdate(bridgesvc.HashToken(strings.TrimSpace(req.DeviceCode)))
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return kernel.NotFound("配对会话不存在")
		}
		if err != nil {
			return err
		}
		if session.PublicKey != strings.TrimSpace(req.PublicKey) {
			return kernel.Unauthorized("设备公钥与配对请求不一致")
		}
		msg := bridgesvc.PairingExchangeMessage(strings.TrimSpace(req.DeviceCode), session.ServerInstance, req.Timestamp)
		if err := bridgesvc.VerifySignature(session.PublicKey, msg, req.Signature); err != nil {
			return kernel.Unauthorized("设备签名校验失败")
		}
		if session.ConsumedAt != nil {
			return kernel.Conflict("配对码已被兑换，请重新发起绑定")
		}
		if session.DeniedAt != nil {
			resp = bridgedto.TokenResponse{Status: "denied"}
			return nil
		}
		if !now.Before(session.ExpiresAt) {
			resp = bridgedto.TokenResponse{Status: "expired"}
			return nil
		}
		if session.ApprovedAt == nil || session.ApprovedDeviceID == "" {
			resp = bridgedto.TokenResponse{Status: "pending"}
			return nil
		}
		// 若客户端经本机 Loopback 回调携带一次性 authCode，强校验其哈希与有效期并在消费后立即清零。
		if rawCode := strings.TrimSpace(req.AuthCode); rawCode != "" {
			if session.AuthCodeHash == "" || (session.AuthCodeExpiresAt != nil && !now.Before(*session.AuthCodeExpiresAt)) {
				return kernel.Unauthorized("一次性授权回调码已过期，请重新发起授权")
			}
			gotHash := bridgesvc.HashToken(rawCode)
			if subtle.ConstantTimeCompare([]byte(gotHash), []byte(session.AuthCodeHash)) != 1 {
				return kernel.Unauthorized("一次性授权回调码无效")
			}
		}
		accessToken, err := bridgesvc.GenerateOpaqueToken(bridgedto.TokenPrefixAccess, 32)
		if err != nil {
			return err
		}
		refreshToken, err := bridgesvc.GenerateOpaqueToken(bridgedto.TokenPrefixRefresh, 32)
		if err != nil {
			return err
		}
		accessExp := now.Add(bridgedto.AccessTokenTTL)
		refreshExp := now.Add(bridgedto.RefreshTokenTTL)
		if err := tx.UpdateDeviceFields(session.ApprovedDeviceID, map[string]any{
			"access_token_hash":        bridgesvc.HashToken(accessToken),
			"access_token_expires_at":  accessExp,
			"refresh_token_hash":       bridgesvc.HashToken(refreshToken),
			"prev_refresh_token_hash":  "",
			"refresh_token_expires_at": refreshExp,
			"refresh_rotated_at":       now,
			"updated_at":               now,
		}); err != nil {
			return err
		}
		session.AuthCodeHash = ""
		session.ConsumedAt = &now
		session.UpdatedAt = now
		if err := tx.SavePairingSession(session); err != nil {
			return err
		}
		devName := session.DeviceName
		if dev, devErr := tx.DeviceByID(session.ApprovedDeviceID); devErr == nil && dev != nil {
			devName = dev.Name
		}
		approvedUserID = session.UserID
		resp = bridgedto.TokenResponse{
			Status:       "approved",
			DeviceID:     session.ApprovedDeviceID,
			DeviceName:   devName,
			AccessToken:  accessToken,
			RefreshToken: refreshToken,
			ExpiresIn:    int(bridgedto.AccessTokenTTL.Seconds()),
			UserID:       session.UserID,
			ServerOrigin: session.ServerInstance,
		}
		return nil
	})
	if err != nil {
		return bridgedto.TokenResponse{}, err
	}
	if approvedUserID != "" {
		if u, ok := s.lookupUserSummary(ctx, approvedUserID); ok {
			resp.Username = u.Username
			resp.UserDisplayName = u.DisplayName
		}
	}
	return resp, nil
}

// RefreshDeviceToken 校验 Ed25519 刷新签名并轮换双令牌；
// 正常旋转时将旧令牌哈希留存至 prev_refresh_token_hash：
// 1. 若收到前一把旧令牌且处于 5 秒并发窄窗内，返回 409 refresh_token_rotated_retry 提示客户端重读本地密钥库，绝不吊销设备；
// 2. 若超出 5 秒窄窗或不匹配前值，则视为刷新令牌重放，同事务吊销设备、收敛该设备在途任务并广播踢线。
func (s *Service) RefreshDeviceToken(ctx context.Context, req bridgedto.TokenRefreshRequest) (bridgedto.TokenResponse, error) {
	if err := s.requireLocalBridgeEnabled(ctx); err != nil {
		return bridgedto.TokenResponse{}, err
	}
	now := time.Now().UTC()
	if !bridgesvc.ValidateProofTimestamp(req.Timestamp, now) {
		return bridgedto.TokenResponse{}, kernel.Unauthorized("设备签名时间戳已过期")
	}
	rawRefresh := strings.TrimSpace(req.RefreshToken)
	if !strings.HasPrefix(rawRefresh, bridgedto.TokenPrefixRefresh) {
		return bridgedto.TokenResponse{}, kernel.Unauthorized("刷新令牌格式无效")
	}
	tokenHash := bridgesvc.HashToken(rawRefresh)
	var resp bridgedto.TokenResponse
	var revokedDeviceID string
	var authErr error

	err := s.repo.Transaction(ctx, func(tx *bridgerepo.Store) error {
		dev, err := tx.DeviceByIDForUpdate(strings.TrimSpace(req.DeviceID))
		if err != nil {
			authErr = kernel.Unauthorized("设备凭证无效")
			return nil
		}
		if dev.Status != bridgedto.DeviceStatusActive {
			authErr = kernel.Unauthorized("设备已被撤销，请重新绑定")
			return nil
		}
		msg := bridgesvc.TokenRefreshMessage(dev.ID, tokenHash, req.Timestamp)
		if err := bridgesvc.VerifySignature(dev.PublicKey, msg, req.Signature); err != nil {
			authErr = kernel.Unauthorized("设备签名校验失败")
			return nil
		}
		matchesCurrent := dev.RefreshTokenHash != "" &&
			subtle.ConstantTimeCompare([]byte(dev.RefreshTokenHash), []byte(tokenHash)) == 1
		if !matchesCurrent {
			// 并发刷新 5 秒窄宽限窗：常用于本机守护进程与短命 CLI/MCP 进程同时触达刷新，避免误吊销。
			matchesPrev := dev.PrevRefreshTokenHash != "" &&
				subtle.ConstantTimeCompare([]byte(dev.PrevRefreshTokenHash), []byte(tokenHash)) == 1
			if matchesPrev && dev.RefreshRotatedAt != nil && now.Sub(*dev.RefreshRotatedAt) <= refreshTokenGraceWindow {
				authErr = kernel.Conflict("refresh_token_rotated_retry")
				return nil
			}
			// 关键安全边界：提交吊销事务并在同事务内收敛该设备全部在途任务，永久熔断被盗或被重放的设备凭证。
			if err := tx.UpdateDeviceFields(dev.ID, map[string]any{
				"status":                  bridgedto.DeviceStatusRevoked,
				"revoked_at":              now,
				"revoke_reason":           "refresh_token_reuse",
				"access_token_hash":       "",
				"refresh_token_hash":      "",
				"prev_refresh_token_hash": "",
				"connection_epoch":        dev.ConnectionEpoch + 1,
				"updated_at":              now,
			}); err != nil {
				return err
			}
			if err := settleDeviceJobsOnRevokeTx(tx, dev.ID, "refresh_token_reuse", now); err != nil {
				return err
			}
			revokedDeviceID = dev.ID
			authErr = kernel.Unauthorized("检测到刷新令牌异常复用，设备已安全撤销，请重新绑定")
			return nil
		}
		if dev.RefreshTokenExpiresAt != nil && now.After(*dev.RefreshTokenExpiresAt) {
			authErr = kernel.Unauthorized("刷新令牌已过期，请重新绑定")
			return nil
		}
		accessToken, err := bridgesvc.GenerateOpaqueToken(bridgedto.TokenPrefixAccess, 32)
		if err != nil {
			return err
		}
		refreshToken, err := bridgesvc.GenerateOpaqueToken(bridgedto.TokenPrefixRefresh, 32)
		if err != nil {
			return err
		}
		accessExp := now.Add(bridgedto.AccessTokenTTL)
		refreshExp := now.Add(bridgedto.RefreshTokenTTL)
		if err := tx.UpdateDeviceFields(dev.ID, map[string]any{
			"access_token_hash":        bridgesvc.HashToken(accessToken),
			"access_token_expires_at":  accessExp,
			"refresh_token_hash":       bridgesvc.HashToken(refreshToken),
			"prev_refresh_token_hash":  dev.RefreshTokenHash,
			"refresh_token_expires_at": refreshExp,
			"refresh_rotated_at":       now,
			"updated_at":               now,
		}); err != nil {
			return err
		}
		resp = bridgedto.TokenResponse{
			Status:       "refreshed",
			DeviceID:     dev.ID,
			AccessToken:  accessToken,
			RefreshToken: refreshToken,
			ExpiresIn:    int(bridgedto.AccessTokenTTL.Seconds()),
			UserID:       dev.UserID,
		}
		return nil
	})
	if err != nil {
		return bridgedto.TokenResponse{}, err
	}
	if revokedDeviceID != "" {
		s.hub.BroadcastRevoke(ctx, revokedDeviceID, "refresh_token_reuse")
	}
	if authErr != nil {
		return bridgedto.TokenResponse{}, authErr
	}
	return resp, nil
}
