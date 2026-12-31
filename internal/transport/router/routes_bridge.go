package router

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"mfncanvas/internal/platform/ratelimit"
	"mfncanvas/internal/transport/middleware"
)

// registerBridgeRoutes 挂载 mfn-bridge 全套公开技能、设备配对、Web 设备/任务/产物管理、WSS 反向通道与设备正向 v1 API。
func registerBridgeRoutes(api *gin.RouterGroup, deps Deps) {
	limiter := deps.RateLimiter
	bridgePairingCreateLimit := limiter.Middleware(ratelimit.RuleBridgePairingCreate())
	bridgePairingPollRefreshLimit := limiter.Middleware(ratelimit.RuleBridgePairingPollRefresh())
	bridgePairingCodeLimit := limiter.Middleware(ratelimit.RuleBridgePairingCode())

	bridgeHTTP := deps.Bridge
	if bridgeHTTP.RequireWritable == nil {
		bridgeHTTP.RequireWritable = deps.RequireWritable
	}
	if bridgeHTTP.Logger == nil {
		bridgeHTTP.Logger = deps.Logger
	}
	bridgeWritableGuard := middleware.StorageReadOnly(func(userID string) error {
		if bridgeHTTP.RequireWritable == nil {
			return nil
		}
		return bridgeHTTP.RequireWritable(userID)
	})

	// 1. 公开只读静态技能文档（动态注入站点域名，零敏感凭据）
	api.GET("/bridge/download/skill.md", gin.WrapF(bridgeHTTP.DownloadSkillMarkdown))
	api.GET("/bridge/download/skill-bundle.json", gin.WrapF(bridgeHTTP.DownloadSkillBundle))

	// 2. 设备端免 Cookie 配对与令牌刷新（受单 IP 限流与 Ed25519 挑战签名保护）
	api.POST("/bridge/device-authorizations", bridgePairingCreateLimit, gin.WrapF(bridgeHTTP.CreateDeviceAuthorization))
	api.POST("/bridge/device-authorizations/token", bridgePairingPollRefreshLimit, gin.WrapF(bridgeHTTP.ExchangeDeviceToken))
	api.POST("/bridge/device-tokens/refresh", bridgePairingPollRefreshLimit, gin.WrapF(bridgeHTTP.RefreshDeviceToken))

	// 3. Web 已登录用户：安装包清单、配对审批、设备管理、任务管理与产物同源下载流，写路由同步挂载存储只读保护中间件。
	bridgeWeb := api.Group("/bridge", func(c *gin.Context) { middleware.UserAuth(deps.CurrentUser, c) })
	bridgeWebWritable := bridgeWeb.Group("", bridgeWritableGuard)
	bridgeWeb.GET("/releases/latest", gin.WrapF(bridgeHTTP.LatestRelease))
	bridgeWeb.GET("/device-authorizations/preview", bridgePairingCodeLimit, gin.WrapF(bridgeHTTP.PreviewDeviceAuthorization))
	bridgeWebWritable.POST("/device-authorizations/approve", bridgePairingCodeLimit, gin.WrapF(bridgeHTTP.ApproveDeviceAuthorization))

	bridgeWeb.GET("/devices", gin.WrapF(bridgeHTTP.ListDevices))
	bridgeWeb.GET("/devices/:id", func(c *gin.Context) {
		bridgeHTTP.GetDevice(c.Writer, c.Request, c.Param("id"))
	})
	bridgeWebWritable.PATCH("/devices/:id", func(c *gin.Context) {
		bridgeHTTP.UpdateDevice(c.Writer, c.Request, c.Param("id"))
	})
	bridgeWeb.DELETE("/devices/:id", func(c *gin.Context) {
		bridgeHTTP.RevokeDevice(c.Writer, c.Request, c.Param("id"))
	})

	bridgeWeb.GET("/jobs", gin.WrapF(bridgeHTTP.ListJobs))
	bridgeWebWritable.POST("/jobs", gin.WrapF(bridgeHTTP.CreateJob))
	bridgeWeb.GET("/jobs/:id", func(c *gin.Context) {
		bridgeHTTP.GetJob(c.Writer, c.Request, c.Param("id"))
	})
	bridgeWeb.GET("/jobs/:id/events", func(c *gin.Context) {
		bridgeHTTP.ListJobEvents(c.Writer, c.Request, c.Param("id"))
	})
	bridgeWeb.POST("/jobs/:id/cancel", func(c *gin.Context) {
		bridgeHTTP.CancelJob(c.Writer, c.Request, c.Param("id"))
	})
	bridgeWeb.POST("/jobs/:id/reconcile", func(c *gin.Context) {
		bridgeHTTP.ReconcileJob(c.Writer, c.Request, c.Param("id"))
	})

	bridgeWeb.GET("/artifacts/:id/download", func(c *gin.Context) {
		bridgeHTTP.DownloadArtifactForUser(c.Writer, c.Request, c.Param("id"))
	})

	// 4. 配对设备短时效令牌/HMAC 签名直传产物通道（免 Cookie、免 Bearer；应用层内校验存储只读保护）
	api.PUT("/bridge/v1/artifacts/:id/upload", func(c *gin.Context) {
		bridgeHTTP.UploadArtifactByToken(c.Writer, c.Request, c.Param("id"))
	})
	api.GET("/bridge/v1/artifacts/:id/download", func(c *gin.Context) {
		bridgeHTTP.DownloadArtifactBySignedURL(c.Writer, c.Request, c.Param("id"))
	})

	// 5. 设备 WSS 反向通道与正向 v1 API（强制拒绝浏览器 Cookie + Bearer mfba_ 鉴权）
	deviceAuth := middleware.ComfyBridgeAuth(bridgeHTTP.AuthenticateBearerToken)
	v1 := api.Group("/bridge/v1", deviceAuth)
	v1.GET("/connect", gin.WrapF(bridgeHTTP.Connect))
	v1.GET("/whoami", gin.WrapF(bridgeHTTP.DeviceWhoAmI))
	v1.GET("/wallet/balance", gin.WrapF(bridgeHTTP.DeviceWalletBalance))
	v1.POST("/unpair", gin.WrapF(bridgeHTTP.DeviceUnpair))

	v1.GET("/canvases", gin.WrapF(bridgeHTTP.DeviceListCanvases))
	v1.POST("/canvases", gin.WrapF(bridgeHTTP.DeviceCreateCanvas))
	v1.GET("/canvases/:id", func(c *gin.Context) {
		bridgeHTTP.DeviceGetCanvas(c.Writer, c.Request, c.Param("id"))
	})
	v1.POST("/canvases/:id/ops", func(c *gin.Context) {
		bridgeHTTP.DeviceApplyCanvasOps(c.Writer, c.Request, c.Param("id"))
	})
	v1.GET("/assets", gin.WrapF(bridgeHTTP.DeviceListAssets))
	v1.GET("/tasks/:id", func(c *gin.Context) {
		bridgeHTTP.DeviceGetTask(c.Writer, c.Request, c.Param("id"))
	})

	v1.GET("/resources", gin.WrapF(bridgeHTTP.DeviceListResources))
	v1.GET("/resources/:id", func(c *gin.Context) {
		bridgeHTTP.DeviceGetResource(c.Writer, c.Request, c.Param("id"))
	})
	v1.GET("/resources/:id/download", func(c *gin.Context) {
		bridgeHTTP.DeviceDownloadResource(c.Writer, c.Request, c.Param("id"))
	})
	v1.POST("/resources/upload", gin.WrapF(bridgeHTTP.DeviceUploadResource))

	v1.GET("/models", gin.WrapF(bridgeHTTP.DeviceListModels))
	v1.GET("/models/:id/schema", func(c *gin.Context) {
		bridgeHTTP.DeviceGetModelSchema(c.Writer, c.Request, c.Param("id"))
	})

	// 6. 零退化单源外部平台工具路由
	v1.GET("/tools", gin.WrapF(bridgeHTTP.DeviceListTools))
	v1.POST("/tools/query", gin.WrapF(bridgeHTTP.DeviceQueryTool))
	v1.POST("/tools/propose", gin.WrapF(bridgeHTTP.DeviceProposeTool))
	v1.GET("/tools/work", func(c *gin.Context) {
		c.Request.Method = http.MethodGet
		bridgeHTTP.DeviceWork(c.Writer, c.Request)
	})
	v1.POST("/tools/work", gin.WrapF(bridgeHTTP.DeviceWork))
}
