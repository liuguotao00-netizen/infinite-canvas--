package application

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	bridgedto "mfncanvas/internal/modules/bridge/dto"
	bridgemodel "mfncanvas/internal/modules/bridge/model"
	bridgerepo "mfncanvas/internal/modules/bridge/repository"
	bridgesvc "mfncanvas/internal/modules/bridge/service"
)

// HandleSessionMessage 处理单条已鉴权设备 WSS 会话上行的控制帧。
// 设备身份一律取自握手已验证的 Session，严禁采信报文载荷中的设备或用户标识。
func (s *Service) HandleSessionMessage(ctx context.Context, sess *Session, env bridgedto.Envelope) error {
	if sess == nil {
		return errors.New("bridge session is nil")
	}
	if env.Protocol != bridgedto.ControlProtocolVersion {
		return errors.New("unsupported bridge control protocol: " + env.Protocol)
	}
	now := time.Now().UTC()
	s.hub.RefreshOnlineLease(ctx, sess.DeviceID, sess.Epoch)

	switch env.Type {
	case bridgedto.MsgDeviceHeartbeat:
		return s.repo.WithContext(ctx).UpdateDeviceFields(sess.DeviceID, map[string]any{
			"last_seen_at": now,
			"updated_at":   now,
		})

	case bridgedto.MsgCapabilitiesSnapshot:
		var snap bridgedto.CapabilitySnapshot
		if err := json.Unmarshal(env.Payload, &snap); err != nil {
			return err
		}
		if err := bridgesvc.ValidateCapabilitySnapshot(&snap); err != nil {
			return err
		}
		snap.ObservedAt = now
		raw, err := json.Marshal(snap)
		if err != nil {
			return err
		}
		_, err = s.repo.WithContext(ctx).SaveCapabilitySnapshot(&bridgemodel.BridgeCapabilitySnapshot{
			ID:             bridgesvc.NewPrefixedID(bridgedto.IDPrefixCapSnapshot),
			DeviceID:       sess.DeviceID,
			UserID:         sess.UserID,
			GrantRevision:  snap.GrantRevision,
			ManifestDigest: snap.ManifestDigest,
			SnapshotJSON:   string(raw),
			ObservedAt:     now,
			CreatedAt:      now,
		})
		return err

	case bridgedto.MsgJobPrepared:
		var p bridgedto.JobPreparedPayload
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			return err
		}
		return s.handleJobPrepared(ctx, sess, p, now)

	case bridgedto.MsgJobElevationRequired:
		var p bridgedto.JobElevationRequiredPayload
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			return err
		}
		return s.handleJobElevation(ctx, sess, p, now)

	case bridgedto.MsgJobRejected:
		var p bridgedto.JobRejectedPayload
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			return err
		}
		return s.handleJobRejected(ctx, sess, p, now)

	case bridgedto.MsgJobStarted:
		var p bridgedto.JobStartedPayload
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			return err
		}
		return s.handleJobStarted(ctx, sess, p, now)

	case bridgedto.MsgJobProgress:
		var p bridgedto.JobProgressPayload
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			return err
		}
		return s.handleJobProgress(ctx, sess, p, now)

	case bridgedto.MsgJobReceipt:
		var p bridgedto.JobReceiptPayload
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			return err
		}
		return s.handleJobReceipt(ctx, sess, p, now)

	case bridgedto.MsgReconcileSnapshot:
		var p bridgedto.ReconcileSnapshotPayload
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			return err
		}
		return s.handleReconcileSnapshot(ctx, sess, p, now)

	default:
		return nil
	}
}

