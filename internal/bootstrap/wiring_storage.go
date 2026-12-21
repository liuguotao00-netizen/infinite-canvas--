package bootstrap

import (
	"context"
	kernel "mfncanvas/internal/platform/kernel"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	canvassvc "mfncanvas/internal/modules/canvas/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	logssvc "mfncanvas/internal/modules/logs/service"
	paymentsvc "mfncanvas/internal/modules/payment/service"
	settingsapp "mfncanvas/internal/modules/settings/application"
	storageMod "mfncanvas/internal/modules/storage"
	storageapp "mfncanvas/internal/modules/storage/application"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagesvc "mfncanvas/internal/modules/storage/service"
	usersapp "mfncanvas/internal/modules/users/application"
	userssvc "mfncanvas/internal/modules/users/service"
	workflowssvc "mfncanvas/internal/modules/workflows/service"
	"mfncanvas/internal/platform/observability"
	"mfncanvas/internal/platform/outbound"

	settingsdto "mfncanvas/internal/modules/settings/dto"
	settingsservice "mfncanvas/internal/modules/settings/service"
)

// storageSettingsAdapter 把 settings 应用服务的运行时策略投影适配为 storage 窄端口。
type storageSettingsAdapter struct {
	store *gorm.DB
}

func (a storageSettingsAdapter) LoadRuntimePolicy() (storagedto.RuntimePolicy, error) {
	modelValue, err := settingsservice.ReadRuntimePolicy(a.store)
	if err != nil {
		return storagedto.RuntimePolicy{}, err
	}
	return toStorageDTORuntimePolicy(modelValue), nil
}

func toStorageDTORuntimePolicy(v settingsdto.RuntimePolicySetting) storagedto.RuntimePolicy {
	return storagedto.RuntimePolicy{
		Resource: storagedto.RuntimeResourcePolicy{
			ResourceUploadMB: v.Resource.ResourceUploadMB, GeneratedFileMB: v.Resource.GeneratedFileMB,
			DailyUploadMB: v.Resource.DailyUploadMB, StoredFileGB: v.Resource.StoredFileGB,
			StructuredDataMB: v.Resource.StructuredDataMB, TaskDataGB: v.Resource.TaskDataGB,
			AssetCount: v.Resource.AssetCount, CanvasCount: v.Resource.CanvasCount, TaskCount: v.Resource.TaskCount,
			APICallLogCount: v.Resource.APICallLogCount, RecycleBinRetentionDays: v.Resource.RecycleBinRetentionDays,
			AgentHistoryMB: v.Resource.AgentHistoryMB, AgentHistoryGlobalMB: v.Resource.AgentHistoryGlobalMB,
		},
		Storage: storagedto.RuntimeStoragePolicy{
			TransferTimeoutSeconds: v.Storage.TransferTimeoutSeconds, AccessURLTTLSeconds: v.Storage.AccessURLTTLSeconds,
			ProviderAccessURLTTLSeconds: v.Storage.ProviderAccessURLTTLSeconds,
			NonSeekableBufferMB:         v.Storage.NonSeekableBufferMB, ErrorBodyKB: v.Storage.ErrorBodyKB,
		},
	}
}

type storageUserDirectory struct {
	store *gorm.DB
}

func (d storageUserDirectory) UserFromContext(ctx context.Context) (storagesvc.Actor, bool) {
	user, ok := userssvc.UserFromContext(ctx)
	if !ok {
		return storagesvc.Actor{}, false
	}
	return storagesvc.Actor{ID: user.ID, Username: user.Username, Role: string(user.Role), UserGroup: user.UserGroup.Code}, true
}

func (d storageUserDirectory) UserByID(id string) (storagesvc.UserInfo, bool, error) {
	user, ok, err := userssvc.GetUserByID(d.store, id)
	if err != nil || !ok {
		return storagesvc.UserInfo{}, ok, err
	}
	return storagesvc.UserInfo{
		ID: user.ID, Username: user.Username, Role: string(user.Role),
		UserGroup: user.UserGroup, MembershipUntil: user.MembershipUntil,
	}, true, nil
}

func (d storageUserDirectory) UsersByIDs(ids []string) (map[string]storagesvc.UserInfo, error) {
	users, err := userssvc.UsersByIDs(d.store, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]storagesvc.UserInfo, len(users))
	for id, user := range users {
		out[id] = storagesvc.UserInfo{ID: user.ID, Username: user.Username, Role: string(user.Role), UserGroup: user.UserGroup, MembershipUntil: user.MembershipUntil}
	}
	return out, nil
}

