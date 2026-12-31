package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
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

// JobApprovalPreview 是面向云端 Agent 审批卡的本机命令预览结果（与 agentdto 解耦）。
type JobApprovalPreview struct {
	Kind        string
	Title       string
	Description string
	CallHash    string
	Operation   string
	Summary     string
	Details     []string
}

// PreviewJob 校验目标设备与受控命令合法性，并计算确定性 CallHash 与可读审批说明。
func (s *Service) PreviewJob(ctx context.Context, userID string, req bridgedto.JobCreateRequest) (JobApprovalPreview, error) {
	if err := s.requireLocalBridgeEnabled(ctx); err != nil {
		return JobApprovalPreview{}, err
	}
	cmd := strings.TrimSpace(req.Command)
	if !bridgesvc.IsAllowedCommand(cmd) {
		return JobApprovalPreview{}, kernel.BadRequest("不支持的本地执行命令类型")
	}
	args := req.Arguments
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	if !json.Valid(args) || len(args) > bridgedto.MaxJobPayloadBytes {
		return JobApprovalPreview{}, kernel.BadRequest("任务参数必须为合法 JSON 且不超过 48KB")
	}
	dev, err := s.repo.WithContext(ctx).DeviceForUser(userID, strings.TrimSpace(req.DeviceID))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return JobApprovalPreview{}, kernel.NotFound("目标设备不存在或无权访问")
	}
	if err != nil {
		return JobApprovalPreview{}, err
	}
	if dev.Status != bridgedto.DeviceStatusActive {
		return JobApprovalPreview{}, kernel.Forbidden("目标设备已撤销")
	}
	summary := bridgesvc.SanitizeText(req.Summary, 240, bridgesvc.SummarizeCommand(cmd, args))
	callHash := bridgesvc.ComputeCallHash(cmd, dev.CapabilityRevision, dev.GrantRevision, args)
	timeout := req.TimeoutSec
	if timeout <= 0 {
		timeout = 60
	}
	if timeout > 600 {
		timeout = 600
	}
	details := []string{
		fmt.Sprintf("目标设备：%s (%s/%s)", dev.Name, dev.Platform, dev.Arch),
		fmt.Sprintf("受控命令：%s（超时 %ds）", cmd, timeout),
	}
	if len(req.InputArtifactIDs) > 0 {
		details = append(details, fmt.Sprintf("输入产物：%d 个", len(req.InputArtifactIDs)))
	}
	return JobApprovalPreview{
		Kind:        "bridge_submit",
		Title:       "确认派发本地设备操作",
		Description: fmt.Sprintf("将在设备「%s」上执行：%s", dev.Name, summary),
		CallHash:    callHash,
		Operation:   cmd,
		Summary:     summary,
		Details:     details,
	}, nil
}

