package bootstrap

import (
	"mfncanvas/internal/modules/payment"
	"mfncanvas/internal/platform/kernel"
	userprincipal "mfncanvas/internal/shared/userprincipal"

	gorm "gorm.io/gorm"

	canvasapp "mfncanvas/internal/modules/canvas/application"

	authsvc "mfncanvas/internal/modules/auth/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	paymentsvc "mfncanvas/internal/modules/payment/service"
	workflowssvc "mfncanvas/internal/modules/workflows/service"

	billingsvc "mfncanvas/internal/modules/billing/service"

	channelssvc "mfncanvas/internal/modules/channels/service"

	logssvc "mfncanvas/internal/modules/logs/service"

	storagesvc "mfncanvas/internal/modules/storage/service"

	"mfncanvas/internal/modules/channels/provider"
	"mfncanvas/internal/modules/channels/provider/bailian"

	paymentapp "mfncanvas/internal/modules/payment/application"

	"errors"
	"fmt"
	"io"
	"log/slog"
	"mfncanvas/internal/modules/channels"

	genmod "mfncanvas/internal/modules/generation"
	"mfncanvas/internal/modules/logs"

	paymenthost "mfncanvas/internal/modules/payment/service/gateway"

	bannerhandler "mfncanvas/internal/modules/settings/handler"

	settingssvc "mfncanvas/internal/modules/settings/service"

	"mfncanvas/internal/modules/auth/service/sms"
	"mfncanvas/internal/modules/canvas"
	storageMod "mfncanvas/internal/modules/storage"
	storageapp "mfncanvas/internal/modules/storage/application"
	"mfncanvas/internal/modules/workflows"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/database"
	"mfncanvas/internal/platform/observability"
	"mfncanvas/internal/platform/outbound"
	"mfncanvas/internal/shared/pluginruntime"

	adminapp "mfncanvas/internal/modules/admin/application"
	platformredis "mfncanvas/internal/platform/redis"
	"mfncanvas/internal/transport/router"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"context"
	adminsvc "mfncanvas/internal/modules/admin/service"
	usersapp "mfncanvas/internal/modules/users/application"
	userssvc "mfncanvas/internal/modules/users/service"
	workflowsapp "mfncanvas/internal/modules/workflows/application"
)