func (d storageUserDirectory) UserIDsByKeyword(keyword string) ([]string, error) {
	return userssvc.UserIDsMatchingKeyword(d.store, keyword, 50)
}

type storageProfileAdapter struct {
	store *gorm.DB
}

func (a storageProfileAdapter) Membership(userID string) (storagesvc.UserStorageMembership, error) {
	fullUser, ok, err := userssvc.GetUserByID(a.store, userID)
	if err != nil || !ok {
		return storagesvc.UserStorageMembership{}, err
	}
	membership := usersapp.ResolvePublicUserGroup(a.store, fullUser, time.Now().UTC(), paymentsvc.ActiveMembershipGroup)
	return storagesvc.UserStorageMembership{
		Active:         membership.MembershipEndsAt != "",
		BaseGroup:      kernel.FirstNonBlankRaw(fullUser.UserGroup, userssvc.DefaultUserGroupCode),
		EffectiveGroup: membership.Code,
		EndsAt:         membership.MembershipEndsAt,
		BadgeLabel:     membership.BadgeLabel,
		BadgeStyle:     membership.BadgeStyle,
	}, nil
}

func (a storageProfileAdapter) CreditAccountPublic(userID string) (storagedto.CreditAccountPublic, error) {
	account, err := billingsvc.GetOrCreateCreditAccount(a.store, userID)
	if err != nil {
		return storagedto.CreditAccountPublic{}, err
	}
	return storagedto.CreditAccountPublic{
		AvailableMicrocredits:      account.AvailableMicrocredits,
		ReservedMicrocredits:       account.ReservedMicrocredits,
		ImageAvailableMicrocredits: account.ImageAvailableMicrocredits,
		ImageReservedMicrocredits:  account.ImageReservedMicrocredits,
		VideoAvailableMicrocredits: account.VideoAvailableMicrocredits,
		VideoReservedMicrocredits:  account.VideoReservedMicrocredits,
	}, nil
}

type storageReferenceLookup struct{ store *gorm.DB }

func (l storageReferenceLookup) ListReferences(resourceID string) ([]storagedto.StorageObjectRef, error) {
	var refs []storagedto.StorageObjectRef
	for _, lookup := range []func(string) ([]storagedto.StorageObjectRef, error){
		func(resourceID string) ([]storagedto.StorageObjectRef, error) {
			return canvassvc.ListStorageObjectReferences(l.store, resourceID)
		},
		func(resourceID string) ([]storagedto.StorageObjectRef, error) {
			return generationsvc.ListStorageObjectReferences(l.store, resourceID)
		},
		func(resourceID string) ([]storagedto.StorageObjectRef, error) {
			return userssvc.ListStorageObjectReferences(l.store, resourceID)
		},
		func(resourceID string) ([]storagedto.StorageObjectRef, error) {
			return workflowssvc.ListStorageObjectReferences(l.store, resourceID)
		},
	} {
		items, err := lookup(resourceID)
		if err != nil {
			return nil, err
		}
		refs = append(refs, items...)
	}
	items, err := logssvc.APICallLogResourceReferences(l.store, "", []string{resourceID})
	for _, item := range items {
		refs = append(refs, storagedto.StorageObjectRef{Kind: item.Kind, ID: item.ID, Title: item.Title})
	}
	return refs, err
}

type storageAdmissionAdapter struct{ store *gorm.DB }

func (a storageAdmissionAdapter) AssetCount(userID string) (int64, error) {
	return userssvc.CountAssets(a.store, userID)
}

func (a storageAdmissionAdapter) TaskCount(userID string) (int64, error) {
	return generationsvc.CountUserTasks(a.store, userID)
}

func (a storageAdmissionAdapter) TaskBytes(userID string) (int64, error) {
	taskBytes, err := generationsvc.SumUserTaskBytes(a.store, userID)
	if err != nil {
		return 0, err
	}
	logBytes, err := logssvc.SumUserAPICallLogBytes(a.store, userID)
	if err != nil {
		return 0, err
	}
	return taskBytes + logBytes, nil
}

