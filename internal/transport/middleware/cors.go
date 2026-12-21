package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"mfncanvas/internal/platform/config"
)

// CORS 只对显式受信任来源开启 Allow-Credentials；生产默认同源，不输出通配符。
func CORS() gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := strings.TrimSpace(c.Request.Header.Get("Origin"))
		if origin == "" {
			c.Next()
			return
		}
		allowed := normalizeOrigin(origin)
		trusted := normalizeOrigin(config.Cfg.PublicBaseURL)
		sameOrigin := allowed != "" && allowed == requestOrigin(c.Request)
		if allowed != "" && (sameOrigin || (trusted != "" && allowed == trusted)) {
			h := c.Writer.Header()
			h.Set("Access-Control-Allow-Origin", allowed)
			h.Set("Vary", "Origin")
			h.Set("Access-Control-Allow-Credentials", "true")
			h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			h.Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Request-ID")
			h.Set("Access-Control-Max-Age", "600")
			if c.Request.Method == http.MethodOptions {
				c.AbortWithStatus(http.StatusNoContent)
				return
			}
		} else if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		c.Next()
	}
}
