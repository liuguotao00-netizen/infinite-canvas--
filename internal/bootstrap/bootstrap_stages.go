package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	goredis "github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"mfncanvas/internal/bootstrap/agentadapters"
	adminapp "mfncanvas/internal/modules/admin/application"
	adminsvc "mfncanvas/internal/modules/admin/service"
	agentapp "mfncanvas/internal/modules/agent/application"
	agentbridge "mfncanvas/internal/modules/agent/handler/bridge"
	agentruntime "mfncanvas/internal/modules/agent/runtime"
	authapp "mfncanvas/internal/modules/auth/application"
	authsvc "mfncanvas/internal/modules/auth/service"
	"mfncanvas/internal/modules/auth/service/sms"
	billingsvc "mfncanvas/internal/modules/billing/service"
	bridgeapp "mfncanvas/internal/modules/bridge/application"
	bridgedto "mfncanvas/internal/modules/bridge/dto"
	"mfncanvas/internal/modules/canvas"
	canvasapp "mfncanvas/internal/modules/canvas/application"
	"mfncanvas/internal/modules/channels"
	channelsapp "mfncanvas/internal/modules/channels/application"
	"mfncanvas/internal/modules/channels/provider"
	"mfncanvas/internal/modules/channels/provider/bailian"
	channelssvc "mfncanvas/internal/modules/channels/service"
	genmod "mfncanvas/internal/modules/generation"
	generationapp "mfncanvas/internal/modules/generation/application"
	generationsvc "mfncanvas/internal/modules/generation/service"
	knowledgeapp "mfncanvas/internal/modules/knowledge/application"
	"mfncanvas/internal/modules/logs"
	logsapp "mfncanvas/internal/modules/logs/application"
	logssvc "mfncanvas/internal/modules/logs/service"
	"mfncanvas/internal/modules/payment"
	paymentapp "mfncanvas/internal/modules/payment/application"
	paymentsvc "mfncanvas/internal/modules/payment/service"
	paymenthost "mfncanvas/internal/modules/payment/service/gateway"
	poselibraryapp "mfncanvas/internal/modules/poselibrary/application"
	settingsapp "mfncanvas/internal/modules/settings/application"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	bannerhandler "mfncanvas/internal/modules/settings/handler"
	settingssvc "mfncanvas/internal/modules/settings/service"
	storageMod "mfncanvas/internal/modules/storage"
	storageapp "mfncanvas/internal/modules/storage/application"
	storagesvc "mfncanvas/internal/modules/storage/service"
	usersapp "mfncanvas/internal/modules/users/application"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/modules/workflows"
	workflowsapp "mfncanvas/internal/modules/workflows/application"
	workflowssvc "mfncanvas/internal/modules/workflows/service"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/database"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
	"mfncanvas/internal/platform/outbound"
	"mfncanvas/internal/platform/ratelimit"
	platformredis "mfncanvas/internal/platform/redis"
	"mfncanvas/internal/shared/pluginruntime"
	"mfncanvas/internal/shared/taskstate"
	userprincipal "mfncanvas/internal/shared/userprincipal"
	"mfncanvas/internal/shared/workspace"
	"mfncanvas/internal/transport/router"
)

// bootstrapInfra 聚合基础设施层对象（DB、Redis、外呼连接池、插件运行时）及幂等关闭回调。
type bootstrapInfra struct {
	db          *gorm.DB
	cleanup     *cleanup
	redisClient *goredis.Client
	pool        *outbound.Pool
	center      *pluginruntime.Center

	closeDBOnce   sync.Once
	closePoolOnce sync.Once
	logger        *slog.Logger
}

func (i *bootstrapInfra) closeDB() {
	if i == nil || i.db == nil {
		return
	}
	i.closeDBOnce.Do(func() {
		if err := database.Close(i.db); err != nil {
			i.logger.Warn("close database failed", "err", err)
		}
	})
}

func (i *bootstrapInfra) closePool() {
	if i == nil || i.pool == nil {
		return
	}
	i.closePoolOnce.Do(i.pool.Close)
}

func (i *bootstrapInfra) close() {
	if i == nil {
		return
	}
	i.closePool()
	if i.cleanup != nil {
		i.cleanup.run()
	}
	i.closeDB()
}