func (s *Service) handleJobPrepared(ctx context.Context, sess *Session, p bridgedto.JobPreparedPayload, now time.Time) error {
	issuedPermit := false
	err := s.repo.Transaction(ctx, func(tx *bridgerepo.Store) error {
		job, err := tx.JobForDeviceSession(p.JobID, sess.DeviceID, sess.UserID)
		if err != nil {
			return err
		}
		attempt, err := tx.AttemptForJobDevice(p.AttemptID, job.ID, sess.DeviceID)
		if err != nil {
			return err
		}
		_ = tx.AckOutboxForAttempt(sess.DeviceID, job.ID, attempt.ID, bridgedto.MsgJobOffer, now)
		if job.CancelIntent == bridgedto.CancelRequested || bridgesvc.IsTerminalPhase(job.ExecutionPhase) {
			return nil
		}
		if attempt.ExecutionPhase == bridgedto.PhaseStartAuthorized ||
			attempt.ExecutionPhase == bridgedto.PhaseStarting ||
			attempt.ExecutionPhase == bridgedto.PhaseRunning {
			return nil
		}
		if !bridgesvc.CanTransitionPhase(attempt.ExecutionPhase, bridgedto.PhasePrepared) {
			return nil
		}
		permitID := bridgesvc.NewPrefixedID(bridgedto.IDPrefixStartPermit)
		notAfter := now.Add(bridgedto.MaxStartPermitWindow)
		if err := tx.UpdateAttemptFields(attempt.ID, map[string]any{
			"prepared_nonce":      p.PreparedNonce,
			"boot_id":             p.BootID,
			"daemon_id":           p.DaemonID,
			"grant_revision":      p.GrantRevision,
			"start_permit_id":     permitID,
			"start_authorized_at": now,
			"start_not_after":     notAfter,
			"execution_phase":     bridgedto.PhaseStartAuthorized,
			"updated_at":          now,
		}); err != nil {
			return err
		}
		if err := tx.UpdateJobFields(job.ID, map[string]any{
			"grant_revision":  p.GrantRevision,
			"execution_phase": bridgedto.PhaseStartAuthorized,
			"updated_at":      now,
		}); err != nil {
			return err
		}
		permitJSON, _ := json.Marshal(bridgedto.JobStartPermitPayload{
			JobID:         job.ID,
			AttemptID:     attempt.ID,
			PermitID:      permitID,
			PreparedNonce: p.PreparedNonce,
			CallHash:      attempt.CallHash,
			GrantRevision: p.GrantRevision,
			StartNotAfter: notAfter,
			TimeoutSec:    job.TimeoutSec,
		})
		if err := tx.CreateOutbox(&bridgemodel.BridgeControlOutbox{
			ID:          bridgesvc.NewPrefixedID(bridgedto.IDPrefixOutbox),
			DeviceID:    sess.DeviceID,
			JobID:       job.ID,
			AttemptID:   attempt.ID,
			MessageType: bridgedto.MsgJobStartPermit,
			PayloadJSON: string(permitJSON),
			ExpiresAt:   &notAfter,
			CreatedAt:   now,
		}); err != nil {
			return err
		}
		issuedPermit = true
		return tx.AppendJobEvent(job.ID, job.UserID, attempt.ID, "start_authorized", map[string]any{
			"permitId":      permitID,
			"grantRevision": p.GrantRevision,
			"startNotAfter": notAfter,
		}, now)
	})
	if err == nil && issuedPermit {
		s.hub.NotifyOutbox(ctx, sess.DeviceID)
	}
	return err
}

func (s *Service) handleJobElevation(ctx context.Context, sess *Session, p bridgedto.JobElevationRequiredPayload, now time.Time) error {
	return s.repo.Transaction(ctx, func(tx *bridgerepo.Store) error {
		job, err := tx.JobForDeviceSession(p.JobID, sess.DeviceID, sess.UserID)
		if err != nil {
			return err
		}
		_ = tx.AckOutboxForAttempt(sess.DeviceID, job.ID, p.AttemptID, bridgedto.MsgJobOffer, now)
		if bridgesvc.IsTerminalPhase(job.ExecutionPhase) {
			return nil
		}
		ttl := bridgedto.ElevationWaitTimeout
		if p.ExpiresInSec > 0 && time.Duration(p.ExpiresInSec)*time.Second < ttl {
			ttl = time.Duration(p.ExpiresInSec) * time.Second
		}
		exp := now.Add(ttl)
		if err := tx.UpdateJobFields(job.ID, map[string]any{
			"execution_phase":      bridgedto.PhaseAwaitingLocalElevation,
			"elevation_reason":     bridgesvc.SanitizeText(p.Reason, 64, bridgedto.ReasonDeniedByLocalPolicy),
			"elevation_detail":     bridgesvc.SanitizeText(p.Detail, 500, ""),
			"elevation_expires_at": exp,
			"updated_at":           now,
		}); err != nil {
			return err
		}
		if err := tx.UpdateAttemptFields(p.AttemptID, map[string]any{
			"execution_phase": bridgedto.PhaseAwaitingLocalElevation,
			"updated_at":      now,
		}); err != nil {
			return err
		}
		return tx.AppendJobEvent(job.ID, job.UserID, p.AttemptID, "elevation_required", map[string]any{
			"reason":    p.Reason,
			"detail":    p.Detail,
			"expiresAt": exp,
		}, now)
	})
}

