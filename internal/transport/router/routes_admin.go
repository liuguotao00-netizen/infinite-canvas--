package router

import (
	userssvc "mfncanvas/internal/modules/users/service"

	"context"

	"github.com/gin-gonic/gin"

	"mfncanvas/internal/modules/analytics"

	billinghandlerrefund "mfncanvas/internal/modules/billing/handler"

	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/ratelimit"
	"mfncanvas/internal/transport/middleware"
)

func registerAdminAPIRoutes(api *gin.RouterGroup, deps Deps) {
	adminExportLimit := deps.RateLimiter.Middleware(ratelimit.RuleAdminExport())
	recoveryHTTP := deps.Admin
	admin := api.Group("/admin", func(c *gin.Context) { middleware.AdminAuth(deps.CurrentUser, c) })
	admin.GET("/users", gin.WrapF(deps.Admin.AdminUsers))
	admin.POST("/users", gin.WrapF(deps.Admin.AdminSaveUser))
	admin.POST("/users/bulk-disable", gin.WrapF(deps.Admin.AdminBulkDisableUsers))
	admin.GET("/users/:id/detail", func(c *gin.Context) {
		deps.Admin.AdminUserDetail(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/users/:id/ledger", func(c *gin.Context) {
		deps.Admin.AdminUserLedger(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/users/:id/tasks", func(c *gin.Context) {
		deps.Admin.AdminUserTasks(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/users/:id/audit-events", func(c *gin.Context) {
		deps.Admin.AdminUserAuditEvents(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/users/:id/credits/adjust", func(c *gin.Context) {
		deps.Admin.AdminAdjustUserPoolCredits(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/users/:id/group", func(c *gin.Context) {
		deps.Admin.AdminSetUserGroup(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/users/:id/storage", func(c *gin.Context) {
		deps.Storage.AdminUserStorageDetail(c.Writer, c.Request, c.Param("id"))
	})
	admin.PUT("/payments/membership/sales", gin.WrapF(deps.Billing.AdminSaveMembershipSales))
	admin.PUT("/payments/storage/sales", gin.WrapF(deps.Billing.AdminSaveStorageSales))
	admin.PUT("/payments/membership/cards/:term", func(c *gin.Context) {
		deps.Billing.AdminSaveMembershipCard(c.Writer, c.Request, c.Param("term"))
	})
	admin.POST("/users/:id/storage/grants", func(c *gin.Context) {
		deps.Storage.AdminGrantUserStorage(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/storage/grants/:id/revoke", func(c *gin.Context) {
		deps.Storage.AdminRevokeUserStorageGrant(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/user-groups", gin.WrapF(deps.Users.AdminUserGroups))
	admin.POST("/user-groups", gin.WrapF(deps.Users.AdminCreateUserGroup))
	admin.POST("/user-groups/:id", func(c *gin.Context) {
		deps.Users.AdminUpdateUserGroup(c.Writer, c.Request, c.Param("id"))
	})
	admin.DELETE("/user-groups/:id", func(c *gin.Context) {
		deps.Users.AdminDeleteUserGroup(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/redeem-batches", gin.WrapF(deps.Billing.AdminRedeemBatches))
	admin.POST("/redeem-batches", gin.WrapF(deps.Billing.AdminCreateRedeemBatch))
	admin.POST("/redeem-batches/:id/disable", func(c *gin.Context) {
		deps.Billing.AdminDisableRedeemBatch(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/topup-products", gin.WrapF(deps.Billing.AdminTopupProducts))
	admin.POST("/topup-products", gin.WrapF(deps.Billing.AdminSaveTopupProduct))
	admin.DELETE("/topup-products/:id", func(c *gin.Context) {
		deps.Billing.AdminDeleteTopupProduct(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/audit-events", gin.WrapF(deps.Admin.AdminAuditEvents))
	admin.DELETE("/users/:id", func(c *gin.Context) {
		deps.Auth.AdminDeleteUser(deps.Redis, c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/users/:id/revoke-sessions", func(c *gin.Context) {
		deps.Auth.AdminRevokeUserSessions(deps.Redis, c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/sms-logs", gin.WrapF(deps.Admin.AdminSmsLogs))
	admin.GET("/sms-logs/stats", gin.WrapF(deps.Admin.AdminSmsStats))
	admin.GET("/security-logs/login", gin.WrapF(deps.Admin.AdminLoginLogs))
	admin.GET("/security-logs/risk", gin.WrapF(deps.Admin.AdminRiskEvents))
	admin.GET("/payment-orders", gin.WrapF(deps.Payment.AdminPaymentOrders))
	admin.GET("/plugins", gin.WrapF(deps.Plugins.AdminListPlugins))
	admin.PUT("/plugins/:id/availability", func(c *gin.Context) {
		deps.Plugins.AdminSetPluginAvailability(c.Writer, c.Request, c.Param("id"))
	})
	deps.Plugins.RegisterRequestProtocolAdminRoutes(admin)
	admin.GET("/logical-models", gin.WrapF(deps.Channels.AdminLogicalModels))
	admin.POST("/logical-models", func(c *gin.Context) {
		deps.Channels.AdminSaveLogicalModel(c.Writer, c.Request, "")
	})
	admin.PATCH("/logical-models/:id", func(c *gin.Context) {
		deps.Channels.AdminSaveLogicalModel(c.Writer, c.Request, c.Param("id"))
	})
	admin.DELETE("/logical-models/:id", func(c *gin.Context) {
		deps.Channels.AdminDeleteLogicalModel(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/logical-models/:id/simulate", func(c *gin.Context) {
		deps.Channels.AdminSimulateLogicalModelRoute(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/logical-models/capability-preview", gin.WrapF(deps.Channels.AdminPreviewLogicalModelCapability))
	admin.GET("/channels", gin.WrapF(deps.Admin.AdminListChannels))
	admin.POST("/channels", gin.WrapF(deps.Admin.AdminCreateChannel))
	admin.POST("/channels/export", gin.WrapF(deps.Admin.AdminExportChannels))
	admin.POST("/channels/import", gin.WrapF(deps.Admin.AdminImportChannels))
	admin.GET("/channels/model-group-order", gin.WrapF(deps.Admin.AdminGetModelGroupOrder))
	admin.PUT("/channels/model-group-order", gin.WrapF(deps.Admin.AdminSaveModelGroupOrder))
	admin.PUT("/channels/display-group-order", gin.WrapF(deps.Admin.AdminSaveDisplayGroupOrder))
	admin.GET("/channels/models/bindable-protocols", gin.WrapF(deps.Admin.AdminChannelModelBindableProtocols))
	admin.GET("/channels/models", gin.WrapF(deps.Admin.AdminAllChannelModels))
	admin.GET("/channels/models/health", gin.WrapF(deps.Admin.AdminChannelModelsHealth))
	admin.POST("/channels/models/reference-pricing", gin.WrapF(deps.Channels.AdminLookupReferencePricing))
	admin.GET("/channels/route-policy", gin.WrapF(deps.Channels.AdminGetRoutePolicy))
	admin.PUT("/channels/route-policy", gin.WrapF(deps.Channels.AdminSaveRoutePolicy))
	admin.POST("/channels/models/batch-update", gin.WrapF(deps.Admin.AdminBatchUpdateAllChannelModels))
	admin.GET("/channels/model-capability-defaults", gin.WrapF(deps.Admin.AdminCapabilityDefaults))
	admin.GET("/channels/model-capability-presets", gin.WrapF(deps.Channels.AdminVideoModelPresets))
	admin.GET("/channels/model-capability-templates", gin.WrapF(deps.Admin.AdminCapabilityTemplates))
	admin.POST("/channels/model-capability-templates", gin.WrapF(deps.Admin.AdminCapabilityTemplates))
	admin.PUT("/channels/model-capability-templates/:id", func(c *gin.Context) {
		deps.Admin.AdminCapabilityTemplateByID(c.Writer, c.Request, c.Param("id"))
	})
	admin.PATCH("/channels/model-capability-templates/:id", func(c *gin.Context) {
		deps.Admin.AdminCapabilityTemplateByID(c.Writer, c.Request, c.Param("id"))
	})
	admin.DELETE("/channels/model-capability-templates/:id", func(c *gin.Context) {
		deps.Admin.AdminCapabilityTemplateByID(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/channels/monitor/run", gin.WrapF(deps.Channels.AdminRunChannelMonitor))
	admin.PATCH("/channels/:id", func(c *gin.Context) {
		deps.Admin.AdminUpdateChannel(c.Writer, c.Request, c.Param("id"))
	})
	admin.DELETE("/channels/:id", func(c *gin.Context) {
		deps.Admin.AdminDeleteChannel(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/channels/:id/keys", func(c *gin.Context) {
		deps.Channels.AdminGetChannelKeyPool(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/channels/:id/keys", func(c *gin.Context) {
		deps.Channels.AdminAddChannelKeys(c.Writer, c.Request, c.Param("id"))
	})
	admin.PATCH("/channels/:id/keys/:keyId", func(c *gin.Context) {
		deps.Channels.AdminUpdateChannelKey(c.Writer, c.Request, c.Param("id"), c.Param("keyId"))
	})
	admin.DELETE("/channels/:id/keys/:keyId", func(c *gin.Context) {
		deps.Channels.AdminDeleteChannelKey(c.Writer, c.Request, c.Param("id"), c.Param("keyId"))
	})
	admin.POST("/channels/:id/keys/recover", func(c *gin.Context) {
		deps.Channels.AdminRecoverChannelKeys(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/channels/:id/probe", func(c *gin.Context) {
		deps.Channels.AdminProbeChannelKeys(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/channels/:id/duplicate", func(c *gin.Context) {
		deps.Admin.AdminDuplicateChannel(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/channels/:id/protocol-suggestion", func(c *gin.Context) {
		deps.Admin.AdminChannelProtocolSuggestion(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/channels/:id/catalog-status", func(c *gin.Context) {
		deps.Admin.AdminChannelCatalogStatus(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/channels/:id/models/fetch", func(c *gin.Context) {
		deps.Admin.AdminFetchChannelCatalog(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/channels/:id/models/import", func(c *gin.Context) {
		deps.Admin.AdminImportChannelModels(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/channels/models/:id", func(c *gin.Context) {
		deps.Admin.AdminGetChannelModel(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/channels/:id/models", func(c *gin.Context) {
		deps.Admin.AdminCreateChannelModel(c.Writer, c.Request, c.Param("id"))
	})
	admin.PATCH("/channels/:id/models/:modelId", func(c *gin.Context) {
		deps.Admin.AdminPatchChannelModel(c.Writer, c.Request, c.Param("id"), c.Param("modelId"))
	})
	admin.DELETE("/channels/:id/models/:modelId", func(c *gin.Context) {
		deps.Admin.AdminDeleteChannelModel(c.Writer, c.Request, c.Param("id"), c.Param("modelId"))
	})
	admin.POST("/channels/:id/models/batch-delete", func(c *gin.Context) {
		deps.Admin.AdminBatchDeleteChannelModels(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/channels/:id/models/test", func(c *gin.Context) {
		deps.Admin.AdminTestChannelModel(c.Writer, c.Request, c.Param("id"))
	})
	admin.PATCH("/channels/models/:id/enabled", func(c *gin.Context) {
		deps.Admin.AdminSetChannelModelEnabled(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/payment-providers", gin.WrapF(deps.Payment.AdminPaymentProviders))
	admin.PUT("/payment-providers/:id/config", func(c *gin.Context) {
		deps.Payment.AdminUpdatePaymentProviderConfig(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/payment-orders/sync-pending", gin.WrapF(deps.Payment.AdminSyncPendingPaymentOrders))
	admin.POST("/payment-reconcile/trade-bill", gin.WrapF(deps.Payment.AdminRunPaymentTradeBillReconciliation))
	admin.GET("/payment-reconcile/runs", gin.WrapF(deps.Payment.AdminPaymentReconciliationRuns))
	admin.GET("/payment-reconcile/:id/items", func(c *gin.Context) {
		deps.Payment.AdminPaymentReconciliationItems(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/payment-orders/:id/sync", func(c *gin.Context) {
		deps.Payment.AdminSyncPaymentOrder(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/payment-orders/:id/close", func(c *gin.Context) {
		deps.Payment.AdminClosePaymentOrder(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/payment/anomalies", gin.WrapF(deps.Payment.AdminPaymentAnomalies))
	admin.GET("/payment/anomalies/:id", func(c *gin.Context) {
		deps.Payment.AdminPaymentAnomaly(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/payment/anomalies/:id/resolve", func(c *gin.Context) {
		deps.Payment.AdminResolvePaymentAnomaly(c.Writer, c.Request, c.Param("id"))
	})

	admin.GET("/api-logs", gin.WrapF(deps.Admin.AdminAPICallLogs))
	admin.DELETE("/api-logs", gin.WrapF(deps.Admin.AdminDeleteAPICallLogs))
	admin.GET("/api-logs-export.csv", adminExportLimit, gin.WrapF(deps.Admin.AdminAPICallLogsCSV))
	admin.POST("/api-logs/recover-batch", gin.WrapF(deps.Admin.AdminBatchRecoverAPICallLogs))
	admin.GET("/api-logs/:id", func(c *gin.Context) {
		deps.Admin.AdminAPICallLog(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/api-logs/:id/media", func(c *gin.Context) {
		deps.Admin.AdminAPICallLogMedia(c.Writer, c.Request, c.Param("id"))
	})
	admin.HEAD("/api-logs/:id/media", func(c *gin.Context) {
		deps.Admin.AdminAPICallLogMedia(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/api-logs/:id/references/:refId/media", func(c *gin.Context) {
		deps.Admin.AdminAPICallLogReferenceMedia(c.Writer, c.Request, c.Param("id"), c.Param("refId"))
	})
	admin.HEAD("/api-logs/:id/references/:refId/media", func(c *gin.Context) {
		deps.Admin.AdminAPICallLogReferenceMedia(c.Writer, c.Request, c.Param("id"), c.Param("refId"))
	})
	admin.POST("/api-logs/:id/query-task", func(c *gin.Context) {
		deps.Admin.AdminQueryAPICallLogTask(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/api-logs/:id/recover-url", func(c *gin.Context) {
		deps.Admin.AdminRecoverAPICallLogVideoByURL(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/api-logs/:id/recover-media", func(c *gin.Context) {
		recoveryHTTP.AdminRecoverAPICallLogMedia(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/client-diagnostics", gin.WrapF(deps.Logs.AdminListClientDiagnosticReports))
	admin.GET("/client-diagnostics/:id", func(c *gin.Context) {
		deps.Logs.AdminGetClientDiagnosticReport(c.Writer, c.Request, c.Param("id"))
	})
	admin.DELETE("/client-diagnostics", gin.WrapF(deps.Logs.AdminCleanupClientDiagnosticReports))
	admin.GET("/settings/public", gin.WrapF(deps.Configuration.AdminPublicSettings))
	admin.POST("/settings/public", gin.WrapF(deps.Configuration.AdminSavePublicSettings))
	admin.GET("/settings/basic", gin.WrapF(deps.Configuration.AdminBasicSettings))
	admin.POST("/settings/basic", gin.WrapF(deps.Configuration.AdminSaveBasicSettings))
	admin.GET("/settings/sms", gin.WrapF(deps.Configuration.AdminSmsSettings))
	admin.POST("/settings/sms", gin.WrapF(deps.Configuration.AdminSaveSmsSettings))
	admin.GET("/settings/payment", gin.WrapF(deps.Configuration.AdminPaymentSettings))
	admin.POST("/settings/payment", gin.WrapF(deps.Configuration.AdminSavePaymentSettings))
	admin.GET("/settings/storage", gin.WrapF(deps.Storage.AdminStorageSettings))
	admin.POST("/settings/storage", gin.WrapF(deps.Storage.AdminSaveStorageSettings))
	admin.GET("/runtime-policy", gin.WrapF(deps.Configuration.AdminRuntimePolicy))
	admin.PUT("/runtime-policy", gin.WrapF(deps.Configuration.AdminSaveRuntimePolicy))
	admin.POST("/runtime-policy/reset", gin.WrapF(deps.Configuration.AdminResetRuntimePolicy))
	admin.GET("/agent/tools", gin.WrapF(deps.Agent.AdminListTools))
	admin.PUT("/agent/tools", gin.WrapF(deps.Agent.AdminSaveToolPolicy))
	admin.GET("/agent/memory-documents", gin.WrapF(deps.Agent.AdminMemoryDocuments))
	admin.GET("/site", gin.WrapF(deps.Configuration.AdminSiteSettings))
	admin.POST("/site", gin.WrapF(deps.Configuration.AdminSaveSiteSettings))
	admin.GET("/banner-announcements", gin.WrapF(deps.Banners.AdminBannerAnnouncements))
	admin.POST("/banner-announcements", gin.WrapF(deps.Banners.AdminCreateBannerAnnouncement))
	admin.PUT("/banner-announcements/:id", func(c *gin.Context) {
		deps.Banners.AdminUpdateBannerAnnouncement(c.Writer, c.Request, c.Param("id"))
	})
	admin.DELETE("/banner-announcements/:id", func(c *gin.Context) {
		deps.Banners.AdminDeleteBannerAnnouncement(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/billing-orders", gin.WrapF(deps.Billing.AdminBillingOrders))
	admin.POST("/billing-orders/batch-review", gin.WrapF(deps.Billing.AdminBatchReviewBillingOrders))
	admin.POST("/billing-orders/:id/reconcile", func(c *gin.Context) {
		deps.Billing.AdminReconcileBillingOrder(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/billing-orders/:id/settle-uncertain", func(c *gin.Context) {
		deps.Billing.AdminSettleUncertainBillingOrder(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/billing-orders/:id/refund-uncertain", func(c *gin.Context) {
		deps.Billing.AdminRefundUncertainBillingOrder(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/billing-orders/:id/restore-refunded", func(c *gin.Context) {
		deps.Billing.AdminRestoreRefundedBillingOrder(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/credit-policy", gin.WrapF(deps.Admin.AdminCreditPolicy))
	admin.POST("/credit-policy", gin.WrapF(deps.Admin.AdminSaveCreditPolicy))
	admin.GET("/settings/billing-auto-refund", gin.WrapF(billinghandlerrefund.RefundEndpoints{Refunds: deps.Refunds, Actor: func(ctx context.Context) (usersdto.Actor, bool) {
		actor, ok := userssvc.UserFromContext(ctx)
		return usersdto.Actor{ID: actor.ID, Role: string(actor.Role)}, ok
	}}.AdminBillingAutoRefundSetting))
	admin.POST("/settings/billing-auto-refund", gin.WrapF(billinghandlerrefund.RefundEndpoints{Refunds: deps.Refunds, Actor: func(ctx context.Context) (usersdto.Actor, bool) {
		actor, ok := userssvc.UserFromContext(ctx)
		return usersdto.Actor{ID: actor.ID, Role: string(actor.Role)}, ok
	}}.AdminSaveBillingAutoRefundSetting))
	admin.GET("/settings/features", gin.WrapF(deps.Settings.AdminFeatureAvailability))
	admin.PUT("/settings/features", gin.WrapF(deps.Settings.AdminSaveFeatureAvailability))
	admin.GET("/generation-policy", gin.WrapF(deps.Generation.AdminGenerationPolicy))
	admin.PUT("/generation-policy", gin.WrapF(deps.Generation.AdminSaveGenerationPolicy))
	admin.GET("/analytics/model-performance", func(c *gin.Context) {
		deps.Analytics.AdminModelPerformance(c.Writer, c.Request, analytics.ModelPerformanceQuery{
			Window: c.Query("window"), From: c.Query("from"), To: c.Query("to"), Capability: c.Query("capability"), ChannelID: c.Query("channelId"), Model: c.Query("model"), TZ: c.Query("tz"),
		})
	})
	admin.GET("/analytics/overview", func(c *gin.Context) {
		deps.Analytics.AdminAnalyticsOverview(c.Writer, c.Request, analytics.Query{
			From: c.Query("from"), To: c.Query("to"), TZ: c.Query("tz"), UserID: c.Query("userId"), Model: c.Query("model"), ChannelID: c.Query("channelId"), Capability: c.Query("capability"),
		})
	})
	admin.GET("/analytics/export.csv", adminExportLimit, func(c *gin.Context) {
		deps.Analytics.AdminAnalyticsCSV(c.Writer, c.Request, analytics.Query{
			From: c.Query("from"), To: c.Query("to"), TZ: c.Query("tz"), UserID: c.Query("userId"), Model: c.Query("model"), ChannelID: c.Query("channelId"), Capability: c.Query("capability"),
		})
	})
	admin.POST("/workflow-providers/runninghub/inspect", gin.WrapF(deps.Workflows.AdminRunningHubInspect))
	admin.GET("/comfy-bridges", gin.WrapF(deps.Workflows.AdminComfyBridges))
	admin.POST("/comfy-bridges", gin.WrapF(deps.Workflows.AdminComfyBridges))
	admin.POST("/comfy-bridges/inspect", gin.WrapF(deps.Workflows.AdminComfyBridgeInspect))
	admin.DELETE("/comfy-bridges/:id", func(c *gin.Context) {
		deps.Workflows.AdminDeleteComfyBridge(c.Writer, c.Request, c.Param("id"))
	})
	// Bridge 路由使用独立 Bearer Token 鉴权中间件：拒绝用户 Cookie，常量时间校验 token。
	bridge := api.Group("/bridge/comfy", middleware.ComfyBridgeAuth(func(ctx context.Context, token string) (any, error) {
		return deps.Workflows.AuthenticateBridgeForMiddleware(ctx, token)
	}))
	bridge.POST("/heartbeat", gin.WrapF(deps.Workflows.BridgeComfyHeartbeat))
	bridge.GET("/poll", gin.WrapF(deps.Workflows.BridgeComfyPoll))
	bridge.POST("/lease", gin.WrapF(deps.Workflows.BridgeComfyLease))
	bridge.POST("/result", gin.WrapF(deps.Workflows.BridgeComfyResult))
	admin.POST("/storage/test", gin.WrapF(deps.Storage.AdminTestStorageProvider))
	admin.POST("/storage/measure", gin.WrapF(deps.Storage.AdminMeasureStorageProvider))
	admin.GET("/storage/objects", gin.WrapF(deps.Storage.AdminStorageObjects))
	admin.GET("/storage/stats", gin.WrapF(deps.Storage.AdminStorageStats))
	admin.POST("/storage/objects/delete", gin.WrapF(deps.Storage.AdminBatchDeleteStorageObjects))
	admin.GET("/storage/offload-jobs", gin.WrapF(deps.Storage.AdminListOffloadJobs))
	admin.POST("/storage/offload-jobs/:id/cancel", func(c *gin.Context) {
		deps.Storage.AdminCancelOffloadJob(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/prompt-categories", gin.WrapF(deps.Admin.AdminPromptCategories))
	admin.POST("/prompt-categories", gin.WrapF(deps.Admin.AdminCreatePromptCategory))
	admin.DELETE("/prompt-categories/:category", func(c *gin.Context) {
		deps.Admin.AdminDeletePromptCategory(c.Writer, c.Request, c.Param("category"))
	})
	admin.GET("/prompts", gin.WrapF(deps.Admin.AdminPrompts))
	admin.POST("/prompts", gin.WrapF(deps.Admin.AdminSavePrompt))
	admin.POST("/prompts/batch-delete", gin.WrapF(deps.Admin.AdminDeletePrompts))
	admin.GET("/prompts/sync-status", gin.WrapF(deps.Admin.AdminPromptSyncStatus))
	admin.PUT("/prompts/sync-config", gin.WrapF(deps.Admin.AdminSavePromptSyncConfig))
	admin.POST("/prompts/sync", gin.WrapF(deps.Admin.AdminSyncPromptsNow))
	admin.DELETE("/prompts/:id", func(c *gin.Context) {
		deps.Admin.AdminDeletePrompt(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/creative-workflows", gin.WrapF(deps.Workflows.AdminCreativeWorkflows))
	admin.POST("/creative-workflows", gin.WrapF(deps.Workflows.AdminSaveCreativeWorkflow))
	admin.POST("/creative-workflows/:id/review", func(c *gin.Context) {
		deps.Workflows.AdminReviewCreativeWorkflow(c.Writer, c.Request, c.Param("id"))
	})
	admin.DELETE("/creative-workflows/:id", func(c *gin.Context) {
		deps.Workflows.AdminDeleteCreativeWorkflow(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/agent-skills", gin.WrapF(deps.Skills.AdminAgentSkills))
	admin.GET("/agent-skills/:id/files", func(c *gin.Context) {
		deps.Skills.AdminAgentSkillFiles(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/agent-skills", gin.WrapF(deps.Skills.AdminSaveAgentSkill))
	admin.DELETE("/agent-skills/:id", func(c *gin.Context) {
		deps.Skills.AdminDeleteAgentSkill(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/knowledge/stats", gin.WrapF(deps.Knowledge.AdminStats))
	admin.GET("/knowledge/categories", gin.WrapF(deps.Knowledge.AdminBrowseCategories))
	admin.PATCH("/knowledge/sources/:id", func(c *gin.Context) {
		deps.Knowledge.AdminToggleSource(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/knowledge/sources/resync", gin.WrapF(deps.Knowledge.AdminResyncBuiltin))
	admin.GET("/knowledge/entries", gin.WrapF(deps.Knowledge.AdminListEntries))
	admin.POST("/knowledge/entries", gin.WrapF(deps.Knowledge.AdminCreateEntry))
	admin.POST("/knowledge/entries/import", gin.WrapF(deps.Knowledge.AdminImportEntries))
	admin.PATCH("/knowledge/entries/:id", func(c *gin.Context) {
		deps.Knowledge.AdminUpdateEntry(c.Writer, c.Request, c.Param("id"))
	})
	admin.DELETE("/knowledge/entries/:id", func(c *gin.Context) {
		deps.Knowledge.AdminDeleteEntry(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/knowledge/entries/:id/review", func(c *gin.Context) {
		deps.Knowledge.AdminReviewEntry(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/pose-library", gin.WrapF(deps.PoseLibrary.AdminList))
	admin.POST("/pose-library/items", gin.WrapF(deps.PoseLibrary.AdminCreateItem))
	admin.PATCH("/pose-library/items/:id", func(c *gin.Context) {
		deps.PoseLibrary.AdminUpdateItem(c.Writer, c.Request, c.Param("id"))
	})
	admin.DELETE("/pose-library/items/:id", func(c *gin.Context) {
		deps.PoseLibrary.AdminDeleteItem(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/pose-library/bulk", gin.WrapF(deps.PoseLibrary.AdminBulk))
	admin.POST("/pose-library/import/preview", gin.WrapF(deps.PoseLibrary.AdminImportPreview))
	admin.POST("/pose-library/import", gin.WrapF(deps.PoseLibrary.AdminImport))
	admin.POST("/pose-library/sync", gin.WrapF(deps.PoseLibrary.AdminSync))
	admin.GET("/assets", gin.WrapF(deps.Users.AdminAssets))
	admin.POST("/assets", gin.WrapF(deps.Users.AdminSaveAsset))
	admin.DELETE("/assets/:id", func(c *gin.Context) {
		deps.Users.AdminDeleteAsset(c.Writer, c.Request, c.Param("id"))
	})
}
