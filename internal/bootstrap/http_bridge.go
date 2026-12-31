package bootstrap

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	bridgeapp "mfncanvas/internal/modules/bridge/application"
	bridgedto "mfncanvas/internal/modules/bridge/dto"
	bridgehandler "mfncanvas/internal/modules/bridge/handler"
	settingsapp "mfncanvas/internal/modules/settings/application"
	settingssvc "mfncanvas/internal/modules/settings/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/httpx"
	"mfncanvas/internal/platform/kernel"
)

// bridgeUserSummaryAdapter 在唯一组合根将 users/service 只读投影适配为 bridge 所需的 UserSummaryPort，避免 bridge 跨模块直查 users 表。
type bridgeUserSummaryAdapter struct {
	store *gorm.DB
}

func (a bridgeUserSummaryAdapter) GetUserSummary(ctx context.Context, userID string) (bridgeapp.UserSummary, bool, error) {
	u, ok, err := userssvc.GetUserByID(a.store.WithContext(ctx), userID)
	if err != nil || !ok {
		return bridgeapp.UserSummary{}, ok, err
	}
	return bridgeapp.UserSummary{
		ID:          u.ID,
		Username:    u.Username,
		DisplayName: u.DisplayName,
		Role:        string(u.Role),
	}, true, nil
}

// bridgeCreditBalanceAdapter 在唯一组合根将 billing/service 只读钱包查询适配为 bridge 所需的 CreditBalancePort。
type bridgeCreditBalanceAdapter struct {
	store       *gorm.DB
	settingsApp settingsapp.Service
}

func (a bridgeCreditBalanceAdapter) GetCreditBalance(ctx context.Context, userID string) (bridgedto.WalletBalance, error) {
	wallet, err := billingsvc.GetUserWallet(a.store.WithContext(ctx), userID, kernel.Query{Page: 1, PageSize: 1})
	if err != nil {
		return bridgedto.WalletBalance{}, err
	}
	creditsEnabled := true
	if enabled, fErr := a.settingsApp.FeatureEnabled(settingssvc.FeatureCredits); fErr == nil {
		creditsEnabled = enabled
	}
	return bridgedto.WalletBalance{
		BalanceMicrocredits: wallet.Account.AvailableMicrocredits,
		FrozenMicrocredits:  wallet.Account.ReservedMicrocredits,
		BalanceCredits:      billingdto.MicroToCredits(wallet.Account.AvailableMicrocredits),
		FrozenCredits:       billingdto.MicroToCredits(wallet.Account.ReservedMicrocredits),
		CreditsEnabled:      creditsEnabled,
	}, nil
}

// bridgeAssetListAdapter 在唯一组合根将 users/service 素材分页查询适配为 bridge 所需的 AssetListPort。
type bridgeAssetListAdapter struct {
	store *gorm.DB
}

func (a bridgeAssetListAdapter) ListUserAssets(ctx context.Context, userID string, limit int) ([]bridgedto.AssetItemView, error) {
	page, err := userssvc.CurrentAssetsPage(
		a.store.WithContext(ctx),
		usersdto.AuthUser{ID: userID, Role: usersdto.UserRoleUser},
		1,
		limit,
		usersdto.AssetPageFilter{},
	)
	if err != nil {
		return nil, err
	}
	items := make([]bridgedto.AssetItemView, 0, len(page.Assets))
	for _, raw := range page.Assets {
		var item bridgedto.AssetItemView
		if json.Unmarshal(raw, &item) == nil && item.ID != "" {
			items = append(items, item)
		}
	}
	return items, nil
}

// newBridgeCheckWritable 构造供 bridge 与 Remote MCP 写操作复用的存储只读保护回调：
// 兼容 Web/Remote MCP 上下文（UserFromContext）与设备窄网关上下文（BridgeIdentity）。
func newBridgeCheckWritable(requireWritable func(string) error) func(context.Context) error {
	return func(ctx context.Context) error {
		if requireWritable == nil {
			return nil
		}
		if user, ok := userssvc.UserFromContext(ctx); ok && strings.TrimSpace(user.ID) != "" {
			return requireWritable(user.ID)
		}
		if cached, ok := httpx.BridgeIdentity(ctx); ok {
			if dev, castOK := cached.(bridgedto.AuthenticatedDevice); castOK && strings.TrimSpace(dev.UserID) != "" {
				return requireWritable(dev.UserID)
			}
		}
		return nil
	}
}

func bindBridgeHTTP(
	svc *bridgeapp.Service,
	gateway *bridgeapp.ExternalToolGateway,
	requireWritable func(string) error,
	shutdownCh <-chan struct{},
	logger *slog.Logger,
) bridgehandler.Endpoints {
	if svc != nil && shutdownCh != nil {
		svc.SetShutdownChannel(shutdownCh)
	}
	return bridgehandler.Endpoints{
		App:             svc,
		ExternalGateway: gateway,
		UserFromContext: userssvc.UserFromContext,
		RequireWritable: requireWritable,
		ShutdownCh:      shutdownCh,
		Logger:          logger,
	}
}