// CreateJob 幂等创建本机执行任务，按设备并发槽位决定立即写入 Outbox 推帧或进入排队。
func (s *Service) CreateJob(ctx context.Context, userID string, req bridgedto.JobCreateRequest) (bridgedto.JobView, error) {
	if err := s.requireLocalBridgeEnabled(ctx); err != nil {
		return bridgedto.JobView{}, err
	}
	if strings.TrimSpace(userID) == "" {
		return bridgedto.JobView{}, kernel.Unauthorized("请先登录")
	}
	cmd := strings.TrimSpace(req.Command)
	if !bridgesvc.IsAllowedCommand(cmd) {
		return bridgedto.JobView{}, kernel.BadRequest("不支持的本地执行命令类型")
	}
	args := req.Arguments
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	if !json.Valid(args) || len(args) > bridgedto.MaxJobPayloadBytes {
		return bridgedto.JobView{}, kernel.BadRequest("任务参数必须为合法 JSON 且不超过 48KB")
	}
	repo := s.repo.WithContext(ctx)
	opID := strings.TrimSpace(req.OperationID)
	if opID == "" {
		opID = bridgesvc.NewPrefixedID("op_")
	}
	if existing, err := repo.JobByOperation(userID, opID); err == nil && existing != nil {
		view := buildJobView(existing)
		if dev, devErr := repo.DeviceForUser(userID, existing.DeviceID); devErr == nil && dev != nil {
			view.DeviceName = dev.Name
		}
		return view, nil
	} else if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return bridgedto.JobView{}, err
	}

	dev, err := repo.DeviceForUser(userID, strings.TrimSpace(req.DeviceID))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return bridgedto.JobView{}, kernel.NotFound("目标设备不存在或无权访问")
	}
	if err != nil {
		return bridgedto.JobView{}, err
	}
	if dev.Status != bridgedto.DeviceStatusActive {
		return bridgedto.JobView{}, kernel.Forbidden("目标设备已撤销")
	}
	if dev.Paused {
		return bridgedto.JobView{}, bridgesvc.BusinessConflictError(bridgedto.ReasonDevicePaused, "目标设备已暂停接单")
	}
	now := time.Now().UTC()
	if !s.isDeviceReachable(ctx, dev, now) {
		return bridgedto.JobView{}, bridgesvc.BusinessConflictError(bridgedto.ReasonDeviceOffline, "目标设备当前离线，请确认客户端已启动并在线")
	}

	timeout := req.TimeoutSec
	if timeout <= 0 {
		timeout = 60
	}
	if timeout > 600 {
		timeout = 600
	}
	summary := bridgesvc.SanitizeText(req.Summary, 240, bridgesvc.SummarizeCommand(cmd, args))
	jobID := bridgesvc.NewPrefixedID(bridgedto.IDPrefixJob)
	attemptID := bridgesvc.NewPrefixedID(bridgedto.IDPrefixAttempt)

	// 入队前仅校验输入产物归属与就绪状态，不提前签发 15 分钟短时效下载 URL；
	// 真正的下载签名与上传令牌延迟至任务进入 PhaseOffered（直派或出队）时现场签发，避免排队过期。
	var inputMeta []bridgedto.ArtifactRef
	for _, artID := range req.InputArtifactIDs {
		trimmedID := strings.TrimSpace(artID)
		if trimmedID == "" {
			continue
		}
		artRow, artErr := repo.ArtifactForUser(userID, trimmedID)
		if errors.Is(artErr, gorm.ErrRecordNotFound) {
			return bridgedto.JobView{}, kernel.NotFound("跨设备产物不存在")
		}
		if artErr != nil {
			return bridgedto.JobView{}, artErr
		}
		if artRow.Status != "ready" || strings.TrimSpace(artRow.ResourceID) == "" {
			return bridgedto.JobView{}, kernel.Conflict("产物尚未上传完成")
		}
		inputMeta = append(inputMeta, bridgedto.ArtifactRef{
			ArtifactID: artRow.ID,
			Filename:   artRow.Filename,
			MimeType:   artRow.MimeType,
			SizeBytes:  artRow.SizeBytes,
			SHA256:     artRow.SHA256,
			ResourceID: artRow.ResourceID,
		})
	}
	inArtJSON := ""
	if len(inputMeta) > 0 {
		if raw, mErr := json.Marshal(inputMeta); mErr == nil {
			inArtJSON = string(raw)
		}
	}

	var createdJob *bridgemodel.BridgeJob
	var devName string
	var notifyOutbox bool
	outName := strings.TrimSpace(req.OutputFilename)

	// 单事务内 FOR UPDATE 锁定设备行统计并发槽位，消除并发建单突破 max_concurrency；
	// 并在确定立即进入 PhaseOffered 时现场签发 15m 新鲜凭证并写入 Outbox。
	err = s.repo.Transaction(ctx, func(tx *bridgerepo.Store) error {
		lockedDev, lockErr := tx.DeviceByIDForUpdate(dev.ID)
		if errors.Is(lockErr, gorm.ErrRecordNotFound) || (lockErr == nil && lockedDev.UserID != userID) {
			return kernel.NotFound("目标设备不存在或无权访问")
		}
		if lockErr != nil {
			return lockErr
		}
		if lockedDev.Status != bridgedto.DeviceStatusActive {
			return kernel.Forbidden("目标设备已撤销")
		}
		if lockedDev.Paused {
			return bridgesvc.BusinessConflictError(bridgedto.ReasonDevicePaused, "目标设备已暂停接单")
		}
		devName = lockedDev.Name

		if outName != "" {
			safeName := bridgesvc.SanitizeArtifactFilename(outName)
			artID := bridgesvc.NewPrefixedID(bridgedto.IDPrefixArtifact)
			pendingArt := &bridgemodel.BridgeArtifact{
				ID:             artID,
				UserID:         userID,
				SourceDeviceID: lockedDev.ID,
				JobID:          jobID,
				Filename:       safeName,
				StorageKey:     "bridge-artifacts/" + userID + "/" + artID,
				Status:         "pending_upload",
				CreatedAt:      now,
				UpdatedAt:      now,
			}
			if err := tx.CreateArtifact(pendingArt); err != nil {
				return err
			}
		}

		maxConc := lockedDev.MaxConcurrency
		if maxConc <= 0 {
			maxConc = 2
		}
		activeCount, countErr := tx.CountActiveJobsForDevice(lockedDev.ID)
		if countErr != nil {
			return countErr
		}

		callHash := bridgesvc.ComputeCallHash(cmd, lockedDev.CapabilityRevision, lockedDev.GrantRevision, args)
		phase := bridgedto.PhaseOffered
		eventType := "job_offered"
		var outbox *bridgemodel.BridgeControlOutbox

		epoch := s.hub.ConnectedEpochLocal(lockedDev.ID)
		if epoch <= 0 {
			epoch = lockedDev.ConnectionEpoch
		}
		job := &bridgemodel.BridgeJob{
			ID:                 jobID,
			UserID:             userID,
			OperationID:        opID,
			DeviceID:           lockedDev.ID,
			ProjectID:          strings.TrimSpace(req.ProjectID),
			CanvasID:           strings.TrimSpace(req.CanvasID),
			AgentRunID:         strings.TrimSpace(req.AgentRunID),
			Command:            cmd,
			CapabilityRevision: lockedDev.CapabilityRevision,
			GrantRevision:      lockedDev.GrantRevision,
			RecoveryClass:      bridgesvc.CommandRecoveryClass(cmd),
			PayloadJSON:        string(args),
			InputArtifactsJSON: inArtJSON,
			Summary:            summary,
			CallHash:           callHash,
			TimeoutSec:         timeout,
			ExecutionPhase:     phase,
			ReconcileState:     bridgedto.ReconcileObserved,
			CancelIntent:       bridgedto.CancelNotRequested,
			EffectState:        bridgedto.EffectNoneProven,
			ActiveAttemptID:    attemptID,
			CreatedAt:          now,
			UpdatedAt:          now,
		}

		if activeCount >= int64(maxConc) {
			phase = bridgedto.PhaseQueued
			eventType = "job_queued"
			job.ExecutionPhase = phase
		} else {
			inputRefs, uploadTargets, credErr := materializeOfferCredentialsTx(tx, job, lockedDev.ID, req.PublicOrigin, now)
			if credErr != nil {
				return credErr
			}
			offerPayload, mErr := json.Marshal(bridgedto.JobOfferPayload{
				JobID:              jobID,
				AttemptID:          attemptID,
				OperationID:        opID,
				AttemptGeneration:  1,
				Command:            cmd,
				CapabilityRevision: lockedDev.CapabilityRevision,
				GrantRevision:      lockedDev.GrantRevision,
				CallHash:           callHash,
				TimeoutSec:         timeout,
				RecoveryClass:      bridgesvc.CommandRecoveryClass(cmd),
				Arguments:          args,
				InputArtifacts:     inputRefs,
				UploadTargets:      uploadTargets,
			})
			if mErr != nil {
				return mErr
			}
			outbox = &bridgemodel.BridgeControlOutbox{
				ID:          bridgesvc.NewPrefixedID(bridgedto.IDPrefixOutbox),
				DeviceID:    lockedDev.ID,
				JobID:       jobID,
				AttemptID:   attemptID,
				MessageType: bridgedto.MsgJobOffer,
				PayloadJSON: string(offerPayload),
				CreatedAt:   now,
			}
			notifyOutbox = true
		}

		attempt := &bridgemodel.BridgeJobAttempt{
			ID:                 attemptID,
			JobID:              jobID,
			UserID:             userID,
			DeviceID:           lockedDev.ID,
			AttemptGeneration:  1,
			ConnectionEpoch:    epoch,
			CapabilityRevision: lockedDev.CapabilityRevision,
			GrantRevision:      lockedDev.GrantRevision,
			CallHash:           callHash,
			ExecutionPhase:     phase,
			ReconcileState:     bridgedto.ReconcileObserved,
			CancelIntent:       bridgedto.CancelNotRequested,
			EffectState:        bridgedto.EffectNoneProven,
			CreatedAt:          now,
			UpdatedAt:          now,
		}
		if err := tx.CreateJobRecordInTx(job, attempt, outbox, eventType, map[string]any{
			"deviceId": lockedDev.ID,
			"command":  cmd,
			"summary":  summary,
			"queued":   phase == bridgedto.PhaseQueued,
		}); err != nil {
			return err
		}
		createdJob = job
		return nil
	})
	if err != nil {
		return bridgedto.JobView{}, err
	}
	if notifyOutbox {
		s.hub.NotifyOutbox(ctx, dev.ID)
	}
	view := buildJobView(createdJob)
	view.DeviceName = devName
	return view, nil
}

