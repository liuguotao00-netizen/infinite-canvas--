package bootstrap

import (
	"context"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"testing"
	"time"

	"gorm.io/gorm"

	adminapp "mfncanvas/internal/modules/admin/application"
	adminrepository "mfncanvas/internal/modules/admin/repository"
	agentapp "mfncanvas/internal/modules/agent/application"
	billingsvc "mfncanvas/internal/modules/billing/service"
	"mfncanvas/internal/modules/channels"
	channelsapp "mfncanvas/internal/modules/channels/application"
	"mfncanvas/internal/modules/channels/provider"
	"mfncanvas/internal/modules/channels/provider/bailian"
	channelssvc "mfncanvas/internal/modules/channels/service"
	genmod "mfncanvas/internal/modules/generation"
	generationapp "mfncanvas/internal/modules/generation/application"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	logsapp "mfncanvas/internal/modules/logs/application"
	logsrepository "mfncanvas/internal/modules/logs/repository"
	"mfncanvas/internal/modules/payment"
	paymentrepository "mfncanvas/internal/modules/payment/repository"
	paymenthost "mfncanvas/internal/modules/payment/service/gateway"
	settingsapp "mfncanvas/internal/modules/settings/application"
	settingssvc "mfncanvas/internal/modules/settings/service"
	storageMod "mfncanvas/internal/modules/storage"
	storagesvc "mfncanvas/internal/modules/storage/service"
	usersapp "mfncanvas/internal/modules/users/application"
	usersdto "mfncanvas/internal/modules/users/dto"
	usersrepository "mfncanvas/internal/modules/users/repository"
	"mfncanvas/internal/modules/workflows"
	workflowsapp "mfncanvas/internal/modules/workflows/application"
	"mfncanvas/internal/platform/outbound"
	"mfncanvas/internal/shared/pluginruntime"
)

// bootstrapTestEnv 用真实生产装配构造函数构造一个完整应用栈，供集成测试复用同一实例。
type bootstrapTestEnv struct {
	store          *gorm.DB
	generation     generationapp.Service
	logs           logsapp.Service
	channels       channelsapp.Service
	users          usersapp.Service
	workflows      workflowsapp.Service
	storage        storagesvc.Service
	storageRuntime *storageMod.Runtime
	writeAccess    storagesvc.WriteAccess
	pricing        billingsvc.Pricing
	settlement     billingsvc.SettlementSources
	settings       settingsapp.Service
	pool           *outbound.Pool
	center         *pluginruntime.Center
	providers      *provider.Registry
	runtime        *genmod.Runtime
}

func openTestStore(t testing.TB) *gorm.DB {
	t.Helper()
	store := testdb.OpenTestDB(t)
	if err := usersrepository.EnsureDefaultUserGroup(store); err != nil {
		t.Fatal(err)
	}
	if err := adminrepository.SeedBundledPluginPlatformStates(store); err != nil {
		t.Fatal(err)
	}
	return store
}

