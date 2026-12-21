package bootstrap

import (
	"context"

	"gorm.io/gorm"

	authsvc "mfncanvas/internal/modules/auth/service"
	billingsvc "mfncanvas/internal/modules/billing/service"
	canvasapp "mfncanvas/internal/modules/canvas/application"
	channelssvc "mfncanvas/internal/modules/channels/service"
	paymentsvc "mfncanvas/internal/modules/payment/service"
	settingssvc "mfncanvas/internal/modules/settings/service"
	storageMod "mfncanvas/internal/modules/storage"
	usersapp "mfncanvas/internal/modules/users/application"
	usersdto "mfncanvas/internal/modules/users/dto"
	kernel "mfncanvas/internal/platform/kernel"
	platformredis "mfncanvas/internal/platform/redis"
)

// newUsersApplication 在装配层注入 users 域所需的配额、画布与支付会员能力。
func newUsersApplication(store *gorm.DB, storageRuntime *storageMod.Runtime, requireStorageWritable func(string) error, redisManager *platformredis.Manager) usersapp.Service {
	return usersapp.New(store, usersapp.Deps{
		Storage:                        storageRuntime,
		RequireStorageWritable:         requireStorageWritable,
		RuntimePolicy:                  settingssvc.ReadRuntimeResourcePolicy,
		CanvasBytes:                    canvasapp.QuotaBytes,
		CanvasProjects:                 canvasapp.CurrentUserCanvasProjects,
		OwnerKey:                       canvasOwnerKey,
		ActiveMembership:               paymentsvc.ActiveMembershipGroup,
		CountMembershipProductsByGroup: billingsvc.CountMembershipProductsByGroup,
		CountActiveMembershipPaymentOrdersByGroup: paymentsvc.CountActiveMembershipPaymentOrdersByGroup,
		NormalizeChannelAPIFormat:                 channelssvc.NormalizeChannelAPIFormat,
		AdminCreditAccount: func(store *gorm.DB, userID string) (usersdto.AdminCreditAccount, error) {
			account, err := billingsvc.GetOrCreateCreditAccount(store, userID)
			if err != nil {
				return usersdto.AdminCreditAccount{}, err
			}
			public := billingsvc.ToCreditAccountPublic(account)
			return usersdto.AdminCreditAccount{
				AvailableMicrocredits:      public.AvailableMicrocredits,
				ReservedMicrocredits:       public.ReservedMicrocredits,
				ImageAvailableMicrocredits: public.ImageAvailableMicrocredits,
				ImageReservedMicrocredits:  public.ImageReservedMicrocredits,
				VideoAvailableMicrocredits: public.VideoAvailableMicrocredits,
				VideoReservedMicrocredits:  public.VideoReservedMicrocredits,
			}, nil
		},
		RevokeUserSessions: func(_ context.Context, store *gorm.DB, userID string) error {
			return authsvc.RevokeUserSessionsInStore(store, userID, "", kernel.Now())
		},
		ClearSessionCache: func(ctx context.Context, userID string) error {
			return authsvc.ClearSessionCacheContext(ctx, store, redisManager, userID, "")
		},
	})
}
