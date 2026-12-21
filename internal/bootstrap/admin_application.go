package bootstrap

import (
	"strings"
	"time"

	"gorm.io/gorm"

	adminsvc "mfncanvas/internal/modules/admin/service"
	billingdto "mfncanvas/internal/modules/billing/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	logssvc "mfncanvas/internal/modules/logs/service"
	paymentsvc "mfncanvas/internal/modules/payment/service"
	storageMod "mfncanvas/internal/modules/storage"
	storagesvc "mfncanvas/internal/modules/storage/service"
	usersapp "mfncanvas/internal/modules/users/application"
	usersdto "mfncanvas/internal/modules/users/dto"
	userssvc "mfncanvas/internal/modules/users/service"
	audit "mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
)

type adminDetailUsersAdapter struct {
	store *gorm.DB
	users usersapp.Service
}

func (a adminDetailUsersAdapter) GetUser(userID string) (adminsvc.AdminUserRecord, bool, error) {
	user, ok, err := userssvc.GetUserByID(a.store, strings.TrimSpace(userID))
	if err != nil || !ok {
		return adminsvc.AdminUserRecord{}, ok, err
	}
	return toAdminUserRecord(user), true, nil
}

func (a adminDetailUsersAdapter) PublicUserGroup(userID string) (adminsvc.AdminUserGroup, error) {
	user, ok, err := userssvc.GetUserByID(a.store, strings.TrimSpace(userID))
	if err != nil || !ok {
		return adminsvc.AdminUserGroup{}, err
	}
	group := a.users.PublicUserGroupForUser(a.store, user)
	return adminsvc.AdminUserGroup{
		Code: group.Code, Name: group.Name, BadgeLabel: group.BadgeLabel, BadgeStyle: group.BadgeStyle,
		RatioBasisPoints: group.RatioBasisPoints, MembershipEndsAt: group.MembershipEndsAt,
	}, nil
}

func toAdminUserRecord(user usersdto.User) adminsvc.AdminUserRecord {
	return adminsvc.AdminUserRecord{
		ID: user.ID, Username: user.Username, Password: user.Password, Phone: user.Phone, AvatarURL: user.AvatarURL,
		Role: string(user.Role), UserGroup: user.UserGroup,
		Status: string(user.Status), LastLoginAt: user.LastLoginAt, PasswordUpdatedAt: user.PasswordUpdatedAt,
		Extra: user.Extra, CreatedAt: user.CreatedAt, UpdatedAt: user.UpdatedAt,
	}
}

type adminDetailBillingAdapter struct{ store *gorm.DB }

func (a adminDetailBillingAdapter) CreditAccountPublic(userID string) (adminsvc.AdminUserCreditAccount, error) {
	account, err := billingsvc.GetOrCreateCreditAccount(a.store, userID)
	if err != nil {
		return adminsvc.AdminUserCreditAccount{}, err
	}
	return adminsvc.AdminUserCreditAccount{
		AvailableMicrocredits: account.AvailableMicrocredits, ReservedMicrocredits: account.ReservedMicrocredits,
		ImageAvailableMicrocredits: account.ImageAvailableMicrocredits, ImageReservedMicrocredits: account.ImageReservedMicrocredits,
		VideoAvailableMicrocredits: account.VideoAvailableMicrocredits, VideoReservedMicrocredits: account.VideoReservedMicrocredits,
	}, nil
}

func (a adminDetailBillingAdapter) CountLedgerByUser(userID string) (int64, error) {
	return billingsvc.CountCreditLedgerByUser(a.store, userID)
}

func (a adminDetailBillingAdapter) ListUserLedger(userID string, query kernel.Query) ([]adminsvc.AdminLedgerEntry, int64, error) {
	items, total, err := billingsvc.ListUserWalletLedgerEntries(a.store, query)
	if err != nil {
		return nil, 0, err
	}
	out := make([]adminsvc.AdminLedgerEntry, 0, len(items))
	for _, item := range items {
		out = append(out, toAdminLedgerEntry(item))
	}
	return out, total, nil
}