// materializeOfferCredentialsTx 在任务真正进入 PhaseOffered（直派或出队）时现场签发新鲜 15 分钟有效期的
// InputArtifacts 下载签名 URL 与 UploadTargets 上传 Token，彻底消除排队超时导致的凭证失效问题。
func materializeOfferCredentialsTx(
	tx *bridgerepo.Store,
	job *bridgemodel.BridgeJob,
	targetDeviceID, publicOrigin string,
	now time.Time,
) ([]bridgedto.ArtifactRef, []bridgedto.ArtifactRef, error) {
	origin := resolveArtifactPublicOrigin(publicOrigin)
	var inputRefs []bridgedto.ArtifactRef
	if strings.TrimSpace(job.InputArtifactsJSON) != "" {
		var saved []bridgedto.ArtifactRef
		if err := json.Unmarshal([]byte(job.InputArtifactsJSON), &saved); err == nil && len(saved) > 0 {
			hmacKey, err := bridgesvc.DeriveArtifactHMACKey(config.Cfg.DataEncryptKey, config.Cfg.JWTSecret)
			if err != nil {
				return nil, nil, err
			}
			exp := now.Add(bridgedto.ArtifactTokenTTL).Unix()
			target := strings.TrimSpace(targetDeviceID)
			for _, ref := range saved {
				artID := strings.TrimSpace(ref.ArtifactID)
				if artID == "" {
					continue
				}
				sig, err := bridgesvc.SignArtifactDownload(hmacKey, artID, target, exp)
				if err != nil {
					return nil, nil, err
				}
				ref.DownloadURL = fmt.Sprintf("%s/api/bridge/v1/artifacts/%s/download?device=%s&exp=%d&sig=%s",
					origin, url.PathEscape(artID), url.QueryEscape(target), exp, url.QueryEscape(sig))
				ref.UploadURL = ""
				inputRefs = append(inputRefs, ref)
			}
		}
	}

	pendingUploads, err := tx.PendingUploadArtifactsForJob(job.ID)
	if err != nil {
		return nil, nil, err
	}
	var uploadTargets []bridgedto.ArtifactRef
	expAt := now.Add(bridgedto.ArtifactTokenTTL)
	for _, art := range pendingUploads {
		rawToken, err := bridgesvc.GenerateOpaqueToken(bridgedto.TokenPrefixArtifactUpload, 24)
		if err != nil {
			return nil, nil, err
		}
		if err := tx.RefreshArtifactUploadToken(art.ID, bridgesvc.HashToken(rawToken), expAt, now); err != nil {
			return nil, nil, err
		}
		uploadURL := fmt.Sprintf("%s/api/bridge/v1/artifacts/%s/upload?token=%s",
			origin, url.PathEscape(art.ID), url.QueryEscape(rawToken))
		uploadTargets = append(uploadTargets, bridgedto.ArtifactRef{
			ArtifactID: art.ID,
			Filename:   art.Filename,
			MimeType:   art.MimeType,
			UploadURL:  uploadURL,
		})
	}
	return inputRefs, uploadTargets, nil
}