// Run 按显式顺序装配并运行服务：配置日志 → DB/迁移预检 → 业务运行时 → worker → HTTP。
// 收到 SIGINT/SIGTERM 或 HTTP 监听异常时执行优雅关停：先停 HTTP，再取消 worker，最后释放 DB/Redis。
func Run(ctx context.Context) error {
	cfg := config.Cfg
	logger := observability.NewLogger(cfg)
	// 让第三方库通过 slog.Default 输出时也复用结构化 JSON 日志。
	slog.SetDefault(logger)
	metrics := observability.NewMetrics()
	lifecycle := NewLifecycle(ctx, logger, metrics)

	// 先执行数据库迁移只读预检，禁止在任何启动路径中隐式 AutoMigrate。
	// 预检、初始化和运行期共用同一连接池，最后一个 worker 退出后再关闭。
	db, err := database.Open(cfg.StorageDriver, cfg.DatabaseDSN)
	if err != nil {
		return fmt.Errorf("打开数据库失败: %w", err)
	}
	defer func() {
		if err := database.Close(db); err != nil {
			logger.Warn("close database failed", "err", err)
		}
	}()
	if err := database.EnsureUpToDate(ctx, db); err != nil {
		return fmt.Errorf("数据库 schema 未就绪，请先执行 migrate up: %w", err)
	}
	store := (db)
	if err := userssvc.EnsureDefaultUserGroup(store); err != nil {
		return fmt.Errorf("初始化数据库连接失败: %w", err)
	}
	if err := adminsvc.SeedBundledPluginPlatformStates(store); err != nil {
		return fmt.Errorf("初始化数据库连接失败: %w", err)
	}
	cleanup := newCleanup(logger)
	defer cleanup.run()
	pool := outbound.NewPool()
	defer pool.Close()
	center, err := pluginruntime.New(pluginruntime.RuntimeDataDir(), pluginruntime.WithPaymentRegistryBuilder(paymenthost.BuildPluginRegistry), pluginruntime.WithReloadObserver(func(result string) {
		if metrics != nil && metrics.PluginReloads != nil {
			metrics.PluginReloads.WithLabelValues(result).Inc()
		}
	}))
	if err != nil {
		return fmt.Errorf("初始化插件运行时失败: %w", err)
	}
	providers := &provider.Registry{}
	providers.Register(bailian.New())
	var capacity *storageMod.Capacity
	cleanupLogs := logs.NewCleanup(func() (string, int, error) { return settingssvc.CleanupSchedule(store) }, func(ctx context.Context, days int) (int, error) {
		return logssvc.DeleteAPICallLogsOlderThan(store.WithContext(kernel.EnsureContext(ctx)), days)
	})
	settingsApp := newSettingsApplication(store, cleanupLogs.Refresh)
	poller := workflows.NewPoller()
	storageRuntime := storageMod.NewRuntime()
	paymentLifecycle := payment.NewLifecycle(func(pluginID, pluginVersion string) (int64, error) {
		return paymentsvc.ActivePaymentOrderCountForPlugin(store, pluginID, pluginVersion)
	})
	channelHealth := &channels.Health{}
	channelCatalog := &channels.Catalog[channelssvc.RouteSnapshot]{}
	pluginsApp := adminapp.NewPlugins(store, center, paymentLifecycle, func(store *gorm.DB, name string) (bool, error) {
		value, err := settingssvc.GetFeatureAvailability(store)
		if err != nil {
			return false, err
		}
		return value.Enabled(name)
	})
	paymentApp := paymentapp.New(store, center)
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
			return errors.As(err, &status)
		},
		Metrics: metrics,
	}
	storageService := newStorageService(store, storageRuntime, personalStorageUsage, pool, lifecycle, metrics, func() {
		if capacity != nil {
			capacity.Refresh()
		}
	})
	capacity = storageMod.NewCapacity(storageService.CapacitySchedule, func(ctx context.Context) {
		storageService.MeasureAllEnabledStorageProvidersContext(ctx)
	})
	usersApp := newUsersApplication(store, storageRuntime, storageService.RequireStorageWritable, cleanup.redis)
	pricing := newPricingService(store, usersApp)
	logsApp := newLogsApplication(store, center, metrics)
	videoPresets, err := channelssvc.NewPresetCatalog()
	if err != nil {
		return fmt.Errorf("初始化视频能力预设失败: %w", err)
	}
	channelsApp := newChannelsApplication(store, pool, channelHealth, channelCatalog, providers, pluginsApp, logsApp, usersApp, center, pricing, videoPresets)
	workflowsApp := newWorkflowsApplication(store, channelsApp, logsApp, pluginsApp, poller, pool, settlement, storageService, pricing, usersApp)
	protocols := protocolRegistryLoader(center)
	runtime := genmod.NewRuntime(protocols)
	generationApp := newGenerationApplication(generationBootstrapDeps{
		store: store, center: center, pool: pool, runtime: runtime,
		storageService: storageService, storageRuntime: storageRuntime,
		usersApp: usersApp, logsApp: logsApp, workflowsApp: workflowsApp, channelsApp: channelsApp,
		pricing: pricing, settlement: settlement, protocols: protocols,
		metrics: metrics,
	})
	membershipService := newMembershipService(store, settingsApp, usersApp)
	topupService := newTopupService(store, settingsApp)
	userDetailAgg := newUserDetailAggregator(store, usersApp, storageService)
	authApp := newAuthApplication(store, usersApp)
	if err := channelssvc.BootstrapModelChannels(store); err != nil {
		return fmt.Errorf("初始化模型渠道失败: %w", err)
	}
	redisClient, err := cleanup.redis.Client()
	if err != nil {
		return fmt.Errorf("初始化 Redis 失败: %w", err)
	}
	hub, err := canvas.NewRealtimeHub(redisClient)
	if err != nil {
		return fmt.Errorf("初始化画布实时服务失败: %w", err)
	}
	defer hub.Close()
	mediaClient := storageapp.MediaClient{Pool: pool}
	videos := canvas.NewVideoAnalyses(mediaClient.PrepareCanvasVideoFFmpeg, func(v0 context.Context, v1 string, v2 string) (io.ReadCloser, error) {
		return canvasapp.OpenCanvasVideoAnalysisURL(store, v0, v1, v2, canvasapp.VideoSourceDeps{
			SafeProxyHTTPClient: mediaClient.SafeProxyHTTPClient,
			OpenResourceByID: func(openCtx context.Context, db *gorm.DB, userID, resourceID string) (io.ReadCloser, error) {
				resource, err := storageService.GetReadyResource(userID, resourceID)
				if err != nil {
					return nil, err
				}
				stream, err := storageService.OpenResourceRangeContext(kernel.EnsureContext(openCtx), resource, "")
				if err != nil || stream.Body == nil {
					return nil, err
				}
				return stream.Body, nil
			},
		})
	})
	defer videos.Close()
	if err := authApp.EnsureDefaultAdmin(); err != nil {
		return fmt.Errorf("初始化默认管理员失败: %w", err)
	}
	if err := usersapp.EnsureDefaultAgentSkills(store); err != nil {
		return fmt.Errorf("初始化默认 Agent Skills 失败: %w", err)
	}
	if err := adminsvc.EnsureBuiltinTools(store); err != nil {
		return fmt.Errorf("初始化内置工具失败: %w", err)
	}
	if err := workflowsapp.EnsureDefaultOfficialCreativeWorkflows(store); err != nil {
		return fmt.Errorf("初始化默认创意工作流失败: %w", err)
	}

	health := observability.NewHealth(logger, metrics,
		observability.ReadyCheck{Name: "database", Fn: func(checkCtx context.Context) error {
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
		observability.ReadyCheck{Name: "redis", Fn: func(checkCtx context.Context) error {
			client, err := cleanup.redis.Client()
			if err != nil {
				return err
			}
			return client.Ping(checkCtx).Err()
		}},
		observability.ReadyCheck{Name: "migrations", Fn: func(checkCtx context.Context) error {
			return database.EnsureUpToDate(checkCtx, db)
		}},
		observability.ReadyCheck{Name: "workers", Fn: func(context.Context) error {
			if !lifecycle.WorkersReady() {
				return errors.New("workers 未全部运行")
			}
			return nil
		}},
	)

	// 后台 worker 全部接入 lifecycle：context 取消即可停止，并由 WaitGroup 统一等待。
	// 硬切：统一 Task worker 负责声明式回查；多表 PlatformTask poller 已下线。
	lifecycle.GoWorker("comfy-bridge", func(ctx context.Context) error {
		return poller.Run(ctx, func(id string) (bool, error) { return workflowsApp.ExpireComfyBridgeRequests(ctx, store, id) }, func(before, inspectBefore time.Time) error {
			return workflowssvc.CleanupComfyBridgeRequests(store, before, inspectBefore)
		})
	})
	lifecycle.GoWorker("workflow-prepared-recovery", workflowsApp.RunPreparedWorkflowRecovery)
	lifecycle.GoWorker("workflow-result-convergence", workflowsApp.RunWorkflowResultConvergence)
	lifecycle.GoWorker("billing-reconcile", generationApp.RunBillingReconcileWorker)
	lifecycle.GoWorker("task-content-cleanup", generationApp.RunTaskContentCleanup)
	lifecycle.GoWorker("sms", func(ctx context.Context) error { return sms.RunWorker(store, cleanup.redis, ctx) })
	lifecycle.GoWorker("payment", paymentApp.RunWorker)
	refunds := billingsvc.NewRefunds(store, generationsvc.FailedTaskIDs, generationsvc.LockRefundTask)
	lifecycle.GoWorker("billing-auto-refund", refunds.RunBillingWorker)
	lifecycle.GoWorker("canvas-project-cleanup", func(v0 context.Context) error {
		return canvasapp.RunCanvasProjectCleanupScheduler(store, v0, usersApp.CleanupExpiredArchivedAssets)
	})
	lifecycle.GoWorker("resource-offload", func(v0 context.Context) error { return storageService.RunResourceOffloadWorker(v0) })
	lifecycle.GoWorker("resource-deletion", func(v0 context.Context) error { return storageService.RunResourceDeletionWorker(v0) })
	defer runtime.Close()
	lifecycle.GoWorker("task-worker", generationApp.RunTaskWorker)
	lifecycle.GoWorker("provider-cancellation", generationApp.RunProviderCancellationWorker)
	lifecycle.GoWorker("api-log-cleanup", cleanupLogs.Run)
	lifecycle.GoWorker("upload-cleanup", func(v0 context.Context) error { return storagesvc.RunUploadSessionCleanupWorker(store, v0) })
	lifecycle.GoWorker("storage-capacity", capacity.Run)
	lifecycle.GoTask("prepare-canvas-video-ffmpeg", func(taskCtx context.Context) error {
		_, err := mediaClient.PrepareCanvasVideoFFmpeg(taskCtx)
		return err
	})

	projects := canvasapp.CanvasProjects{Store: store, OwnerKey: canvasOwnerKey, RequireWritable: storageService.RequireStorageWritable, ContainsInlineMedia: userssvc.ContainsInlineMediaDataURL, ActiveAssets: userssvc.ActiveAssetPayloads, AssetBytes: userssvc.StructuredAssetBytes, WithQuota: storageRuntime.WithQuota, Limits: func(tx *gorm.DB) (int64, int64, error) {
		policy, err := settingssvc.ReadRuntimePolicy(tx)
		return int64(policy.Resource.CanvasCount), settingssvc.Megabytes(policy.Resource.StructuredDataMB), err
	}, Realtime: hub}
	billing := billingBindings{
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
		Querier:       newBillingTaskQuerier(generationApp, workflowsApp),
		TaskSnapshots: billingTaskSnapshots{},
	}
	storageHTTP := bindStorageHTTP(store, storageService, settingsApp)
	engine := router.New(router.Deps{Refunds: refunds, Banners: bannerhandler.Endpoints{Service: settingssvc.New(store), ActorID: func(ctx context.Context) (string, bool) {
		actor, ok := userssvc.UserFromContext(ctx)
		return actor.ID, ok
	}}, Pool: pool, Redis: cleanup.redis,
		RequireWritable: storageService.RequireStorageWritable,
		CurrentUser: func(ctx context.Context, token string) (userprincipal.AuthUser, bool) {
			id, ok := authsvc.ActiveUserIDContext(ctx, store, cleanup.redis, token)
			if !ok {
				return userprincipal.AuthUser{}, false
			}
			projected, ok, err := authApp.LoadAuthUser(store, id)
			if err != nil || !ok {
				return userprincipal.AuthUser{}, false
			}
			return projected, true
		},

		Admin:         bindAdminHTTP(store, billing, usersApp, authApp, cleanup.redis, logsApp, generationApp, storageHTTP, channelsApp, userDetailAgg),
		Analytics:     bindAnalyticsHTTP(store),
		Proxy:         bindProxyHTTP(channelsApp, usersApp, logsApp),
		Auth:          bindAuthHTTP(store, billing, authApp),
		Billing:       bindBillingHTTP(store, billing, membershipService, topupService, metrics),
		Payment:       bindPaymentHTTP(store, paymentApp),
		Canvas:        bindCanvasHTTP(store, storageService, generationApp, projects, videos, storageHTTP, cleanup.redis),
		Channels:      bindChannelsHTTP(channelsApp, settingsApp, generationApp.ActiveLogicalModelTasks, videoPresets),
		Logs:          bindLogsHTTP(newGenerationLogs(store)),
		Plugins:       bindPluginsHTTP(pluginsApp, channelsApp, workflowsApp),
		Skills:        bindSkillsHTTP(store),
		Settings:      bindSettingsHTTP(settingsApp),
		Prompts:       bindPromptsHTTP(store),
		Configuration: bindConfigurationHTTP(settingsApp, storageService),
		Tools:         bindToolsHTTP(store),
		Storage:       storageHTTP,
		Generation:    bindGenerationHTTP(generationApp, runtime),
		Users:         bindUsersHTTP(store, usersApp),
		Workflows:     bindWorkflowsHTTP(store, workflowsApp),

		Logger:  logger,
		Metrics: metrics,
		Health:  health,
	})
	server := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           engine,
		ReadHeaderTimeout: 10 * time.Second,
	}
	listener, err := net.Listen("tcp", server.Addr)
	if err != nil {
		_ = lifecycle.Shutdown(5 * time.Second)
		return fmt.Errorf("监听端口 %s 失败: %w", cfg.Port, err)
	}

	logger.Info("server listening", "addr", listener.Addr().String())
	serveErr := make(chan error, 1)
	go func() {
		err := server.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		serveErr <- err
	}()

	signalCtx, stopSignals := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	select {
	case <-signalCtx.Done():
		logger.Info("shutdown signal received")
		health.SetShuttingDown()
		shutdownErr := gracefulShutdown(server, lifecycle, cfg.ShutdownTimeoutSeconds, logger)
		return shutdownErr
	case err := <-serveErr:
		health.SetShuttingDown()
		if err != nil {
			logger.Error("http server stopped unexpectedly", "err", err)
		}
		shutdownErr := gracefulShutdown(server, lifecycle, cfg.ShutdownTimeoutSeconds, logger)
		if err != nil {
			return fmt.Errorf("HTTP 服务异常退出: %w", err)
		}
		return shutdownErr
	}
}

