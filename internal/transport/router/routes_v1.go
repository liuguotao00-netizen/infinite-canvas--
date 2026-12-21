package router

import (
	"mfncanvas/internal/transport/middleware"

	"github.com/gin-gonic/gin"
)

func registerV1Routes(api *gin.RouterGroup, deps Deps) {
	canvasHTTP := deps.Canvas
	taskHTTP := deps.Generation
	canvasTasks := deps.Canvas
	v1 := api.Group("/v1", func(c *gin.Context) { middleware.UserAuth(deps.CurrentUser, c) })
	// 写路径默认受存储只读拦截；只读状态下的自救/清理路由直接注册在 v1 上。
	v1Writable := v1.Group("", middleware.StorageReadOnly(deps.RequireWritable))
	v1Writable.GET("/tts/voices", gin.WrapF(deps.Proxy.AITTSVoices))
	v1.POST("/canvas/tasks/stop", gin.WrapF(canvasTasks.StopCanvasTask))
	v1Writable.POST("/tasks", gin.WrapF(taskHTTP.CreateTask))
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
	v1Writable.POST("/tasks/:id/cancel", func(c *gin.Context) {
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
	v1Writable.GET("/tools", gin.WrapF(deps.Tools.ListTools))
	v1Writable.GET("/tools/:id", func(c *gin.Context) {
		deps.Tools.ToolDetail(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.POST("/tools/:id/favorite", func(c *gin.Context) {
		deps.Tools.SetToolFavorite(c.Writer, c.Request, c.Param("id"), true)
	})
	v1Writable.DELETE("/tools/:id/favorite", func(c *gin.Context) {
		deps.Tools.SetToolFavorite(c.Writer, c.Request, c.Param("id"), false)
	})
	v1Writable.GET("/model-catalog", gin.WrapF(deps.Channels.ModelCatalog))
	v1Writable.POST("/model-catalog", gin.WrapF(deps.Channels.ModelCatalog))
	v1Writable.POST("/model-catalog/quote", gin.WrapF(deps.Channels.ModelCatalogQuote))
	v1Writable.GET("/models", gin.WrapF(deps.Channels.PublicLogicalModels))
	v1Writable.POST("/models/available", gin.WrapF(deps.Channels.PublicLogicalModelsAvailable))
	v1Writable.POST("/models/:id/quote", func(c *gin.Context) {
		deps.Channels.QuoteLogicalModel(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.GET("/videos/:id/content", func(c *gin.Context) {
		deps.Proxy.AIVideoContent(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.GET("/workflows", gin.WrapF(deps.Workflows.UserWorkflows))
	v1Writable.POST("/workflows", gin.WrapF(deps.Workflows.SaveUserWorkflow))
	v1Writable.POST("/workflows/agent-draft", gin.WrapF(deps.Workflows.DraftUserWorkflow))
	v1.GET("/workflows/agent-drafts", gin.WrapF(deps.Workflows.ListAgentDrafts))
	v1.GET("/workflows/agent-drafts/:id", func(c *gin.Context) {
		deps.Workflows.GetAgentDraft(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.POST("/workflows/:id/fork", func(c *gin.Context) {
		deps.Workflows.ForkUserWorkflow(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.POST("/workflows/:id/submit", func(c *gin.Context) {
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
	v1.POST("/resources/access", gin.WrapF(deps.Storage.ResourceAccessBatch))
	v1Writable.GET("/storage/usage", gin.WrapF(deps.Storage.CurrentUserStorageUsage))
	v1Writable.GET("/storage/grants", gin.WrapF(deps.Storage.UserStorageGrants))
	v1Writable.POST("/files", gin.WrapF(deps.Storage.UploadFile))
	v1Writable.POST("/uploads", gin.WrapF(deps.Storage.CreateUploadSession))
	v1Writable.PUT("/uploads/:id/chunks/:index", func(c *gin.Context) {
		deps.Storage.PutUploadChunk(c.Writer, c.Request, c.Param("id"), c.Param("index"))
	})
	v1Writable.POST("/uploads/:id/complete", func(c *gin.Context) {
		deps.Storage.CompleteUploadSession(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.GET("/user-config", gin.WrapF(deps.Users.UserConfig))
	v1Writable.POST("/user-config/model", gin.WrapF(deps.Users.SaveUserModelConfig))
	v1Writable.POST("/workflow-providers/runninghub/inspect", gin.WrapF(deps.Workflows.RunningHubInspect))
	v1Writable.GET("/comfy-bridges", gin.WrapF(deps.Workflows.UserComfyBridges))
	v1Writable.POST("/comfy-bridges", gin.WrapF(deps.Workflows.UserComfyBridges))
	v1Writable.POST("/comfy-bridges/inspect", gin.WrapF(deps.Workflows.UserComfyBridgeInspect))
	v1Writable.DELETE("/comfy-bridges/:id", func(c *gin.Context) {
		deps.Workflows.UserDeleteComfyBridge(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.GET("/user-data/snapshot", gin.WrapF(deps.Users.UserDataSnapshot))
	registerCanvasProjectRoutes(v1, canvasHTTP, deps.RequireWritable)
	v1Writable.GET("/generation-logs/videos", gin.WrapF(deps.Logs.UserVideoGenerationLogs))
	v1Writable.POST("/generation-logs/videos", gin.WrapF(deps.Logs.SaveUserVideoGenerationLogs))
	v1.POST("/generation-logs/videos/delete", gin.WrapF(deps.Logs.DeleteUserVideoGenerationLogs))
	v1Writable.DELETE("/generation-logs/videos/:id", func(c *gin.Context) {
		deps.Logs.DeleteUserVideoGenerationLog(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.GET("/generation-logs/images", gin.WrapF(deps.Logs.UserImageGenerationLogs))
	v1Writable.POST("/generation-logs/images", gin.WrapF(deps.Logs.SaveUserImageGenerationLogs))
	v1.POST("/generation-logs/images/delete", gin.WrapF(deps.Logs.DeleteUserImageGenerationLogs))
	v1Writable.DELETE("/generation-logs/images/:id", func(c *gin.Context) {
		deps.Logs.DeleteUserImageGenerationLog(c.Writer, c.Request, c.Param("id"))
	})
	v1Writable.GET("/assets", gin.WrapF(deps.Users.UserAssets))
	v1Writable.POST("/assets/batch", gin.WrapF(deps.Users.BatchGetUserAssets))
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
