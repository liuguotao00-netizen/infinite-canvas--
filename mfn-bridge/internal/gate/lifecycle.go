package gate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"mfncanvas/bridge/internal/ledger"
	"mfncanvas/bridge/internal/protocol"
	"mfncanvas/bridge/internal/runners/mcphost"
	"mfncanvas/bridge/internal/runners/probe"
)

func (g *Gate) HandleOffer(env protocol.Envelope) error {
	var offer protocol.JobOfferPayload
	if err := json.Unmarshal(env.Payload, &offer); err != nil {
		return err
	}
	if len(offer.InputArtifacts) > 0 || len(offer.UploadTargets) > 0 {
		g.mu.Lock()
		g.transfers[offer.AttemptID] = transferRefs{inputs: offer.InputArtifacts, uploads: offer.UploadTargets}
		g.mu.Unlock()
	}
	if existing, err := g.ledger.GetAttempt(offer.AttemptID); err == nil {
		// 服务端 Outbox 重传同一 MessageID 时：若仍停留在 prepared 等待 start_permit，重发 prepared 自愈网络丢帧。
		if existing.ExecutionPhase == protocol.PhasePrepared && existing.PermitID == "" && !existing.CancelRequested {
			g.mu.Lock()
			g.preparedAt[offer.AttemptID] = time.Now()
			g.mu.Unlock()
			return g.sendPrepared(offer, existing.PreparedNonce, existing.GrantRevision)
		}
		return nil
	}
	inserted, err := g.ledger.RecordInboxMessage(env.MessageID)
	if err != nil {
		return err
	}
	if !inserted {
		return nil
	}
	grant, err := g.ledger.LoadGrant()
	if err != nil {
		return err
	}
	reason, detail := g.evaluateEnvelope(grant, offer)
	if reason != "" {
		g.Log("warn", "elevation", offer.JobID, offer.AttemptID, offer.Command, "任务超出当前信任范围，等待你在本机确认："+detail)
		return g.queueElevation(offer, grant, reason, detail)
	}
	g.Log("info", "job", offer.JobID, offer.AttemptID, offer.Command, "收到来自云端工作台的任务，正在校验本地策略")
	return g.prepareAttempt(offer, grant.GrantRevision)
}

func (g *Gate) queueElevation(offer protocol.JobOfferPayload, grant ledger.LocalTrustProfile, reason, detail string) error {
	exp := time.Now().UTC().Add(protocol.ElevationWaitTimeout)
	rec := ledger.AttemptRecord{
		AttemptID:          offer.AttemptID,
		JobID:              offer.JobID,
		Command:            offer.Command,
		CallHash:           offer.CallHash,
		GrantRevision:      grant.GrantRevision,
		ExecutionPhase:     protocol.PhaseAwaitingLocalElevation,
		TimeoutSec:         offer.TimeoutSec,
		ArgumentsJSON:      string(offer.Arguments),
		ElevationReason:    reason,
		ElevationDetail:    detail,
		ElevationExpiresAt: &exp,
	}
	if err := g.ledger.SaveAttempt(rec); err != nil {
		return err
	}
	item := ledger.ElevationItem{
		AttemptID:     offer.AttemptID,
		JobID:         offer.JobID,
		Command:       offer.Command,
		Reason:        reason,
		Detail:        detail,
		Summary:       summarizeOffer(offer),
		ArgumentsJSON: string(offer.Arguments),
		ExpiresAt:     exp,
	}
	g.mu.Lock()
	timer := time.AfterFunc(protocol.ElevationWaitTimeout, func() {
		_, _ = g.ResolveElevation(offer.AttemptID, "deny")
	})
	g.elevations[offer.AttemptID] = &pendingElevation{item: item, offer: offer, timer: timer}
	g.mu.Unlock()
	return g.emit(protocol.MsgJobElevationRequired, protocol.JobElevationRequiredPayload{
		JobID:         offer.JobID,
		AttemptID:     offer.AttemptID,
		Reason:        reason,
		Detail:        detail,
		GrantRevision: grant.GrantRevision,
		ExpiresInSec:  int(protocol.ElevationWaitTimeout.Seconds()),
	})
}

