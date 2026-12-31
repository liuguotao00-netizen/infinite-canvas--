package gate

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mfncanvas/bridge/internal/adapters"
	"mfncanvas/bridge/internal/artifacts"
	"mfncanvas/bridge/internal/ledger"
	"mfncanvas/bridge/internal/protocol"
	"mfncanvas/bridge/internal/runners/comfyui"
	"mfncanvas/bridge/internal/runners/jianying"
	"mfncanvas/bridge/internal/runners/mediaqa"
	"mfncanvas/bridge/internal/runners/rag"
)

// finalizeReceipt 将终态执行结果计算不可变摘要后写入 SQLite receipt_outbox，并异步推送至云端等待确认。
func (g *Gate) finalizeReceipt(rec ledger.AttemptRecord, receipt protocol.JobReceiptPayload) {
	if fresh, err := g.ledger.GetAttempt(rec.AttemptID); err == nil && fresh.CancelRequested && receipt.Outcome == protocol.PhaseSucceeded {
		receipt.CancelStatus = protocol.CancelTooLate
	}
	receipt.FinishedAt = time.Now().UTC()
	receipt.ReceiptDigest = protocol.ComputeReceiptDigest(receipt)
	if err := g.ledger.QueueReceipt(receipt); err != nil {
		return
	}
	g.mu.Lock()
	delete(g.progress, rec.AttemptID)
	g.mu.Unlock()
	switch receipt.Outcome {
	case protocol.PhaseSucceeded:
		g.Log("info", "job", rec.JobID, rec.AttemptID, rec.Command, "任务执行成功，正在回传结果至云端")
	case protocol.PhaseCancelled:
		g.Log("warn", "job", rec.JobID, rec.AttemptID, rec.Command, "任务已停止并取消")
	default:
		msg := firstNonEmptyStr(receipt.ErrorMessage, receipt.ErrorReason, "未知原因")
		g.Log("error", "job", rec.JobID, rec.AttemptID, rec.Command, "任务执行失败："+msg)
	}
	_ = g.emit(protocol.MsgJobReceipt, receipt)
}

// BuildReconcileSnapshot 从本地 SQLite WAL 账本构造断线重连核对快照（reconcile.snapshot）。
// 若某条记录在上一轮进程崩溃前已进入 starting/running 但当前进程内无活跃协程，保留其最后持久化阶段供云端标为 outcome_unknown，绝不自动重跑。
func (g *Gate) BuildReconcileSnapshot() (protocol.ReconcileSnapshotPayload, error) {
	attempts, err := g.ledger.ListAttemptsForReconcile()
	if err != nil {
		return protocol.ReconcileSnapshotPayload{}, err
	}
	g.mu.Lock()
	activeSet := make(map[string]bool, len(g.running))
	for attemptID := range g.running {
		activeSet[attemptID] = true
	}
	g.mu.Unlock()

	filtered := make([]protocol.ReconcileAttemptSummary, 0, len(attempts))
	for _, item := range attempts {
		if activeSet[item.AttemptID] && (item.ExecutionPhase == protocol.PhaseStarting || item.ExecutionPhase == protocol.PhaseSubmitted) {
			item.ExecutionPhase = protocol.PhaseRunning
		}
		filtered = append(filtered, item)
	}
	return protocol.ReconcileSnapshotPayload{
		BootID:      g.bootID,
		DaemonID:    g.daemonID,
		Attempts:    filtered,
		RequestedAt: time.Now().UTC(),
	}, nil
}

// ReplayPendingReceipts 在 WSS 重连成功后重放 receipt_outbox 中尚未收到 receipt.committed 确认的终态回执。
func (g *Gate) ReplayPendingReceipts() (int, error) {
	receipts, err := g.ledger.PendingReceipts()
	if err != nil {
		return 0, err
	}
	replayed := 0
	for _, r := range receipts {
		if err := g.emit(protocol.MsgJobReceipt, r); err == nil {
			replayed++
		}
	}
	return replayed, nil
}

// HandleReceiptCommitted 处理云端回传的 receipt.committed 确认帧并标记本地 SQLite Outbox 已送达。
func (g *Gate) HandleReceiptCommitted(env protocol.Envelope) error {
	var ack protocol.ReceiptCommittedPayload
	if err := json.Unmarshal(env.Payload, &ack); err != nil {
		return err
	}
	if ack.AttemptID == "" {
		return nil
	}
	if err := g.ledger.MarkReceiptAcked(ack.AttemptID); err != nil {
		return err
	}
	g.Log("info", "job", ack.JobID, ack.AttemptID, "", "任务回执已确认送达云端")
	return nil
}