func (s *Service) handleJobRejected(ctx context.Context, sess *Session, p bridgedto.JobRejectedPayload, now time.Time) error {
	err := s.repo.Transaction(ctx, func(tx *bridgerepo.Store) error {
		job, err := tx.JobForDeviceSession(p.JobID, sess.DeviceID, sess.UserID)
		if err != nil {
			return err
		}
		_ = tx.AckOutboxForAttempt(sess.DeviceID, job.ID, p.AttemptID, "", now)
		if bridgesvc.IsTerminalPhase(job.ExecutionPhase) {
			return nil
		}
		if err := tx.UpdateJobFields(job.ID, map[string]any{
			"execution_phase": bridgedto.PhaseRejected,
			"error_reason":    bridgesvc.SanitizeText(p.Reason, 64, bridgedto.ReasonDeniedByLocalPolicy),
			"error_message":   bridgesvc.SanitizeText(p.Detail, 500, "本机策略拒绝执行"),
			"completed_at":    now,
			"updated_at":      now,
		}); err != nil {
			return err
		}
		if err := tx.UpdateAttemptFields(p.AttemptID, map[string]any{
			"execution_phase": bridgedto.PhaseRejected,
			"finished_at":     now,
			"updated_at":      now,
		}); err != nil {
			return err
		}
		return tx.AppendJobEvent(job.ID, job.UserID, p.AttemptID, "job_rejected", map[string]any{
			"reason": p.Reason,
			"detail": p.Detail,
		}, now)
	})
	if err == nil {
		s.drainQueuedJobsForDevice(ctx, sess.DeviceID)
	}
	return err
}

func (s *Service) handleJobStarted(ctx context.Context, sess *Session, p bridgedto.JobStartedPayload, now time.Time) error {
	return s.repo.Transaction(ctx, func(tx *bridgerepo.Store) error {
		job, err := tx.JobForDeviceSession(p.JobID, sess.DeviceID, sess.UserID)
		if err != nil {
			return err
		}
		_ = tx.AckOutboxForAttempt(sess.DeviceID, job.ID, p.AttemptID, bridgedto.MsgJobStartPermit, now)
		if bridgesvc.IsTerminalPhase(job.ExecutionPhase) {
			return nil
		}
		if err := tx.UpdateJobFields(job.ID, map[string]any{
			"execution_phase": bridgedto.PhaseRunning,
			"reconcile_state": bridgedto.ReconcileObserved,
			"effect_state":    bridgedto.EffectPossible,
			"updated_at":      now,
		}); err != nil {
			return err
		}
		if err := tx.UpdateAttemptFields(p.AttemptID, map[string]any{
			"execution_phase": bridgedto.PhaseRunning,
			"reconcile_state": bridgedto.ReconcileObserved,
			"effect_state":    bridgedto.EffectPossible,
			"external_ref":    bridgesvc.SanitizeText(p.ExternalRef, 160, ""),
			"updated_at":      now,
		}); err != nil {
			return err
		}
		return tx.AppendJobEvent(job.ID, job.UserID, p.AttemptID, "job_started", map[string]any{
			"permitId": p.PermitID,
		}, now)
	})
}

func (s *Service) handleJobProgress(ctx context.Context, sess *Session, p bridgedto.JobProgressPayload, now time.Time) error {
	tail, truncated := bridgesvc.TruncateUTF8Tail(p.OutputTail, bridgedto.MaxOutputTailBytes)
	pct := p.ProgressPct
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return s.repo.Transaction(ctx, func(tx *bridgerepo.Store) error {
		job, err := tx.JobForDeviceSession(p.JobID, sess.DeviceID, sess.UserID)
		if err != nil {
			return err
		}
		if bridgesvc.IsTerminalPhase(job.ExecutionPhase) {
			return nil
		}
		updates := map[string]any{
			"output_tail":      tail,
			"output_truncated": job.OutputTruncated || truncated || p.Truncated,
			"updated_at":       now,
		}
		if p.ProgressPct > 0 {
			updates["progress_pct"] = pct
		}
		if msg := bridgesvc.SanitizeText(p.Message, 240, ""); msg != "" {
			updates["progress_message"] = msg
		} else if st := bridgesvc.SanitizeText(p.Stage, 120, ""); st != "" {
			updates["progress_message"] = st
		}
		return tx.UpdateJobFields(job.ID, updates)
	})
}

