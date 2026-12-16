package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"mfncanvas/internal/service"
)

// 只读豁免：GET/HEAD/OPTIONS/DELETE 全放行；下列写路径放行以便腾空间/自救。
var storageReadOnlyExemptExact = map[string]struct{}{
	"/api/v1/canvas/tasks/stop":           {},
	"/api/v1/tasks/status":                {},
	"/api/v1/canvas/projects/delete":        {},
	"/api/v1/assets/batch-delete":           {},
	"/api/v1/generation-logs/images/delete": {},
	"/api/v1/generation-logs/videos/delete": {},
}

var storageReadOnlyExemptPrefixes = []string{
	"/api/auth/",
	"/api/payment/",
	"/api/admin/",
	"/api/bridge/",
}

func StorageReadOnly() gin.HandlerFunc {
	return func(c *gin.Context) {
		method := c.Request.Method
		if method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions || method == http.MethodDelete {
			c.Next()
			return
		}
		path := c.FullPath()
		if path == "" {
			path = c.Request.URL.Path
		}
		if _, ok := storageReadOnlyExemptExact[path]; ok {
			c.Next()
			return
		}
		for _, prefix := range storageReadOnlyExemptPrefixes {
			if strings.HasPrefix(path, prefix) || strings.HasPrefix(c.Request.URL.Path, prefix) {
				c.Next()
				return
			}
		}
		user, ok := service.UserFromContext(c.Request.Context())
		if !ok || user.ID == "" {
			c.Next()
			return
		}
		if err := service.RequireStorageWritable(user.ID); err != nil {
			c.Abort()
			c.JSON(http.StatusForbidden, gin.H{"code": 1, "data": gin.H{"errorCode": "storage_read_only"}, "msg": err.Error()})
			return
		}
		c.Next()
	}
}