// SweepExpiredElevations 清理已超时的越界确认弹窗并向云端发送拒绝帧。
func (g *Gate) SweepExpiredElevations(now time.Time) int {
	g.mu.Lock()
	var expiredIDs []string
	for id, pending := range g.elevations {
		if !now.Before(pending.item.ExpiresAt) {
			expiredIDs = append(expiredIDs, id)
		}
	}
	g.mu.Unlock()

	swept := 0
	for _, id := range expiredIDs {
		if ok, _ := g.ResolveElevation(id, "deny"); ok {
			swept++
		}
	}
	return swept
}

func (g *Gate) popTransfers(attemptID string) transferRefs {
	g.mu.Lock()
	defer g.mu.Unlock()
	tr := g.transfers[attemptID]
	delete(g.transfers, attemptID)
	return tr
}

func (g *Gate) emitProgressPct(jobID, attemptID string, pct int, msg string) {
	g.mu.Lock()
	p := g.progress[attemptID]
	p.Pct = pct
	p.Message = msg
	g.progress[attemptID] = p
	g.mu.Unlock()
	g.Log("info", "job", jobID, attemptID, "", fmt.Sprintf("进度 %d%%：%s", pct, msg))
	_ = g.emit(protocol.MsgJobProgress, protocol.JobProgressPayload{
		JobID:       jobID,
		AttemptID:   attemptID,
		ProgressPct: pct,
		Message:     msg,
	})
}

func (g *Gate) downloadInputArtifacts(ctx context.Context, inputs []protocol.ArtifactRef) (map[string]string, error) {
	files := make(map[string]string, len(inputs)*2)
	origin := g.ServerOrigin()
	for _, ref := range inputs {
		localPath, err := artifacts.DownloadToCache(ctx, g.homeDir, origin, ref)
		if err != nil {
			return nil, err
		}
		files[filepath.Base(ref.Filename)] = localPath
		files[ref.ArtifactID] = localPath
	}
	return files, nil
}

func (g *Gate) executeJianyingDraft(ctx context.Context, rec ledger.AttemptRecord, receipt *protocol.JobReceiptPayload) {
	cfg, _ := adapters.LoadConfig(g.homeDir)
	draftsDir := adapters.ResolveJianyingDraftsDir(cfg.Jianying)
	if draftsDir == "" {
		draftsDir = filepath.Join(g.homeDir, "jianying-drafts")
	}
	var args jianying.DraftArgs
	if err := json.Unmarshal([]byte(rec.ArgumentsJSON), &args); err != nil {
		receipt.ErrorReason = protocol.ReasonInvalidPayload
		receipt.ErrorMessage = err.Error()
		return
	}
	tr := g.popTransfers(rec.AttemptID)
	g.emitProgressPct(rec.JobID, rec.AttemptID, 20, "正在拉取跨设备媒体素材…")
	mediaFiles, err := g.downloadInputArtifacts(ctx, tr.inputs)
	if err != nil {
		receipt.ErrorReason = protocol.ReasonArtifactError
		receipt.ErrorMessage = err.Error()
		return
	}
	zipOut := ""
	if len(tr.uploads) > 0 {
		zipOut = filepath.Join(g.homeDir, "artifact-cache", rec.AttemptID+".zip")
		defer func() { _ = os.Remove(zipOut) }()
	}
	g.emitProgressPct(rec.JobID, rec.AttemptID, 60, "正在生成剪映草稿工程…")
	res, err := jianying.BuildDraft(draftsDir, args, mediaFiles, zipOut)
	if err != nil {
		receipt.ErrorMessage = err.Error()
		return
	}
	if len(tr.uploads) > 0 && zipOut != "" {
		g.emitProgressPct(rec.JobID, rec.AttemptID, 85, "正在回传剪映草稿压缩包…")
		uploaded, uerr := artifacts.UploadFile(ctx, g.ServerOrigin(), tr.uploads[0], zipOut, "application/zip")
		if uerr != nil {
			receipt.ErrorReason = protocol.ReasonArtifactError
			receipt.ErrorMessage = uerr.Error()
			return
		}
		receipt.Artifacts = append(receipt.Artifacts, uploaded)
	}
	raw, _ := json.Marshal(res)
	receipt.ResultJSON = raw
	receipt.Outcome = protocol.PhaseSucceeded
	receipt.EffectState = protocol.EffectConfirmed
}