// ResolveElevation 处理本机三态越界审批："allow_once" | "allow_and_trust" | "deny"。
func (g *Gate) ResolveElevation(attemptID, decision string) (bool, error) {
	decision = strings.ToLower(strings.TrimSpace(decision))
	if decision != "allow_once" && decision != "allow_and_trust" && decision != "deny" {
		return false, fmt.Errorf("无效的审批决策 %q（仅允许 allow_once | allow_and_trust | deny）", decision)
	}
	g.mu.Lock()
	pending, ok := g.elevations[attemptID]
	if ok {
		delete(g.elevations, attemptID)
		pending.timer.Stop()
	}
	g.mu.Unlock()
	if !ok {
		return false, errors.New("未找到待确认的提权请求或已处理")
	}
	if decision == "deny" {
		g.Log("warn", "elevation", pending.offer.JobID, attemptID, pending.offer.Command, "你已在本机拒绝此次越界请求")
		rec, err := g.ledger.GetAttempt(attemptID)
		if err == nil {
			rec.ExecutionPhase = protocol.PhaseRejected
			_ = g.ledger.SaveAttempt(*rec)
		}
		_ = g.emit(protocol.MsgJobRejected, protocol.JobRejectedPayload{
			JobID:     pending.offer.JobID,
			AttemptID: attemptID,
			Reason:    protocol.ReasonDeniedByLocalPolicy,
			Detail:    "用户已在本机拒绝此次越界请求",
		})
		return true, nil
	}
	grant, err := g.ledger.LoadGrant()
	if err != nil {
		return false, err
	}
	if decision == "allow_and_trust" {
		if err := g.expandGrantForOffer(&grant, pending.offer); err != nil {
			return false, err
		}
		grant.GrantRevision++
		if err := g.ledger.SaveGrant(grant); err != nil {
			return false, err
		}
		snap := g.BuildSnapshot(context.Background())
		_ = g.emit(protocol.MsgCapabilitiesSnapshot, snap)
	}
	g.mu.Lock()
	g.overrides[attemptID] = pending.offer.CallHash
	g.mu.Unlock()
	g.Log("info", "elevation", pending.offer.JobID, attemptID, pending.offer.Command, "已确认放行，正在通知云端签发启动许可")
	return true, g.prepareAttempt(pending.offer, grant.GrantRevision)
}

func (g *Gate) prepareAttempt(offer protocol.JobOfferPayload, grantRevision int64) error {
	nonce, err := protocol.GenerateOpaqueToken("np_", 16)
	if err != nil {
		return err
	}
	rec := ledger.AttemptRecord{
		AttemptID:      offer.AttemptID,
		JobID:          offer.JobID,
		Command:        offer.Command,
		CallHash:       offer.CallHash,
		GrantRevision:  grantRevision,
		PreparedNonce:  nonce,
		ExecutionPhase: protocol.PhasePrepared,
		TimeoutSec:     offer.TimeoutSec,
		ArgumentsJSON:  string(offer.Arguments),
	}
	if err := g.ledger.SaveAttempt(rec); err != nil {
		return err
	}
	g.mu.Lock()
	g.preparedAt[offer.AttemptID] = time.Now()
	g.mu.Unlock()
	g.Log("info", "job", offer.JobID, offer.AttemptID, offer.Command, "本地校验通过，已就绪等待云端派发许可")
	return g.sendPrepared(offer, nonce, grantRevision)
}

func (g *Gate) sendPrepared(offer protocol.JobOfferPayload, nonce string, grantRevision int64) error {
	return g.emit(protocol.MsgJobPrepared, protocol.JobPreparedPayload{
		JobID:         offer.JobID,
		AttemptID:     offer.AttemptID,
		PreparedNonce: nonce,
		GrantRevision: grantRevision,
		BootID:        g.bootID,
		DaemonID:      g.daemonID,
	})
}