func (s *Service) isDeviceReachable(ctx context.Context, dev *bridgemodel.BridgeDevice, now time.Time) bool {
	if dev == nil || dev.Status != bridgedto.DeviceStatusActive {
		return false
	}
	if s.hub.IsDeviceOnline(ctx, dev.ID) {
		return true
	}
	if s.hub.redis == nil && dev.LastSeenAt != nil && now.Sub(*dev.LastSeenAt) <= bridgedto.SuspectAfter {
		return true
	}
	return false
}

func (s *Service) drainQueuedJobsForDevice(ctx context.Context, deviceID string) {
	repo := s.repo.WithContext(ctx)
	dev, err := repo.DeviceByID(deviceID)
	if err != nil || dev == nil || dev.Status != bridgedto.DeviceStatusActive || dev.Paused {
		return
	}
	now := time.Now().UTC()
	if !s.isDeviceReachable(ctx, dev, now) {
		return
	}
	dispatched := false
	_ = s.repo.Transaction(ctx, func(tx *bridgerepo.Store) error {
		lockedDev, lockErr := tx.DeviceByIDForUpdate(deviceID)
		if lockErr != nil || lockedDev == nil || lockedDev.Status != bridgedto.DeviceStatusActive || lockedDev.Paused {
			return nil
		}
		maxConc := lockedDev.MaxConcurrency
		if maxConc <= 0 {
			maxConc = 2
		}
		activeCount, cErr := tx.CountActiveJobsForDevice(deviceID)
		if cErr != nil || activeCount >= int64(maxConc) {
			return nil
		}
		slots := int(int64(maxConc) - activeCount)
		queued, qErr := tx.QueuedJobsForDevice(deviceID, slots)
		if qErr != nil || len(queued) == 0 {
			return nil
		}
		for i := range queued {
			job := &queued[i]
			inputRefs, uploadTargets, credErr := materializeOfferCredentialsTx(tx, job, deviceID, "", now)
			if credErr != nil {
				continue
			}
			offerPayload, mErr := json.Marshal(bridgedto.JobOfferPayload{
				JobID:              job.ID,
				AttemptID:          job.ActiveAttemptID,
				OperationID:        job.OperationID,
				AttemptGeneration:  1,
				Command:            job.Command,
				CapabilityRevision: job.CapabilityRevision,
				GrantRevision:      job.GrantRevision,
				CallHash:           job.CallHash,
				TimeoutSec:         job.TimeoutSec,
				RecoveryClass:      job.RecoveryClass,
				Arguments:          json.RawMessage(job.PayloadJSON),
				InputArtifacts:     inputRefs,
				UploadTargets:      uploadTargets,
			})
			if mErr != nil {
				continue
			}
			affected, uErr := tx.UpdateJobWherePhase(job.ID, bridgedto.PhaseQueued, map[string]any{
				"execution_phase": bridgedto.PhaseOffered,
				"updated_at":      now,
			})
			if uErr != nil || affected == 0 {
				continue
			}
			if err := tx.UpdateAttemptFields(job.ActiveAttemptID, map[string]any{
				"execution_phase": bridgedto.PhaseOffered,
				"updated_at":      now,
			}); err != nil {
				return err
			}
			if err := tx.CreateOutbox(&bridgemodel.BridgeControlOutbox{
				ID:          bridgesvc.NewPrefixedID(bridgedto.IDPrefixOutbox),
				DeviceID:    deviceID,
				JobID:       job.ID,
				AttemptID:   job.ActiveAttemptID,
				MessageType: bridgedto.MsgJobOffer,
				PayloadJSON: string(offerPayload),
				CreatedAt:   now,
			}); err != nil {
				return err
			}
			if err := tx.AppendJobEvent(job.ID, job.UserID, job.ActiveAttemptID, "job_dequeued_offered", map[string]any{
				"deviceId": deviceID,
			}, now); err != nil {
				return err
			}
			dispatched = true
		}
		return nil
	})
	if dispatched {
		s.hub.NotifyOutbox(ctx, deviceID)
	}
}

