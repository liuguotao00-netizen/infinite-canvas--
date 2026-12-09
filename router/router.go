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
	v1 := api.Group("/v1", middleware.UserAuth)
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
	v1.POST("/files", gin.WrapF(handler.UploadFile))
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
	v1.GET("/user-data/assets", gin.WrapF(handler.UserAssetData))
	v1.POST("/user-data/assets", gin.WrapF(handler.SaveUserAssetData))
	api.GET("/proxy-image", gin.WrapF(handler.ProxyImage))
	api.GET("/workflows", middleware.OptionalAuth, gin.WrapF(handler.PublicWorkflows))
	api.GET("/prompts", middleware.OptionalAuth, gin.WrapF(handler.Prompts))
	api.GET("/agent-skills", gin.WrapF(handler.AgentSkills))
	api.GET("/agent-skills/:id/file", func(c *gin.Context) {
		handler.AgentSkillFile(c.Writer, c.Request, c.Param("id"))
	})
	api.GET("/assets", middleware.OptionalAuth, gin.WrapF(handler.Assets))
	api.GET("/credit-packages", middleware.UserAuth, gin.WrapF(handler.CreditPackages))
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
	admin.POST("/users/:id/credits", func(c *gin.Context) {
		handler.AdminAdjustUserCredits(c.Writer, c.Request, c.Param("id"))
	})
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
	admin.GET("/credit-packages", gin.WrapF(handler.AdminCreditPackages))
	admin.POST("/credit-packages", gin.WrapF(handler.AdminSaveCreditPackage))
	admin.GET("/payment-orders", gin.WrapF(handler.AdminPaymentOrders))
	admin.POST("/settings/payment", gin.WrapF(handler.AdminSavePaymentSettings))
	admin.GET("/credit-logs", gin.WrapF(handler.AdminCreditLogs))
	admin.POST("/credit-logs", gin.WrapF(handler.AdminSaveCreditLog))
	admin.DELETE("/credit-logs/:id", func(c *gin.Context) {
		handler.AdminDeleteCreditLog(c.Writer, c.Request, c.Param("id"))
	})
	admin.GET("/ai-logs", gin.WrapF(handler.AdminAICallLogs))
	admin.DELETE("/ai-logs", gin.WrapF(handler.AdminDeleteAICallLogs))
	admin.GET("/settings", gin.WrapF(handler.AdminSettings))
	admin.POST("/settings", gin.WrapF(handler.AdminSaveSettings))
	admin.POST("/settings/public", gin.WrapF(handler.AdminSavePublicSettings))
	admin.POST("/settings/basic", gin.WrapF(handler.AdminSaveBasicSettings))
	admin.POST("/settings/sms", gin.WrapF(handler.AdminSaveSmsSettings))
	admin.POST("/settings/storage", gin.WrapF(handler.AdminSaveStorageSettings))
	admin.POST("/settings/channels", gin.WrapF(handler.AdminSaveChannelSettings))
	admin.GET("/site", gin.WrapF(handler.AdminSiteSettings))
	admin.POST("/site", gin.WrapF(handler.AdminSaveSiteSettings))
	admin.GET("/open-models/catalog", gin.WrapF(handler.AdminOpenCatalog))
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
	admin.DELETE("/storage/objects/:id", func(c *gin.Context) {
		handler.AdminDeleteStorageObject(c.Writer, c.Request, c.Param("id"))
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
