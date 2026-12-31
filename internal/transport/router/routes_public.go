package router

import (
	"mfncanvas/internal/platform/ratelimit"
	"mfncanvas/internal/transport/middleware"
	"net/http"

	"github.com/gin-gonic/gin"
)

func registerPublicAPIRoutes(api *gin.RouterGroup, deps Deps) {
	limiter := deps.RateLimiter
	mediaProxyLimit := limiter.Middleware(ratelimit.RuleMediaProxy())
	redeemLimit := limiter.Middleware(ratelimit.RuleRedeem())
	paymentNotifyLimit := limiter.Middleware(ratelimit.RulePaymentNotify())
	adminLoginLimit := limiter.Middleware(ratelimit.RuleAdminLogin())

	api.GET("/proxy-image", func(c *gin.Context) { middleware.UserAuth(deps.CurrentUser, c) }, mediaProxyLimit, func(c *gin.Context) { deps.Storage.ProxyImage(deps.Pool, c.Writer, c.Request) })
	api.GET("/workflows", func(c *gin.Context) { middleware.OptionalAuth(deps.CurrentUser, c) }, gin.WrapF(deps.Workflows.PublicWorkflows))
	api.GET("/prompts", func(c *gin.Context) { middleware.OptionalAuth(deps.CurrentUser, c) }, gin.WrapF(deps.Prompts.Prompts))
	api.GET("/agent-skills", gin.WrapF(deps.Skills.AgentSkills))
	api.GET("/agent-skills/:id/file", func(c *gin.Context) {
		deps.Skills.AgentSkillFile(c.Writer, c.Request, c.Param("id"))
	})
	api.GET("/assets", func(c *gin.Context) { middleware.OptionalAuth(deps.CurrentUser, c) }, gin.WrapF(deps.Users.Assets))
	api.GET("/topup-products", func(c *gin.Context) { middleware.UserAuth(deps.CurrentUser, c) }, gin.WrapF(deps.Billing.PublicTopupProducts))
	api.POST("/redeem", func(c *gin.Context) { middleware.UserAuth(deps.CurrentUser, c) }, redeemLimit, gin.WrapF(deps.Billing.RedeemCode))
	api.GET("/wallet", func(c *gin.Context) { middleware.UserAuth(deps.CurrentUser, c) }, gin.WrapF(deps.Billing.GetWallet))
	api.POST("/wallet/checkin", func(c *gin.Context) { middleware.UserAuth(deps.CurrentUser, c) }, gin.WrapF(deps.Billing.WalletCheckin))
	api.GET("/payments/membership", func(c *gin.Context) { middleware.UserAuth(deps.CurrentUser, c) }, gin.WrapF(deps.Billing.MembershipStatus))
	api.POST("/payments/notify/:providerId/:configId", paymentNotifyLimit, func(c *gin.Context) {
		deps.Payment.PaymentNotify(c.Writer, c.Request, c.Param("providerId"), c.Param("configId"))
	})
	api.GET("/payments/notify/:providerId/:configId", paymentNotifyLimit, func(c *gin.Context) {
		deps.Payment.PaymentNotify(c.Writer, c.Request, c.Param("providerId"), c.Param("configId"))
	})
	payment := api.Group("/payment", func(c *gin.Context) { middleware.UserAuth(deps.CurrentUser, c) })
	payment.GET("/providers", gin.WrapF(deps.Payment.ListPaymentProviders))
	payment.GET("/settings", gin.WrapF(deps.Payment.PublicPaymentSettings))
	paymentOrders := payment.Group("/orders")
	paymentOrders.POST("", gin.WrapF(deps.Payment.CreatePaymentOrder))
	paymentOrders.GET("/:id", func(c *gin.Context) {
		deps.Payment.GetPaymentOrder(c.Writer, c.Request, c.Param("id"))
	})
	paymentOrders.POST("/:id/pay", func(c *gin.Context) {
		deps.Payment.RefreshPaymentOrderPay(c.Writer, c.Request, c.Param("id"))
	})
	api.GET("/credits/summary", func(c *gin.Context) { middleware.UserAuth(deps.CurrentUser, c) }, gin.WrapF(deps.Payment.UserCreditsSummary))
	api.GET("/me/payment-orders", func(c *gin.Context) { middleware.UserAuth(deps.CurrentUser, c) }, gin.WrapF(deps.Payment.UserPaymentOrders))
	pluginRoutes := api.Group("", func(c *gin.Context) { middleware.UserAuth(deps.CurrentUser, c) })
	deps.Plugins.RegisterPluginRoutes(pluginRoutes)
	api.POST("/admin/login", adminLoginLimit, gin.WrapF(func(w http.ResponseWriter, r *http.Request) {
		deps.Auth.AdminLogin(deps.Redis, w, r)
	}))
}