// ListJobs 查询用户的本地设备任务列表。
func (s *Service) ListJobs(ctx context.Context, userID, deviceID string, limit int) ([]bridgedto.JobView, error) {
	if err := s.requireLocalBridgeEnabled(ctx); err != nil {
		return nil, err
	}
	repo := s.repo.WithContext(ctx)
	rows, err := repo.JobsForUser(userID, strings.TrimSpace(deviceID), limit)
	if err != nil {
		return nil, err
	}
	devs, _ := repo.DevicesForUser(userID)
	names := make(map[string]string, len(devs))
	for _, d := range devs {
		names[d.ID] = d.Name
	}
	out := make([]bridgedto.JobView, 0, len(rows))
	for i := range rows {
		view := buildJobView(&rows[i])
		view.DeviceName = names[rows[i].DeviceID]
		out = append(out, view)
	}
	return out, nil
}

// GetJob 读取单个本地任务详情。
func (s *Service) GetJob(ctx context.Context, userID, jobID string) (bridgedto.JobView, error) {
	if err := s.requireLocalBridgeEnabled(ctx); err != nil {
		return bridgedto.JobView{}, err
	}
	repo := s.repo.WithContext(ctx)
	job, err := repo.JobForUser(userID, strings.TrimSpace(jobID))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return bridgedto.JobView{}, kernel.NotFound("任务不存在")
	}
	if err != nil {
		return bridgedto.JobView{}, err
	}
	view := buildJobView(job)
	if dev, devErr := repo.DeviceForUser(userID, job.DeviceID); devErr == nil && dev != nil {
		view.DeviceName = dev.Name
	}
	return view, nil
}

