package router

import (
	"mfncanvas/internal/service/analytics"
	"net/http"

	"github.com/gin-gonic/gin"
	"mfncanvas/internal/handler"
	"mfncanvas/internal/middleware"
	"mfncanvas/internal/webdist"
)

func New() *gin.Engine {
	router := gin.Default()
	router.RedirectTrailingSlash = false
	_ = router.SetTrustedProxies(nil)
	api := router.Group("/api")
	api.GET("/health", func(c *gin.Context) {
		c.String(http.StatusOK, "ok")
	})
	api.GET("/auth/captcha", gin.WrapF(handler.AuthCaptcha))
	api.POST("/auth/sms/send", gin.WrapF(handler.AuthSendSms))
	api.POST("/auth/sms/verify", gin.WrapF(handler.AuthSmsVerify))
	api.POST("/auth/sms/login", gin.WrapF(handler.AuthSmsLogin))
	api.GET("/auth/sms/status", gin.WrapF(handler.AuthSmsStatus))
	api.POST("/auth/register", gin.WrapF(handler.Register))
	api.POST("/auth/login", gin.WrapF(handler.Login))
	api.POST("/auth/password/reset", gin.WrapF(handler.AuthPasswordReset))
	api.POST("/auth/refresh", gin.WrapF(handler.AuthRefresh))
	api.POST("/auth/logout", middleware.UserAuth, gin.WrapF(handler.AuthLogout))
	authAccount := api.Group("/auth", middleware.UserAuth)
	authAccount.POST("/sms/send-bound", gin.WrapF(handler.AuthSendBoundSms))
	authAccount.POST("/password/setup", gin.WrapF(handler.AuthSetupPassword))
	authAccount.POST("/phone/bind", gin.WrapF(handler.AuthBindPhone))
	authAccount.POST("/account/delete", gin.WrapF(handler.AuthDeleteAccount))
	authAccount.GET("/sessions", gin.WrapF(handler.AuthSessions))
	authAccount.POST("/sessions/revoke-others", gin.WrapF(handler.AuthRevokeOtherSessions))
	authAccount.DELETE("/sessions/:id", func(c *gin.Context) {
		handler.AuthRevokeSession(c.Writer, c.Request, c.Param("id"))
	})
	api.GET("/auth/me", middleware.OptionalAuth, gin.WrapF(handler.CurrentUser))
	api.GET("/settings", gin.WrapF(handler.Settings))
	api.GET("/banner-announcements", gin.WrapF(handler.ActiveBannerAnnouncements))
	api.GET("/storage/config", gin.WrapF(handler.StorageConfig))
	api.GET("/resources/:id/file", middleware.UserAuth, func(c *gin.Context) {
		handler.ResourceFile(c.Writer, c.Request, c.Param("id"))
	})
	api.HEAD("/resources/:id/file", middleware.UserAuth, func(c *gin.Context) {
		handler.ResourceFile(c.Writer, c.Request, c.Param("id"))
	})
	api.GET("/public/resources/:id/file", func(c *gin.Context) {
		handler.PublicResourceFile(c.Writer, c.Request, c.Param("id"))
	})
	api.HEAD("/public/resources/:id/file", func(c *gin.Context) {
		handler.PublicResourceFile(c.Writer, c.Request, c.Param("id"))
	})
	api.GET("/public/canvas-shares/:token", func(c *gin.Context) {
		handler.PublicCanvasShare(c.Writer, c.Request, c.Param("token"))
	})
	api.GET("/public/canvas-shares/:token/resources/:resourceId/file", func(c *gin.Context) {
		handler.PublicCanvasShareResource(c.Writer, c.Request, c.Param("token"), c.Param("resourceId"))
	})
	api.HEAD("/public/canvas-shares/:token/resources/:resourceId/file", func(c *gin.Context) {
		handler.PublicCanvasShareResource(c.Writer, c.Request, c.Param("token"), c.Param("resourceId"))
	})
	v1 := api.Group("/v1", middleware.UserAuth)
	// 写路径默认受存储只读拦截；只读状态下的自救/清理路由直接注册在 v1 上。
	v1Writable := v1.Group("", middleware.StorageReadOnly())
	v1Writable.GET("/tts/voices", gin.WrapF(handler.AITTSVoices))
	v1.POST("/canvas/tasks/stop", gin.WrapF(handler.StopCanvasTask))
	v1Writable.POST("/tasks", gin.WrapF(handler.CreateTask))
	v1Writable.GET("/tasks", gin.WrapF(handler.ListTasks))
	v1.POST("/tasks/status", gin.WrapF(handler.BatchTasks))
	v1Writable.GET("/tasks/:id/text-events", func(c *gin.Context) {
		handler.TaskTextEvents(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.GET("/tasks/:id", func(c *gin.Context) {
		handler.GetTask(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.DELETE("/tasks/:id", func(c *gin.Context) {
		handler.DeleteTask(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.POST("/tasks/:id/cancel", func(c *gin.Context) {
		handler.CancelTask(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.POST("/tasks/:id/recover-media", func(c *gin.Context) {
		handler.RecoverTaskMedia(c.Writer, c.Request, c.Param("id"))
	})
	videoAnalysis := v1Writable.Group("/canvas/video-analysis")
	videoAnalysis.POST("", gin.WrapF(handler.StartCanvasVideoAnalysis))
	videoAnalysis.POST("/:id/frames", func(c *gin.Context) {
		handler.CanvasVideoAnalysisFrames(c.Writer, c.Request, c.Param("id"))
	})
	videoAnalysis.DELETE("/:id", func(c *gin.Context) {
		handler.CloseCanvasVideoAnalysis(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.GET("/tools", gin.WrapF(handler.ListTools))
	v1Writable.GET("/tools/:id", func(c *gin.Context) {
		handler.ToolDetail(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.POST("/tools/:id/favorite", func(c *gin.Context) {
		handler.SetToolFavorite(c.Writer, c.Request, c.Param("id"), true)
	})
	v1Writable.DELETE("/tools/:id/favorite", func(c *gin.Context) {
		handler.SetToolFavorite(c.Writer, c.Request, c.Param("id"), false)
	})
	v1Writable.GET("/model-catalog", gin.WrapF(handler.ModelCatalog))
	v1Writable.POST("/model-catalog", gin.WrapF(handler.ModelCatalog))
	v1Writable.POST("/model-catalog/quote", gin.WrapF(handler.ModelCatalogQuote))
	v1Writable.GET("/models", gin.WrapF(handler.PublicLogicalModels))
	v1Writable.POST("/models/available", gin.WrapF(handler.PublicLogicalModelsAvailable))
	v1Writable.POST("/models/:id/quote", func(c *gin.Context) {
		handler.QuoteLogicalModel(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.GET("/videos/:id/content", func(c *gin.Context) {
		handler.AIVideoContent(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.GET("/workflows", gin.WrapF(handler.UserWorkflows))
	v1Writable.POST("/workflows", gin.WrapF(handler.SaveUserWorkflow))
	v1Writable.POST("/workflows/agent-draft", gin.WrapF(handler.DraftUserWorkflow))
	v1Writable.POST("/workflows/:id/fork", func(c *gin.Context) {
		handler.ForkUserWorkflow(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.POST("/workflows/:id/submit", func(c *gin.Context) {
		handler.SubmitUserWorkflow(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.DELETE("/workflows/:id", func(c *gin.Context) {
		handler.DeleteUserWorkflow(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.GET("/agent-skills", gin.WrapF(handler.UserAgentSkills))
	v1Writable.POST("/agent-skills", gin.WrapF(handler.SaveUserAgentSkill))
	v1Writable.DELETE("/agent-skills/:id", func(c *gin.Context) {
		handler.DeleteUserAgentSkill(c.Writer, c.Request, c.Param("id"))
	})
	v1.POST("/resources/access", gin.WrapF(handler.ResourceAccessBatch))
	v1Writable.GET("/storage/usage", gin.WrapF(handler.CurrentUserStorageUsage))
	v1Writable.GET("/storage/grants", gin.WrapF(handler.UserStorageGrants))
	v1Writable.POST("/files", gin.WrapF(handler.UploadFile))
	v1Writable.POST("/uploads", gin.WrapF(handler.CreateUploadSession))
	v1Writable.PUT("/uploads/:id/chunks/:index", func(c *gin.Context) {
		handler.PutUploadChunk(c.Writer, c.Request, c.Param("id"), c.Param("index"))
	})
	v1Writable.POST("/uploads/:id/complete", func(c *gin.Context) {
		handler.CompleteUploadSession(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.GET("/user-config", gin.WrapF(handler.UserConfig))
	v1Writable.POST("/user-config/model", gin.WrapF(handler.SaveUserModelConfig))
	v1Writable.POST("/ai/models", gin.WrapF(handler.UserChannelModels))
	v1Writable.POST("/workflow-providers/runninghub/inspect", gin.WrapF(handler.RunningHubInspect))
	v1Writable.GET("/comfy-bridges", gin.WrapF(handler.UserComfyBridges))
	v1Writable.POST("/comfy-bridges", gin.WrapF(handler.UserComfyBridges))
	v1Writable.POST("/comfy-bridges/inspect", gin.WrapF(handler.UserComfyBridgeInspect))
	v1Writable.DELETE("/comfy-bridges/:id", func(c *gin.Context) {
		handler.UserDeleteComfyBridge(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.GET("/user-data/snapshot", gin.WrapF(handler.UserDataSnapshot))
	registerCanvasProjectRoutes(v1)
	teamWorkspace := v1.Group("/teams/:teamId/workspace", middleware.CanvasTeamScope())
	registerCanvasProjectRoutes(teamWorkspace)
	teamWorkspace.GET("/user-data/snapshot", middleware.StorageReadOnly(), gin.WrapF(handler.UserDataSnapshot))
	v1Writable.GET("/generation-logs/videos", gin.WrapF(handler.UserVideoGenerationLogs))
	v1Writable.POST("/generation-logs/videos", gin.WrapF(handler.SaveUserVideoGenerationLogs))
	v1.POST("/generation-logs/videos/delete", gin.WrapF(handler.DeleteUserVideoGenerationLogs))
	v1Writable.DELETE("/generation-logs/videos/:id", func(c *gin.Context) {
		handler.DeleteUserVideoGenerationLog(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.GET("/generation-logs/images", gin.WrapF(handler.UserImageGenerationLogs))
	v1Writable.POST("/generation-logs/images", gin.WrapF(handler.SaveUserImageGenerationLogs))
	v1.POST("/generation-logs/images/delete", gin.WrapF(handler.DeleteUserImageGenerationLogs))
	v1Writable.DELETE("/generation-logs/images/:id", func(c *gin.Context) {
		handler.DeleteUserImageGenerationLog(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.GET("/assets", gin.WrapF(handler.UserAssets))
	v1Writable.POST("/assets/batch", gin.WrapF(handler.BatchGetUserAssets))
	v1.POST("/assets/batch-delete", gin.WrapF(handler.BatchDeleteUserAssets))
	v1Writable.PATCH("/assets/folder", gin.WrapF(handler.MoveUserAssetsFolder))
	v1Writable.PUT("/assets/:id", func(c *gin.Context) {
		handler.UpsertUserAsset(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.DELETE("/assets/:id", func(c *gin.Context) {
		handler.DeleteUserAsset(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.GET("/asset-folders", gin.WrapF(handler.UserAssetFolders))
	v1Writable.POST("/asset-folders", gin.WrapF(handler.CreateUserAssetFolder))
	v1Writable.PATCH("/asset-folders/:id", func(c *gin.Context) {
		handler.UpdateUserAssetFolder(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.DELETE("/asset-folders/:id", func(c *gin.Context) {
		handler.DeleteUserAssetFolder(c.Writer, c.Request, c.Param("id"))
	})
	api.GET("/proxy-image", gin.WrapF(handler.ProxyImage))
	api.GET("/workflows", middleware.OptionalAuth, gin.WrapF(handler.PublicWorkflows))
	api.GET("/prompts", middleware.OptionalAuth, gin.WrapF(handler.Prompts))
	api.GET("/agent-skills", gin.WrapF(handler.AgentSkills))
	api.GET("/agent-skills/:id/file", func(c *gin.Context) {
		handler.AgentSkillFile(c.Writer, c.Request, c.Param("id"))
	})
	api.GET("/assets", middleware.OptionalAuth, gin.WrapF(handler.Assets))
	api.GET("/topup-products", middleware.UserAuth, gin.WrapF(handler.PublicTopupProducts))
	api.POST("/redeem", middleware.UserAuth, gin.WrapF(handler.RedeemCode))
	api.GET("/wallet", middleware.UserAuth, gin.WrapF(handler.GetWallet))
	api.POST("/wallet/checkin", middleware.UserAuth, gin.WrapF(handler.WalletCheckin))
	api.GET("/payments/membership", middleware.UserAuth, gin.WrapF(handler.MembershipStatus))
	api.POST("/payments/notify/:providerId/:configId", func(c *gin.Context) {
		handler.PaymentNotify(c.Writer, c.Request, c.Param("providerId"), c.Param("configId"))
	})
	api.GET("/payments/notify/:providerId/:configId", func(c *gin.Context) {
		handler.PaymentNotify(c.Writer, c.Request, c.Param("providerId"), c.Param("configId"))
	})
	payment := api.Group("/payment", middleware.UserAuth)
	payment.GET("/providers", gin.WrapF(handler.ListPaymentProviders))
	payment.GET("/settings", gin.WrapF(handler.PublicPaymentSettings))
	payment.POST("/orders", gin.WrapF(handler.CreatePaymentOrder))
	payment.GET("/orders/:id", func(c *gin.Context) {
		handler.GetPaymentOrder(c.Writer, c.Request, c.Param("id"))
	})
	payment.POST("/orders/:id/pay", func(c *gin.Context) {
		handler.RefreshPaymentOrderPay(c.Writer, c.Request, c.Param("id"))
	})
	api.GET("/credits/summary", middleware.UserAuth, gin.WrapF(handler.UserCreditsSummary))
	api.GET("/me/payment-orders", middleware.UserAuth, gin.WrapF(handler.UserPaymentOrders))
	pluginRoutes := api.Group("", middleware.UserAuth)
	handler.RegisterPluginRoutes(pluginRoutes)
	api.POST("/admin/login", gin.WrapF(handler.AdminLogin))

	admin := api.Group("/admin", middleware.AdminAuth)
	admin.GET("/users", gin.WrapF(handler.AdminUsers))
	admin.POST("/users", gin.WrapF(handler.AdminSaveUser))
	admin.POST("/users/bulk-disable", gin.WrapF(handler.AdminBulkDisableUsers))
	admin.GET("/users/:id/detail", func(c *gin.Context) {
		handler.AdminUserDetail(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/users/:id/ledger", func(c *gin.Context) {
		handler.AdminUserLedger(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/users/:id/tasks", func(c *gin.Context) {
		handler.AdminUserTasks(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/users/:id/audit-events", func(c *gin.Context) {
		handler.AdminUserAuditEvents(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/users/:id/credits/adjust", func(c *gin.Context) {
		handler.AdminAdjustUserPoolCredits(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/users/:id/group", func(c *gin.Context) {
		handler.AdminSetUserGroup(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/users/:id/storage", func(c *gin.Context) {
		handler.AdminUserStorageDetail(c.Writer, c.Request, c.Param("id"))
	})
	admin.PUT("/payments/membership/sales", gin.WrapF(handler.AdminSaveMembershipSales))
	admin.PUT("/payments/storage/sales", gin.WrapF(handler.AdminSaveStorageSales))
	admin.PUT("/payments/membership/cards/:term", func(c *gin.Context) {
		handler.AdminSaveMembershipCard(c.Writer, c.Request, c.Param("term"))
	})
	admin.POST("/users/:id/storage/grants", func(c *gin.Context) {
		handler.AdminGrantUserStorage(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/storage/grants/:id/revoke", func(c *gin.Context) {
		handler.AdminRevokeUserStorageGrant(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/user-groups", gin.WrapF(handler.AdminUserGroups))
	admin.POST("/user-groups", gin.WrapF(handler.AdminCreateUserGroup))
	admin.POST("/user-groups/:id", func(c *gin.Context) {
		handler.AdminUpdateUserGroup(c.Writer, c.Request, c.Param("id"))
	})
	admin.DELETE("/user-groups/:id", func(c *gin.Context) {
		handler.AdminDeleteUserGroup(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/redeem-batches", gin.WrapF(handler.AdminRedeemBatches))
	admin.POST("/redeem-batches", gin.WrapF(handler.AdminCreateRedeemBatch))
	admin.POST("/redeem-batches/:id/disable", func(c *gin.Context) {
		handler.AdminDisableRedeemBatch(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/topup-products", gin.WrapF(handler.AdminTopupProducts))
	admin.POST("/topup-products", gin.WrapF(handler.AdminSaveTopupProduct))
	admin.DELETE("/topup-products/:id", func(c *gin.Context) {
		handler.AdminDeleteTopupProduct(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/audit-events", gin.WrapF(handler.AdminAuditEvents))
	admin.DELETE("/users/:id", func(c *gin.Context) {
		handler.AdminDeleteUser(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/users/:id/revoke-sessions", func(c *gin.Context) {
		handler.AdminRevokeUserSessions(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/sms-logs", gin.WrapF(handler.AdminSmsLogs))
	admin.GET("/sms-logs/stats", gin.WrapF(handler.AdminSmsStats))
	admin.GET("/security-logs/login", gin.WrapF(handler.AdminLoginLogs))
	admin.GET("/security-logs/risk", gin.WrapF(handler.AdminRiskEvents))
	admin.GET("/payment-orders", gin.WrapF(handler.AdminPaymentOrders))
	admin.GET("/plugins", gin.WrapF(handler.AdminListPlugins))
	admin.PUT("/plugins/:id/availability", func(c *gin.Context) {
		handler.AdminSetPluginAvailability(c.Writer, c.Request, c.Param("id"))
	})
	handler.RegisterRequestProtocolAdminRoutes(admin)
	admin.GET("/logical-models", gin.WrapF(handler.AdminLogicalModels))
	admin.POST("/logical-models", func(c *gin.Context) {
		handler.AdminSaveLogicalModel(c.Writer, c.Request, "")
	})
	admin.PATCH("/logical-models/:id", func(c *gin.Context) {
		handler.AdminSaveLogicalModel(c.Writer, c.Request, c.Param("id"))
	})
	admin.DELETE("/logical-models/:id", func(c *gin.Context) {
		handler.AdminDeleteLogicalModel(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/logical-models/:id/simulate", func(c *gin.Context) {
		handler.AdminSimulateLogicalModelRoute(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/channels/models/bindable-protocols", gin.WrapF(handler.AdminChannelModelBindableProtocols))
	admin.GET("/channels/models", gin.WrapF(handler.AdminAllChannelModels))
	admin.GET("/channels/models/health", gin.WrapF(handler.AdminChannelModelsHealth))
	admin.POST("/channels/models/batch-update", gin.WrapF(handler.AdminBatchUpdateAllChannelModels))
	admin.GET("/channels/model-capability-defaults", gin.WrapF(handler.AdminCapabilityDefaults))
	admin.GET("/channels/model-capability-presets", gin.WrapF(handler.AdminVideoModelPresets))
	admin.GET("/channels/model-capability-templates", gin.WrapF(handler.AdminCapabilityTemplates))
	admin.POST("/channels/model-capability-templates", gin.WrapF(handler.AdminCapabilityTemplates))
	admin.PUT("/channels/model-capability-templates/:id", func(c *gin.Context) {
		handler.AdminCapabilityTemplateByID(c.Writer, c.Request, c.Param("id"))
	})
	admin.PATCH("/channels/model-capability-templates/:id", func(c *gin.Context) {
		handler.AdminCapabilityTemplateByID(c.Writer, c.Request, c.Param("id"))
	})
	admin.DELETE("/channels/model-capability-templates/:id", func(c *gin.Context) {
		handler.AdminCapabilityTemplateByID(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/channels/:id/protocol-suggestion", func(c *gin.Context) {
		handler.AdminChannelProtocolSuggestion(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/channels/:id/catalog-status", func(c *gin.Context) {
		handler.AdminChannelCatalogStatus(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/channels/:id/models/fetch", func(c *gin.Context) {
		handler.AdminFetchChannelCatalog(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/channels/:id/models/import", func(c *gin.Context) {
		handler.AdminImportChannelModels(c.Writer, c.Request, c.Param("id"))
	})
	admin.PUT("/channels/:id/retired-models", func(c *gin.Context) {
		handler.AdminSetChannelRetiredModels(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/channels/models/:id", func(c *gin.Context) {
		handler.AdminGetChannelModel(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/channels/:id/models", func(c *gin.Context) {
		handler.AdminCreateChannelModel(c.Writer, c.Request, c.Param("id"))
	})
	admin.PATCH("/channels/:id/models/:modelId", func(c *gin.Context) {
		handler.AdminPatchChannelModel(c.Writer, c.Request, c.Param("id"), c.Param("modelId"))
	})
	admin.DELETE("/channels/:id/models/:modelId", func(c *gin.Context) {
		handler.AdminDeleteChannelModel(c.Writer, c.Request, c.Param("id"), c.Param("modelId"))
	})
	admin.POST("/channels/:id/models/batch-delete", func(c *gin.Context) {
		handler.AdminBatchDeleteChannelModels(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/channels/:id/models/test", func(c *gin.Context) {
		handler.AdminTestChannelModel(c.Writer, c.Request, c.Param("id"))
	})
	admin.PATCH("/channels/models/:id/enabled", func(c *gin.Context) {
		handler.AdminSetChannelModelEnabled(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/payment-providers", gin.WrapF(handler.AdminPaymentProviders))
	admin.PUT("/payment-providers/:id/config", func(c *gin.Context) {
		handler.AdminUpdatePaymentProviderConfig(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/payment-orders/sync-pending", gin.WrapF(handler.AdminSyncPendingPaymentOrders))
	admin.POST("/payment-reconcile/trade-bill", gin.WrapF(handler.AdminRunPaymentTradeBillReconciliation))
	admin.GET("/payment-reconcile/runs", gin.WrapF(handler.AdminPaymentReconciliationRuns))
	admin.GET("/payment-reconcile/:id/items", func(c *gin.Context) {
		handler.AdminPaymentReconciliationItems(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/payment-orders/:id/sync", func(c *gin.Context) {
		handler.AdminSyncPaymentOrder(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/payment-orders/:id/close", func(c *gin.Context) {
		handler.AdminClosePaymentOrder(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/settings/payment", gin.WrapF(handler.AdminSavePaymentSettings))
	admin.GET("/credit-logs", gin.WrapF(handler.AdminCreditLogs))

	admin.GET("/api-logs", gin.WrapF(handler.AdminAPICallLogs))
	admin.DELETE("/api-logs", gin.WrapF(handler.AdminDeleteAPICallLogs))
	admin.GET("/api-logs-export.csv", gin.WrapF(handler.AdminAPICallLogsCSV))
	admin.POST("/api-logs/recover-batch", gin.WrapF(handler.AdminBatchRecoverAPICallLogs))
	admin.GET("/api-logs/:id", func(c *gin.Context) {
		handler.AdminAPICallLog(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/api-logs/:id/media", func(c *gin.Context) {
		handler.AdminAPICallLogMedia(c.Writer, c.Request, c.Param("id"))
	})
	admin.HEAD("/api-logs/:id/media", func(c *gin.Context) {
		handler.AdminAPICallLogMedia(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/api-logs/:id/references/:refId/media", func(c *gin.Context) {
		handler.AdminAPICallLogReferenceMedia(c.Writer, c.Request, c.Param("id"), c.Param("refId"))
	})
	admin.HEAD("/api-logs/:id/references/:refId/media", func(c *gin.Context) {
		handler.AdminAPICallLogReferenceMedia(c.Writer, c.Request, c.Param("id"), c.Param("refId"))
	})
	admin.POST("/api-logs/:id/query-task", func(c *gin.Context) {
		handler.AdminQueryAPICallLogTask(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/api-logs/:id/recover-url", func(c *gin.Context) {
		handler.AdminRecoverAPICallLogVideoByURL(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/api-logs/:id/recover-media", func(c *gin.Context) {
		handler.AdminRecoverAPICallLogMedia(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/settings", gin.WrapF(handler.AdminSettings))
	admin.POST("/settings", gin.WrapF(handler.AdminSaveSettings))
	admin.POST("/settings/public", gin.WrapF(handler.AdminSavePublicSettings))
	admin.POST("/settings/basic", gin.WrapF(handler.AdminSaveBasicSettings))
	admin.POST("/settings/sms", gin.WrapF(handler.AdminSaveSmsSettings))
	admin.POST("/settings/storage", gin.WrapF(handler.AdminSaveStorageSettings))
	admin.GET("/runtime-policy", gin.WrapF(handler.AdminRuntimePolicy))
	admin.PUT("/runtime-policy", gin.WrapF(handler.AdminSaveRuntimePolicy))
	admin.POST("/runtime-policy/reset", gin.WrapF(handler.AdminResetRuntimePolicy))
	admin.POST("/settings/channels", gin.WrapF(handler.AdminSaveChannelSettings))
	admin.GET("/site", gin.WrapF(handler.AdminSiteSettings))
	admin.POST("/site", gin.WrapF(handler.AdminSaveSiteSettings))
	admin.GET("/banner-announcements", gin.WrapF(handler.AdminBannerAnnouncements))
	admin.POST("/banner-announcements", gin.WrapF(handler.AdminCreateBannerAnnouncement))
	admin.PUT("/banner-announcements/:id", func(c *gin.Context) {
		handler.AdminUpdateBannerAnnouncement(c.Writer, c.Request, c.Param("id"))
	})
	admin.DELETE("/banner-announcements/:id", func(c *gin.Context) {
		handler.AdminDeleteBannerAnnouncement(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/billing-orders", gin.WrapF(handler.AdminBillingOrders))
	admin.POST("/billing-orders/batch-resolve", gin.WrapF(handler.AdminBatchResolveBillingOrders))
	admin.POST("/billing-orders/:id/resolve", func(c *gin.Context) {
		handler.AdminResolveBillingOrder(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/credit-policy", gin.WrapF(handler.AdminCreditPolicy))
	admin.POST("/credit-policy", gin.WrapF(handler.AdminSaveCreditPolicy))
	admin.GET("/settings/billing-auto-refund", gin.WrapF(handler.AdminBillingAutoRefundSetting))
	admin.POST("/settings/billing-auto-refund", gin.WrapF(handler.AdminSaveBillingAutoRefundSetting))
	admin.GET("/settings/features", gin.WrapF(handler.AdminFeatureAvailability))
	admin.PUT("/settings/features", gin.WrapF(handler.AdminSaveFeatureAvailability))
	admin.GET("/analytics/overview", func(c *gin.Context) {
		handler.AdminAnalyticsOverview(c.Writer, c.Request, analytics.Query{
			From: c.Query("from"), To: c.Query("to"), TZ: c.Query("tz"), UserID: c.Query("userId"), Model: c.Query("model"), ChannelID: c.Query("channelId"), Capability: c.Query("capability"),
		})
	})
	admin.GET("/analytics/export.csv", func(c *gin.Context) {
		handler.AdminAnalyticsCSV(c.Writer, c.Request, analytics.Query{
			From: c.Query("from"), To: c.Query("to"), TZ: c.Query("tz"), UserID: c.Query("userId"), Model: c.Query("model"), ChannelID: c.Query("channelId"), Capability: c.Query("capability"),
		})
	})
	admin.POST("/workflow-providers/runninghub/inspect", gin.WrapF(handler.AdminRunningHubInspect))
	admin.GET("/comfy-bridges", gin.WrapF(handler.AdminComfyBridges))
	admin.POST("/comfy-bridges", gin.WrapF(handler.AdminComfyBridges))
	admin.POST("/comfy-bridges/inspect", gin.WrapF(handler.AdminComfyBridgeInspect))
	admin.DELETE("/comfy-bridges/:id", func(c *gin.Context) {
		handler.AdminDeleteComfyBridge(c.Writer, c.Request, c.Param("id"))
	})
	bridge := api.Group("/bridge/comfy")
	bridge.POST("/heartbeat", gin.WrapF(handler.BridgeComfyHeartbeat))
	bridge.GET("/poll", gin.WrapF(handler.BridgeComfyPoll))
	bridge.POST("/lease", gin.WrapF(handler.BridgeComfyLease))
	bridge.POST("/result", gin.WrapF(handler.BridgeComfyResult))
	admin.POST("/storage/test", gin.WrapF(handler.AdminTestStorageProvider))
	admin.POST("/storage/measure", gin.WrapF(handler.AdminMeasureStorageProvider))
	admin.GET("/storage/objects", gin.WrapF(handler.AdminStorageObjects))
	admin.GET("/storage/stats", gin.WrapF(handler.AdminStorageStats))
	admin.POST("/storage/objects/delete", gin.WrapF(handler.AdminBatchDeleteStorageObjects))
	admin.GET("/storage/offload-jobs", gin.WrapF(handler.AdminListOffloadJobs))
	admin.POST("/storage/offload-jobs/:id/cancel", func(c *gin.Context) {
		handler.AdminCancelOffloadJob(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/prompt-categories", gin.WrapF(handler.AdminPromptCategories))
	admin.POST("/prompt-categories", gin.WrapF(handler.AdminCreatePromptCategory))
	admin.DELETE("/prompt-categories/:category", func(c *gin.Context) {
		handler.AdminDeletePromptCategory(c.Writer, c.Request, c.Param("category"))
	})
	admin.GET("/prompts", gin.WrapF(handler.AdminPrompts))
	admin.POST("/prompts", gin.WrapF(handler.AdminSavePrompt))
	admin.POST("/prompts/batch-delete", gin.WrapF(handler.AdminDeletePrompts))
	admin.DELETE("/prompts/:id", func(c *gin.Context) {
		handler.AdminDeletePrompt(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/creative-workflows", gin.WrapF(handler.AdminCreativeWorkflows))
	admin.POST("/creative-workflows", gin.WrapF(handler.AdminSaveCreativeWorkflow))
	admin.POST("/creative-workflows/:id/review", func(c *gin.Context) {
		handler.AdminReviewCreativeWorkflow(c.Writer, c.Request, c.Param("id"))
	})
	admin.DELETE("/creative-workflows/:id", func(c *gin.Context) {
		handler.AdminDeleteCreativeWorkflow(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/agent-skills", gin.WrapF(handler.AdminAgentSkills))
	admin.GET("/agent-skills/:id/files", func(c *gin.Context) {
		handler.AdminAgentSkillFiles(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/agent-skills", gin.WrapF(handler.AdminSaveAgentSkill))
	admin.DELETE("/agent-skills/:id", func(c *gin.Context) {
		handler.AdminDeleteAgentSkill(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/assets", gin.WrapF(handler.AdminAssets))
	admin.POST("/assets", gin.WrapF(handler.AdminSaveAsset))
	admin.DELETE("/assets/:id", func(c *gin.Context) {
		handler.AdminDeleteAsset(c.Writer, c.Request, c.Param("id"))
	})

	webdist.Mount(router, webdist.ResolveDir(), middleware.NotFoundJSON)

	return router
}
