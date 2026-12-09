package router

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"mfncanvas/handler"
	"mfncanvas/middleware"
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
	api.GET("/storage/config", gin.WrapF(handler.StorageConfig))
	api.GET("/files/:id", func(c *gin.Context) {
		handler.FileInfo(c.Writer, c.Request, c.Param("id"))
	})
	api.GET("/files/:id/content", func(c *gin.Context) {
		handler.FileContent(c.Writer, c.Request, c.Param("id"))
	})
	api.POST("/ai/direct-request", middleware.UserAuth, gin.WrapF(handler.PrepareDirectAIRequest))
	api.POST("/ai/autodl/workflows", middleware.UserAuth, gin.WrapF(handler.AutoDLWorkflows))
	anonymousFiles := api.Group("/anonymous/files", middleware.AnonymousStorage)
	anonymousFiles.POST("/session", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	anonymousFiles.POST("", gin.WrapF(handler.UploadFile))
	anonymousFiles.POST("/temporary", gin.WrapF(handler.UploadTemporaryFile))
	anonymousFiles.DELETE("/:id", func(c *gin.Context) {
		handler.DeleteFile(c.Writer, c.Request, c.Param("id"))
	})
	v1 := api.Group("/v1", middleware.UserAuth, middleware.StorageReadOnly())
	v1.POST("/images/generations", gin.WrapF(handler.AIImagesGenerations))
	v1.POST("/images/edits", gin.WrapF(handler.AIImagesEdits))
	v1.POST("/responses", gin.WrapF(handler.AIResponses))
	v1.POST("/chat/completions", gin.WrapF(handler.AIChatCompletions))
	v1.POST("/audio/speech", gin.WrapF(handler.AIAudioSpeech))
	v1.GET("/tts/voices", gin.WrapF(handler.AITTSVoices))
	v1.POST("/canvas/tasks/stop", gin.WrapF(handler.StopCanvasTask))
	v1.POST("/canvas/image-tasks", gin.WrapF(handler.CreateCanvasImageTask))
	v1.GET("/canvas/image-tasks", gin.WrapF(handler.UserCanvasImageTasks))
	v1.POST("/canvas/image-tasks/status", gin.WrapF(handler.BatchCanvasImageTasks))
	v1.GET("/canvas/image-tasks/:id", func(c *gin.Context) {
		handler.GetCanvasImageTask(c.Writer, c.Request, c.Param("id"))
	})
	v1.DELETE("/canvas/image-tasks/:id", func(c *gin.Context) {
		handler.DeleteUserCanvasImageTask(c.Writer, c.Request, c.Param("id"))
	})
	v1.POST("/canvas/audio-tasks", gin.WrapF(handler.CreateCanvasAudioTask))
	v1.GET("/canvas/audio-tasks/:id", func(c *gin.Context) {
		handler.GetCanvasAudioTask(c.Writer, c.Request, c.Param("id"))
	})
	videoAnalysis := v1.Group("/canvas/video-analysis")
	videoAnalysis.POST("", gin.WrapF(handler.StartCanvasVideoAnalysis))
	videoAnalysis.POST("/:id/frames", func(c *gin.Context) {
		handler.CanvasVideoAnalysisFrames(c.Writer, c.Request, c.Param("id"))
	})
	videoAnalysis.DELETE("/:id", func(c *gin.Context) {
		handler.CloseCanvasVideoAnalysis(c.Writer, c.Request, c.Param("id"))
	})
	v1.POST("/ai-logs", gin.WrapF(handler.ClientAICallLog))
	v1.POST("/billing/quote", gin.WrapF(handler.BillingQuote))
	v1.POST("/videos", gin.WrapF(handler.AIVideos))
	v1.GET("/video-tasks", gin.WrapF(handler.UserVideoTasks))
	v1.DELETE("/video-tasks/:id", func(c *gin.Context) {
		handler.DeleteUserVideoTask(c.Writer, c.Request, c.Param("id"))
	})
	v1.GET("/videos/:id", func(c *gin.Context) {
		handler.AIVideo(c.Writer, c.Request, c.Param("id"))
	})
	v1.GET("/videos/:id/content", func(c *gin.Context) {
		handler.AIVideoContent(c.Writer, c.Request, c.Param("id"))
	})
	v1.GET("/workflows", gin.WrapF(handler.UserWorkflows))
	v1.POST("/workflows", gin.WrapF(handler.SaveUserWorkflow))
	v1.POST("/workflows/agent-draft", gin.WrapF(handler.DraftUserWorkflow))
	v1.POST("/workflows/:id/fork", func(c *gin.Context) {
		handler.ForkUserWorkflow(c.Writer, c.Request, c.Param("id"))
	})
	v1.POST("/workflows/:id/submit", func(c *gin.Context) {
		handler.SubmitUserWorkflow(c.Writer, c.Request, c.Param("id"))
	})
	v1.DELETE("/workflows/:id", func(c *gin.Context) {
		handler.DeleteUserWorkflow(c.Writer, c.Request, c.Param("id"))
	})
	v1.POST("/workflow-tasks", gin.WrapF(handler.CreateWorkflowTask))
	v1.GET("/workflow-tasks/:id", func(c *gin.Context) {
		handler.GetWorkflowTask(c.Writer, c.Request, c.Param("id"))
	})
	v1.GET("/agent-skills", gin.WrapF(handler.UserAgentSkills))
	v1.POST("/agent-skills", gin.WrapF(handler.SaveUserAgentSkill))
	v1.DELETE("/agent-skills/:id", func(c *gin.Context) {
		handler.DeleteUserAgentSkill(c.Writer, c.Request, c.Param("id"))
	})
	v1.GET("/storage/usage", gin.WrapF(handler.CurrentUserStorageUsage))
	v1.GET("/storage/grants", gin.WrapF(handler.UserStorageGrants))
	v1.POST("/files", gin.WrapF(handler.UploadFile))
	v1.POST("/uploads", gin.WrapF(handler.CreateUploadSession))
	v1.PUT("/uploads/:id/chunks/:index", func(c *gin.Context) {
		handler.PutUploadChunk(c.Writer, c.Request, c.Param("id"), c.Param("index"))
	})
	v1.POST("/uploads/:id/complete", func(c *gin.Context) {
		handler.CompleteUploadSession(c.Writer, c.Request, c.Param("id"))
	})
	v1.DELETE("/files/:id", func(c *gin.Context) {
		handler.DeleteFile(c.Writer, c.Request, c.Param("id"))
	})
	v1.GET("/user-config", gin.WrapF(handler.UserConfig))
	v1.POST("/user-config/model", gin.WrapF(handler.SaveUserModelConfig))
	v1.POST("/workflow-providers/runninghub/inspect", gin.WrapF(handler.RunningHubInspect))
	v1.GET("/comfy-bridges", gin.WrapF(handler.UserComfyBridges))
	v1.POST("/comfy-bridges", gin.WrapF(handler.UserComfyBridges))
	v1.POST("/comfy-bridges/inspect", gin.WrapF(handler.UserComfyBridgeInspect))
	v1.DELETE("/comfy-bridges/:id", func(c *gin.Context) {
		handler.UserDeleteComfyBridge(c.Writer, c.Request, c.Param("id"))
	})
	v1.GET("/canvas/projects", gin.WrapF(handler.UserCanvasProjects))
	v1.POST("/canvas/projects", gin.WrapF(handler.SaveUserCanvasProject))
	v1.POST("/canvas/projects/sync", gin.WrapF(handler.SyncUserCanvasProjects))
	v1.POST("/canvas/projects/delete", gin.WrapF(handler.DeleteUserCanvasProjects))
	v1.GET("/generation-logs/videos", gin.WrapF(handler.UserVideoGenerationLogs))
	v1.POST("/generation-logs/videos", gin.WrapF(handler.SaveUserVideoGenerationLogs))
	v1.POST("/generation-logs/videos/delete", gin.WrapF(handler.DeleteUserVideoGenerationLogs))
	v1.DELETE("/generation-logs/videos/:id", func(c *gin.Context) {
		handler.DeleteUserVideoGenerationLog(c.Writer, c.Request, c.Param("id"))
	})
	v1.GET("/generation-logs/images", gin.WrapF(handler.UserImageGenerationLogs))
	v1.POST("/generation-logs/images", gin.WrapF(handler.SaveUserImageGenerationLogs))
	v1.POST("/generation-logs/images/delete", gin.WrapF(handler.DeleteUserImageGenerationLogs))
	v1.DELETE("/generation-logs/images/:id", func(c *gin.Context) {
		handler.DeleteUserImageGenerationLog(c.Writer, c.Request, c.Param("id"))
	})
	v1.GET("/assets", gin.WrapF(handler.UserAssets))
	v1.POST("/assets", gin.WrapF(handler.SaveUserAsset))
	v1.POST("/assets/delete", gin.WrapF(handler.DeleteUserAssets))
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
	api.POST("/wallet/redeem", middleware.UserAuth, gin.WrapF(handler.RedeemCode))
	api.GET("/payments/membership", middleware.UserAuth, gin.WrapF(handler.MembershipStatus))
	api.POST("/payment/alipay/notify", gin.WrapF(handler.AlipayNotify))
	payment := api.Group("/payment", middleware.UserAuth)
	payment.GET("/orders", gin.WrapF(handler.PaymentOrdersHint))
	payment.POST("/orders", gin.WrapF(handler.CreatePaymentOrder))
	payment.GET("/orders/:id", func(c *gin.Context) {
		handler.GetPaymentOrder(c.Writer, c.Request, c.Param("id"))
	})
	payment.POST("/orders/:id/pay", func(c *gin.Context) {
		handler.RefreshPaymentOrderPay(c.Writer, c.Request, c.Param("id"))
	})
	api.GET("/credits/summary", middleware.UserAuth, gin.WrapF(handler.UserCreditsSummary))
	api.GET("/me/credit-logs", middleware.UserAuth, gin.WrapF(handler.UserCreditLogs))
	api.GET("/me/payment-orders", middleware.UserAuth, gin.WrapF(handler.UserPaymentOrders))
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
	admin.POST("/users/:id/credits", func(c *gin.Context) {
		handler.AdminAdjustUserCredits(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/users/:id/credits/pool", func(c *gin.Context) {
		handler.AdminAdjustUserPoolCredits(c.Writer, c.Request, c.Param("id"))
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
	admin.POST("/payment-orders/:id/sync", func(c *gin.Context) {
		handler.AdminSyncPaymentOrder(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/payment-orders/:id/close", func(c *gin.Context) {
		handler.AdminClosePaymentOrder(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/settings/payment", gin.WrapF(handler.AdminSavePaymentSettings))
	admin.GET("/credit-logs", gin.WrapF(handler.AdminCreditLogs))

	admin.GET("/ai-logs", gin.WrapF(handler.AdminAICallLogs))
	admin.DELETE("/ai-logs", gin.WrapF(handler.AdminDeleteAICallLogs))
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
	admin.GET("/open-models/catalog", gin.WrapF(handler.AdminOpenCatalog))
	admin.GET("/logical-models", gin.WrapF(handler.AdminLogicalModels))
	admin.GET("/logical-models/:id", func(c *gin.Context) {
		handler.AdminGetLogicalModel(c.Writer, c.Request, c.Param("id"))
	})
	admin.POST("/logical-models", gin.WrapF(handler.AdminSaveLogicalModel))
	admin.POST("/logical-models/sync", gin.WrapF(handler.AdminSyncLogicalModels))
	admin.DELETE("/logical-models/:id", func(c *gin.Context) {
		handler.AdminDeleteLogicalModel(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/credit-policy", gin.WrapF(handler.AdminCreditPolicy))
	admin.POST("/credit-policy", gin.WrapF(handler.AdminSaveCreditPolicy))
	admin.GET("/finance-kpi", gin.WrapF(handler.AdminFinanceKPI))
	admin.POST("/settings/channel-models", gin.WrapF(handler.AdminChannelModels))
	admin.POST("/settings/channel-test", gin.WrapF(handler.AdminTestChannelModel))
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
	admin.GET("/storage/usage", gin.WrapF(handler.AdminStorageUsage))
	admin.GET("/storage/objects", gin.WrapF(handler.AdminStorageObjects))
	admin.GET("/storage/stats", gin.WrapF(handler.AdminStorageStats))
	admin.POST("/storage/objects/delete", gin.WrapF(handler.AdminBatchDeleteStorageObjects))
	admin.DELETE("/storage/objects/:id", func(c *gin.Context) {
		handler.AdminDeleteStorageObject(c.Writer, c.Request, c.Param("id"))
	})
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

	router.NoRoute(middleware.NotFoundJSON)

	return router
}
