package service

import (
	"errors"
	"fmt"
	"mfncanvas/internal/service/audit"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

type AdminStorageGrantRequest struct {
	Bytes        int64  `json:"bytes"`
	DurationDays int    `json:"durationDays"`
	Note         string `json:"note"`
}

type RevokeStorageGrantRequest struct {
	Reason string `json:"reason"`
}

func validStorageGrantSize(bytes int64, days int) error {
	const maxGrant = int64(100_000) << 30
	if bytes <= 0 || bytes > maxGrant || bytes%(int64(1)<<30) != 0 {
		return errors.New("扩容容量必须是 1-100000 GB 的整数")
	}
	if days < 0 || days > 3650 {
		return errors.New("扩容有效期必须是 0-3650 天（0 表示永久）")
	}
	return nil
}

// UserStorageMetricsFile 文件存储指标块。
type UserStorageMetricsFile struct {
	Label          string `json:"label"`
	Used           int64  `json:"used"`
	Limit          int64  `json:"limit"`
	Unlimited      bool   `json:"unlimited"`
	Base           int64  `json:"base"`
	Granted        int64  `json:"granted"`
	OverLimit      bool   `json:"overLimit"`
	ReadOnly       bool   `json:"readOnly"`
	OverLimitSince string `json:"overLimitSince"`
	ReadOnlyAt     string `json:"readOnlyAt"`
	NextExpiresAt  string `json:"nextExpiresAt"`
}

// UserStorageMetricsDaily 当日上传指标块。
type UserStorageMetricsDaily struct {
	Label string `json:"label"`
	Used  int64  `json:"used"`
	Limit int64  `json:"limit"`
}

// UserStorageMetricsStructured 结构化数据指标块。
type UserStorageMetricsStructured struct {
	Label       string `json:"label"`
	Used        int64  `json:"used"`
	Limit       int64  `json:"limit"`
	CanvasCount int64  `json:"canvasCount"`
	CanvasLimit int64  `json:"canvasLimit"`
	AssetCount  int64  `json:"assetCount"`
	AssetLimit  int64  `json:"assetLimit"`
}

// UserStorageMetricsTask 任务数据指标块。
type UserStorageMetricsTask struct {
	Label      string `json:"label"`
	Bytes      int64  `json:"bytes"`
	BytesLimit int64  `json:"bytesLimit"`
	Count      int64  `json:"count"`
	CountLimit int64  `json:"countLimit"`
}

// UserStorageMetrics 分层存储指标。
type UserStorageMetrics struct {
	File       UserStorageMetricsFile       `json:"file"`
	Daily      UserStorageMetricsDaily      `json:"daily"`
	Structured UserStorageMetricsStructured `json:"structured"`
	Task       UserStorageMetricsTask       `json:"task"`
}

// AdminUserStorageView 管理端用户存储详情。
type AdminUserStorageView struct {
	Usage   AccountFileStorageUsage  `json:"usage"`
	Metrics UserStorageMetrics       `json:"metrics"`
	Grants  []model.UserStorageGrant `json:"grants"`
}

func AdminUserStorage(actor model.AuthUser, userID string) (AdminUserStorageView, error) {
	if err := requireAdminAuth(actor); err != nil {
		return AdminUserStorageView{}, err
	}
	userID = strings.TrimSpace(userID)
	user, ok, err := repository.GetUserByID(userID)
	if err != nil {
		return AdminUserStorageView{}, err
	}
	if !ok {
		return AdminUserStorageView{}, errors.New("用户不存在")
	}
	now := time.Now()
	usage, err := ComputeAccountFileStorageUsage(user.ID, now, false)
	if err != nil {
		return AdminUserStorageView{}, err
	}
	grants, err := repository.ListUserStorageGrants(user.ID, 200)
	if err != nil {
		return AdminUserStorageView{}, err
	}
	metrics, err := BuildUserStorageMetrics(user.ID, usage, now)
	if err != nil {
		return AdminUserStorageView{}, err
	}
	return AdminUserStorageView{Usage: *usage, Metrics: metrics, Grants: grants}, nil
}

// BuildUserStorageMetrics 管理端/详情抽屉用的分层存储指标（对齐 Yingce 指标口径，术语用本产品）。
func BuildUserStorageMetrics(userID string, fileUsage *AccountFileStorageUsage, now time.Time) (UserStorageMetrics, error) {
	if fileUsage == nil {
		var err error
		fileUsage, err = ComputeAccountFileStorageUsage(userID, now, false)
		if err != nil {
			return UserStorageMetrics{}, err
		}
	}
	settings, err := repository.GetSettings()
	if err != nil {
		return UserStorageMetrics{}, err
	}
	settings = normalizeSettings(settings)
	policy := normalizeRuntimePolicy(settings.Private.Runtime)
	day := now.UTC().Format("2006-01-02")
	dailyUsed, _ := repository.GetDailyUploadBytes(userID, day)
	canvasBytes, _ := repository.SumCanvasProjectDataBytes(userID)
	assetBytes, _ := repository.SumAssetPayloadBytes(userID)
	canvasCount, _ := repository.CountCanvasProjects(userID)
	assetCount, _ := repository.CountAssets(userID)
	taskBytes, _ := repository.SumUserTaskBytes(userID)
	taskCount, _ := repository.CountUserTasks(userID)
	fileLabel := "资源与附件"
	if fileUsage.ReadOnly {
		fileLabel = "资源与附件（只读）"
	} else if fileUsage.OverLimit {
		fileLabel = "资源与附件（超额宽限期）"
	}
	return UserStorageMetrics{
		File: UserStorageMetricsFile{
			Label: fileLabel, Used: fileUsage.UsedBytes, Limit: fileUsage.TotalBytes,
			Unlimited: fileUsage.Unlimited, Base: fileUsage.BaseBytes, Granted: fileUsage.GrantedBytes,
			OverLimit: fileUsage.OverLimit, ReadOnly: fileUsage.ReadOnly,
			OverLimitSince: formatOptionalTime(fileUsage.OverLimitSince),
			ReadOnlyAt:     formatOptionalTime(fileUsage.ReadOnlyAt),
			NextExpiresAt:  formatOptionalTime(fileUsage.NextExpiresAt),
		},
		Daily: UserStorageMetricsDaily{
			Label: "今日上传（UTC）", Used: dailyUsed, Limit: megabytes(policy.Resource.DailyUploadMB),
		},
		Structured: UserStorageMetricsStructured{
			Label: "画布与素材数据", Used: canvasBytes + assetBytes, Limit: megabytes(policy.Resource.StructuredDataMB),
			CanvasCount: canvasCount, CanvasLimit: policy.Resource.CanvasCount,
			AssetCount: assetCount, AssetLimit: policy.Resource.AssetCount,
		},
		Task: UserStorageMetricsTask{
			Label: "任务数据", Bytes: taskBytes, BytesLimit: gigabytes(policy.Resource.TaskDataGB),
			Count: taskCount, CountLimit: policy.Resource.TaskCount,
		},
	}, nil
}

func formatOptionalTime(value *time.Time) string {
	if value == nil || value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

func GrantStorageFromPayment(userID string, bytes int64, days int, orderID, productID, productName string) error {
	if bytes <= 0 {
		return nil
	}
	now := time.Now().UTC()
	grant := &model.UserStorageGrant{
		ID: newID("sgrant"), UserID: userID, Source: model.UserStorageGrantSourcePayment,
		Bytes: bytes, DurationDays: days, StartsAt: now.Format(time.RFC3339),
		CreatedAt: now.Format(time.RFC3339), PaymentOrderID: orderID, ProductID: productID,
		ProductName: productName, ReferenceKey: "payment:" + orderID,
	}
	if days > 0 {
		grant.ExpiresAt = now.Add(time.Duration(days) * 24 * time.Hour).Format(time.RFC3339)
	}
	if err := repository.CreateUserStorageGrant(grant); err != nil {
		return err
	}
	InvalidateStorageStatus(userID)
	return nil
}

func AdminGrantUserStorage(actor model.AuthUser, userID string, request AdminStorageGrantRequest) (*model.UserStorageGrant, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	if err := validStorageGrantSize(request.Bytes, request.DurationDays); err != nil {
		return nil, err
	}
	user, ok, err := repository.GetUserByID(strings.TrimSpace(userID))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("用户不存在")
	}
	now := time.Now().UTC()
	grant := &model.UserStorageGrant{
		ID: newID("sgrant"), UserID: user.ID, Source: model.UserStorageGrantSourceAdmin,
		Bytes: request.Bytes, DurationDays: request.DurationDays, StartsAt: now.Format(time.RFC3339),
		Note: truncateRunes(strings.TrimSpace(request.Note), 500), CreatedBy: actor.ID, CreatedAt: now.Format(time.RFC3339),
		ReferenceKey: fmt.Sprintf("admin:%s", newID("ref")),
	}
	if request.DurationDays > 0 {
		grant.ExpiresAt = now.Add(time.Duration(request.DurationDays) * 24 * time.Hour).Format(time.RFC3339)
	}
	if err := repository.CreateUserStorageGrant(grant); err != nil {
		return nil, err
	}
	InvalidateStorageStatus(user.ID)
	_ = audit.AppendAdminAudit(actor.ID, "storage_grant.create", "user", user.ID, "赠送存储空间", map[string]any{
		"grantId": grant.ID, "bytes": grant.Bytes, "durationDays": grant.DurationDays,
	})
	return grant, nil
}

func AdminRevokeUserStorageGrant(actor model.AuthUser, grantID string, request RevokeStorageGrantRequest) (*model.UserStorageGrant, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	reason := truncateRunes(strings.TrimSpace(request.Reason), 500)
	if reason == "" {
		return nil, errors.New("请填写撤销原因")
	}
	grant, err := repository.RevokeUserStorageGrant(grantID, actor.ID, reason, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	InvalidateStorageStatus(grant.UserID)
	_ = audit.AppendAdminAudit(actor.ID, "storage_grant.revoke", "user", grant.UserID, "撤销存储空间", map[string]any{
		"grantId": grant.ID, "bytes": grant.Bytes, "reason": reason,
	})
	return grant, nil
}

func UserStorageGrants(actor model.AuthUser) ([]model.UserStorageGrant, error) {
	if actor.ID == "" {
		return nil, errors.New(MsgLoginRequired)
	}
	return repository.ListUserStorageGrants(actor.ID, 100)
}

func requireAdminAuth(actor model.AuthUser) error {
	if actor.Role != model.UserRoleAdmin {
		return errors.New("权限不足")
	}
	return nil
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}
