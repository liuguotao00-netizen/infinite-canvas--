package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	logsdto "mfncanvas/internal/modules/logs/dto"
	logsmodel "mfncanvas/internal/modules/logs/model"
)

const (
	clientDiagnosticDeleteBatchSize  = 1000
	clientDiagnosticFingerprintRange = 7 * 24 * time.Hour
)

// CreateClientDiagnosticReport 写入一条脱敏后的客户端诊断报告。
func (store *Store) CreateClientDiagnosticReport(ctx context.Context, row logsdto.ClientDiagnosticReportRecord) error {
	db := store.WithContext(ctx).DB()
	modelRow := logsmodel.ClientDiagnosticReport{
		ID:          row.ID,
		UserID:      row.UserID,
		Username:    row.Username,
		ProjectID:   row.ProjectID,
		Route:       row.Route,
		Fingerprint: row.Fingerprint,
		Summary:     row.Summary,
		ErrorCount:  row.ErrorCount,
		UserAgent:   row.UserAgent,
		PayloadJSON: row.PayloadJSON,
		CreatedAt:   row.CreatedAt,
	}
	return db.Create(&modelRow).Error
}

// ListClientDiagnosticReports 按条件在服务端分页查询客户端诊断列表（跳过大体积 payload_json），
// 并以单条聚合查询补齐本页每条记录近 7 天同指纹命中次数（零 N+1）。
func (store *Store) ListClientDiagnosticReports(
	ctx context.Context,
	filter logsdto.ClientDiagnosticReportFilter,
) ([]logsdto.ClientDiagnosticReportSummary, int64, error) {
	db := store.WithContext(ctx).DB()
	page := filter.Page
	if page <= 0 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize <= 0 || pageSize > 200 {
		pageSize = 20
	}

	buildQuery := func() *gorm.DB {
		q := db.Model(&logsmodel.ClientDiagnosticReport{})
		if userID := strings.TrimSpace(filter.UserID); userID != "" {
			q = q.Where("user_id = ?", userID)
		}
		if projectID := strings.TrimSpace(filter.ProjectID); projectID != "" {
			q = q.Where("project_id = ?", projectID)
		}
		if fingerprint := strings.TrimSpace(filter.Fingerprint); fingerprint != "" {
			q = q.Where("fingerprint = ?", fingerprint)
		}
		if !filter.From.IsZero() {
			q = q.Where("created_at >= ?", filter.From)
		}
		if !filter.To.IsZero() {
			q = q.Where("created_at <= ?", filter.To)
		}
		if keyword := strings.TrimSpace(filter.Keyword); keyword != "" {
			like := "%" + escapeLikePattern(keyword) + "%"
			q = q.Where(
				`id ILIKE ? ESCAPE '\' OR username ILIKE ? ESCAPE '\' OR user_id ILIKE ? ESCAPE '\' OR project_id ILIKE ? ESCAPE '\' OR route ILIKE ? ESCAPE '\' OR fingerprint ILIKE ? ESCAPE '\' OR summary ILIKE ? ESCAPE '\'`,
				like, like, like, like, like, like, like,
			)
		}
		return q
	}

	var total int64
	if err := buildQuery().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []logsdto.ClientDiagnosticReportSummary{}, 0, nil
	}

	var rows []logsmodel.ClientDiagnosticReport
	if err := buildQuery().
		Omit("PayloadJSON").
		Order("created_at DESC, id DESC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&rows).Error; err != nil {
		return nil, 0, err
	}

	fpCounts, err := countRecentClientDiagnosticFingerprints(db, rows)
	if err != nil {
		return nil, 0, err
	}

	items := make([]logsdto.ClientDiagnosticReportSummary, 0, len(rows))
	for _, row := range rows {
		items = append(items, logsdto.ClientDiagnosticReportSummary{
			ID:                   row.ID,
			UserID:               row.UserID,
			Username:             row.Username,
			ProjectID:            row.ProjectID,
			Route:                row.Route,
			Fingerprint:          row.Fingerprint,
			SameFingerprintCount: fpCounts[row.Fingerprint],
			Summary:              row.Summary,
			ErrorCount:           row.ErrorCount,
			UserAgent:            row.UserAgent,
			CreatedAt:            row.CreatedAt,
		})
	}
	return items, total, nil
}

