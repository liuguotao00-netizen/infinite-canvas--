package bootstrap

import (
	"context"
	kernel "mfncanvas/internal/platform/kernel"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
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
	"mfncanvas/internal/platform/observability"
	"mfncanvas/internal/platform/outbound"

	settingsdto "mfncanvas/internal/modules/settings/dto"
	settingsservice "mfncanvas/internal/modules/settings/service"
)

// storageSettingsAdapter 把 settings 应用服务的运行时策略投影适配为 storage 窄端口。
type storageSettingsAdapter struct {
	store *gorm.DB
}

func (a storageSettingsAdapter) LoadRuntimePolicy(store *gorm.DB) (storagedto.RuntimePolicy, error) {
	if store == nil {
		store = a.store
	}
	modelValue, err := settingsservice.ReadRuntimePolicy(store)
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
	return user.Actor(), true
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
	membership, err := usersapp.ResolvePublicUserGroup(a.store, fullUser, time.Now().UTC(), paymentsvc.ActiveMembershipGroup)
	if err != nil {
		return storagesvc.UserStorageMembership{}, err
	}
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

// ListReferences 经结构化索引表 resource_references 查询单条资源的全部业务引用，
// 替代对 7 张业务大文本表逐表 %LIKE% 扫描。
func (l storageReferenceLookup) ListReferences(db *gorm.DB, resourceID string) ([]storagedto.StorageObjectRef, error) {
	if db == nil {
		db = l.store
	}
	byID, err := storagesvc.ListStructuredStorageReferencesBatch(db, []string{resourceID})
	if err != nil {
		return nil, err
	}
	return byID[resourceID], nil
}

// ListReferencesBatch 单条 SQL 批量查询多个资源在 resource_references 中的业务引用明细，
// 供管理端批量删除受阻时向管理员展示引用来源。
func (l storageReferenceLookup) ListReferencesBatch(db *gorm.DB, resourceIDs []string) (map[string][]storagedto.StorageObjectRef, error) {
	if db == nil {
		db = l.store
	}
	return storagesvc.ListStructuredStorageReferencesBatch(db, resourceIDs)
}

// BlockedResourceIDs 使用单一 SQL EXISTS 精确判定哪些资源仍存在阻断性业务引用，不受条数截断限制。
func (l storageReferenceLookup) BlockedResourceIDs(db *gorm.DB, resourceIDs []string) (map[string]bool, error) {
	if db == nil {
		db = l.store
	}
	ctx := context.Background()
	if db != nil && db.Statement != nil && db.Statement.Context != nil {
		ctx = db.Statement.Context
	}
	return storagesvc.BlockedResourceIDsTx(ctx, db, resourceIDs, storagedto.StorageBlockingReferenceOwnerTypes(), "", nil)
}

type storageAdmissionAdapter struct{ store *gorm.DB }

func (a storageAdmissionAdapter) resolveStore(store *gorm.DB) *gorm.DB {
	if store != nil {
		return store
	}
	return a.store
}

func (a storageAdmissionAdapter) AssetCount(store *gorm.DB, userID string) (int64, error) {
	return userssvc.CountAssets(a.resolveStore(store), userID)
}

func (a storageAdmissionAdapter) TaskCount(store *gorm.DB, userID string) (int64, error) {
	return generationsvc.CountUserTasks(a.resolveStore(store), userID)
}

func (a storageAdmissionAdapter) TaskBytes(store *gorm.DB, userID string) (int64, error) {
	db := a.resolveStore(store)
	taskBytes, err := generationsvc.SumUserTaskBytes(db, userID)
	if err != nil {
		return 0, err
	}
	logBytes, err := logssvc.SumUserAPICallLogBytes(db, userID)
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
	if lifecycle == nil {
		panic("newStorageService requires non-nil lifecycle")
	}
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
			lifecycle.GoTask("storage-async", func(ctx context.Context) error { fn(ctx); return nil })
		},
		OutboundPool: pool,
		Admission:    storageAdmissionAdapter{store: store},
		Metrics:      metrics,
		// 24h 孤儿 ready 资源兜底 GC 的跨模块活跃引用复核：
		// StorageBlockingReferenceOwnerTypes 刻意不含作品历史日志，此处补查 image_generation_log 与 video_generation_log，
		// 防止仅存在于用户 /image 或 /video 历史作品中的 ready 资源被孤儿 GC 误删。
		IsResourceReferencedByOtherModules: func(tx *gorm.DB, resourceIDs []string) (map[string]bool, error) {
			if len(resourceIDs) == 0 {
				return map[string]bool{}, nil
			}
			db := tx
			if db == nil {
				db = store
			}
			txCtx := context.Background()
			if db != nil && db.Statement != nil && db.Statement.Context != nil {
				txCtx = db.Statement.Context
			}
			return storagesvc.BlockedResourceIDsTx(
				txCtx,
				db,
				resourceIDs,
				[]string{
					storagedto.ResourceReferenceOwnerImageLog,
					storagedto.ResourceReferenceOwnerVideoLog,
				},
				"",
				nil,
			)
		},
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

func (a membershipPaymentAdapter) EffectiveMembershipGroup(userID string, at time.Time) (string, string, bool, error) {
	return paymentsvc.ActiveMembershipGroup(a.store, userID, at)
}