func toAdminLedgerEntry(item billingdto.CreditLedgerEntry) adminsvc.AdminLedgerEntry {
	return adminsvc.AdminLedgerEntry{
		ID: item.ID, AccountID: item.AccountID, UserID: item.UserID, TeamID: item.TeamID,
		MembershipID: item.MembershipID, TransferID: item.TransferID, Type: string(item.Type),
		AmountMicrocredits: item.AmountMicrocredits, AvailableDeltaMicrocredits: item.AvailableDeltaMicrocredits,
		ReservedDeltaMicrocredits: item.ReservedDeltaMicrocredits, AvailableAfterMicrocredits: item.AvailableAfterMicrocredits,
		ReservedAfterMicrocredits: item.ReservedAfterMicrocredits, BillingOrderID: item.BillingOrderID,
		PaymentOrderID: item.PaymentOrderID, RedeemCodeID: item.RedeemCodeID, ActorUserID: item.ActorUserID,
		Model: item.Model, ChannelID: item.ChannelID, Scene: item.Scene, Pool: item.Pool,
		ReferenceKey: item.ReferenceKey, Note: item.Note, CreatedAt: item.CreatedAt, Amount: item.Amount,
		Balance: item.Balance, BalanceMicrocredits: item.BalanceMicrocredits, UserDisplayName: item.UserDisplayName,
		BillingStatus: item.BillingStatus, ReservedMicrocredits: item.ReservedMicrocredits,
		ChargedMicrocredits: item.ChargedMicrocredits, RefundedMicrocredits: item.RefundedMicrocredits,
	}
}

type adminDetailStorageAdapter struct {
	storage storagesvc.Service
}

func (a adminDetailStorageAdapter) AccountUsage(userID string, now time.Time) (*adminsvc.AdminUserStorageUsage, error) {
	usage, err := a.storage.ComputeAccountFileStorageUsage(userID, now, false)
	if err != nil {
		return nil, err
	}
	return toAdminStorageUsage(usage), nil
}

func (a adminDetailStorageAdapter) StorageMetrics(userID string, usage *adminsvc.AdminUserStorageUsage, now time.Time) (adminsvc.AdminUserStorageMetrics, error) {
	metrics, err := a.storage.BuildUserStorageMetrics(userID, fromAdminStorageUsage(usage), now)
	if err != nil {
		return adminsvc.AdminUserStorageMetrics{}, err
	}
	return adminsvc.AdminUserStorageMetrics{
		File: adminsvc.AdminStorageMetricsFile{
			Label: metrics.File.Label, Used: metrics.File.Used, Limit: metrics.File.Limit,
			Unlimited: metrics.File.Unlimited, Base: metrics.File.Base, Granted: metrics.File.Granted,
			OverLimit: metrics.File.OverLimit, ReadOnly: metrics.File.ReadOnly,
			OverLimitSince: metrics.File.OverLimitSince, ReadOnlyAt: metrics.File.ReadOnlyAt,
			NextExpiresAt: metrics.File.NextExpiresAt,
		},
		Daily: adminsvc.AdminStorageMetricsDaily{Label: metrics.Daily.Label, Used: metrics.Daily.Used, Limit: metrics.Daily.Limit},
		Structured: adminsvc.AdminStorageMetricsStructured{
			Label: metrics.Structured.Label, Used: metrics.Structured.Used, Limit: metrics.Structured.Limit,
			CanvasCount: metrics.Structured.CanvasCount, CanvasLimit: metrics.Structured.CanvasLimit,
			AssetCount: metrics.Structured.AssetCount, AssetLimit: metrics.Structured.AssetLimit,
		},
		Task: adminsvc.AdminStorageMetricsTask{
			Label: metrics.Task.Label, Bytes: metrics.Task.Bytes, BytesLimit: metrics.Task.BytesLimit,
			Count: metrics.Task.Count, CountLimit: metrics.Task.CountLimit,
		},
	}, nil
}

