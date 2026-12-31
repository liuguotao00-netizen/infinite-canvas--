package application

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	bridgedto "mfncanvas/internal/modules/bridge/dto"
	bridgemodel "mfncanvas/internal/modules/bridge/model"
	bridgerepo "mfncanvas/internal/modules/bridge/repository"
	bridgesvc "mfncanvas/internal/modules/bridge/service"
	"mfncanvas/internal/platform/kernel"
)

// AuthenticateDevice 校验设备 Bearer mfba_ 访问令牌并返回纯 DTO 设备身份。
func (s *Service) AuthenticateDevice(ctx context.Context, accessToken string) (bridgedto.AuthenticatedDevice, error) {
	if err := s.requireLocalBridgeEnabled(ctx); err != nil {
		return bridgedto.AuthenticatedDevice{}, err
	}
	token := strings.TrimSpace(accessToken)
	if !strings.HasPrefix(token, bridgedto.TokenPrefixAccess) {
		return bridgedto.AuthenticatedDevice{}, kernel.Unauthorized("缺少有效的设备访问凭证")
	}
	dev, err := s.repo.WithContext(ctx).DeviceByAccessTokenHash(bridgesvc.HashToken(token))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return bridgedto.AuthenticatedDevice{}, kernel.Unauthorized("设备访问凭证无效或已失效")
	}
	if err != nil {
		return bridgedto.AuthenticatedDevice{}, err
	}
	if dev.Status != bridgedto.DeviceStatusActive {
		return bridgedto.AuthenticatedDevice{}, kernel.Unauthorized("设备已被撤销")
	}
	if dev.AccessTokenExpiresAt != nil && time.Now().UTC().After(*dev.AccessTokenExpiresAt) {
		return bridgedto.AuthenticatedDevice{}, kernel.Unauthorized("设备访问凭证已过期，请刷新令牌")
	}
	return bridgedto.AuthenticatedDevice{
		ID:                 dev.ID,
		UserID:             dev.UserID,
		Name:               dev.Name,
		PublicKey:          dev.PublicKey,
		Status:             dev.Status,
		Paused:             dev.Paused,
		ConnectionEpoch:    dev.ConnectionEpoch,
		CapabilityRevision: dev.CapabilityRevision,
		GrantRevision:      dev.GrantRevision,
	}, nil
}

// VerifyConnectHandshake 校验 WSS 连接握手的 Bearer mfba_ 令牌、±120s 时间戳、Ed25519 签名与防重放 Nonce。
func (s *Service) VerifyConnectHandshake(ctx context.Context, accessToken, timestampRaw, signatureRaw string) (bridgedto.AuthenticatedDevice, error) {
	return s.VerifyConnectHandshakeWithNonce(ctx, accessToken, timestampRaw, signatureRaw, "")
}

// VerifyConnectHandshakeWithNonce 校验 WSS 连接握手凭证并经 Redis SetNX（单机降级内存表）强制防重放。
func (s *Service) VerifyConnectHandshakeWithNonce(ctx context.Context, accessToken, timestampRaw, signatureRaw, nonceRaw string) (bridgedto.AuthenticatedDevice, error) {
	dev, err := s.AuthenticateDevice(ctx, accessToken)
	if err != nil {
		return bridgedto.AuthenticatedDevice{}, err
	}
	ts, parseErr := strconv.ParseInt(strings.TrimSpace(timestampRaw), 10, 64)
	now := time.Now().UTC()
	if parseErr != nil || !bridgesvc.ValidateProofTimestamp(ts, now) {
		return bridgedto.AuthenticatedDevice{}, kernel.Unauthorized("设备连接签名时间戳无效")
	}
	sig := strings.TrimSpace(signatureRaw)
	msg := bridgesvc.ConnectProofMessage(dev.ID, bridgesvc.HashToken(strings.TrimSpace(accessToken)), ts)
	if err := bridgesvc.VerifySignature(dev.PublicKey, msg, sig); err != nil {
		return bridgedto.AuthenticatedDevice{}, kernel.Unauthorized("设备连接签名无效")
	}
	// 使用显式 X-Bridge-Nonce 或 (deviceId, timestamp, signature) 摘要作为防重放键，TTL 5 分钟覆盖 ±120s 窗口。
	nonce := strings.TrimSpace(nonceRaw)
	replaySeed := dev.ID + ":" + strconv.FormatInt(ts, 10) + ":" + sig
	if nonce != "" {
		replaySeed = dev.ID + ":nonce:" + nonce
	}
	replayKey := bridgesvc.HashToken(replaySeed)
	if !s.hub.ConsumeConnectNonce(ctx, replayKey, 5*time.Minute) {
		return bridgedto.AuthenticatedDevice{}, kernel.Unauthorized("设备连接握手凭证不可重放")
	}
	return dev, nil
}

// ListDevices 列出用户名下全部已绑定设备及实时在线态、最新能力快照。
func (s *Service) ListDevices(ctx context.Context, userID string) ([]bridgedto.DeviceView, error) {
	if err := s.requireLocalBridgeEnabled(ctx); err != nil {
		return nil, err
	}
	rows, err := s.repo.WithContext(ctx).DevicesForUser(userID)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	out := make([]bridgedto.DeviceView, 0, len(rows))
	for i := range rows {
		out = append(out, s.buildDeviceView(ctx, &rows[i], now))
	}
	return out, nil
}