// initBootstrapInfra 执行数据库打开、迁移只读预检、默认种子、Redis 客户端、外呼连接池与插件运行时初始化。
func initBootstrapInfra(ctx context.Context, cfg config.Config, logger *slog.Logger, metrics *observability.Metrics) (*bootstrapInfra, error) {
	// 先执行数据库迁移只读预检，禁止在任何启动路径中隐式 AutoMigrate。
	// 预检、初始化和运行期共用同一连接池，最后一个 worker 退出后再关闭。
	db, err := database.Open(cfg.StorageDriver, cfg.DatabaseDSN)
	if err != nil {
		return nil, fmt.Errorf("打开数据库失败: %w", err)
	}
	infra := &bootstrapInfra{db: db, logger: logger}
	ok := false
	defer func() {
		if !ok {
			infra.close()
		}
	}()

	if err := database.EnsureUpToDate(ctx, db); err != nil {
		return nil, fmt.Errorf("数据库 schema 未就绪，请先执行 migrate up: %w", err)
	}
	if err := userssvc.EnsureDefaultUserGroup(db); err != nil {
		return nil, fmt.Errorf("初始化数据库连接失败: %w", err)
	}
	if err := adminsvc.SeedBundledPluginPlatformStates(db); err != nil {
		return nil, fmt.Errorf("初始化数据库连接失败: %w", err)
	}
	infra.cleanup = newCleanup(logger)
	redisClient, err := infra.cleanup.redis.Client()
	if err != nil {
		return nil, fmt.Errorf("初始化 Redis 失败: %w", err)
	}
	infra.redisClient = redisClient
	registerRuntimeMetricCollectors(metrics, db, redisClient, logger)
	infra.pool = outbound.NewPool()

	pluginRegistryStore := adminsvc.NewPluginRegistryStore(db)
	center, err := pluginruntime.New(
		pluginruntime.RuntimeDataDir(),
		pluginruntime.WithRegistryStore(pluginRegistryStore),
		pluginruntime.WithRedisClient(redisClient),
		pluginruntime.WithPaymentRegistryBuilder(paymenthost.BuildPluginRegistry),
		pluginruntime.WithReloadObserver(func(result string) {
			if metrics != nil && metrics.PluginReloads != nil {
				metrics.PluginReloads.WithLabelValues(result).Inc()
			}
		}),
	)
	if err != nil {
		return nil, fmt.Errorf("初始化插件运行时失败: %w", err)
	}
	infra.center = center
	ok = true
	return infra, nil
}

// bootstrapApps 聚合装配完成的业务应用、运行时句柄与幂等关闭回调。
type bootstrapApps struct {
	capacity              *storageMod.Capacity
	cleanupLogs           *logs.Cleanup
	channelCatalog        *channels.Catalog[channelssvc.RouteSnapshot]
	settingsApp           settingsapp.Service
	knowledgeApp          *knowledgeapp.Service
	poseLibraryApp        *poselibraryapp.Service
	poller                *workflows.Poller
	storageRuntime        *storageMod.Runtime
	pluginsApp            adminapp.Plugins
	paymentApp            paymentapp.Service
	storageService        storagesvc.Service
	agentBroker           *agentapp.EventBroker
	agentRunner           agentruntime.Runner
	agentBridge           *agentbridge.Server
	usersApp              usersapp.Service
	logsApp               logsapp.Service
	adminAPILogs          adminapp.APILogs
	videoPresets          *channelssvc.PresetCatalog
	channelsApp           channelsapp.Service
	workflowsApp          workflowsapp.Service
	runtime               *genmod.Runtime
	generationApp         generationapp.Service
	membershipService     billingsvc.MembershipService
	topupService          billingsvc.TopupService
	userDetailAgg         adminsvc.UserDetailAggregator
	promptSync            *adminsvc.PromptSyncManager
	authApp               authapp.Service
	hub                   *canvas.RealtimeHub
	mediaClient           storageapp.MediaClient
	videos                *canvas.VideoAnalyses
	runnerHealth          *agentRunnerHealthMonitor
	taskTerminalBus       *taskTerminalDispatcher
	bridgeApp             *bridgeapp.Service
	bridgeExternalGateway *bridgeapp.ExternalToolGateway
	agentService          *agentapp.Service
	projects              canvasapp.CanvasProjects
	refunds               billingsvc.Refunds
	billing               billingBindings

	closeHubOnce     sync.Once
	closeVideosOnce  sync.Once
	closeRuntimeOnce sync.Once
}

func (a *bootstrapApps) closeHub() {
	if a == nil || a.hub == nil {
		return
	}
	a.closeHubOnce.Do(a.hub.Close)
}

func (a *bootstrapApps) closeVideos() {
	if a == nil || a.videos == nil {
		return
	}
	a.closeVideosOnce.Do(a.videos.Close)
}

func (a *bootstrapApps) closeRuntime() {
	if a == nil || a.runtime == nil {
		return
	}
	a.closeRuntimeOnce.Do(a.runtime.Close)
}

func (a *bootstrapApps) closeAgentBridgeOnRollback(logger *slog.Logger) {
	if a == nil || a.agentBridge == nil {
		return
	}
	closeCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if closeErr := a.agentBridge.Close(closeCtx); closeErr != nil {
		logger.Warn("close agent bridge server on startup rollback failed", "err", closeErr)
	}
}

