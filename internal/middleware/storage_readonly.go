package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"mfncanvas/internal/httpx"
	"mfncanvas/internal/service"
)

// StorageReadOnly 在账号文件只读（超额宽限期结束）时拦截写请求。
// 放行哪些写路由由路由表决定：需要放行的路由不挂载本中间件，而不是在中间件里维护路径白名单。
func StorageReadOnly() gin.HandlerFunc {
	return func(c *gin.Context) {
		method := c.Request.Method
		if method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions || method == http.MethodDelete {
			c.Next()
			return
		}
		user, ok := service.UserFromContext(c.Request.Context())
		if !ok || user.ID == "" {
			c.Next()
			return
		}
		if err := service.RequireStorageWritable(user.ID); err != nil {
			c.Abort()
			httpx.WriteJSONWithStatus(c.Writer, http.StatusForbidden, httpx.Response{Code: 1, Data: map[string]any{"errorCode": "storage_read_only"}, Msg: err.Error()})
			return
		}
		c.Next()
	}
}