// GetDevice 读取单台绑定设备详情。
func (s *Service) GetDevice(ctx context.Context, userID, deviceID string) (bridgedto.DeviceView, error) {
	if err := s.requireLocalBridgeEnabled(ctx); err != nil {
		return bridgedto.DeviceView{}, err
	}
	dev, err := s.repo.WithContext(ctx).DeviceForUser(userID, strings.TrimSpace(deviceID))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return bridgedto.DeviceView{}, kernel.NotFound("设备不存在")
	}
	if err != nil {
		return bridgedto.DeviceView{}, err
	}
	return s.buildDeviceView(ctx, dev, time.Now().UTC()), nil
}

// ListDeviceCapabilities 供云端 Agent 按需过滤读取指定设备的脱敏能力与本地 MCP 工具目录。
func (s *Service) ListDeviceCapabilities(ctx context.Context, userID, deviceID, serverAlias, toolName string) (bridgedto.DeviceCapabilitiesResponse, error) {
	view, err := s.GetDevice(ctx, userID, deviceID)
	if err != nil {
		return bridgedto.DeviceCapabilitiesResponse{}, err
	}
	return bridgedto.DeviceCapabilitiesResponse{
		DeviceID:           view.ID,
		DeviceName:         view.Name,
		ConnectionState:    view.ConnectionState,
		Paused:             view.Paused,
		CapabilityRevision: view.CapabilityRevision,
		GrantRevision:      view.GrantRevision,
		Capabilities:       bridgesvc.FilterCapabilitySnapshot(view.Capabilities, serverAlias, toolName),
		UntrustedData:      true,
	}, nil
}

// UpdateDeviceProfile 更新设备暂停接单状态、说明与最大并发度（设备名称始终只读反映系统真实主机名）。
func (s *Service) UpdateDeviceProfile(ctx context.Context, userID, deviceID string, req bridgedto.DeviceUpdateRequest) (bridgedto.DeviceView, error) {
	if err := s.requireLocalBridgeEnabled(ctx); err != nil {
		return bridgedto.DeviceView{}, err
	}
	repo := s.repo.WithContext(ctx)
	dev, err := repo.DeviceForUser(userID, strings.TrimSpace(deviceID))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return bridgedto.DeviceView{}, kernel.NotFound("设备不存在")
	}
	if err != nil {
		return bridgedto.DeviceView{}, err
	}
	if dev.Status != bridgedto.DeviceStatusActive {
		return bridgedto.DeviceView{}, kernel.Conflict("已撤销设备不能修改")
	}
	fields := map[string]any{"updated_at": time.Now().UTC()}
	if req.Paused != nil {
		fields["paused"] = *req.Paused
	}
	if req.Description != nil {
		fields["description"] = bridgesvc.SanitizeText(*req.Description, 240, "")
	}
	if req.MaxConcurrency != nil {
		mc := *req.MaxConcurrency
		if mc < 1 {
			mc = 1
		}
		if mc > 16 {
			mc = 16
		}
		fields["max_concurrency"] = mc
	}
	if err := repo.UpdateDeviceFields(dev.ID, fields); err != nil {
		return bridgedto.DeviceView{}, err
	}
	if req.MaxConcurrency != nil || (req.Paused != nil && !*req.Paused) {
		s.drainQueuedJobsForDevice(ctx, dev.ID)
	}
	return s.GetDevice(ctx, userID, dev.ID)
}

// RevokeDevice 在单个事务内吊销设备凭证并同步收敛该设备全部在途任务，提交后通过 Redis 广播踢断活跃 WSS 连接。
func (s *Service) RevokeDevice(ctx context.Context, userID, deviceID string) error {
	if err := s.requireLocalBridgeEnabled(ctx); err != nil {
		return err
	}
	now := time.Now().UTC()
	var revokedID string
	err := s.repo.Transaction(ctx, func(tx *bridgerepo.Store) error {
		dev, err := tx.DeviceByIDForUpdate(strings.TrimSpace(deviceID))
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return kernel.NotFound("设备不存在")
		}
		if err != nil {
			return err
		}
		if dev.UserID != userID {
			return kernel.NotFound("设备不存在")
		}
		if err := tx.UpdateDeviceFields(dev.ID, map[string]any{
			"status":                  bridgedto.DeviceStatusRevoked,
			"revoked_at":              now,
			"revoke_reason":           "user_revoked",
			"access_token_hash":       "",
			"refresh_token_hash":      "",
			"prev_refresh_token_hash": "",
			"connection_epoch":        dev.ConnectionEpoch + 1,
			"updated_at":              now,
		}); err != nil {
			return err
		}
		if err := settleDeviceJobsOnRevokeTx(tx, dev.ID, "user_revoked", now); err != nil {
			return err
		}
		revokedID = dev.ID
		return nil
	})
	if err != nil {
		return err
	}
	if revokedID != "" {
		s.hub.BroadcastRevoke(ctx, revokedID, "user_revoked")
	}
	return nil
}

