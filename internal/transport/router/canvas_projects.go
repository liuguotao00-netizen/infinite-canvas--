package router

import (
	canvashandler "mfncanvas/internal/modules/canvas/handler"
	"mfncanvas/internal/transport/middleware"

	"github.com/gin-gonic/gin"
)

// registerCanvasProjectRoutes 挂载画布 REST 与实时通道，仅注册个人空间路由。
// 团队功能本期不提供路由/入口，仅保留 internal/modules/billing/team 骨架；未来接入团队时通过 workspace Resolver 统一归属键，不在这里复制一套 handler。
func registerCanvasProjectRoutes(group *gin.RouterGroup, canvasHTTP canvashandler.Handler, requireWritable func(string) error) {
	writable := group.Group("", middleware.StorageReadOnly(requireWritable))
	writable.GET("/canvas-projects", gin.WrapF(canvasHTTP.ListCanvasProjects))
	writable.GET("/canvas-projects/:id", func(c *gin.Context) {
		canvasHTTP.GetCanvasProject(c.Writer, c.Request, c.Param("id"))
	})
	writable.GET("/canvas-projects/:id/sync-status", func(c *gin.Context) {
		canvasHTTP.CanvasProjectSyncStatus(c.Writer, c.Request, c.Param("id"))
	})
	writable.GET("/canvas-projects/:id/realtime", func(c *gin.Context) {
		canvasHTTP.CanvasProjectRealtime(c.Writer, c.Request, c.Param("id"))
	})
	// 存储只读期间仍允许续期/释放租约。
	group.POST("/canvas-projects/:id/edit-lease", func(c *gin.Context) {
		canvasHTTP.ChangeCanvasEditLease(c.Writer, c.Request, c.Param("id"))
	})
	writable.PATCH("/canvas-projects/:id/operations", func(c *gin.Context) {
		canvasHTTP.ApplyCanvasOperations(c.Writer, c.Request, c.Param("id"))
	})
	writable.PATCH("/canvas-projects/:id", func(c *gin.Context) {
		canvasHTTP.RenameCanvasProject(c.Writer, c.Request, c.Param("id"))
	})
	writable.GET("/canvas-projects/:id/versions", func(c *gin.Context) {
		canvasHTTP.ListCanvasVersions(c.Writer, c.Request, c.Param("id"))
	})
	writable.POST("/canvas-projects/:id/versions", func(c *gin.Context) {
		canvasHTTP.CreateCanvasVersion(c.Writer, c.Request, c.Param("id"))
	})
	writable.DELETE("/canvas-projects/:id/versions/:versionId", func(c *gin.Context) {
		canvasHTTP.DeleteCanvasVersion(c.Writer, c.Request, c.Param("id"), c.Param("versionId"))
	})
	writable.GET("/canvas-projects/:id/history", func(c *gin.Context) {
		canvasHTTP.ListCanvasHistory(c.Writer, c.Request, c.Param("id"))
	})
	writable.GET("/canvas-projects/:id/history/:snapshotId", func(c *gin.Context) {
		canvasHTTP.GetCanvasHistorySnapshot(c.Writer, c.Request, c.Param("id"), c.Param("snapshotId"))
	})
	writable.POST("/canvas-projects/:id/history/:snapshotId/restore", func(c *gin.Context) {
		canvasHTTP.RestoreCanvasHistory(c.Writer, c.Request, c.Param("id"), c.Param("snapshotId"))
	})
	writable.POST("/canvas-projects/:id/duplicate", func(c *gin.Context) {
		canvasHTTP.DuplicateCanvasProject(c.Writer, c.Request, c.Param("id"))
	})
	writable.GET("/canvas-projects/:id/share", func(c *gin.Context) {
		canvasHTTP.GetCanvasShare(c.Writer, c.Request, c.Param("id"))
	})
	writable.POST("/canvas-projects/:id/share", func(c *gin.Context) {
		canvasHTTP.CreateCanvasShare(c.Writer, c.Request, c.Param("id"))
	})
	group.DELETE("/canvas-projects/:id/share", func(c *gin.Context) {
		canvasHTTP.DeleteCanvasShare(c.Writer, c.Request, c.Param("id"))
	})
	group.DELETE("/canvas-projects/:id", func(c *gin.Context) {
		canvasHTTP.DeleteCanvasProject(c.Writer, c.Request, c.Param("id"))
	})
	group.POST("/canvas-projects/delete", gin.WrapF(canvasHTTP.DeleteUserCanvasProjects))
}