// assembleBootstrapApps 装配全部业务模块应用、画布实时服务、Agent 运行时与默认种子数据。
func assembleBootstrapApps(
	cfg config.Config,
	infra *bootstrapInfra,
	lifecycle *Lifecycle,
	logger *slog.Logger,
	metrics *observability.Metrics,
) (*bootstrapApps, error) {
	store := infra.db
	redisClient := infra.redisClient
	pool := infra.pool
	center := infra.center

	apps := &bootstrapApps{}
	ok := false
	defer func() {
		if !ok {
			apps.closeHub()
			apps.closeVideos()
			apps.closeRuntime()
			apps.closeAgentBridgeOnRollback(logger)
		}
	}()

	providers := &provider.Registry{}
	providers.Register(bailian.New())
	apps.capacity = storageMod.NewCapacity()
	apps.storageRuntime = storageMod.NewRuntime()
	apps.storageRuntime.SetRedisClient(redisClient)
	apps.storageService = newStorageService(store, apps.storageRuntime, personalStorageUsage, pool, lifecycle, metrics, apps.capacity.Refresh)
	releaseAPILogResources := func(ctx context.Context, userID string, resourceIDs []string) error {
		_, err := apps.storageService.ReleaseUnreferencedResources(ctx, userID, resourceIDs)
		return err
	}
	apps.logsApp = newLogsApplication(store, center, metrics)
	apps.adminAPILogs = adminapp.NewAPILogs(store, center, releaseAPILogResources)
	apps.cleanupLogs = logs.NewCleanup(func() (string, int, error) { return settingssvc.CleanupSchedule(store) }, func(ctx context.Context, days int) (int, error) {
		runCtx := kernel.EnsureContext(ctx)
		return logssvc.DeleteAPICallLogsOlderThan(store.WithContext(runCtx), days, releaseAPILogResources)
	})
	apps.channelCatalog = &channels.Catalog[channelssvc.RouteSnapshot]{}
	apps.channelCatalog.AttachRedis(infra.cleanup.redis, config.InstanceID(), logger)
	routePolicyHolder := channelssvc.NewRoutePolicyHolder(infra.cleanup.redis)
	routeCircuitBreaker := channelssvc.NewRouteCircuitBreakerWithPolicy(infra.cleanup.redis, routePolicyHolder)
	routeAffinity := channelssvc.NewRouteAffinityTracker(infra.cleanup.redis)
	generationPolicyHolder := generationsvc.NewGenerationPolicyHolder(infra.cleanup.redis)
	apps.settingsApp = newSettingsApplication(store, apps.cleanupLogs.Refresh, apps.channelCatalog.Invalidate, func() settingsdto.PublicGenerationPolicy {
		return settingsdto.PublicGenerationPolicy{
			ImageCompressEnabled: generationPolicyHolder.Snapshot().Decrypted.ImageCompress.Enabled,
		}
	})
	apps.poller = workflows.NewPoller()
	paymentLifecycle := payment.NewLifecycle(func(pluginID, pluginVersion string) (int64, error) {
		return paymentsvc.ActivePaymentOrderCountForPlugin(store, pluginID, pluginVersion)
	})
	channelHealth := &channels.Health{}
	apps.pluginsApp = adminapp.NewPlugins(store, center, paymentLifecycle, func(store *gorm.DB, name string) (bool, error) {
		value, err := settingssvc.GetFeatureAvailability(store)
		if err != nil {
			return false, err
		}
		return value.Enabled(name)
	})
	apps.paymentApp = paymentapp.New(store, center)
	settlement := billingsvc.SettlementSources{
		VideoSeconds: func(tx *gorm.DB, taskID, userID string) (int64, error) {
			return generationsvc.VideoSeconds(tx, taskID, userID)
		},
		LatestUsage: func(tx *gorm.DB, orderID, userID string) (billingsvc.SettlementUsage, error) {
			usage, err := logssvc.LatestUsage(tx, orderID, userID)
			return billingsvc.SettlementUsage(usage), err
		},
		SuccessfulCreate: func(tx *gorm.DB, orderID string) (bool, error) {
			return logssvc.BillingOrderHasSuccessfulCreate(tx, orderID)
		},
		IsUpstreamStatus: func(err error) bool {
			var status generationsvc.ProtocolHTTPStatusError
			return errors.As(err, &status) && !taskstate.IsDefinitiveRejectionStatus(status.StatusCode)
		},
		Metrics: metrics,
	}
	apps.agentBroker = agentapp.NewEventBroker()
	agentRunner, agentBridge, err := newAgentRuntime(cfg, logger)
	if err != nil {
		return nil, fmt.Errorf("初始化 Agent Bridge 服务失败: %w", err)
	}
	apps.agentRunner = agentRunner
	apps.agentBridge = agentBridge
	agentBridge.SetRedisClient(redisClient)
	if remoteRunner, ok := agentRunner.(*agentadapters.RemoteRunner); ok {
		remoteRunner.SetRedisClient(redisClient)
	}
	logger.Info("agent bridge listening", "url", agentBridge.URL())

	agentHooks := newAgentAccountHooks(agentRunner, apps.agentBroker)
	agentSupersede := agentapp.NewNodeSupersede(store, apps.agentBroker, metrics, logger)
	releaseUserResources := func(ctx context.Context, userID string, resourceIDs []string) {
		if _, releaseErr := apps.storageService.ReleaseUnreferencedResources(ctx, userID, resourceIDs); releaseErr != nil {
			logger.Warn("release unreferenced user resources failed", "userId", userID, "count", len(resourceIDs), "err", releaseErr)
		}
	}
	apps.usersApp = newUsersApplication(store, apps.storageRuntime, apps.storageService.RequireStorageWritable, releaseUserResources, infra.cleanup.redis, agentHooks)
	pricing := newPricingService(store, apps.usersApp)
	videoPresets, err := channelssvc.NewPresetCatalog()
	if err != nil {
		return nil, fmt.Errorf("初始化视频能力预设失败: %w", err)
	}
	apps.videoPresets = videoPresets
	channelsApp, err := newChannelsApplication(store, pool, channelHealth, apps.channelCatalog, routePolicyHolder, routeCircuitBreaker, routeAffinity, providers, apps.pluginsApp, apps.logsApp, apps.usersApp, center, pricing, videoPresets, metrics)
	if err != nil {
		return nil, fmt.Errorf("初始化模型渠道应用服务失败: %w", err)
	}
	apps.channelsApp = channelsApp
	if loadErr := apps.channelsApp.LoadRoutePolicyFromStore(context.Background()); loadErr != nil {
		logger.Warn("load channel route policy failed, using default policy", "err", loadErr)
	}
	// 全站任务终态零轮询异步有界事件总线：统一承接 generation 与 workflows 终态，
	// 本机直推 Agent 观察池与批量调度器，跨实例经有界异步队列发布至 Redis Pub/Sub（0ms 阻塞任务结算）。
	apps.taskTerminalBus = newTaskTerminalDispatcher(config.InstanceID(), redisClient, logger)
	moderationEvaluator := generationapp.NewModerationEvaluator(store, generationPolicyHolder, newGenerationMediaDeps(apps.storageService), pool, metrics)
	apps.workflowsApp = newWorkflowsApplication(store, apps.settingsApp, apps.channelsApp, apps.logsApp, apps.pluginsApp, apps.poller, pool, settlement, apps.storageService, pricing, apps.usersApp, moderationEvaluator)
	apps.workflowsApp.SetOnTaskTerminal(apps.taskTerminalBus.Dispatch)
	protocols := protocolRegistryLoader(center)
	apps.runtime = genmod.NewRuntime(protocols)
	apps.generationApp = newGenerationApplication(generationBootstrapDeps{
		store: store, center: center, pool: pool, runtime: apps.runtime,
		storageService: apps.storageService, storageRuntime: apps.storageRuntime,
		usersApp: apps.usersApp, logsApp: apps.logsApp, workflowsApp: apps.workflowsApp, channelsApp: apps.channelsApp,
		pricing: pricing, settlement: settlement, protocols: protocols,
		policyHolder:   generationPolicyHolder,
		metrics:        metrics,
		onTaskTerminal: apps.taskTerminalBus.Dispatch,
		agentNode: generationapp.AgentDeps{
			SupersedeNodeApprovalTx: func(ctx context.Context, tx *gorm.DB, userID, projectID, nodeID, taskID, taskType string) ([]string, error) {
				return agentSupersede.SupersedeInTx(ctx, tx, agentapp.NodeSupersedeScope{
					UserID: userID, ProjectID: projectID, NodeID: nodeID, TaskID: taskID, TaskType: taskType, TaskSource: "canvas",
					TaskStatusInTx: generationapp.TaskStatusInTx,
				})
			},
			ProjectWaitingReady: agentSupersede.ProjectWaitingReady,
		},
	})
	if loadErr := apps.generationApp.LoadGenerationPolicyFromStore(context.Background()); loadErr != nil {
		logger.Warn("load generation policy failed, using default policy", "err", loadErr)
	}
	apps.membershipService = newMembershipService(store, apps.settingsApp, apps.usersApp)
	apps.topupService = newTopupService(store, apps.settingsApp)
	apps.userDetailAgg = newUserDetailAggregator(store, apps.usersApp, apps.storageService)
	apps.promptSync = adminsvc.NewPromptSyncManager(store, promptSyncKVAdapter{}, pool.OutboundHTTPClient(45*time.Second))
	apps.knowledgeApp = knowledgeapp.New(store)
	authHooks := agentHooks
	authHooks.PurgeUserDataTx = func(ctx context.Context, tx *gorm.DB, userID string) ([]string, error) {
		runIDs, err := agentHooks.PurgeUserDataTx(ctx, tx, userID)
		if err != nil {
			return nil, err
		}
		if err := apps.usersApp.PurgeUserCardsAndVoicesTx(ctx, tx, userID); err != nil {
			return nil, err
		}
		if err := apps.knowledgeApp.PurgeUserKnowledgeTx(ctx, tx, userID); err != nil {
			return nil, err
		}
		return runIDs, nil
	}
	apps.authApp = newAuthApplication(store, apps.usersApp, authHooks)
	if err := channelssvc.BootstrapModelChannels(store); err != nil {
		return nil, fmt.Errorf("初始化模型渠道失败: %w", err)
	}
	hub, err := canvas.NewRealtimeHub(redisClient)
	if err != nil {
		return nil, fmt.Errorf("初始化画布实时服务失败: %w", err)
	}
	hub.SetConnectionObserver(metrics.ObserveWSConnectionDelta)
	apps.hub = hub
	apps.mediaClient = storageapp.MediaClient{Pool: pool}
	apps.videos = newCanvasVideoAnalyses(store, apps.mediaClient, apps.storageService)
	apps.videos.SetRedisClient(redisClient)
	if err := apps.authApp.EnsureDefaultAdmin(); err != nil {
		return nil, fmt.Errorf("初始化默认管理员失败: %w", err)
	}
	if err := usersapp.EnsureDefaultAgentSkills(store); err != nil {
		return nil, fmt.Errorf("初始化默认 Agent Skills 失败: %w", err)
	}
	apps.poseLibraryApp = poselibraryapp.New(store, apps.storageService, pool, logger)
	if summary, err := apps.knowledgeApp.EnsureBuiltin(context.Background(), false); err != nil {
		return nil, fmt.Errorf("初始化内置知识库失败: %w", err)
	} else if !summary.Skipped {
		logger.Info("builtin knowledge bundle bootstrapped", "bundle_hash", summary.BundleHash, "sources_inserted", summary.SourcesInserted, "entries_inserted", summary.EntriesInserted)
	}
	if err := workflowsapp.EnsureDefaultOfficialCreativeWorkflows(store); err != nil {
		return nil, fmt.Errorf("初始化默认创意工作流失败: %w", err)
	}

	// /readyz 仅校验主站核心依赖（database/redis/migrations/storage/workers 与 shuttingDown）；
	// 独立 agent_runner 改为后台 15s 探活更新 mfncanvas_agent_runner_up 与原子状态供 Agent 入口快速降级，
	// 避免 agent_runner 瞬断触发 K8s/LB 摘流整个主站。
	apps.runnerHealth = newAgentRunnerHealthMonitor(agentRunner, cfg.AgentRunnerURL, metrics, logger)

	// 先构造零 Agent 依赖的不可变 CanvasDocumentService 注入 wireAgent，
	// 再在 wireAgent 返回后一次性不可变构造含 AgentActivity/AgentBusy/AgentPurge 的 CanvasProjects，
	// 彻底消除“先传半成品指针 → 事后回填字段 → 再解引用拷贝”的双向构造环。
	canvasDocs := canvasapp.CanvasDocumentService{
		Store: store, OwnerKey: canvasOwnerKey, RequireWritable: apps.storageService.RequireStorageWritableInTx,
		ContainsInlineMedia: userssvc.ContainsInlineMediaDataURL, ActiveAssets: userssvc.ActiveAssetPayloads,
		AssetBytes: userssvc.StructuredAssetBytes, WithQuota: apps.storageRuntime.WithQuota,
		Limits: func(tx *gorm.DB) (int64, int64, error) {
			policy, err := settingssvc.ReadRuntimePolicy(tx)
			return int64(policy.Resource.CanvasCount), settingssvc.Megabytes(policy.Resource.StructuredDataMB), err
		},
		Realtime: hub,
	}
	// 严格按单向无环顺序装配：1. bridgeApp（含只读窄端口与存储只读回调）→ 2. agentService（注入 LocalBridgeAdapter）→ 3. 不可变 ExternalToolGateway。
	apps.bridgeApp = bridgeapp.NewService(bridgeapp.Dependencies{
		DB:                    store,
		RedisClient:           redisClient,
		InstanceID:            config.InstanceID(),
		BridgeVersion:         cfg.BridgeVersion,
		BridgeDownloadBaseURL: cfg.BridgeDownloadBaseURL,
		BridgeBinarySigned:    cfg.BridgeBinarySigned,
		SettingsApp:           apps.settingsApp,
		CanvasDocs:            canvasDocs,
		StorageService:        &apps.storageService,
		StorageRuntime:        apps.storageRuntime,
		UsersApp:              apps.usersApp,
		ChannelsApp:           apps.channelsApp,
		GenerationApp:         apps.generationApp,
		UserSummary:           bridgeUserSummaryAdapter{store: store},
		CreditBalance:         bridgeCreditBalanceAdapter{store: store, settingsApp: apps.settingsApp},
		AssetList:             bridgeAssetListAdapter{store: store},
		CheckWritable:         newBridgeCheckWritable(apps.storageService.RequireStorageWritable),
		Logger:                logger,
	})
	apps.agentService = wireAgentWithHealth(agentWiringDeps{
		Cfg:           cfg,
		Store:         store,
		CanvasDocs:    canvasDocs,
		GenerationApp: apps.generationApp,
		UsersApp:      apps.usersApp,
		ChannelsApp:   apps.channelsApp,
		KnowledgeApp:  apps.knowledgeApp,
		Videos:        apps.videos,
		StorageSvc:    &apps.storageService,
		SettingsApp:   apps.settingsApp,
		LocalBridge:   agentadapters.LocalBridgeAdapter{Bridge: apps.bridgeApp},
		Broker:        apps.agentBroker,
		Runner:        agentRunner,
		BridgePort:    agentBridge,
		RunnerHealth:  apps.runnerHealth.CheckReady,
		Logger:        logger,
		Metrics:       metrics,
	})
	var extToolPort bridgedto.ExternalAgentToolPort
	if apps.agentService != nil {
		extToolPort = agentadapters.ExternalAgentToolAdapter{
			Agent:    apps.agentService,
			Settings: apps.settingsApp,
		}
	}
	apps.bridgeExternalGateway = bridgeapp.NewExternalToolGateway(apps.bridgeApp, extToolPort)
	apps.taskTerminalBus.BindLocal(apps.agentService.NotifyTaskDone)
	agentBridge.SetHandler(apps.agentService)
	canvasActivity := agentadapters.CanvasAgentActivityAdapter{Agent: apps.agentService}
	apps.projects = canvasapp.CanvasProjects{
		CanvasDocumentService: canvasDocs,
		AgentActivity:         canvasActivity.Activity,
		AgentBusy:             canvasActivity.Busy,
		AgentPurge: func(purgeCtx context.Context, tx *gorm.DB, ownerKey string, ids []string) error {
			return agentapp.PurgeProjectsInTx(purgeCtx, tx, ownerKey, ids)
		},
		ReleaseStorageResources: apps.storageService.ReleaseUnreferencedResourcesTx,
		AfterStorageResourcesReleased: func(ownerKey string) {
			apps.storageService.InvalidateAccountStorageUsage(ownerKey)
			apps.storageService.RefreshStorageJobBacklog()
		},
	}
	apps.refunds = billingsvc.NewRefunds(store, generationsvc.FailedTaskIDs, generationsvc.LockRefundTask)
	apps.billing = billingBindings{
		Store:         store,
		FailedTaskIDs: generationsvc.FailedTaskIDs,
		Refund:        billingsvc.RefundBilling,
		Settle:        settlement.SettleBilling,
		LookupUserID: func(id string) (string, bool, error) {
			user, ok, err := userssvc.GetUserByID(store, id)
			if err != nil || !ok {
				return "", false, err
			}
			return user.ID, true, nil
		},
		Querier:       newBillingTaskQuerier(apps.generationApp, apps.workflowsApp),
		TaskSnapshots: billingTaskSnapshots{},
	}
	ok = true
	return apps, nil
}

