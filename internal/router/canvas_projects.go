package router

import (
	"github.com/gin-gonic/gin"
	"mfncanvas/internal/handler"
	"mfncanvas/internal/middleware"
)

// registerCanvasProjectRoutes 挂载画布 REST 与实时通道。个人空间与 /teams/:teamId/workspace 复用同一套 handler。
func registerCanvasProjectRoutes(group *gin.RouterGroup) {
	writable := group.Group("", middleware.StorageReadOnly())
	writable.GET("/canvas-projects", gin.WrapF(handler.ListCanvasProjects))
	writable.GET("/canvas-projects/:id", func(c *gin.Context) {
		handler.GetCanvasProject(c.Writer, c.Request, c.Param("id"))
	})
	writable.GET("/canvas-projects/:id/sync-status", func(c *gin.Context) {
		handler.CanvasProjectSyncStatus(c.Writer, c.Request, c.Param("id"))
	})
	writable.GET("/canvas-projects/:id/realtime", func(c *gin.Context) {
		handler.CanvasProjectRealtime(c.Writer, c.Request, c.Param("id"))
	})
	// 存储只读期间仍允许续期/释放租约。
	group.POST("/canvas-projects/:id/edit-lease", func(c *gin.Context) {
		handler.ChangeCanvasEditLease(c.Writer, c.Request, c.Param("id"))
	})
	writable.PATCH("/canvas-projects/:id/operations", func(c *gin.Context) {
		handler.ApplyCanvasOperations(c.Writer, c.Request, c.Param("id"))
	})
	writable.GET("/canvas-projects/:id/share", func(c *gin.Context) {
		handler.GetCanvasShare(c.Writer, c.Request, c.Param("id"))
	})
	writable.POST("/canvas-projects/:id/share", func(c *gin.Context) {
		handler.CreateCanvasShare(c.Writer, c.Request, c.Param("id"))
	})
	group.DELETE("/canvas-projects/:id/share", func(c *gin.Context) {
		handler.DeleteCanvasShare(c.Writer, c.Request, c.Param("id"))
	})
	group.DELETE("/canvas-projects/:id", func(c *gin.Context) {
		handler.DeleteCanvasProject(c.Writer, c.Request, c.Param("id"))
	})
	group.POST("/canvas-projects/delete", gin.WrapF(handler.DeleteUserCanvasProjects))
}