// gracefulShutdown 先停止接收新请求并排空在途 HTTP 请求，再取消并等待所有 worker。
func gracefulShutdown(server *http.Server, lifecycle *Lifecycle, timeoutSeconds int, logger *slog.Logger) error {
	if timeoutSeconds <= 0 {
		timeoutSeconds = 30
	}
	timeout := time.Duration(timeoutSeconds) * time.Second
	// HTTP 排空与 worker 退出共享同一个总截止时间，避免两段各自等待导致总关停耗时翻倍。
	deadline := time.Now().Add(timeout)
	httpCtx, cancelHTTP := kernel.BoundedContextDeadline(deadline)
	defer cancelHTTP()

	var errs []error
	if err := server.Shutdown(httpCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("http server shutdown failed", "err", err)
		errs = append(errs, fmt.Errorf("HTTP 关停失败: %w", err))
	}
	if err := lifecycle.Shutdown(time.Until(deadline)); err != nil {
		logger.Error("worker shutdown timed out", "err", err)
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// cleanup 集中释放进程级资源，确保启动失败与优雅关停两条路径行为一致。
type cleanup struct {
	redis  *platformredis.Manager
	once   sync.Once
	logger *slog.Logger
}

func newCleanup(logger *slog.Logger) *cleanup {
	return &cleanup{logger: logger, redis: platformredis.NewManager()}
}

func (c *cleanup) run() {
	c.once.Do(func() {
		if err := c.redis.Close(); err != nil {
			c.logger.Warn("close redis failed", "err", err)
		}

	})
}

// canvasOwnerKey 由画布应用层解析 owner_key，注入用户上下文投影。
func canvasOwnerKey(ctx context.Context) (string, error) {
	return canvasapp.CanvasOwnerKeyFromContext(ctx, func(c context.Context) (string, bool) {
		user, ok := userssvc.UserFromContext(c)
		return user.ID, ok
	})
}