func (g *Gate) HandleStartPermit(env protocol.Envelope) error {
	var permit protocol.JobStartPermitPayload
	if err := json.Unmarshal(env.Payload, &permit); err != nil {
		return err
	}
	rec, err := g.ledger.GetAttempt(permit.AttemptID)
	if err != nil {
		return nil
	}
	if rec.ReceiptDigest != "" {
		var r protocol.JobReceiptPayload
		if json.Unmarshal([]byte(rec.ReceiptJSON), &r) == nil {
			return g.emit(protocol.MsgJobReceipt, r)
		}
		return nil
	}
	if rec.ExecutionPhase != protocol.PhasePrepared || rec.CancelRequested {
		return nil
	}
	if rec.PreparedNonce != permit.PreparedNonce || rec.CallHash != permit.CallHash {
		return g.rejectPermit(permit, protocol.ReasonCapabilityMismatch, "启动许可校验失败（nonce 或 callHash 不匹配）")
	}
	g.mu.Lock()
	prepTime, hasPrep := g.preparedAt[permit.AttemptID]
	delete(g.preparedAt, permit.AttemptID)
	overrideHash, hasOverride := g.overrides[permit.AttemptID]
	delete(g.overrides, permit.AttemptID)
	g.mu.Unlock()
	if !hasPrep || time.Since(prepTime) > protocol.MaxStartPermitWindow+5*time.Second {
		return g.rejectPermit(permit, protocol.ReasonGrantExpired, "启动许可 30 秒单调时钟窗口已过期，请重新发起")
	}
	grant, err := g.ledger.LoadGrant()
	if err != nil {
		return err
	}
	if grant.GrantRevision != permit.GrantRevision && !(hasOverride && overrideHash == permit.CallHash) {
		return g.rejectPermit(permit, protocol.ReasonGrantRevisionMismatch, "本机信任范围已更新，旧启动许可已作废")
	}
	committed, err := g.ledger.CommitStarting(permit.AttemptID, permit.PermitID)
	if err != nil || !committed {
		return err
	}
	startedAt := time.Now().UTC()
	g.mu.Lock()
	g.progress[permit.AttemptID] = LiveProgress{StartedAt: startedAt, Message: "正在执行"}
	g.mu.Unlock()
	g.Log("info", "job", permit.JobID, permit.AttemptID, rec.Command, "开始执行任务")
	_ = g.emit(protocol.MsgJobStarted, protocol.JobStartedPayload{
		JobID:     permit.JobID,
		AttemptID: permit.AttemptID,
		PermitID:  permit.PermitID,
		StartedAt: startedAt,
	})
	runCtx, cancel := context.WithCancel(context.Background())
	g.mu.Lock()
	g.running[permit.AttemptID] = cancel
	g.mu.Unlock()
	go func() {
		defer func() {
			cancel()
			g.mu.Lock()
			delete(g.running, permit.AttemptID)
			g.mu.Unlock()
		}()
		g.executeCommittedAttempt(runCtx, *rec, grant, permit)
	}()
	return nil
}

func (g *Gate) rejectPermit(permit protocol.JobStartPermitPayload, reason, detail string) error {
	if rec, err := g.ledger.GetAttempt(permit.AttemptID); err == nil {
		rec.ExecutionPhase = protocol.PhaseRejected
		_ = g.ledger.SaveAttempt(*rec)
	}
	return g.emit(protocol.MsgJobRejected, protocol.JobRejectedPayload{
		JobID:     permit.JobID,
		AttemptID: permit.AttemptID,
		Reason:    reason,
		Detail:    detail,
	})
}

func (g *Gate) HandleCancel(env protocol.Envelope) error {
	var cancelReq protocol.JobCancelPayload
	if err := json.Unmarshal(env.Payload, &cancelReq); err != nil {
		return err
	}
	g.mu.Lock()
	if pending, ok := g.elevations[cancelReq.AttemptID]; ok {
		delete(g.elevations, cancelReq.AttemptID)
		pending.timer.Stop()
	}
	cancelFn := g.running[cancelReq.AttemptID]
	g.mu.Unlock()

	if rec, err := g.ledger.GetAttempt(cancelReq.AttemptID); err == nil {
		rec.CancelRequested = true
		if rec.ExecutionPhase == protocol.PhasePrepared || rec.ExecutionPhase == protocol.PhaseAwaitingLocalElevation {
			rec.ExecutionPhase = protocol.PhaseCancelled
		}
		_ = g.ledger.SaveAttempt(*rec)
	}
	if cancelFn != nil {
		cancelFn()
	}
	return nil
}