func (g *Gate) executeRAGSearch(ctx context.Context, rec ledger.AttemptRecord, receipt *protocol.JobReceiptPayload) {
	cfg, _ := adapters.LoadConfig(g.homeDir)
	var args rag.SearchArgs
	if err := json.Unmarshal([]byte(rec.ArgumentsJSON), &args); err != nil {
		receipt.ErrorReason = protocol.ReasonInvalidPayload
		receipt.ErrorMessage = err.Error()
		return
	}
	g.emitProgressPct(rec.JobID, rec.AttemptID, 40, "正在检索本机知识库…")
	res, err := rag.Search(ctx, cfg.RAG, args)
	if err != nil {
		receipt.ErrorMessage = err.Error()
		return
	}
	raw, _ := json.Marshal(res)
	receipt.ResultJSON = raw
	receipt.Outcome = protocol.PhaseSucceeded
	receipt.EffectState = protocol.EffectNoneProven
}

func (g *Gate) executeRAGIngest(rec ledger.AttemptRecord, receipt *protocol.JobReceiptPayload) {
	cfg, _ := adapters.LoadConfig(g.homeDir)
	var args rag.IngestArgs
	if err := json.Unmarshal([]byte(rec.ArgumentsJSON), &args); err != nil {
		receipt.ErrorReason = protocol.ReasonInvalidPayload
		receipt.ErrorMessage = err.Error()
		return
	}
	res, err := rag.Ingest(cfg.RAG, args)
	if err != nil {
		receipt.ErrorMessage = err.Error()
		return
	}
	raw, _ := json.Marshal(res)
	receipt.ResultJSON = raw
	receipt.Outcome = protocol.PhaseSucceeded
	receipt.EffectState = protocol.EffectConfirmed
}

func (g *Gate) executeComfyUI(ctx context.Context, rec ledger.AttemptRecord, receipt *protocol.JobReceiptPayload) {
	cfg, _ := adapters.LoadConfig(g.homeDir)
	var args comfyui.RunArgs
	if err := json.Unmarshal([]byte(rec.ArgumentsJSON), &args); err != nil {
		receipt.ErrorReason = protocol.ReasonInvalidPayload
		receipt.ErrorMessage = err.Error()
		return
	}
	tr := g.popTransfers(rec.AttemptID)
	dlDir := filepath.Join(g.homeDir, "artifact-cache", rec.AttemptID+"-comfy")
	defer func() { _ = os.RemoveAll(dlDir) }()
	res, err := comfyui.RunWorkflow(ctx, cfg.ComfyUI.Endpoint, args, dlDir, func(pct int, msg string) {
		g.emitProgressPct(rec.JobID, rec.AttemptID, pct, msg)
	})
	if err != nil {
		if ctx.Err() != nil {
			receipt.Outcome = protocol.PhaseCancelled
			receipt.CancelStatus = protocol.CancelConfirmed
		}
		receipt.ErrorMessage = err.Error()
		return
	}
	if len(tr.uploads) > 0 && res.LocalPath != "" {
		uploaded, uerr := artifacts.UploadFile(ctx, g.ServerOrigin(), tr.uploads[0], res.LocalPath, "")
		if uerr != nil {
			receipt.ErrorReason = protocol.ReasonArtifactError
			receipt.ErrorMessage = uerr.Error()
			return
		}
		receipt.Artifacts = append(receipt.Artifacts, uploaded)
	}
	raw, _ := json.Marshal(res)
	receipt.ResultJSON = raw
	receipt.Outcome = protocol.PhaseSucceeded
	receipt.EffectState = protocol.EffectConfirmed
}

func (g *Gate) executeMediaInspect(ctx context.Context, rec ledger.AttemptRecord, receipt *protocol.JobReceiptPayload) {
	tr := g.popTransfers(rec.AttemptID)
	mediaFiles, err := g.downloadInputArtifacts(ctx, tr.inputs)
	if err != nil {
		receipt.ErrorReason = protocol.ReasonArtifactError
		receipt.ErrorMessage = err.Error()
		return
	}
	var targetPath, displayName string
	for _, ref := range tr.inputs {
		targetPath = mediaFiles[ref.ArtifactID]
		displayName = ref.Filename
		break
	}
	if targetPath == "" {
		receipt.ErrorReason = protocol.ReasonInvalidPayload
		receipt.ErrorMessage = "请通过 inputArtifacts 指定要质检的媒体产物"
		return
	}
	rep, err := mediaqa.InspectFile(ctx, targetPath, displayName)
	if err != nil {
		receipt.ErrorMessage = err.Error()
		return
	}
	raw, _ := json.Marshal(rep)
	receipt.ResultJSON = raw
	receipt.Outcome = protocol.PhaseSucceeded
	receipt.EffectState = protocol.EffectNoneProven
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