// GetClientDiagnosticReportByID 按主键查询单条完整客户端诊断报告（含 payload_json 与近 7 天同指纹计数）。
func (store *Store) GetClientDiagnosticReportByID(
	ctx context.Context,
	id string,
) (*logsdto.ClientDiagnosticReportRecord, int64, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, 0, nil
	}
	db := store.WithContext(ctx).DB()
	var row logsmodel.ClientDiagnosticReport
	err := db.Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	var sameCount int64
	if fp := strings.TrimSpace(row.Fingerprint); fp != "" {
		cutoff := time.Now().UTC().Add(-clientDiagnosticFingerprintRange)
		if err := db.Model(&logsmodel.ClientDiagnosticReport{}).
			Where("fingerprint = ? AND created_at >= ?", fp, cutoff).
			Count(&sameCount).Error; err != nil {
			return nil, 0, err
		}
	}
	record := &logsdto.ClientDiagnosticReportRecord{
		ID:          row.ID,
		UserID:      row.UserID,
		Username:    row.Username,
		ProjectID:   row.ProjectID,
		Route:       row.Route,
		Fingerprint: row.Fingerprint,
		Summary:     row.Summary,
		ErrorCount:  row.ErrorCount,
		UserAgent:   row.UserAgent,
		PayloadJSON: row.PayloadJSON,
		CreatedAt:   row.CreatedAt,
	}
	return record, sameCount, nil
}

// DeleteClientDiagnosticReportsBefore 分批清理早于 before 的客户端诊断报告，避免长事务锁表并响应上下文取消。
func (store *Store) DeleteClientDiagnosticReportsBefore(ctx context.Context, before time.Time) (int64, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	db := store.WithContext(ctx).DB()
	var totalRemoved int64
	for {
		if err := ctx.Err(); err != nil {
			return totalRemoved, err
		}
		res := db.Exec(
			`DELETE FROM client_diagnostic_reports
			WHERE ctid IN (
				SELECT ctid FROM client_diagnostic_reports
				WHERE created_at < ?
				LIMIT ?
			)`,
			before,
			clientDiagnosticDeleteBatchSize,
		)
		if res.Error != nil {
			return totalRemoved, res.Error
		}
		totalRemoved += res.RowsAffected
		if res.RowsAffected < clientDiagnosticDeleteBatchSize {
			return totalRemoved, nil
		}
	}
}

func countRecentClientDiagnosticFingerprints(
	db *gorm.DB,
	rows []logsmodel.ClientDiagnosticReport,
) (map[string]int64, error) {
	seen := make(map[string]struct{}, len(rows))
	fingerprints := make([]string, 0, len(rows))
	for _, row := range rows {
		fp := strings.TrimSpace(row.Fingerprint)
		if fp == "" {
			continue
		}
		if _, dup := seen[fp]; dup {
			continue
		}
		seen[fp] = struct{}{}
		fingerprints = append(fingerprints, fp)
	}
	if len(fingerprints) == 0 {
		return map[string]int64{}, nil
	}
	cutoff := time.Now().UTC().Add(-clientDiagnosticFingerprintRange)
	type fpCountRow struct {
		Fingerprint string `gorm:"column:fingerprint"`
		Cnt         int64  `gorm:"column:cnt"`
	}
	var counts []fpCountRow
	if err := db.Model(&logsmodel.ClientDiagnosticReport{}).
		Select("fingerprint, COUNT(*) AS cnt").
		Where("fingerprint IN ? AND created_at >= ?", fingerprints, cutoff).
		Group("fingerprint").
		Scan(&counts).Error; err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(counts))
	for _, item := range counts {
		out[item.Fingerprint] = item.Cnt
	}
	return out, nil
}
