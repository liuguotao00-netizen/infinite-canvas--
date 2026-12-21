package middleware

import (
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/httpx"
	"net/http"

	"github.com/gin-gonic/gin"
)

// StorageReadOnly 在账号文件只读（超额宽限期结束）时拦截写请求。
// 放行哪些写路由由路由表决定：需要放行的路由不挂载本中间件，而不是在中间件里维护路径白名单。
func StorageReadOnly(requireWritable func(string) error) gin.HandlerFunc {
	return func(c *gin.Context) {
		method := c.Request.Method
		if method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions || method == http.MethodDelete {
			c.Next()
			return
		}
		user, ok := userssvc.UserFromContext(c.Request.Context())
		if !ok || user.ID == "" {
			c.Next()
			return
		}
		if err := requireWritable(user.ID); err != nil {
			c.Abort()
			httpx.FailError(c.Writer, err)
			return
		}
		c.Next()
	}
}
