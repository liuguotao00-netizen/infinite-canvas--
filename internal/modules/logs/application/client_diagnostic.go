package application

import (
	"context"
	"log/slog"
	"strings"
	"time"

	logsdto "mfncanvas/internal/modules/logs/dto"
	logsrepository "mfncanvas/internal/modules/logs/repository"
	logssvc "mfncanvas/internal/modules/logs/service"
	audit "mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/kernel"
)

// CreateClientDiagnosticReport 接收已登录用户上报的客户端诊断摘要与事件环缓，
// 经服务端二次脱敏、确定性指纹计算与 64 KiB 体积约束后落库并返回报告编号。
func (svc Service) CreateClientDiagnosticReport(
	ctx context.Context,
	actor Actor,
	req logsdto.CreateClientDiagnosticReportRequest,
) (*logsdto.CreateClientDiagnosticReportResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(actor.ID) == "" {
		return nil, kernel.Unauthorized("未登录")
	}
	store := svc.store.WithContext(ctx)
	username := strings.TrimSpace(actor.Username)
	if username == "" && svc.deps.UsersByIDs != nil {
		if users, err := svc.deps.UsersByIDs(store, []string{actor.ID}); err == nil {
			if info, ok := users[actor.ID]; ok {
				username = strings.TrimSpace(info.Username)
			}
		}
	}
	record := logssvc.BuildClientDiagnosticReport(actor.ID, username, req, time.Now().UTC())
	if err := logsrepository.NewStore(store).CreateClientDiagnosticReport(ctx, record); err != nil {
		return nil, err
	}
	return &logsdto.CreateClientDiagnosticReportResult{
		ID:          record.ID,
		Fingerprint: record.Fingerprint,
		CreatedAt:   record.CreatedAt,
	}, nil
}

// ListClientDiagnosticReports 管理端分页查询客户端诊断列表（不拉取 payload_json，附带近 7 天同指纹聚合计数）。
func (svc Service) ListClientDiagnosticReports(
	ctx context.Context,
	actor Actor,
	filter logsdto.ClientDiagnosticReportFilter,
) (*logsdto.ClientDiagnosticReportPage, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := requireAdminActor(actor); err != nil {
		return nil, err
	}
	if !filter.From.IsZero() && !filter.To.IsZero() && filter.From.After(filter.To) {
		return nil, kernel.BadRequest("开始时间不能晚于结束时间")
	}
	page := filter.Page
	if page <= 0 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize <= 0 || pageSize > 200 {
		pageSize = 20
	}
	filter.Page = page
	filter.PageSize = pageSize

	store := svc.store.WithContext(ctx)
	items, total, err := logsrepository.NewStore(store).ListClientDiagnosticReports(ctx, filter)
	if err != nil {
		return nil, err
	}
	return &logsdto.ClientDiagnosticReportPage{
		Items:    items,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
	}, nil
}

// GetClientDiagnosticReport 管理端查看单条客户端诊断报告完整详情（含完整脱敏 payload）。
func (svc Service) GetClientDiagnosticReport(
	ctx context.Context,
	actor Actor,
	id string,
) (*logsdto.ClientDiagnosticReportDetail, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := requireAdminActor(actor); err != nil {
		return nil, err
	}
	store := svc.store.WithContext(ctx)
	record, sameCount, err := logsrepository.NewStore(store).GetClientDiagnosticReportByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if record == nil {
		return nil, kernel.NewBusinessError(kernel.ReasonNotFound, "诊断报告不存在")
	}
	return &logsdto.ClientDiagnosticReportDetail{
		ID:                   record.ID,
		UserID:               record.UserID,
		Username:             record.Username,
		ProjectID:            record.ProjectID,
		Route:                record.Route,
		Fingerprint:          record.Fingerprint,
		SameFingerprintCount: sameCount,
		Summary:              record.Summary,
		ErrorCount:           record.ErrorCount,
		UserAgent:            record.UserAgent,
		Payload:              logssvc.DecodeClientDiagnosticPayload(record.PayloadJSON),
		CreatedAt:            record.CreatedAt,
	}, nil
}