func (s *Service) handleJobReceipt(ctx context.Context, sess *Session, p bridgedto.JobReceiptPayload, now time.Time) error {
	if p.ReceiptDigest == "" {
		p.ReceiptDigest = bridgesvc.ComputeReceiptDigest(p)
	}
	tail, truncated := bridgesvc.TruncateUTF8Tail(p.OutputTail, bridgedto.MaxOutputTailBytes)
	truncated = truncated || p.Truncated
	outcome := p.Outcome
	if outcome != bridgedto.PhaseSucceeded && outcome != bridgedto.PhaseFailed &&
		outcome != bridgedto.PhaseCancelled && outcome != bridgedto.PhaseRejected {
		outcome = bridgedto.PhaseFailed
	}
	var ackPayload json.RawMessage
	err := s.repo.Transaction(ctx, func(tx *bridgerepo.Store) error {
		job, err := tx.JobForDeviceSession(p.JobID, sess.DeviceID, sess.UserID)
		if err != nil {
			return err
		}
		attempt, err := tx.AttemptForJobDevice(p.AttemptID, job.ID, sess.DeviceID)
		if err != nil {
			return err
		}
		if p.CallHash != "" && attempt.CallHash != p.CallHash {
			return errors.New("receipt callHash mismatch")
		}
		// 人工已核对结单或任务已进入终态时，迟到重连的设备回执仅记审计事件并下发 Ack 清理客户端重放队列，严禁覆写人工结论。
		if job.ReconcileState == bridgedto.ReconcileHumanReconciled || bridgesvc.IsTerminalPhase(job.ExecutionPhase) {
			if err := tx.AppendJobEvent(job.ID, job.UserID, attempt.ID, "late_receipt_ignored_after_terminal", map[string]any{
				"existingPhase":     job.ExecutionPhase,
				"existingReconcile": job.ReconcileState,
				"incomingOutcome":   outcome,
				"incomingDigest":    p.ReceiptDigest,
			}, now); err != nil {
				return err
			}
			ackPayload, _ = json.Marshal(bridgedto.ReceiptCommittedPayload{
				JobID:         job.ID,
				AttemptID:     attempt.ID,
				ReceiptDigest: p.ReceiptDigest,
			})
			return nil
		}
		if attempt.ReceiptDigest != "" {
			if attempt.ReceiptDigest == p.ReceiptDigest {
				ackPayload, _ = json.Marshal(bridgedto.ReceiptCommittedPayload{
					JobID:         job.ID,
					AttemptID:     attempt.ID,
					ReceiptDigest: attempt.ReceiptDigest,
				})
				return nil
			}
			return tx.AppendJobEvent(job.ID, job.UserID, attempt.ID, "receipt_conflict_quarantined", map[string]any{
				"existingDigest": attempt.ReceiptDigest,
				"incomingDigest": p.ReceiptDigest,
			}, now)
		}
		cancelStatus := p.CancelStatus
		if job.CancelIntent == bridgedto.CancelRequested && outcome == bridgedto.PhaseSucceeded {
			cancelStatus = bridgedto.CancelTooLate
		}
		if cancelStatus == "" {
			cancelStatus = job.CancelIntent
		}
		effectState := p.EffectState
		if effectState == "" {
			effectState = bridgedto.EffectPossible
		}
		resultJSON := ""
		if len(p.ResultJSON) > 0 && len(p.ResultJSON) <= bridgedto.MaxJobPayloadBytes && json.Valid(p.ResultJSON) {
			resultJSON = string(p.ResultJSON)
		}
		if err := tx.UpdateAttemptFields(attempt.ID, map[string]any{
			"execution_phase": outcome,
			"reconcile_state": bridgedto.ReconcileObserved,
			"cancel_intent":   cancelStatus,
			"effect_state":    effectState,
			"external_ref":    bridgesvc.SanitizeText(p.ExternalRef, 160, attempt.ExternalRef),
			"receipt_digest":  p.ReceiptDigest,
			"finished_at":     now,
			"updated_at":      now,
		}); err != nil {
			return err
		}
		outArtJSON := ""
		if len(p.Artifacts) > 0 {
			if raw, mErr := json.Marshal(p.Artifacts); mErr == nil {
				outArtJSON = string(raw)
			}
		}
		jobUpdates := map[string]any{
			"execution_phase":       outcome,
			"reconcile_state":       bridgedto.ReconcileObserved,
			"cancel_intent":         cancelStatus,
			"effect_state":          effectState,
			"output_tail":           tail,
			"output_truncated":      truncated,
			"output_artifacts_json": outArtJSON,
			"result_json":           resultJSON,
			"exit_code":             p.ExitCode,
			"error_reason":          bridgesvc.SanitizeText(p.ErrorReason, 64, ""),
			"error_message":         bridgesvc.SanitizeText(p.ErrorMessage, 500, ""),
			"completed_at":          now,
			"updated_at":            now,
		}
		if outcome == bridgedto.PhaseSucceeded {
			jobUpdates["progress_pct"] = 100
		}
		if err := tx.UpdateJobFields(job.ID, jobUpdates); err != nil {
			return err
		}
		_ = tx.AckOutboxForAttempt(sess.DeviceID, job.ID, attempt.ID, "", now)
		ackPayload, _ = json.Marshal(bridgedto.ReceiptCommittedPayload{
			JobID:         job.ID,
			AttemptID:     attempt.ID,
			ReceiptDigest: p.ReceiptDigest,
		})
		return tx.AppendJobEvent(job.ID, job.UserID, attempt.ID, "receipt_committed", map[string]any{
			"outcome":       outcome,
			"cancelStatus":  cancelStatus,
			"effectState":   effectState,
			"exitCode":      p.ExitCode,
			"receiptDigest": p.ReceiptDigest,
			"untrustedData": true,
		}, now)
	})
	if err != nil {
		return err
	}
	if len(ackPayload) > 0 {
		s.hub.SendLocal(sess.DeviceID, bridgedto.Envelope{
			Protocol:  bridgedto.ControlProtocolVersion,
			MessageID: bridgesvc.NewPrefixedID(bridgedto.IDPrefixOutbox),
			Type:      bridgedto.MsgReceiptCommitted,
			Payload:   ackPayload,
			IssuedAt:  now,
		})
	}
	s.drainQueuedJobsForDevice(ctx, sess.DeviceID)
	return nil
}

