package bootstrap

import (
	"context"

	"gorm.io/gorm"

	authsvc "mfncanvas/internal/modules/auth/service"
	billingsvc "mfncanvas/internal/modules/billing/service"
	canvasapp "mfncanvas/internal/modules/canvas/application"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	paymentsvc "mfncanvas/internal/modules/payment/service"
	settingssvc "mfncanvas/internal/modules/settings/service"
	storageMod "mfncanvas/internal/modules/storage"
	usersapp "mfncanvas/internal/modules/users/application"
	usersdto "mfncanvas/internal/modules/users/dto"
	kernel "mfncanvas/internal/platform/kernel"
	platformredis "mfncanvas/internal/platform/redis"
)

// newUsersApplication 在装配层注入 users 域所需的配额、画布、支付会员与账号生命周期 Agent 能力。
func newUsersApplication(store *gorm.DB, storageRuntime *storageMod.Runtime, requireStorageWritable func(string) error, redisManager *platformredis.Manager, hooks agentAccountHooks) usersapp.Service {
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
		BatchAdminCreditAccounts: func(store *gorm.DB, userIDs []string) (map[string]usersdto.AdminCreditAccount, error) {
			accounts, err := billingsvc.GetCreditAccountsByUserIDs(store, userIDs)
			if err != nil {
				return nil, err
			}
			out := make(map[string]usersdto.AdminCreditAccount, len(userIDs))
			for _, userID := range userIDs {
				public := billingsvc.ToCreditAccountPublic(accounts[userID])
				out[userID] = usersdto.AdminCreditAccount{
					AvailableMicrocredits:      public.AvailableMicrocredits,
					ReservedMicrocredits:       public.ReservedMicrocredits,
					ImageAvailableMicrocredits: public.ImageAvailableMicrocredits,
					ImageReservedMicrocredits:  public.ImageReservedMicrocredits,
					VideoAvailableMicrocredits: public.VideoAvailableMicrocredits,
					VideoReservedMicrocredits:  public.VideoReservedMicrocredits,
				}
			}
			return out, nil
		},
		RevokeUserSessions: func(_ context.Context, store *gorm.DB, userID string) error {
			return authsvc.RevokeUserSessionsInStore(store, userID, "", kernel.Now())
		},
		ClearSessionCache: func(ctx context.Context, userID string) error {
			return authsvc.ClearSessionCacheContext(ctx, store, redisManager, userID, "")
		},
		SuspendUserRunsTx: hooks.SuspendUserRunsTx,
		StopUserRuns:      hooks.StopUserRuns,
		AssetMutationLock: canvasapp.LockCanvasOwnerTx,
		AssetUseGuard: func(tx *gorm.DB, userID string, checks []usersapp.AssetUseCheck) ([]usersapp.AssetUseConflict, error) {
			canvasChecks := make([]canvasapp.CanvasAssetUsageCheck, 0, len(checks))
			for _, check := range checks {
				canvasChecks = append(canvasChecks, canvasapp.CanvasAssetUsageCheck{
					AssetID: check.AssetID, ResourceIDs: check.ResourceIDs, CheckHistory: check.CheckHistory,
				})
			}
			conflicts, err := canvasapp.CheckCanvasAssetUsageTx(tx, userID, canvasChecks)
			if err != nil {
				return nil, err
			}
			result := make([]usersapp.AssetUseConflict, 0, len(conflicts))
			for _, conflict := range conflicts {
				result = append(result, usersapp.AssetUseConflict{
					AssetID: conflict.AssetID, CanvasIDs: conflict.CanvasIDs, NodeIDs: conflict.NodeIDs, Scopes: conflict.Scopes,
				})
			}
			return result, nil
		},
		ActiveTaskResourceIDsTx: generationsvc.ActiveTaskResourceIDsTx,
	})
}
