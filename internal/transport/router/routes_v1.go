package router

import (
	"mfncanvas/internal/platform/ratelimit"
	"mfncanvas/internal/transport/middleware"

	"github.com/gin-gonic/gin"
)

func registerV1Routes(api *gin.RouterGroup, deps Deps) {
	limiter := deps.RateLimiter
	aiTaskCreateLimit := limiter.Middleware(ratelimit.RuleAITaskCreate())
	workflowInspectLimit := limiter.Middleware(ratelimit.RuleWorkflowInspect())
	mediaProxyLimit := limiter.Middleware(ratelimit.RuleMediaProxy())
	uploadLimit := limiter.Middleware(ratelimit.RuleUpload())
	uploadChunkLimit := limiter.Middleware(ratelimit.RuleUploadChunk())
	clientDiagnosticLimit := limiter.Middleware(ratelimit.RuleClientDiagnosticReport())
	canvasHTTP := deps.Canvas
	taskHTTP := deps.Generation
	if taskHTTP.RequireWritable == nil {
		taskHTTP.RequireWritable = deps.RequireWritable
	}
	agentHTTP := deps.Agent
	if agentHTTP.RequireWritable == nil {
		agentHTTP.RequireWritable = deps.RequireWritable
	}
	canvasTasks := deps.Canvas
	v1 := api.Group("/v1", func(c *gin.Context) { middleware.UserAuth(deps.CurrentUser, c) })
	// 写路径默认受存储只读拦截；只读状态下的自救/取消/只读查询路由直接注册在 v1 上。
	v1Writable := v1.Group("", middleware.StorageReadOnly(deps.RequireWritable))
	// Agent Run API：创建受写保护；取消/查询/审批决策挂于 v1（其中 decide 仅对写入决策校验只读）；SSE 事件流走只读 GET。
	agentRuns := v1Writable.Group("/agent")
	v1.GET("/agent/actions", gin.WrapF(agentHTTP.ListActions))
	v1.GET("/agent/work", gin.WrapF(agentHTTP.Work))
	agentRuns.POST("/work", gin.WrapF(agentHTTP.Work))
	agentRuns.POST("/work/answer", gin.WrapF(agentHTTP.Work))
	agentRuns.POST("/work/advice", gin.WrapF(agentHTTP.Work))
	agentRuns.POST("/work/resume", gin.WrapF(agentHTTP.WorkResume))
	v1.GET("/agent/permission", gin.WrapF(agentHTTP.SessionAccess))
	agentRuns.PUT("/permission", gin.WrapF(agentHTTP.SessionAccess))
	agentRuns.POST("/actions/propose", gin.WrapF(agentHTTP.PlatformCall))
	v1.POST("/agent/actions/query", gin.WrapF(agentHTTP.PlatformQuery))
	v1.POST("/agent/actions/decide", gin.WrapF(agentHTTP.DecideAction))
	agentRuns.POST("/actions/requote", gin.WrapF(agentHTTP.ReviseAction))
	agentRuns.POST("/runs", aiTaskCreateLimit, gin.WrapF(agentHTTP.CreateRun))
	agentRuns.GET("/runs", gin.WrapF(agentHTTP.ListRuns))
	agentRuns.GET("/runs/:id", func(c *gin.Context) {
		agentHTTP.GetRun(c.Writer, c.Request, c.Param("id"))
	})
	agentRuns.POST("/runs/:id/undo", func(c *gin.Context) {
		agentHTTP.UndoCanvasStep(c.Writer, c.Request, c.Param("id"))
	})
	v1.POST("/agent/runs/:id/cancel", func(c *gin.Context) {
		agentHTTP.CancelRun(c.Writer, c.Request, c.Param("id"))
	})
	agentRuns.DELETE("/conversations/:id", func(c *gin.Context) {
		agentHTTP.DeleteConversation(c.Writer, c.Request, c.Param("id"))
	})
	v1.GET("/agent/runs/:id/events", func(c *gin.Context) {
		agentHTTP.StreamEvents(c.Writer, c.Request, c.Param("id"))
	})
	// 长期记忆与分层偏好：查询走只读组，所有写操作受存储只读保护。
	v1.GET("/agent/memory", gin.WrapF(agentHTTP.GetMemory))
	v1.GET("/agent/memory/revisions", gin.WrapF(agentHTTP.MemoryRevisions))
	v1.GET("/agent/memory/canvas-settings", gin.WrapF(agentHTTP.CanvasMemorySettings))
	v1.GET("/agent/memory/candidates", gin.WrapF(agentHTTP.MemoryCandidates))
	v1.GET("/agent/profile", gin.WrapF(agentHTTP.AgentProfile))
	v1Writable.PUT("/agent/memory", gin.WrapF(agentHTTP.SaveMemory))
	v1Writable.PATCH("/agent/memory/settings", gin.WrapF(agentHTTP.UpdateMemorySettings))
	v1Writable.PATCH("/agent/memory/canvas-settings", gin.WrapF(agentHTTP.UpdateCanvasMemorySettings))
	v1Writable.POST("/agent/memory/candidates/decide", gin.WrapF(agentHTTP.DecideMemoryCandidates))
	v1Writable.POST("/agent/memory/revisions/:id/undo", func(c *gin.Context) {
		agentHTTP.UndoMemoryRevision(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.POST("/agent/memory/revisions/:id/decide", func(c *gin.Context) {
		agentHTTP.DecideMemoryRevision(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.PATCH("/agent/profile", gin.WrapF(agentHTTP.UpdateAgentProfile))
	v1Writable.GET("/tts/voices", gin.WrapF(deps.Proxy.AITTSVoices))
	v1Writable.POST("/tts/voices/design", aiTaskCreateLimit, gin.WrapF(taskHTTP.VoiceDesign))
	v1Writable.POST("/tts/voices/clone", aiTaskCreateLimit, gin.WrapF(taskHTTP.VoiceClone))
	v1.GET("/voices", gin.WrapF(deps.Users.UserVoices))
	v1Writable.POST("/voices", gin.WrapF(deps.Users.CreateUserVoice))
	v1Writable.PATCH("/voices/:id", func(c *gin.Context) {
		deps.Users.UpdateUserVoice(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.DELETE("/voices/:id", func(c *gin.Context) {
		deps.Users.DeleteUserVoice(c.Writer, c.Request, c.Param("id"))
	})
	// 跨画布独立角色卡库、商品卡库 CRUD 与 VLM 一键识图填卡（11 条路由）。
	v1.GET("/character-cards", gin.WrapF(deps.Users.ListCharacterCards))
	v1Writable.POST("/character-cards", gin.WrapF(deps.Users.CreateCharacterCard))
	v1.GET("/character-cards/:id", func(c *gin.Context) {
		deps.Users.GetCharacterCard(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.PATCH("/character-cards/:id", func(c *gin.Context) {
		deps.Users.UpdateCharacterCard(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.DELETE("/character-cards/:id", func(c *gin.Context) {
		deps.Users.DeleteCharacterCard(c.Writer, c.Request, c.Param("id"))
	})
	v1.GET("/product-cards", gin.WrapF(deps.Users.ListProductCards))
	v1Writable.POST("/product-cards", gin.WrapF(deps.Users.CreateProductCard))
	v1Writable.POST("/product-cards/analyze", aiTaskCreateLimit, gin.WrapF(deps.Generation.AnalyzeProductCard))
	v1.GET("/product-cards/:id", func(c *gin.Context) {
		deps.Users.GetProductCard(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.PATCH("/product-cards/:id", func(c *gin.Context) {
		deps.Users.UpdateProductCard(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.DELETE("/product-cards/:id", func(c *gin.Context) {
		deps.Users.DeleteProductCard(c.Writer, c.Request, c.Param("id"))
	})
	v1.POST("/canvas/tasks/stop", gin.WrapF(canvasTasks.StopCanvasTask))
	v1Writable.POST("/canvas-shares/:token/clone", uploadLimit, func(c *gin.Context) {
		canvasHTTP.CloneSharedCanvasProject(c.Writer, c.Request, c.Param("token"))
	})
	v1Writable.POST("/tasks", aiTaskCreateLimit, gin.WrapF(taskHTTP.CreateTask))
	v1Writable.GET("/tasks", gin.WrapF(deps.Generation.ListTasks))
	v1.POST("/tasks/status", gin.WrapF(deps.Generation.BatchTasks))
	v1Writable.GET("/tasks/:id/text-events", func(c *gin.Context) {
		taskHTTP.TaskTextEvents(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.GET("/tasks/:id", func(c *gin.Context) {
		deps.Generation.GetTask(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.DELETE("/tasks/:id", func(c *gin.Context) {
		deps.Generation.DeleteTask(c.Writer, c.Request, c.Param("id"))
	})
	v1.POST("/tasks/:id/cancel", func(c *gin.Context) {
		taskHTTP.CancelTask(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.POST("/tasks/:id/recover-media", func(c *gin.Context) {
		taskHTTP.RecoverTaskMedia(c.Writer, c.Request, c.Param("id"))
	})
	videoAnalysis := v1Writable.Group("/canvas/video-analysis")
	videoAnalysis.POST("", gin.WrapF(canvasHTTP.StartCanvasVideoAnalysis))
	videoAnalysis.POST("/:id/frames", func(c *gin.Context) {
		canvasHTTP.CanvasVideoAnalysisFrames(c.Writer, c.Request, c.Param("id"))
	})
	videoAnalysis.DELETE("/:id", func(c *gin.Context) {
		canvasHTTP.CloseCanvasVideoAnalysis(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.GET("/model-catalog", gin.WrapF(deps.Channels.ModelCatalog))
	// 纯只读模型目录、可用列表与报价 POST 移出写阻断组，保障存储只读态下正常浏览与估价。
	v1.POST("/model-catalog", gin.WrapF(deps.Channels.ModelCatalog))
	v1.POST("/model-catalog/quote", gin.WrapF(deps.Channels.ModelCatalogQuote))
	v1Writable.GET("/models", gin.WrapF(deps.Channels.PublicLogicalModels))
	v1.POST("/models/available", gin.WrapF(deps.Channels.PublicLogicalModelsAvailable))
	v1.POST("/models/:id/quote", func(c *gin.Context) {
		deps.Channels.QuoteLogicalModel(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.GET("/videos/:id/content", mediaProxyLimit, func(c *gin.Context) {
		deps.Proxy.AIVideoContent(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.GET("/workflows", gin.WrapF(deps.Workflows.UserWorkflows))
	v1Writable.POST("/workflows", gin.WrapF(deps.Workflows.SaveUserWorkflow))
	v1Writable.POST("/workflows/agent-draft", aiTaskCreateLimit, gin.WrapF(deps.Workflows.DraftUserWorkflow))
	v1.GET("/workflows/agent-drafts", gin.WrapF(deps.Workflows.ListAgentDrafts))
	v1.GET("/workflows/agent-drafts/:id", func(c *gin.Context) {
		deps.Workflows.GetAgentDraft(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.POST("/workflows/:id/fork", func(c *gin.Context) {
		deps.Workflows.ForkUserWorkflow(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.POST("/workflows/:id/submit", aiTaskCreateLimit, func(c *gin.Context) {
		deps.Workflows.SubmitUserWorkflow(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.DELETE("/workflows/:id", func(c *gin.Context) {
		deps.Workflows.DeleteUserWorkflow(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.GET("/agent-skills", gin.WrapF(deps.Skills.UserAgentSkills))
	v1Writable.POST("/agent-skills", gin.WrapF(deps.Skills.SaveUserAgentSkill))
	v1Writable.DELETE("/agent-skills/:id", func(c *gin.Context) {
		deps.Skills.DeleteUserAgentSkill(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.GET("/knowledge/sources", gin.WrapF(deps.Knowledge.UserListSources))
	v1Writable.GET("/knowledge/styles", gin.WrapF(deps.Knowledge.UserListStyles))
	v1Writable.POST("/knowledge/sources", gin.WrapF(deps.Knowledge.UserCreateSource))
	v1Writable.PATCH("/knowledge/sources/:id", func(c *gin.Context) {
		deps.Knowledge.UserUpdateSource(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.DELETE("/knowledge/sources/:id", func(c *gin.Context) {
		deps.Knowledge.UserDeleteSource(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.GET("/knowledge/sources/:id/entries", func(c *gin.Context) {
		deps.Knowledge.UserListEntries(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.POST("/knowledge/sources/:id/entries", func(c *gin.Context) {
		deps.Knowledge.UserCreateEntries(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.PATCH("/knowledge/entries/:id", func(c *gin.Context) {
		deps.Knowledge.UserUpdateEntry(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.DELETE("/knowledge/entries/:id", func(c *gin.Context) {
		deps.Knowledge.UserDeleteEntry(c.Writer, c.Request, c.Param("id"))
	})
	v1.GET("/pose-library", gin.WrapF(deps.PoseLibrary.UserCatalog))
	v1.GET("/pose-library/items/:id/file", func(c *gin.Context) {
		deps.PoseLibrary.UserItemFile(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.POST("/pose-library/copy", gin.WrapF(deps.PoseLibrary.UserCopy))
	v1.POST("/resources/access", gin.WrapF(deps.Storage.ResourceAccessBatch))
	v1Writable.GET("/storage/usage", gin.WrapF(deps.Storage.CurrentUserStorageUsage))
	v1Writable.GET("/storage/grants", gin.WrapF(deps.Storage.UserStorageGrants))
	v1Writable.POST("/files", uploadLimit, gin.WrapF(deps.Storage.UploadFile))
	v1Writable.POST("/uploads", uploadLimit, gin.WrapF(deps.Storage.CreateUploadSession))
	v1Writable.PUT("/uploads/:id/chunks/:index", uploadChunkLimit, func(c *gin.Context) {
		deps.Storage.PutUploadChunk(c.Writer, c.Request, c.Param("id"), c.Param("index"))
	})
	v1Writable.POST("/uploads/:id/complete", uploadLimit, func(c *gin.Context) {
		deps.Storage.CompleteUploadSession(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.GET("/user-config", gin.WrapF(deps.Users.UserConfig))
	v1Writable.POST("/user-config/model", gin.WrapF(deps.Users.SaveUserModelConfig))
	v1Writable.POST("/workflow-providers/runninghub/inspect", workflowInspectLimit, gin.WrapF(deps.Workflows.RunningHubInspect))
	v1Writable.GET("/user-data/snapshot", gin.WrapF(deps.Users.UserDataSnapshot))
	registerCanvasProjectRoutes(v1, canvasHTTP, deps.RequireWritable)
	v1Writable.GET("/generation-logs/videos", gin.WrapF(deps.Logs.UserVideoGenerationLogs))
	v1Writable.POST("/generation-logs/videos", gin.WrapF(deps.Logs.SaveUserVideoGenerationLogs))
	v1.POST("/generation-logs/videos/delete", gin.WrapF(deps.Logs.DeleteUserVideoGenerationLogs))
	v1Writable.GET("/generation-logs/images", gin.WrapF(deps.Logs.UserImageGenerationLogs))
	v1Writable.POST("/generation-logs/images", gin.WrapF(deps.Logs.SaveUserImageGenerationLogs))
	v1.POST("/generation-logs/images/delete", gin.WrapF(deps.Logs.DeleteUserImageGenerationLogs))
	// 客户端诊断上报不拦截于存储只读组，保证存储告警/故障场景仍可上报排障，由独立单用户限流桶保护。
	v1.POST("/diagnostics/client-reports", clientDiagnosticLimit, gin.WrapF(deps.Logs.CreateClientDiagnosticReport))
	v1Writable.GET("/assets", gin.WrapF(deps.Users.UserAssets))
	v1.POST("/assets/batch", gin.WrapF(deps.Users.BatchGetUserAssets))
	v1.POST("/assets/by-resource-keys", gin.WrapF(deps.Users.BatchGetUserAssetsByResourceKeys))
	v1.POST("/assets/batch-delete", gin.WrapF(deps.Users.BatchDeleteUserAssets))
	v1Writable.PATCH("/assets/folder", gin.WrapF(deps.Users.MoveUserAssetsFolder))
	v1Writable.PUT("/assets/:id", func(c *gin.Context) {
		deps.Users.UpsertUserAsset(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.DELETE("/assets/:id", func(c *gin.Context) {
		deps.Users.DeleteUserAsset(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.GET("/asset-folders", gin.WrapF(deps.Users.UserAssetFolders))
	v1Writable.POST("/asset-folders", gin.WrapF(deps.Users.CreateUserAssetFolder))
	v1Writable.PATCH("/asset-folders/:id", func(c *gin.Context) {
		deps.Users.UpdateUserAssetFolder(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.DELETE("/asset-folders/:id", func(c *gin.Context) {
		deps.Users.DeleteUserAssetFolder(c.Writer, c.Request, c.Param("id"))
	})
}