func toAdminStorageUsage(usage *storageMod.AccountFileStorageUsage) *adminsvc.AdminUserStorageUsage {
	if usage == nil {
		return nil
	}
	return &adminsvc.AdminUserStorageUsage{
		UsedBytes: usage.UsedBytes, BaseBytes: usage.BaseBytes, GrantedBytes: usage.GrantedBytes,
		TotalBytes: usage.TotalBytes, Unlimited: usage.Unlimited, OverLimit: usage.OverLimit,
		OverLimitSince: usage.OverLimitSince, ReadOnlyAt: usage.ReadOnlyAt,
		ReadOnly: usage.ReadOnly, NextExpiresAt: usage.NextExpiresAt,
	}
}

func fromAdminStorageUsage(usage *adminsvc.AdminUserStorageUsage) *storageMod.AccountFileStorageUsage {
	if usage == nil {
		return nil
	}
	return &storageMod.AccountFileStorageUsage{
		UsedBytes: usage.UsedBytes, BaseBytes: usage.BaseBytes, GrantedBytes: usage.GrantedBytes,
		TotalBytes: usage.TotalBytes, Unlimited: usage.Unlimited, OverLimit: usage.OverLimit,
		OverLimitSince: usage.OverLimitSince, ReadOnlyAt: usage.ReadOnlyAt,
		ReadOnly: usage.ReadOnly, NextExpiresAt: usage.NextExpiresAt,
	}
}

type adminDetailGenerationAdapter struct{ store *gorm.DB }

func (a adminDetailGenerationAdapter) CountUserTasks(userID string) (int64, error) {
	return generationsvc.CountUserTasks(a.store, userID)
}

func (a adminDetailGenerationAdapter) ListUserTasksByTypes(userID string, types []string) ([]generationdto.Task, error) {
	return generationsvc.ListUserTasksByTypes(a.store, userID, types, 50)
}

type adminDetailLogsAdapter struct{ store *gorm.DB }

func (a adminDetailLogsAdapter) CountAPICallLogsByUser(userID string) (int64, error) {
	return logssvc.CountAPICallLogsByUser(a.store, userID)
}

type adminDetailPaymentAdapter struct{ store *gorm.DB }

func (a adminDetailPaymentAdapter) CountPaymentOrdersByUser(userID string) (int64, error) {
	return paymentsvc.CountPaymentOrdersByUser(a.store, userID)
}

type adminDetailAuditAdapter struct{ store *gorm.DB }

func (a adminDetailAuditAdapter) CountAdminAuditByTarget(targetType, targetID string) (int64, error) {
	return audit.CountAdminAuditByTarget(a.store, targetType, targetID)
}

func (a adminDetailAuditAdapter) ListAdminAuditEventsByTarget(targetType, targetID string, query audit.ListQuery) (audit.AdminAuditEventList, error) {
	return audit.ListAdminAuditEventsByTarget(a.store, targetType, targetID, query)
}

func newUserDetailAggregator(store *gorm.DB, usersApp usersapp.Service, storage storagesvc.Service) adminsvc.UserDetailAggregator {
	return adminsvc.NewUserDetailAggregator(adminsvc.UserDetailAggregatorDeps{
		Users:      adminDetailUsersAdapter{store: store, users: usersApp},
		Billing:    adminDetailBillingAdapter{store: store},
		Storage:    adminDetailStorageAdapter{storage: storage},
		Generation: adminDetailGenerationAdapter{store: store},
		Logs:       adminDetailLogsAdapter{store: store},
		Payment:    adminDetailPaymentAdapter{store: store},
		Audit:      adminDetailAuditAdapter{store: store},
	})
}
