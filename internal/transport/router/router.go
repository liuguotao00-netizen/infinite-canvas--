package router

import (
	adminhandler "mfncanvas/internal/modules/admin/handler"
	adminhandlerconfiguration "mfncanvas/internal/modules/admin/handler/configuration"
	adminhandlerplugins "mfncanvas/internal/modules/admin/handler/plugins"
	adminhandlerprompts "mfncanvas/internal/modules/admin/handler/prompts"
	agenthandler "mfncanvas/internal/modules/agent/handler"
	analyticshandler "mfncanvas/internal/modules/analytics/handler"
	authhandler "mfncanvas/internal/modules/auth/handler"
	billinghandlercredits "mfncanvas/internal/modules/billing/handler/credits"
	bridgehandler "mfncanvas/internal/modules/bridge/handler"
	canvashandler "mfncanvas/internal/modules/canvas/handler"
	channelshandler "mfncanvas/internal/modules/channels/handler"
	channelshandlerproxy "mfncanvas/internal/modules/channels/handler/proxy"
	generationhandler "mfncanvas/internal/modules/generation/handler"
	knowledgehandler "mfncanvas/internal/modules/knowledge/handler"
	logshandler "mfncanvas/internal/modules/logs/handler"
	paymenthandler "mfncanvas/internal/modules/payment/handler"
	poselibraryhandler "mfncanvas/internal/modules/poselibrary/handler"
	settingshandlerfeatures "mfncanvas/internal/modules/settings/handler/features"
	storagehandler "mfncanvas/internal/modules/storage/handler"
	usershandler "mfncanvas/internal/modules/users/handler"
	usershandlerskills "mfncanvas/internal/modules/users/handler/skills"
	workflowshandler "mfncanvas/internal/modules/workflows/handler"

	"log/slog"
	billingsvc "mfncanvas/internal/modules/billing/service"

	"github.com/gin-gonic/gin"

	bannerhandler "mfncanvas/internal/modules/settings/handler"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/observability"
	"mfncanvas/internal/platform/outbound"
	"mfncanvas/internal/platform/ratelimit"
	"mfncanvas/internal/shared/workspace"
	"net/http"

	platformredis "mfncanvas/internal/platform/redis"
	"mfncanvas/internal/transport/middleware"
	"mfncanvas/internal/webdist"
)

// Deps 是路由层显式依赖；由 bootstrap 注入日志、指标与健康检查器。
type Deps struct {
	Refunds         billingsvc.Refunds
	Banners         bannerhandler.Endpoints
	Pool            *outbound.Pool
	CurrentUser     middleware.CurrentUser
	RequireWritable func(string) error

	Redis       *platformredis.Manager
	RateLimiter *ratelimit.Limiter

	Admin         adminhandler.Endpoints
	Analytics     analyticshandler.Endpoints
	Agent         agenthandler.Endpoints
	Bridge        bridgehandler.Endpoints
	Proxy         channelshandlerproxy.Endpoints
	Auth          authhandler.Endpoints
	Billing       billinghandlercredits.Endpoints
	Payment       paymenthandler.Endpoints
	Canvas        canvashandler.Handler
	Channels      channelshandler.Endpoints
	Logs          logshandler.Endpoints
	Plugins       adminhandlerplugins.Endpoints
	Skills        usershandlerskills.Endpoints
	Knowledge     knowledgehandler.Endpoints
	PoseLibrary   poselibraryhandler.Endpoints
	Settings      settingshandlerfeatures.Endpoints
	Prompts       adminhandlerprompts.Endpoints
	Configuration adminhandlerconfiguration.Endpoints
	Storage       storagehandler.Endpoints
	Generation    generationhandler.Endpoints
	Users         usershandler.Endpoints
	Workflows     workflowshandler.Endpoints

	Logger  *slog.Logger
	Metrics *observability.Metrics
	Health  *observability.Health
}

