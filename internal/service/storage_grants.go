package service

import (
	"errors"
	"fmt"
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

func AdminUserStorage(actor model.AuthUser, userID string) (map[string]any, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	userID = strings.TrimSpace(userID)
	user, ok, err := repository.GetUserByID(userID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("用户不存在")
	}
	now := time.Now()
	usage, err := ComputeAccountFileStorageUsage(user.ID, now, false)
	if err != nil {
		return nil, err
	}
	grants, err := repository.ListUserStorageGrants(user.ID, 200)
	if err != nil {
		return nil, err
	}
	metrics, err := BuildUserStorageMetrics(user.ID, usage, now)
	if err != nil {
		return nil, err
	}
	return map[string]any{"usage": usage, "metrics": metrics, "grants": grants}, nil
}

// BuildUserStorageMetrics 管理端/详情抽屉用的分层存储指标（对齐 Yingce 指标口径，术语用本产品）。
func BuildUserStorageMetrics(userID string, fileUsage *AccountFileStorageUsage, now time.Time) (map[string]any, error) {
	if fileUsage == nil {
		var err error
		fileUsage, err = ComputeAccountFileStorageUsage(userID, now, false)
		if err != nil {
			return nil, err
		}
	}
	settings, err := repository.GetSettings()
	if err != nil {
		return nil, err
	}
	settings = normalizeSettings(settings)
	policy := normalizeRuntimePolicy(settings.Private.Runtime)
	day := now.UTC().Format("2006-01-02")
	dailyUsed, _ := repository.GetDailyUploadBytes(userID, day)
	canvasBytes, _ := repository.SumCanvasProjectDataBytes(userID)
	assetBytes, _ := repository.SumUserAssetPayloadBytes(userID)
	canvasCount, _ := repository.CountCanvasProjects(userID)
	assetCount, _ := repository.CountUserAssets(userID)
	taskBytes, _ := repository.SumUserTaskBytes(userID)
	taskCount, _ := repository.CountUserTasks(userID)
	fileLabel := "资源与附件"
	if fileUsage.ReadOnly {
		fileLabel = "资源与附件（只读）"
	} else if fileUsage.OverLimit {
		fileLabel = "资源与附件（超额宽限期）"
	}
	return map[string]any{
		"file": map[string]any{
			"label": fileLabel, "used": fileUsage.UsedBytes, "limit": fileUsage.TotalBytes,
			"unlimited": fileUsage.Unlimited, "base": fileUsage.BaseBytes, "granted": fileUsage.GrantedBytes,
			"overLimit": fileUsage.OverLimit, "readOnly": fileUsage.ReadOnly,
			"overLimitSince": formatOptionalTime(fileUsage.OverLimitSince),
			"readOnlyAt":     formatOptionalTime(fileUsage.ReadOnlyAt),
			"nextExpiresAt":  formatOptionalTime(fileUsage.NextExpiresAt),
		},
		"daily": map[string]any{
			"label": "今日上传（UTC）", "used": dailyUsed, "limit": megabytes(policy.Resource.DailyUploadMB),
		},
		"structured": map[string]any{
			"label": "画布与素材数据", "used": canvasBytes + assetBytes, "limit": megabytes(policy.Resource.StructuredDataMB),
			"canvasCount": canvasCount, "canvasLimit": policy.Resource.CanvasCount,
			"assetCount": assetCount, "assetLimit": policy.Resource.AssetCount,
		},
		"task": map[string]any{
			"label": "任务数据", "bytes": taskBytes, "bytesLimit": gigabytes(policy.Resource.TaskDataGB),
			"count": taskCount, "countLimit": policy.Resource.TaskCount,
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
	_ = AppendAdminAudit(actor.ID, "storage_grant.create", "user", user.ID, "赠送存储空间", map[string]any{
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
	_ = AppendAdminAudit(actor.ID, "storage_grant.revoke", "user", grant.UserID, "撤销存储空间", map[string]any{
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