// WaitJob 支持最长 45s 的长轮询等待本地任务进入终态或提权确认；
// 同时监听 sseShutdownCh，确保服务端优雅关停时立即返回当前快照而不阻塞 HTTP 排空。
func (s *Service) WaitJob(ctx context.Context, userID, jobID string, waitSec int) (bridgedto.JobView, error) {
	if waitSec <= 0 {
		return s.GetJob(ctx, userID, jobID)
	}
	if waitSec > 45 {
		waitSec = 45
	}
	deadline := time.Now().Add(time.Duration(waitSec) * time.Second)
	for {
		view, err := s.GetJob(ctx, userID, jobID)
		if err != nil {
			return bridgedto.JobView{}, err
		}
		if bridgesvc.IsTerminalPhase(view.ExecutionPhase) ||
			view.ExecutionPhase == bridgedto.PhaseAwaitingLocalElevation ||
			time.Now().After(deadline) {
			return view, nil
		}
		timer := time.NewTimer(400 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return view, ctx.Err()
		case <-s.getShutdownChannel():
			timer.Stop()
			return view, nil
		case <-timer.C:
		}
	}
}

// JobEvents 按递增游标读取任务的审计与进度事件列表。
func (s *Service) JobEvents(ctx context.Context, userID, jobID string, after int64) ([]bridgedto.JobEventView, error) {
	if err := s.requireLocalBridgeEnabled(ctx); err != nil {
		return nil, err
	}
	repo := s.repo.WithContext(ctx)
	if _, err := repo.JobForUser(userID, strings.TrimSpace(jobID)); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, kernel.NotFound("任务不存在")
		}
		return nil, err
	}
	rows, err := repo.JobEventsAfter(userID, strings.TrimSpace(jobID), after, 100)
	if err != nil {
		return nil, err
	}
	out := make([]bridgedto.JobEventView, 0, len(rows))
	for _, r := range rows {
		out = append(out, bridgedto.JobEventView{
			JobID:     r.JobID,
			Sequence:  r.Sequence,
			AttemptID: r.AttemptID,
			EventType: r.EventType,
			EventJSON: r.EventJSON,
			CreatedAt: r.CreatedAt,
		})
	}
	return out, nil
}