// buildBootstrapHealth 构造主站 /readyz 核心就绪探针。
func buildBootstrapHealth(
	infra *bootstrapInfra,
	lifecycle *Lifecycle,
	metrics *observability.Metrics,
	logger *slog.Logger,
) *observability.Health {
	db := infra.db
	readyChecks := []observability.ReadyCheck{
		{Name: "database", Fn: func(checkCtx context.Context) error {
			sqlDB, err := db.DB()
			if err != nil {
				if metrics != nil && metrics.DBPingFailures != nil {
					metrics.DBPingFailures.WithLabelValues("primary").Inc()
				}
				return err
			}
			if pingErr := sqlDB.PingContext(checkCtx); pingErr != nil {
				if metrics != nil && metrics.DBPingFailures != nil {
					metrics.DBPingFailures.WithLabelValues("primary").Inc()
				}
				return pingErr
			}
			return nil
		}},
		{Name: "redis", Fn: func(checkCtx context.Context) error {
			client, err := infra.cleanup.redis.Client()
			if err != nil {
				return err
			}
			return client.Ping(checkCtx).Err()
		}},
		{Name: "migrations", Fn: newCachedReadyCheck(30*time.Second, func(checkCtx context.Context) error {
			return database.EnsureUpToDate(checkCtx, db)
		})},
		{Name: "storage", Fn: newCachedReadyCheck(10*time.Second, func(context.Context) error {
			return checkLocalStorageWritable(config.DataPath())
		})},
		{Name: "workers", Fn: func(context.Context) error {
			if !lifecycle.WorkersReady() {
				return errors.New("workers 未全部运行")
			}
			return nil
		}},
	}
	return observability.NewHealth(logger, metrics, readyChecks...)
}

