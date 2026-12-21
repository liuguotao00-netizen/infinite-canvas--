package service

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	audit "mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
)

// AdminUserStorage 返回管理端用户存储详情（用量/指标/扩容记录）。
func (svc Service) AdminUserStorage(actor Actor, userID string) (AdminUserStorageView, error) {
	if err := requireStorageAdmin(actor); err != nil {
		return AdminUserStorageView{}, err
	}
	userID = strings.TrimSpace(userID)
	if svc.deps.Users == nil {
		return AdminUserStorageView{}, errors.New("用户查询端口未配置")
	}
	user, ok, err := svc.deps.Users.UserByID(userID)
	if err != nil {
		return AdminUserStorageView{}, err
	}
	if !ok {
		return AdminUserStorageView{}, errors.New("用户不存在")
	}
	now := time.Now()
	usage, err := svc.ComputeAccountFileStorageUsage(user.ID, now, false)
	if err != nil {
		return AdminUserStorageView{}, err
	}
	grants, err := storagerepository.NewStore(svc.store).ListUserStorageGrants(user.ID, 200)
	if err != nil {
		return AdminUserStorageView{}, err
	}
	metrics, err := svc.BuildUserStorageMetrics(user.ID, usage, now)
	if err != nil {
		return AdminUserStorageView{}, err
	}
	return AdminUserStorageView{Usage: *usage, Metrics: metrics, Grants: grants}, nil
}

// GrantStorageFromPayment 支付履约发放存储扩容（事务由调用方控制或本方法内落库）。
func (svc Service) GrantStorageFromPayment(userID string, bytes int64, days int, orderID, productID, productName string) error {
	if bytes <= 0 {
		return nil
	}
	now := time.Now().UTC()
	grant := &storagedto.UserStorageGrant{
		ID: kernel.PrefixedID("sgrant"), UserID: userID, Source: storagedto.UserStorageGrantSourcePayment,
		Bytes: bytes, DurationDays: days, StartsAt: now.Format(time.RFC3339),
		CreatedAt: now.Format(time.RFC3339), PaymentOrderID: orderID, ProductID: productID,
		ProductName: productName, ReferenceKey: "payment:" + orderID,
	}
	if days > 0 {
		grant.ExpiresAt = now.Add(time.Duration(days) * 24 * time.Hour).Format(time.RFC3339)
	}
	if err := storagerepository.NewStore(svc.store).CreateUserStorageGrant(grant); err != nil {
		return err
	}
	svc.runtime().Invalidate(userID)
	return nil
}

// AdminGrantUserStorage 管理员赠送存储空间并写审计。
func (svc Service) AdminGrantUserStorage(actor Actor, userID string, request AdminStorageGrantRequest) (*storagedto.UserStorageGrant, error) {
	if err := requireStorageAdmin(actor); err != nil {
		return nil, err
	}
	if err := ValidStorageGrantSize(request.Bytes, request.DurationDays); err != nil {
		return nil, err
	}
	if svc.deps.Users == nil {
		return nil, errors.New("用户查询端口未配置")
	}
	user, ok, err := svc.deps.Users.UserByID(strings.TrimSpace(userID))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("用户不存在")
	}
	now := time.Now().UTC()
	grant := &storagedto.UserStorageGrant{
		ID: kernel.PrefixedID("sgrant"), UserID: user.ID, Source: storagedto.UserStorageGrantSourceAdmin,
		Bytes: request.Bytes, DurationDays: request.DurationDays, StartsAt: now.Format(time.RFC3339),
		Note: TruncateRunes(strings.TrimSpace(request.Note), 500), CreatedBy: actor.ID, CreatedAt: now.Format(time.RFC3339),
		ReferenceKey: fmt.Sprintf("admin:%s", kernel.PrefixedID("ref")),
	}
	if request.DurationDays > 0 {
		grant.ExpiresAt = now.Add(time.Duration(request.DurationDays) * 24 * time.Hour).Format(time.RFC3339)
	}
	var stored *storagedto.UserStorageGrant
	err = svc.store.Transaction(func(tx *gorm.DB) error {
		if err := storagerepository.NewStore(tx).CreateUserStorageGrant(grant); err != nil {
			return err
		}
		if err := audit.AppendAdminAudit(tx, actor.ID, "storage_grant.create", "user", user.ID, "赠送存储空间", map[string]any{
			"grantId": grant.ID, "bytes": grant.Bytes, "durationDays": grant.DurationDays,
		}); err != nil {
			return err
		}
		stored = grant
		return nil
	})
	if err != nil {
		return nil, err
	}
	svc.runtime().Invalidate(user.ID)
	return stored, nil
}

// AdminRevokeUserStorageGrant 管理员撤销扩容并写审计。
func (svc Service) AdminRevokeUserStorageGrant(actor Actor, grantID string, request RevokeStorageGrantRequest) (*storagedto.UserStorageGrant, error) {
	if err := requireStorageAdmin(actor); err != nil {
		return nil, err
	}
	reason := TruncateRunes(strings.TrimSpace(request.Reason), 500)
	if reason == "" {
		return nil, errors.New("请填写撤销原因")
	}
	var revoked *storagedto.UserStorageGrant
	err := svc.store.Transaction(func(tx *gorm.DB) error {
		item, revokeErr := storagerepository.NewStore(tx).RevokeUserStorageGrant(grantID, actor.ID, reason, time.Now().UTC())
		if revokeErr != nil {
			return revokeErr
		}
		if err := audit.AppendAdminAudit(tx, actor.ID, "storage_grant.revoke", "user", item.UserID, "撤销存储空间", map[string]any{
			"grantId": item.ID, "bytes": item.Bytes, "reason": reason,
		}); err != nil {
			return err
		}
		revoked = item
		return nil
	})
	if err != nil {
		return nil, err
	}
	svc.runtime().Invalidate(revoked.UserID)
	return revoked, nil
}

// UserStorageGrants 返回当前登录用户的扩容记录。
func (svc Service) UserStorageGrants(actor Actor) ([]storagedto.UserStorageGrant, error) {
	if strings.TrimSpace(actor.ID) == "" {
		return nil, errors.New(kernel.MsgLoginRequired)
	}
	return storagerepository.NewStore(svc.store).ListUserStorageGrants(actor.ID, 100)
}
