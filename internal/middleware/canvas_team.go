package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"mfncanvas/internal/service"
)

// CanvasTeamScope 把路径中的 teamId 写入请求上下文，后续 CanvasOwnerKey 解析为 t:{teamId}。
func CanvasTeamScope() gin.HandlerFunc {
	return func(c *gin.Context) {
		teamID := strings.TrimSpace(c.Param("teamId"))
		if teamID == "" {
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"code": 1, "data": nil, "msg": "缺少团队 ID"})
			return
		}
		c.Request = c.Request.WithContext(service.WithCanvasTeamID(c.Request.Context(), teamID))
		c.Next()
	}
}