// startBootstrapWorkers 将全部后台 worker 与初始化异步任务注册到 lifecycle。
func startBootstrapWorkers(
	lifecycle *Lifecycle,
	infra *bootstrapInfra,
	apps *bootstrapApps,
	metrics *observability.Metrics,
	logger *slog.Logger,
) {
	store := infra.db
	redisClient := infra.redisClient

	// 后台 worker 全部接入 lifecycle：context 取消即可停止，并由 WaitGroup 统一等待。
	// 硬切：统一 Task worker 负责声明式回查；多表 PlatformTask poller 已下线。
	lifecycle.GoWorker("plugin-cluster-sync", func(workerCtx context.Context) error {
		return infra.center.RunClusterSyncListener(workerCtx, redisClient)
	})
	lifecycle.GoWorker("storage-cache-invalidation", apps.storageRuntime.RunCacheInvalidationListener)
	lifecycle.GoWorker("agent-runner-health", apps.runnerHealth.Run)
	if remoteRunner, ok := apps.agentRunner.(*agentadapters.RemoteRunner); ok {
		lifecycle.GoWorker("agent-cancel-listener", func(workerCtx context.Context) error {
			return remoteRunner.RunCancelListener(workerCtx, redisClient)
		})
	}
	businessMetrics := newBusinessMetricsRefresher(store, apps.paymentApp, apps.storageService, metrics, logger)
	lifecycle.GoWorker("business-metrics", businessMetrics.Run)
	lifecycle.GoWorker("channel-catalog-pubsub", apps.channelCatalog.RunInvalidationListener)
	lifecycle.GoWorker("channels-route-policy-sync", apps.channelsApp.RunRoutePolicySync)
	lifecycle.GoWorker("channels-circuit-clear-sync", apps.channelsApp.RunCircuitClearSync)
	lifecycle.GoWorker("generation-policy-sync", apps.generationApp.RunGenerationPolicySync)
	lifecycle.GoWorker("channel-monitor", func(workerCtx context.Context) error {
		return apps.channelsApp.RunChannelMonitorWorker(workerCtx, apps.generationApp.RunChannelModelProbe)
	})
	lifecycle.GoWorker("comfy-bridge", func(ctx context.Context) error {
		return apps.poller.Run(ctx, func(id string) (bool, error) { return apps.workflowsApp.ExpireComfyBridgeRequests(ctx, store, id) }, func(before, inspectBefore time.Time) error {
			return workflowssvc.CleanupComfyBridgeRequests(store, before, inspectBefore)
		})
	})
	lifecycle.GoWorker("workflow-prepared-recovery", apps.workflowsApp.RunPreparedWorkflowRecovery)
	lifecycle.GoWorker("workflow-result-convergence", apps.workflowsApp.RunWorkflowResultConvergence)
	lifecycle.GoWorker("billing-reconcile", apps.generationApp.RunBillingReconcileWorker)
	lifecycle.GoWorker("task-content-cleanup", apps.generationApp.RunTaskContentCleanup)
	lifecycle.GoWorker("sms", func(ctx context.Context) error { return sms.RunWorker(store, infra.cleanup.redis, infra.pool, ctx) })
	lifecycle.GoWorker("payment", apps.paymentApp.RunWorker)
	lifecycle.GoWorker("billing-auto-refund", apps.refunds.RunBillingWorker)
	lifecycle.GoWorker("resource-offload", func(v0 context.Context) error { return apps.storageService.RunResourceOffloadWorker(v0) })
	lifecycle.GoWorker("resource-deletion", func(v0 context.Context) error { return apps.storageService.RunResourceDeletionWorker(v0) })
	lifecycle.GoWorker("task-worker", apps.generationApp.RunTaskWorker)
	lifecycle.GoWorker("provider-cancellation", apps.generationApp.RunProviderCancellationWorker)
	lifecycle.GoWorker("api-log-cleanup", apps.cleanupLogs.Run)
	// 客户端诊断报告 7 天过期清理独立无条件运行，彻底与 api_log_cleanup.Enabled 解耦。
	lifecycle.GoWorker("client-diagnostic-cleanup", apps.logsApp.RunClientDiagnosticCleanupWorker)
	lifecycle.GoWorker("upload-cleanup", apps.storageService.RunUploadSessionCleanupWorkerContext)
	lifecycle.GoWorker("storage-capacity", func(ctx context.Context) error {
		return apps.capacity.Run(ctx, apps.storageService.CapacitySchedule, apps.storageService.MeasureAllEnabledStorageProvidersContext)
	})
	lifecycle.GoTask("prepare-canvas-video-ffmpeg", func(taskCtx context.Context) error {
		_, err := apps.mediaClient.PrepareCanvasVideoFFmpeg(taskCtx)
		return err
	})
	// 画布删除已硬切为立即物理硬删；本调度器用于定期清理过期归档素材，画布变更回执由独立 worker 定期清理（7 天保留期）。
	lifecycle.GoWorker("canvas-project-cleanup", func(v0 context.Context) error {
		return canvasapp.RunCanvasProjectCleanupScheduler(apps.projects, v0, apps.usersApp.CleanupExpiredArchivedAssets)
	})
	lifecycle.GoWorker("canvas-mutation-receipt-cleanup", func(v0 context.Context) error {
		return canvasapp.RunCanvasMutationReceiptCleanupWorker(apps.projects, v0)
	})
	apps.agentBroker.AttachRemote(platformredis.NewAgentRunPubSub(infra.cleanup.redis, logger))
	lifecycle.GoWorker("agent-event-pubsub", apps.agentBroker.RunRemoteListener)
	if redisClient != nil && apps.taskTerminalBus != nil {
		lifecycle.GoWorker("agent-task-done-publisher", apps.taskTerminalBus.RunPublisher)
	}
	if redisClient != nil && apps.agentService != nil {
		instanceID := config.InstanceID()
		lifecycle.GoWorker("agent-task-done-listener", func(workerCtx context.Context) error {
			return runAgentTaskDoneListener(workerCtx, redisClient, instanceID, apps.agentService.NotifyTaskDone, logger)
		})
	}
	lifecycle.GoWorker("agent-recovery", apps.agentService.RunRecoveryWorker)
	lifecycle.GoWorker("agent-cleanup", apps.agentService.RunCleanupWorker)
	if apps.bridgeApp != nil {
		lifecycle.GoWorker("bridge-sweep", apps.bridgeApp.RunSweepWorker)
		if redisClient != nil {
			lifecycle.GoWorker("bridge-control-pubsub", apps.bridgeApp.RunControlListener)
		}
	}
	lifecycle.GoWorker("prompt-sync", func(ctx context.Context) error {
		apps.promptSync.RunWorker(ctx)
		return nil
	})
}