func newBootstrapTestEnv(t testing.TB, store *gorm.DB) *bootstrapTestEnv {
	t.Helper()
	if store == nil {
		store = openTestStore(t)
	}
	pool := outbound.NewPool()
	t.Cleanup(pool.Close)
	center, err := pluginruntime.New(t.TempDir(), pluginruntime.WithPaymentRegistryBuilder(paymenthost.BuildPluginRegistry))
	if err != nil {
		t.Fatal(err)
	}
	providers := &provider.Registry{}
	providers.Register(bailian.New())
	settingsApp := newSettingsApplication(store, func() {}, func() {}, nil)
	storageRuntime := storageMod.NewRuntime()
	paymentLifecycle := payment.NewLifecycle(paymentrepository.NewStore(store).ActivePaymentOrderCountForPlugin)
	pluginsApp := adminapp.NewPlugins(store, center, paymentLifecycle, func(tx *gorm.DB, name string) (bool, error) {
		value, err := settingssvc.GetFeatureAvailability(tx)
		if err != nil {
			return false, err
		}
		return value.Enabled(name)
	})
	lifecycle := NewLifecycle(context.Background(), nil, nil)
	t.Cleanup(func() { _ = lifecycle.Shutdown(time.Second) })
	storageService := newStorageService(store, storageRuntime, personalStorageUsage, pool, lifecycle, nil, nil)
	writeAccess := storagesvc.WriteAccess(func(id string) (storageMod.AccountFileStorageUsage, error) {
		return storageService.CachedAccountFileStorageUsage(id)
	})
	usersApp := newUsersApplication(store, storageRuntime, storageService.RequireStorageWritable, nil, nil, agentAccountHooks{})
	settlement := billingsvc.SettlementSources{
		VideoSeconds: func(tx *gorm.DB, taskID, userID string) (int64, error) {
			return generationrepository.NewStore(tx).VideoSeconds(taskID, userID)
		},
		LatestUsage: func(tx *gorm.DB, orderID, userID string) (billingsvc.SettlementUsage, error) {
			usage, err := logsrepository.NewStore(tx).LatestUsage(orderID, userID)
			return billingsvc.SettlementUsage(usage), err
		},
		SuccessfulCreate: func(tx *gorm.DB, orderID string) (bool, error) {
			return logsrepository.NewStore(tx).BillingOrderHasSuccessfulCreate(orderID)
		},
		IsUpstreamStatus: func(err error) bool {
			var status generationsvc.ProtocolHTTPStatusError
			return errors.As(err, &status)
		},
	}
	pricing := newPricingService(store, usersApp)
	logsApp := newLogsApplication(store, center, nil)
	routePolicyHolder := channelssvc.NewRoutePolicyHolder(nil)
	channelsApp, err := newChannelsApplication(store, pool, &channels.Health{}, &channels.Catalog[channelssvc.RouteSnapshot]{}, routePolicyHolder, channelssvc.NewRouteCircuitBreakerWithPolicy(nil, routePolicyHolder), channelssvc.NewRouteAffinityTracker(nil), providers, pluginsApp, logsApp, usersApp, center, pricing, nil, nil)
	if err != nil {
		t.Fatalf("newChannelsApplication: %v", err)
	}
	workflowsApp := newWorkflowsApplication(store, settingsApp, channelsApp, logsApp, pluginsApp, workflows.NewPoller(), pool, settlement, storageService, pricing, usersApp, nil)
	protocols := protocolRegistryLoader(center)
	runtime := genmod.NewRuntime(protocols)
	t.Cleanup(runtime.Close)
	agentSupersede := agentapp.NewNodeSupersede(store, agentapp.NewEventBroker(), nil, nil)
	generationApp := newGenerationApplication(generationBootstrapDeps{
		store: store, center: center, pool: pool, runtime: runtime,
		storageService: storageService, storageRuntime: storageRuntime,
		usersApp: usersApp, logsApp: logsApp, workflowsApp: workflowsApp, channelsApp: channelsApp,
		pricing: pricing, settlement: settlement, protocols: protocols,
		agentNode: generationapp.AgentDeps{
			SupersedeNodeApprovalTx: func(ctx context.Context, tx *gorm.DB, userID, projectID, nodeID, taskID, taskType string) ([]string, error) {
				return agentSupersede.SupersedeInTx(ctx, tx, agentapp.NodeSupersedeScope{
					UserID: userID, ProjectID: projectID, NodeID: nodeID, TaskID: taskID, TaskType: taskType, TaskSource: "canvas",
					TaskStatusInTx: generationapp.TaskStatusInTx,
				})
			},
			ProjectWaitingReady: agentSupersede.ProjectWaitingReady,
			TurnBudgetLimits:    generationTurnBudgetLimits,
		},
	})
	return &bootstrapTestEnv{
		store: store, generation: generationApp, logs: logsApp, channels: channelsApp, users: usersApp,
		workflows: workflowsApp, storage: storageService, storageRuntime: storageRuntime,
		writeAccess: writeAccess, pricing: pricing, settlement: settlement, settings: settingsApp,
		pool: pool, center: center, providers: providers, runtime: runtime,
	}
}

func generationBootstrapActor(user usersdto.AuthUser) channelsapp.Actor {
	return channelsapp.Actor{ID: user.ID, Username: user.Username, Role: string(user.Role)}
}