func (g *Gate) CancelLocal(attemptID string) {
	g.mu.Lock()
	cancelFn := g.running[attemptID]
	g.mu.Unlock()
	if cancelFn != nil {
		g.Log("warn", "job", "", attemptID, "", "已在本机触发紧急停止")
		cancelFn()
	}
}

func (g *Gate) executeCommittedAttempt(ctx context.Context, rec ledger.AttemptRecord, grant ledger.LocalTrustProfile, permit protocol.JobStartPermitPayload) {
	timeout := time.Duration(max(permit.TimeoutSec, 1)) * time.Second
	receipt := protocol.JobReceiptPayload{
		JobID:         rec.JobID,
		AttemptID:     rec.AttemptID,
		CallHash:      rec.CallHash,
		Outcome:       protocol.PhaseFailed,
		EffectState:   protocol.EffectPossible,
		CancelStatus:  protocol.CancelNotRequested,
		UntrustedData: true,
	}
	switch rec.Command {
	case protocol.CmdProbeSystem:
		p := probe.DetectWithHome(ctx, g.homeDir, g.keystore)
		raw, _ := json.Marshal(p)
		receipt.Outcome = protocol.PhaseSucceeded
		receipt.EffectState = protocol.EffectNoneProven
		receipt.ResultJSON = raw
	case protocol.CmdJianyingCreateDraft:
		g.executeJianyingDraft(ctx, rec, &receipt)
	case protocol.CmdRAGSearch:
		g.executeRAGSearch(ctx, rec, &receipt)
	case protocol.CmdRAGIngest:
		g.executeRAGIngest(rec, &receipt)
	case protocol.CmdComfyUIRun:
		g.executeComfyUI(ctx, rec, &receipt)
	case protocol.CmdMediaInspect:
		g.executeMediaInspect(ctx, rec, &receipt)
	case protocol.CmdMCPListTools:
		g.executeMCPListTools(ctx, grant, &receipt)
	case protocol.CmdMCPCallTool:
		g.executeMCPCallTool(ctx, rec, timeout, &receipt)
	default:
		receipt.ErrorReason = protocol.ReasonCapabilityMismatch
		receipt.ErrorMessage = "不支持的本地命令"
	}
	g.finalizeReceipt(rec, receipt)
}

func (g *Gate) executeMCPListTools(ctx context.Context, grant ledger.LocalTrustProfile, receipt *protocol.JobReceiptPayload) {
	wl := make(map[string]map[string]bool)
	for _, srv := range grant.MCPServers {
		set := make(map[string]bool)
		for _, t := range srv.AllowedTools {
			set[t] = true
		}
		wl[srv.Alias] = set
	}
	servers := mcphost.DiscoverAll(ctx, g.homeDir, wl)
	raw, _ := json.Marshal(map[string]any{"servers": servers})
	receipt.Outcome = protocol.PhaseSucceeded
	receipt.EffectState = protocol.EffectNoneProven
	receipt.ResultJSON = raw
}

func (g *Gate) executeMCPCallTool(ctx context.Context, rec ledger.AttemptRecord, timeout time.Duration, receipt *protocol.JobReceiptPayload) {
	var args mcphost.CallArgs
	if err := json.Unmarshal([]byte(rec.ArgumentsJSON), &args); err != nil {
		receipt.ErrorReason = protocol.ReasonInvalidPayload
		receipt.ErrorMessage = err.Error()
		return
	}
	res, err := mcphost.CallTool(ctx, g.homeDir, args, timeout)
	if err != nil {
		if ctx.Err() != nil {
			receipt.Outcome = protocol.PhaseCancelled
			receipt.CancelStatus = protocol.CancelConfirmed
		}
		receipt.ErrorMessage = err.Error()
		return
	}
	receipt.Outcome = protocol.PhaseSucceeded
	receipt.EffectState = protocol.EffectConfirmed
	receipt.ResultJSON = res
}