// CancelJob 向本机任务发出取消意图；尚未获启动许可的前置阶段直接收敛为 cancelled。
func (s *Service) CancelJob(ctx context.Context, userID, jobID, reason string) (bridgedto.JobView, error) {
	if err := s.requireLocalBridgeEnabled(ctx); err != nil {
		return bridgedto.JobView{}, err
	}
	now := time.Now().UTC()
	cleanReason := bridgesvc.SanitizeText(reason, 120, "user_cancelled")
	var notifyDevice string
	err := s.repo.Transaction(ctx, func(tx *bridgerepo.Store) error {
		job, err := tx.JobForUser(userID, strings.TrimSpace(jobID))
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return kernel.NotFound("任务不存在")
		}
		if err != nil {
			return err
		}
		if bridgesvc.IsTerminalPhase(job.ExecutionPhase) {
			return nil
		}
		fields := map[string]any{
			"cancel_intent": bridgedto.CancelRequested,
			"updated_at":    now,
		}
		attemptFields := map[string]any{
			"cancel_intent": bridgedto.CancelRequested,
			"updated_at":    now,
		}
		if job.ExecutionPhase == bridgedto.PhaseQueued ||
			job.ExecutionPhase == bridgedto.PhaseOffered ||
			job.ExecutionPhase == bridgedto.PhaseAwaitingLocalElevation ||
			job.ExecutionPhase == bridgedto.PhasePrepared {
			fields["execution_phase"] = bridgedto.PhaseCancelled
			fields["cancel_intent"] = bridgedto.CancelConfirmed
			fields["completed_at"] = now
			attemptFields["execution_phase"] = bridgedto.PhaseCancelled
			attemptFields["cancel_intent"] = bridgedto.CancelConfirmed
			attemptFields["finished_at"] = now
		}
		if err := tx.UpdateJobFields(job.ID, fields); err != nil {
			return err
		}
		if err := tx.UpdateAttemptFields(job.ActiveAttemptID, attemptFields); err != nil {
			return err
		}
		payload, _ := json.Marshal(bridgedto.JobCancelPayload{
			JobID:     job.ID,
			AttemptID: job.ActiveAttemptID,
			Reason:    cleanReason,
		})
		if err := tx.CreateOutbox(&bridgemodel.BridgeControlOutbox{
			ID:          bridgesvc.NewPrefixedID(bridgedto.IDPrefixOutbox),
			DeviceID:    job.DeviceID,
			JobID:       job.ID,
			AttemptID:   job.ActiveAttemptID,
			MessageType: bridgedto.MsgJobCancel,
			PayloadJSON: string(payload),
			CreatedAt:   now,
		}); err != nil {
			return err
		}
		notifyDevice = job.DeviceID
		return tx.AppendJobEvent(job.ID, job.UserID, job.ActiveAttemptID, "cancel_requested", map[string]any{
			"reason": cleanReason,
		}, now)
	})
	if err != nil {
		return bridgedto.JobView{}, err
	}
	if notifyDevice != "" {
		s.hub.NotifyOutbox(ctx, notifyDevice)
	}
	return s.GetJob(ctx, userID, jobID)
}