// CleanupClientDiagnosticReports 管理端手动按保留天数清理过期客户端诊断报告，并记录管理员审计日志。
func (svc Service) CleanupClientDiagnosticReports(
	ctx context.Context,
	actor Actor,
	retentionDays int,
) (*logsdto.DeleteClientDiagnosticReportsResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := requireAdminActor(actor); err != nil {
		return nil, err
	}
	if retentionDays < 0 || retentionDays > logssvc.MaxClientDiagnosticRetentionDays {
		return nil, kernel.BadRequest("保留天数必须在 0 到 365 之间")
	}
	store := svc.store.WithContext(ctx)
	removed, acquired, err := logssvc.DeleteClientDiagnosticReportsOlderThanWithLock(ctx, store, retentionDays)
	if err != nil {
		return nil, err
	}
	if !acquired {
		return nil, kernel.Conflict("客户端诊断清理任务正在执行中，请稍后重试")
	}
	if auditErr := audit.AppendAdminAudit(
		store,
		actor.ID,
		"client_diagnostic.cleanup",
		string(audit.TargetTypeClientDiagnosticReport),
		"",
		"手动清理客户端诊断报告",
		map[string]any{"retentionDays": retentionDays, "removed": removed},
	); auditErr != nil {
		slog.Warn("手动清理客户端诊断报告后写审计失败", "actor_id", actor.ID, "retention_days", retentionDays, "removed", removed, "err", auditErr)
	}
	return &logsdto.DeleteClientDiagnosticReportsResult{
		RetentionDays: retentionDays,
		Removed:       removed,
	}, nil
}

// CleanupExpiredClientDiagnosticReportsSystem 供后台定时清理任务调用，默认清理 7 天前客户端诊断报告。
func (svc Service) CleanupExpiredClientDiagnosticReportsSystem(ctx context.Context, retentionDays int) (int64, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if retentionDays <= 0 {
		retentionDays = logssvc.DefaultClientDiagnosticRetentionDays
	}
	store := svc.store.WithContext(ctx)
	return logssvc.DeleteClientDiagnosticReportsOlderThan(ctx, store, retentionDays)
}

const defaultClientDiagnosticCleanupInterval = time.Hour

// RunClientDiagnosticCleanupWorker 独立无条件运行客户端诊断 7 天过期清理后台 worker：
// 与 api_log_cleanup.Enabled 彻底解耦，启动时立即清理一轮，之后每小时按咨询锁互斥清理一次，
// 收到 ctx 取消信号后立即优雅退出；清理失败记录 slog.Warn，不中断后台循环。
func (svc Service) RunClientDiagnosticCleanupWorker(ctx context.Context) error {
	return svc.runClientDiagnosticCleanupLoop(ctx, defaultClientDiagnosticCleanupInterval, logssvc.DefaultClientDiagnosticRetentionDays)
}

func (svc Service) runClientDiagnosticCleanupLoop(ctx context.Context, interval time.Duration, retentionDays int) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if interval <= 0 {
		interval = defaultClientDiagnosticCleanupInterval
	}
	if retentionDays <= 0 {
		retentionDays = logssvc.DefaultClientDiagnosticRetentionDays
	}
	runOnce := func() {
		if ctx.Err() != nil {
			return
		}
		removed, err := svc.CleanupExpiredClientDiagnosticReportsSystem(ctx, retentionDays)
		if err != nil {
			if ctx.Err() == nil {
				slog.Warn("scheduled client diagnostic cleanup failed", "retention_days", retentionDays, "err", err)
			}
			return
		}
		if removed > 0 {
			slog.Info("scheduled client diagnostic cleanup done", "removed", removed, "retention_days", retentionDays)
		}
	}

	runOnce()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			runOnce()
		}
	}
}