// buildBootstrapHTTPServer 绑定全量 HTTP 路由与中间件并构造 *http.Server。
func buildBootstrapHTTPServer(
	cfg config.Config,
	infra *bootstrapInfra,
	apps *bootstrapApps,
	health *observability.Health,
	sseShutdownCh chan struct{},
	logger *slog.Logger,
	metrics *observability.Metrics,
) *http.Server {
	store := infra.db
	storageHTTP := bindStorageHTTP(apps.storageService)
	rateLimiter := ratelimit.New(infra.cleanup.redis, ratelimit.Options{
		Logger:            logger,
		UserIDFromContext: workspace.UserIDFromContext,
		OnRejected:        metrics.IncHTTPRateLimited,
	})
	generationHTTP := bindGenerationHTTP(apps.generationApp, apps.runtime)
	generationHTTP.ShutdownCh = sseShutdownCh
	canvasHTTP := bindCanvasHTTP(store, apps.storageService, apps.generationApp, apps.projects, apps.videos, storageHTTP, infra.cleanup.redis)
	canvasHTTP.ShutdownCh = sseShutdownCh
	engine := router.New(router.Deps{
		Refunds: apps.refunds,
		Banners: bannerhandler.Endpoints{Service: settingssvc.New(store), ActorID: func(ctx context.Context) (string, bool) {
			actor, ok := userssvc.UserFromContext(ctx)
			return actor.ID, ok
		}},
		Pool:            infra.pool,
		Redis:           infra.cleanup.redis,
		RateLimiter:     rateLimiter,
		RequireWritable: apps.storageService.RequireStorageWritable,
		CurrentUser: func(ctx context.Context, token string) (userprincipal.AuthUser, bool) {
			id, ok := authsvc.ActiveUserIDContext(ctx, store, infra.cleanup.redis, token)
			if !ok {
				return userprincipal.AuthUser{}, false
			}
			projected, ok, err := apps.authApp.LoadAuthUser(store, id)
			if err != nil || !ok {
				return userprincipal.AuthUser{}, false
			}
			return projected, true
		},

		Admin:         bindAdminHTTP(store, apps.billing, apps.usersApp, apps.authApp, infra.cleanup.redis, apps.adminAPILogs, apps.generationApp, storageHTTP, apps.channelsApp, apps.userDetailAgg, apps.promptSync),
		Analytics:     bindAnalyticsHTTP(store),
		Agent:         bindAgentHTTP(apps.agentService, metrics, sseShutdownCh),
		Bridge:        bindBridgeHTTP(apps.bridgeApp, apps.bridgeExternalGateway, apps.storageService.RequireStorageWritable, sseShutdownCh, logger),
		Proxy:         bindProxyHTTP(store, apps.channelsApp, apps.usersApp, apps.logsApp, apps.generationApp),
		Auth:          bindAuthHTTP(store, apps.authApp),
		Billing:       bindBillingHTTP(store, apps.billing, apps.membershipService, apps.topupService, metrics),
		Payment:       bindPaymentHTTP(store, apps.paymentApp),
		Canvas:        canvasHTTP,
		Channels:      bindChannelsHTTP(apps.channelsApp, apps.settingsApp, apps.generationApp.ActiveLogicalModelTasks, apps.videoPresets, apps.generationApp.RunChannelModelProbe),
		Logs:          bindLogsHTTP(newGenerationLogs(store), apps.logsApp),
		Plugins:       bindPluginsHTTP(apps.pluginsApp, apps.channelsApp, apps.workflowsApp),
		Skills:        bindSkillsHTTP(store),
		Knowledge:     bindKnowledgeHTTP(apps.knowledgeApp),
		PoseLibrary:   bindPoseLibraryHTTP(apps.poseLibraryApp),
		Settings:      bindSettingsHTTP(apps.settingsApp),
		Prompts:       bindPromptsHTTP(store),
		Configuration: bindConfigurationHTTP(apps.settingsApp),
		Storage:       storageHTTP,
		Generation:    generationHTTP,
		Users:         bindUsersHTTP(store, apps.usersApp),
		Workflows:     bindWorkflowsHTTP(store, apps.workflowsApp),

		Logger:  logger,
		Metrics: metrics,
		Health:  health,
	})
	return &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           engine,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
}