func New(deps Deps) *gin.Engine {
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}
	if deps.Metrics == nil {
		deps.Metrics = observability.NewMetrics()
	}
	if deps.Health == nil {
		deps.Health = observability.NewHealth(deps.Logger, deps.Metrics)
	}
	if deps.RateLimiter == nil {
		deps.RateLimiter = ratelimit.New(deps.Redis, ratelimit.Options{
			Logger:            deps.Logger,
			UserIDFromContext: workspace.UserIDFromContext,
			OnRejected:        deps.Metrics.IncHTTPRateLimited,
		})
	}
	limiter := deps.RateLimiter
	// 未显式配置 GIN_MODE 时使用 release，避免 Gin 默认调试文本污染结构化 JSON 日志。
	if config.Cfg.GinMode == "" {
		gin.SetMode(gin.ReleaseMode)
	}
	router := gin.New()
	// 中间件固定顺序：request_id → access log → metrics → recover → cors → csrf（认证在路由组，storage_readonly 在写路由组）。
	// recover 位于 access log/metrics 之后，使 panic 请求仍进入访问日志与 500 指标统计。
	router.Use(
		observability.RequestID(),
		observability.AccessLog(deps.Logger),
		observability.MetricsMiddleware(deps.Metrics),
		observability.Recover(deps.Logger),
	)
	router.RedirectTrailingSlash = false
	// 只信任 TRUSTED_PROXIES 显式列出的代理；为空时完全忽略 X-Forwarded-For/X-Real-IP。
	if trusted := config.TrustedProxyList(); len(trusted) > 0 {
		if err := router.SetTrustedProxies(trusted); err != nil {
			// 配置校验已在 config.Load 拦截非法 IP/CIDR；此处任何错误都回退为不信任转发头并记录。
			deps.Logger.Error("invalid TRUSTED_PROXIES, disabling forwarded headers", "err", err)
			_ = router.SetTrustedProxies(nil)
		}
	} else {
		_ = router.SetTrustedProxies(nil)
	}
	router.Use(middleware.CORS())
	// CSRF 只作用于 Cookie 认证写请求与会写 Cookie 的认证端点；Bearer 机器请求自动跳过。
	router.Use(middleware.CSRFMiddleware())
	// 探针与指标独立于 /api 前缀，避免被 API 鉴权/限流中间件影响。
	router.GET("/healthz", deps.Health.Liveness())
	router.GET("/readyz", deps.Health.Readiness())
	router.GET("/metrics", observability.MetricsHandler(deps.Metrics, config.Cfg.MetricsToken))
	api := router.Group("/api")
	authCaptchaLimit := limiter.Middleware(ratelimit.RuleAuthCaptcha())
	authPublicLimit := limiter.Middleware(ratelimit.RuleAuthPublic())
	authRefreshLimit := limiter.Middleware(ratelimit.RuleAuthRefresh())
	authSmsStatusLimit := limiter.Middleware(ratelimit.RuleAuthSmsStatus())
	authPasswordSetupLimit := limiter.Middleware(ratelimit.RuleAuthPasswordSetup())
	authAccountDeleteLimit := limiter.Middleware(ratelimit.RuleAuthAccountDelete())
	authProfileUpdateLimit := limiter.Middleware(ratelimit.RuleAuthProfileUpdate())
	authPhoneBindLimit := limiter.Middleware(ratelimit.RuleAuthPhoneBind())
	authSmsSendBoundLimit := limiter.Middleware(ratelimit.RuleAuthSmsSendBound())
	api.GET("/auth/captcha", authCaptchaLimit, gin.WrapF(func(w http.ResponseWriter, r *http.Request) { deps.Auth.AuthCaptcha(deps.Redis, w, r) }))
	api.POST("/auth/sms/send", authPublicLimit, gin.WrapF(func(w http.ResponseWriter, r *http.Request) {
		deps.Auth.AuthSendSms(deps.Redis, w, r)
	}))
	api.POST("/auth/sms/verify", authPublicLimit, gin.WrapF(func(w http.ResponseWriter, r *http.Request) {
		deps.Auth.AuthSmsVerify(deps.Redis, w, r)
	}))
	api.POST("/auth/sms/login", authPublicLimit, gin.WrapF(func(w http.ResponseWriter, r *http.Request) {
		deps.Auth.AuthSmsLogin(deps.Redis, w, r)
	}))
	api.GET("/auth/sms/status", authSmsStatusLimit, gin.WrapF(deps.Auth.AuthSmsStatus))
	api.POST("/auth/register", authPublicLimit, gin.WrapF(func(w http.ResponseWriter, r *http.Request) {
		deps.Auth.Register(deps.Redis, w, r)
	}))
	api.POST("/auth/login", authPublicLimit, gin.WrapF(func(w http.ResponseWriter, r *http.Request) {
		deps.Auth.Login(deps.Redis, w, r)
	}))
	api.POST("/auth/password/reset", authPublicLimit, gin.WrapF(func(w http.ResponseWriter, r *http.Request) {
		deps.Auth.AuthPasswordReset(deps.Redis, w, r)
	}))
	api.POST("/auth/refresh", authRefreshLimit, gin.WrapF(func(w http.ResponseWriter, r *http.Request) {
		deps.Auth.AuthRefresh(deps.Redis, w, r)
	}))
	api.POST("/auth/logout", gin.WrapF(func(w http.ResponseWriter, r *http.Request) {
		deps.Auth.AuthLogout(deps.Redis, w, r)
	}))
	api.POST("/auth/token", authPublicLimit, gin.WrapF(func(w http.ResponseWriter, r *http.Request) {
		deps.Auth.AuthToken(deps.Redis, w, r)
	}))
	api.POST("/auth/token/refresh", authRefreshLimit, gin.WrapF(func(w http.ResponseWriter, r *http.Request) {
		deps.Auth.AuthTokenRefresh(deps.Redis, w, r)
	}))
	api.POST("/auth/token/revoke", gin.WrapF(func(w http.ResponseWriter, r *http.Request) {
		deps.Auth.AuthTokenRevoke(deps.Redis, w, r)
	}))
	authAccount := api.Group("/auth", func(c *gin.Context) { middleware.UserAuth(deps.CurrentUser, c) })
	authAccount.POST("/sms/send-bound", authSmsSendBoundLimit, gin.WrapF(func(w http.ResponseWriter, r *http.Request) {
		deps.Auth.AuthSendBoundSms(deps.Redis, w, r)
	}))
	authAccount.POST("/password/setup", authPasswordSetupLimit, gin.WrapF(func(w http.ResponseWriter, r *http.Request) {
		deps.Auth.AuthSetupPassword(deps.Redis, w, r)
	}))
	authAccount.POST("/phone/bind", authPhoneBindLimit, gin.WrapF(func(w http.ResponseWriter, r *http.Request) {
		deps.Auth.AuthBindPhone(deps.Redis, w, r)
	}))
	authAccount.POST("/account/delete", authAccountDeleteLimit, gin.WrapF(func(w http.ResponseWriter, r *http.Request) {
		deps.Auth.AuthDeleteAccount(deps.Redis, w, r)
	}))
	authAccount.PATCH("/profile", authProfileUpdateLimit, gin.WrapF(deps.Auth.AuthUpdateProfile))
	authAccount.GET("/sessions", gin.WrapF(deps.Auth.AuthSessions))
	authAccount.POST("/sessions/revoke-others", gin.WrapF(func(w http.ResponseWriter, r *http.Request) {
		deps.Auth.AuthRevokeOtherSessions(deps.Redis, w, r)
	}))
	authAccount.DELETE("/sessions/:id", func(c *gin.Context) {
		deps.Auth.AuthRevokeSession(deps.Redis, c.Writer, c.Request, c.Param("id"))
	})
	api.GET("/auth/me", func(c *gin.Context) { middleware.OptionalAuth(deps.CurrentUser, c) }, gin.WrapF(deps.Auth.CurrentUser))
	api.GET("/settings", gin.WrapF(deps.Configuration.Settings))
	api.GET("/banner-announcements", gin.WrapF(deps.Banners.ActiveBannerAnnouncements))
	api.GET("/storage/config", gin.WrapF(deps.Storage.StorageConfig))
	api.GET("/resources/:id/file", func(c *gin.Context) { middleware.UserAuth(deps.CurrentUser, c) }, func(c *gin.Context) {
		deps.Storage.ResourceFile(c.Writer, c.Request, c.Param("id"))
	})
	api.HEAD("/resources/:id/file", func(c *gin.Context) { middleware.UserAuth(deps.CurrentUser, c) }, func(c *gin.Context) {
		deps.Storage.ResourceFile(c.Writer, c.Request, c.Param("id"))
	})
	api.GET("/public/resources/:id/file", func(c *gin.Context) {
		deps.Storage.PublicResourceFile(c.Writer, c.Request, c.Param("id"))
	})
	api.HEAD("/public/resources/:id/file", func(c *gin.Context) {
		deps.Storage.PublicResourceFile(c.Writer, c.Request, c.Param("id"))
	})
	api.GET("/public/ephemeral-media/:date/:name", func(c *gin.Context) {
		deps.Storage.PublicEphemeralMedia(c.Writer, c.Request, c.Param("date"), c.Param("name"))
	})
	api.HEAD("/public/ephemeral-media/:date/:name", func(c *gin.Context) {
		deps.Storage.PublicEphemeralMedia(c.Writer, c.Request, c.Param("date"), c.Param("name"))
	})
	api.GET("/public/canvas-shares/:token", func(c *gin.Context) {
		deps.Canvas.PublicCanvasShare(c.Writer, c.Request, c.Param("token"))
	})
	api.GET("/public/canvas-shares/:token/resources/:resourceId/file", func(c *gin.Context) {
		deps.Canvas.PublicCanvasShareResource(c.Writer, c.Request, c.Param("token"), c.Param("resourceId"))
	})
	api.HEAD("/public/canvas-shares/:token/resources/:resourceId/file", func(c *gin.Context) {
		deps.Canvas.PublicCanvasShareResource(c.Writer, c.Request, c.Param("token"), c.Param("resourceId"))
	})
	registerPublicAPIRoutes(api, deps)
	registerBridgeRoutes(api, deps)
	registerV1Routes(api, deps)
	registerAdminAPIRoutes(api, deps)

	webdist.Mount(router, webdist.ResolveDir(), middleware.NotFoundJSON)

	return router
}
