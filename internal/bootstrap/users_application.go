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
	storagesvc "mfncanvas/internal/modules/storage/service"
	usersapp "mfncanvas/internal/modules/users/application"
	usersdto "mfncanvas/internal/modules/users/dto"
	kernel "mfncanvas/internal/platform/kernel"
	platformredis "mfncanvas/internal/platform/redis"
)

// newUsersApplication 在装配层注入 users 域所需的配额、画布、支付会员与账号生命周期 Agent 能力。
func newUsersApplication(
	store *gorm.DB,
	storageRuntime *storageMod.Runtime,
	requireStorageWritable func(string) error,
	releaseUnreferencedResources func(ctx context.Context, userID string, resourceIDs []string),
	redisManager *platformredis.Manager,
	hooks agentAccountHooks,
) usersapp.Service {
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
			allResourceIDs := make([]string, 0, len(checks))
			resourceToAssets := make(map[string][]string, len(checks))
			for _, check := range checks {
				canvasChecks = append(canvasChecks, canvasapp.CanvasAssetUsageCheck{
					AssetID: check.AssetID, ResourceIDs: check.ResourceIDs, CheckHistory: check.CheckHistory,
				})
				for _, rid := range check.ResourceIDs {
					if rid == "" {
						continue
					}
					allResourceIDs = append(allResourceIDs, rid)
					resourceToAssets[rid] = append(resourceToAssets[rid], check.AssetID)
				}
			}
			conflicts, err := canvasapp.CheckCanvasAssetUsageTx(tx, userID, canvasChecks)
			if err != nil {
				return nil, err
			}
			byAsset := make(map[string]*usersapp.AssetUseConflict, len(conflicts))
			order := make([]string, 0, len(conflicts))
			for _, conflict := range conflicts {
				item := &usersapp.AssetUseConflict{
					AssetID: conflict.AssetID, CanvasIDs: conflict.CanvasIDs, NodeIDs: conflict.NodeIDs, Scopes: conflict.Scopes,
				}
				byAsset[conflict.AssetID] = item
				order = append(order, conflict.AssetID)
			}
			// 同步复核角色卡、商品卡与个人音色库对素材资源的引用，防止删除仍在卡库或音色库使用的素材。
			if len(allResourceIDs) > 0 {
				cardVoiceRefs, refErr := storagesvc.FindBlockingUserAssetReferences(tx, userID, allResourceIDs)
				if refErr != nil {
					return nil, refErr
				}
				for _, ref := range cardVoiceRefs {
					for _, assetID := range resourceToAssets[ref.ResourceID] {
						entry, exists := byAsset[assetID]
						if !exists {
							entry = &usersapp.AssetUseConflict{AssetID: assetID}
							byAsset[assetID] = entry
							order = append(order, assetID)
						}
						scopeExists := false
						for _, existing := range entry.Scopes {
							if existing == ref.OwnerType {
								scopeExists = true
								break
							}
						}
						if !scopeExists {
							entry.Scopes = append(entry.Scopes, ref.OwnerType)
						}
					}
				}
			}
			result := make([]usersapp.AssetUseConflict, 0, len(order))
			for _, assetID := range order {
				result = append(result, *byAsset[assetID])
			}
			return result, nil
		},
		ActiveTaskResourceIDsTx:      generationsvc.ActiveTaskResourceIDsTx,
		ReleaseUnreferencedResources: releaseUnreferencedResources,
	})
}