func newStorageService(
	store *gorm.DB,
	storageRuntime *storageMod.Runtime,
	usageQuery storagesvc.UsageQuery,
	pool *outbound.Pool,
	lifecycle *Lifecycle,
	metrics *observability.Metrics,
	refreshCapacity func(),
) storagesvc.Service {
	media := storageapp.MediaClient{Pool: pool}
	return storagesvc.NewService(store, storagesvc.ServiceDeps{
		Settings:         storageSettingsAdapter{store: store},
		RefreshCapacity:  refreshCapacity,
		Users:            storageUserDirectory{store: store},
		Profile:          storageProfileAdapter{store: store},
		References:       storageReferenceLookup{store: store},
		Runtime:          storageRuntime,
		UsageQuery:       usageQuery,
		ProbeStoredMedia: storageapp.ApplyStoredMediaProbeWithSource,
		PrepareFFmpeg:    media.PrepareCanvasVideoFFmpeg,
		GoAsync: func(fn func(context.Context)) {
			if lifecycle == nil {
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
					defer cancel()
					fn(ctx)
				}()
				return
			}
			lifecycle.GoTask("storage-async", func(ctx context.Context) error { fn(ctx); return nil })
		},
		OutboundPool: pool,
		Admission:    storageAdmissionAdapter{store: store},
		Metrics:      metrics,
	})
}

// billing/membership/topup adapters

type salesSettingsAdapter struct {
	app settingsapp.Service
}

func (a salesSettingsAdapter) ReadPaymentSales() (billingdto.PaymentSalesFlags, error) {
	payment, err := a.app.PaymentSettings()
	if err != nil {
		return billingdto.PaymentSalesFlags{}, err
	}
	return billingdto.PaymentSalesFlags{
		MembershipEnabled: payment.Membership.SalesEnabled,
		StorageEnabled:    payment.Storage.SalesEnabled,
	}, nil
}

func (a salesSettingsAdapter) SaveMembershipSales(enabled bool) (billingdto.MembershipSalesSetting, error) {
	payment, err := a.app.UpdatePaymentSettings(func(p *settingsdto.PrivatePaymentSetting) error {
		p.Membership.SalesEnabled = enabled
		return nil
	})
	if err != nil {
		return billingdto.MembershipSalesSetting{}, err
	}
	return billingdto.MembershipSalesSetting{SalesEnabled: payment.Membership.SalesEnabled}, nil
}

func (a salesSettingsAdapter) SaveStorageSales(enabled bool) (billingdto.StorageSalesSetting, error) {
	payment, err := a.app.UpdatePaymentSettings(func(p *settingsdto.PrivatePaymentSetting) error {
		p.Storage.SalesEnabled = enabled
		return nil
	})
	if err != nil {
		return billingdto.StorageSalesSetting{}, err
	}
	return billingdto.StorageSalesSetting{SalesEnabled: payment.Storage.SalesEnabled}, nil
}

type accountDirectoryAdapter struct {
	store *gorm.DB
	users usersapp.Service
}

func (a accountDirectoryAdapter) UserByID(userID string) (billingdto.UserIdentity, bool, error) {
	user, ok, err := userssvc.GetUserByID(a.store, userID)
	if err != nil || !ok {
		return billingdto.UserIdentity{}, ok, err
	}
	return billingdto.UserIdentity{ID: user.ID, UserGroup: user.UserGroup, MembershipUntil: user.MembershipUntil}, true, nil
}

func (a accountDirectoryAdapter) UserGroupExists(code string) (bool, error) {
	group, err := userssvc.GetUserGroupByCode(a.store, code)
	return group != nil, err
}

type membershipPaymentAdapter struct{ store *gorm.DB }

func (a membershipPaymentAdapter) ListMembershipPeriods(userID string, limit int) ([]billingdto.MembershipPeriod, error) {
	items, err := paymentsvc.ListMembershipPeriodsFromPaymentOrders(a.store, userID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]billingdto.MembershipPeriod, 0, len(items))
	for _, item := range items {
		out = append(out, billingdto.MembershipPeriod(item))
	}
	return out, nil
}

func (a membershipPaymentAdapter) EffectiveMembershipGroup(userID string, at time.Time) (string, string, bool) {
	return paymentsvc.ActiveMembershipGroup(a.store, userID, at)
}

type productSalesAdapter struct{ store *gorm.DB }

func (a productSalesAdapter) ReservedSales(tx *gorm.DB, productID string) (int64, error) {
	return paymentsvc.ReservedSales(tx, productID)
}