// settleDeviceJobsOnRevokeTx 在设备吊销同一事务内收敛该设备名下全部未终结任务：
// - pre-permit（queued/offered/prepared/awaiting_local_elevation）：未获启动许可，零本机副作用，直接 CAS 置 cancelled；
// - post-permit（start_authorized/starting/submitted/running）：可能已产生本机副作用，置 reconcile_state=outcome_unknown 等待人工核对。
func settleDeviceJobsOnRevokeTx(tx *bridgerepo.Store, deviceID, reason string, now time.Time) error {
	jobs, err := tx.InFlightJobsForDeviceForUpdate(deviceID)
	if err != nil {
		return err
	}
	for _, job := range jobs {
		_ = tx.AckOutboxForAttempt(deviceID, job.ID, job.ActiveAttemptID, "", now)
		switch job.ExecutionPhase {
		case bridgedto.PhaseQueued,
			bridgedto.PhaseOffered,
			bridgedto.PhasePrepared,
			bridgedto.PhaseAwaitingLocalElevation:
			affected, err := tx.UpdateJobWherePhase(job.ID, job.ExecutionPhase, map[string]any{
				"execution_phase": bridgedto.PhaseCancelled,
				"cancel_intent":   bridgedto.CancelConfirmed,
				"error_reason":    bridgedto.ReasonDeviceRevoked,
				"error_message":   "目标设备已撤销，未启动任务已自动取消",
				"completed_at":    now,
				"updated_at":      now,
			})
			if err != nil {
				return err
			}
			if affected == 0 {
				continue
			}
			if err := tx.UpdateAttemptFields(job.ActiveAttemptID, map[string]any{
				"execution_phase": bridgedto.PhaseCancelled,
				"cancel_intent":   bridgedto.CancelConfirmed,
				"finished_at":     now,
				"updated_at":      now,
			}); err != nil {
				return err
			}
			if err := tx.AppendJobEvent(job.ID, job.UserID, job.ActiveAttemptID, "device_revoked_cancelled", map[string]any{
				"reason": reason,
			}, now); err != nil {
				return err
			}
		case bridgedto.PhaseStartAuthorized,
			bridgedto.PhaseStarting,
			bridgedto.PhaseSubmitted,
			bridgedto.PhaseRunning:
			if job.ReconcileState == bridgedto.ReconcileOutcomeUnknown || job.ReconcileState == bridgedto.ReconcileHumanReconciled {
				continue
			}
			if err := tx.UpdateJobFields(job.ID, map[string]any{
				"reconcile_state": bridgedto.ReconcileOutcomeUnknown,
				"error_reason":    bridgedto.ReasonDeviceRevoked,
				"error_message":   "设备已撤销，已获启动许可的在途任务结果未知，请核对本机结果后人工收敛",
				"updated_at":      now,
			}); err != nil {
				return err
			}
			if err := tx.UpdateAttemptFields(job.ActiveAttemptID, map[string]any{
				"reconcile_state": bridgedto.ReconcileOutcomeUnknown,
				"updated_at":      now,
			}); err != nil {
				return err
			}
			if err := tx.AppendJobEvent(job.ID, job.UserID, job.ActiveAttemptID, "device_revoked_outcome_unknown", map[string]any{
				"reason": reason,
			}, now); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) buildDeviceView(ctx context.Context, dev *bridgemodel.BridgeDevice, now time.Time) bridgedto.DeviceView {
	maxConc := dev.MaxConcurrency
	if maxConc <= 0 {
		maxConc = 2
	}
	online := s.hub.IsDeviceOnline(ctx, dev.ID)
	view := bridgedto.DeviceView{
		ID:                 dev.ID,
		Name:               dev.Name,
		Description:        dev.Description,
		MaxConcurrency:     maxConc,
		Platform:           dev.Platform,
		Arch:               dev.Arch,
		ClientVersion:      dev.ClientVersion,
		ProtocolVersion:    dev.ProtocolVersion,
		KeyThumbprint:      dev.KeyThumbprint,
		Status:             dev.Status,
		ConnectionState:    bridgesvc.DeriveConnectionState(dev.Status, dev.LastSeenAt, online, now),
		Paused:             dev.Paused,
		CapabilityRevision: dev.CapabilityRevision,
		GrantRevision:      dev.GrantRevision,
		LastSeenAt:         dev.LastSeenAt,
		RevokedAt:          dev.RevokedAt,
		RevokeReason:       dev.RevokeReason,
		CreatedAt:          dev.CreatedAt,
		UpdatedAt:          dev.UpdatedAt,
	}
	if snap, err := s.repo.WithContext(ctx).LatestCapabilitySnapshot(dev.UserID, dev.ID); err == nil && snap != nil {
		var parsed bridgedto.CapabilitySnapshot
		if json.Unmarshal([]byte(snap.SnapshotJSON), &parsed) == nil {
			parsed.UntrustedData = true
			view.Capabilities = &parsed
		}
	}
	return view
}