// ReconcileJob 人工核对收敛处于 outcome_unknown 且未结束的本地任务；其他状态一律返回 409 conflict。
func (s *Service) ReconcileJob(ctx context.Context, userID, jobID string, req bridgedto.JobReconcileRequest) (bridgedto.JobView, error) {
	if err := s.requireLocalBridgeEnabled(ctx); err != nil {
		return bridgedto.JobView{}, err
	}
	outcome := strings.TrimSpace(req.Outcome)
	if outcome != bridgedto.PhaseSucceeded && outcome != bridgedto.PhaseFailed && outcome != bridgedto.PhaseCancelled {
		return bridgedto.JobView{}, kernel.BadRequest("核对结论必须为 succeeded、failed 或 cancelled")
	}
	note := bridgesvc.SanitizeText(req.Note, 500, "")
	if note == "" {
		return bridgedto.JobView{}, kernel.BadRequest("请填写人工核对说明")
	}
	now := time.Now().UTC()
	err := s.repo.Transaction(ctx, func(tx *bridgerepo.Store) error {
		job, err := tx.JobForUser(userID, strings.TrimSpace(jobID))
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return kernel.NotFound("任务不存在")
		}
		if err != nil {
			return err
		}
		if job.ReconcileState != bridgedto.ReconcileOutcomeUnknown || bridgesvc.IsTerminalPhase(job.ExecutionPhase) {
			return kernel.Conflict("只有结果未知且未结束的任务才能人工核对")
		}
		affected, err := tx.UpdateJobWhereReconcile(job.ID, bridgedto.ReconcileOutcomeUnknown, map[string]any{
			"execution_phase": outcome,
			"reconcile_state": bridgedto.ReconcileHumanReconciled,
			"completed_at":    now,
			"updated_at":      now,
		})
		if err != nil {
			return err
		}
		if affected != 1 {
			return kernel.Conflict("任务核对状态已变化，请刷新后重试")
		}
		if err := tx.UpdateAttemptFields(job.ActiveAttemptID, map[string]any{
			"execution_phase": outcome,
			"reconcile_state": bridgedto.ReconcileHumanReconciled,
			"reconciled_by":   userID,
			"reconcile_note":  note,
			"finished_at":     now,
			"updated_at":      now,
		}); err != nil {
			return err
		}
		return tx.AppendJobEvent(job.ID, job.UserID, job.ActiveAttemptID, "human_reconciled", map[string]any{
			"outcome": outcome,
			"note":    note,
		}, now)
	})
	if err != nil {
		return bridgedto.JobView{}, err
	}
	return s.GetJob(ctx, userID, jobID)
}

func buildJobView(job *bridgemodel.BridgeJob) bridgedto.JobView {
	view := bridgedto.JobView{
		ID:                 job.ID,
		UserID:             job.UserID,
		OperationID:        job.OperationID,
		DeviceID:           job.DeviceID,
		ProjectID:          job.ProjectID,
		CanvasID:           job.CanvasID,
		AgentRunID:         job.AgentRunID,
		Command:            job.Command,
		CapabilityRevision: job.CapabilityRevision,
		GrantRevision:      job.GrantRevision,
		RecoveryClass:      job.RecoveryClass,
		Summary:            job.Summary,
		CallHash:           job.CallHash,
		TimeoutSec:         job.TimeoutSec,
		ExecutionPhase:     job.ExecutionPhase,
		ReconcileState:     job.ReconcileState,
		CancelIntent:       job.CancelIntent,
		EffectState:        job.EffectState,
		ElevationReason:    job.ElevationReason,
		ElevationDetail:    job.ElevationDetail,
		ElevationExpiresAt: job.ElevationExpiresAt,
		ActiveAttemptID:    job.ActiveAttemptID,
		OutputTail:         job.OutputTail,
		OutputTruncated:    job.OutputTruncated,
		ProgressPct:        job.ProgressPct,
		ProgressMessage:    job.ProgressMessage,
		ExitCode:           job.ExitCode,
		ErrorReason:        job.ErrorReason,
		ErrorMessage:       job.ErrorMessage,
		EventSeq:           job.EventSeq,
		CreatedAt:          job.CreatedAt,
		UpdatedAt:          job.UpdatedAt,
		CompletedAt:        job.CompletedAt,
	}
	if json.Valid([]byte(job.PayloadJSON)) {
		view.Arguments = json.RawMessage(job.PayloadJSON)
	}
	if job.ResultJSON != "" && json.Valid([]byte(job.ResultJSON)) {
		view.Result = json.RawMessage(job.ResultJSON)
	}
	if job.InputArtifactsJSON != "" {
		_ = json.Unmarshal([]byte(job.InputArtifactsJSON), &view.InputArtifacts)
	}
	if job.OutputArtifactsJSON != "" {
		_ = json.Unmarshal([]byte(job.OutputArtifactsJSON), &view.OutputArtifacts)
		for i := range view.OutputArtifacts {
			artID := strings.TrimSpace(view.OutputArtifacts[i].ArtifactID)
			if artID != "" {
				view.OutputArtifacts[i].ArtifactID = artID
				view.OutputArtifacts[i].DownloadURL = "/api/bridge/artifacts/" + url.PathEscape(artID) + "/download"
			} else {
				view.OutputArtifacts[i].DownloadURL = ""
			}
			view.OutputArtifacts[i].UploadURL = ""
		}
	}
	return view
}