// handleReconcileSnapshot 处理设备断线重连后上报的本机尝试账本快照：
// 任何已获得 StartPermit 但本机账本缺失的尝试一律标记为 outcome_unknown 等待人工核对，严禁自动重跑。
func (s *Service) handleReconcileSnapshot(ctx context.Context, sess *Session, p bridgedto.ReconcileSnapshotPayload, now time.Time) error {
	deviceSide := make(map[string]bridgedto.ReconcileAttemptSummary, len(p.Attempts))
	for _, a := range p.Attempts {
		deviceSide[a.AttemptID] = a
	}
	active, err := s.repo.WithContext(ctx).ActiveAttemptsForDevice(sess.DeviceID)
	if err != nil {
		return err
	}
	var joinErr error
	for _, attempt := range active {
		if _, seen := deviceSide[attempt.ID]; seen {
			continue
		}
		if attempt.ExecutionPhase == bridgedto.PhaseStartAuthorized ||
			attempt.ExecutionPhase == bridgedto.PhaseStarting ||
			attempt.ExecutionPhase == bridgedto.PhaseSubmitted ||
			attempt.ExecutionPhase == bridgedto.PhaseRunning {
			txErr := s.repo.Transaction(ctx, func(tx *bridgerepo.Store) error {
				if err := tx.UpdateJobFields(attempt.JobID, map[string]any{
					"reconcile_state": bridgedto.ReconcileOutcomeUnknown,
					"updated_at":      now,
				}); err != nil {
					return err
				}
				if err := tx.UpdateAttemptFields(attempt.ID, map[string]any{
					"reconcile_state": bridgedto.ReconcileOutcomeUnknown,
					"updated_at":      now,
				}); err != nil {
					return err
				}
				return tx.AppendJobEvent(attempt.JobID, attempt.UserID, attempt.ID, "reconcile_missing_unknown", map[string]any{
					"message": "重连对账时设备账本缺少该已授权尝试记录，已标记为结果未知，请人工核对（不会自动重跑）",
				}, now)
			})
			if txErr != nil {
				joinErr = errors.Join(joinErr, txErr)
			}
		}
	}
	return joinErr
}
