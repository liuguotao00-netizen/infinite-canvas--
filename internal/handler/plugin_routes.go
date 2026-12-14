package handler

import (
	"io"
	"net/http"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/protocol"
	"mfncanvas/internal/service"

	"github.com/gin-gonic/gin"
)

func RegisterPluginRoutes(api *gin.RouterGroup) {
	api.GET("/plugins/status", pluginStatusGin)
	plugins := api.Group("/plugins", pluginCenterMiddleware())
	plugins.GET("", pluginListGin)
	plugins.GET("/catalog", pluginCatalogGin)
	plugins.POST("", pluginInstallGin)
	plugins.GET("/:id/package", pluginPackageGin)
	plugins.POST("/:id/enable", pluginToggleGin(true))
	plugins.POST("/:id/disable", pluginToggleGin(false))
	plugins.PUT("/:id/activation", pluginActivationGin)
	plugins.DELETE("/:id", pluginUninstallGin)
}

func RegisterRequestProtocolAdminRoutes(admin *gin.RouterGroup) {
	admin.GET("/request-protocols", adminRequestProtocolsGin)
	admin.POST("/request-protocols/check", adminRequestProtocolCheckGin)
	admin.POST("/request-protocols", adminRequestProtocolPublishGin)
}

func pluginCenterMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		user, ok := service.UserFromContext(c.Request.Context())
		if !ok {
			FailWithStatus(c.Writer, http.StatusUnauthorized, "未登录或权限不足")
			c.Abort()
			return
		}
		if err := service.RequirePluginCenterAccess(user); err != nil {
			FailError(c.Writer, err)
			c.Abort()
			return
		}
		c.Next()
	}
}

func pluginStatusGin(c *gin.Context) {
	user, ok := service.UserFromContext(c.Request.Context())
	if !ok {
		FailWithStatus(c.Writer, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	states, err := service.PluginStatesForUser(user)
	if err != nil {
		FailError(c.Writer, err)
		return
	}
	statuses, err := service.WorkflowPluginStatusesForUser(user.ID)
	if err != nil {
		FailError(c.Writer, err)
		return
	}
	OK(c.Writer, map[string]any{"statuses": statuses, "states": states})
}

func pluginListGin(c *gin.Context) {
	user, ok := service.UserFromContext(c.Request.Context())
	if !ok {
		FailWithStatus(c.Writer, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	plugins, err := service.PluginsForUser(user)
	if err != nil {
		FailError(c.Writer, err)
		return
	}
	states, err := service.PluginStatesForUser(user)
	if err != nil {
		FailError(c.Writer, err)
		return
	}
	OK(c.Writer, map[string]any{"plugins": plugins, "states": states})
}

func pluginCatalogGin(c *gin.Context) {
	scope := strings.TrimSpace(c.DefaultQuery("scope", "user.custom-channel"))
	capability := strings.TrimSpace(c.Query("capability"))
	// 影策同构：管理端 system-channel 目录需含不可用项，由前端再筛 enabled。
	includeUnavailable := scope == string(protocol.SurfaceAdminSystemChannel)
	OK(c.Writer, map[string]any{"providers": service.PluginProviderCatalog(scope, capability, includeUnavailable)})
}

func pluginInstallGin(c *gin.Context) {
	user, ok := service.UserFromContext(c.Request.Context())
	if !ok || user.Role != model.UserRoleAdmin {
		FailWithStatus(c.Writer, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, protocol.PluginPackageMaxBytes)
	var data []byte
	var err error
	fileName := ""
	if strings.HasPrefix(strings.ToLower(c.GetHeader("Content-Type")), "multipart/form-data") {
		file, header, fileErr := c.Request.FormFile("file")
		if fileErr != nil {
			Fail(c.Writer, "缺少插件文件")
			return
		}
		defer file.Close()
		fileName = header.Filename
		data, err = io.ReadAll(io.LimitReader(file, protocol.PluginPackageMaxBytes+1))
	} else {
		data, err = io.ReadAll(io.LimitReader(c.Request.Body, protocol.PluginPackageMaxBytes+1))
	}
	if err != nil || len(data) > protocol.PluginPackageMaxBytes {
		Fail(c.Writer, "插件包读取失败或超过大小限制")
		return
	}
	plugin, err := service.InstallPluginForAdmin(user, data, fileName)
	if err != nil {
		FailError(c.Writer, err)
		return
	}
	OK(c.Writer, map[string]any{"plugin": plugin})
}

func pluginPackageGin(c *gin.Context) {
	user, ok := service.UserFromContext(c.Request.Context())
	if !ok {
		FailWithStatus(c.Writer, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	id := c.Param("id")
	visible, err := service.PluginsForUser(user)
	if err != nil {
		FailError(c.Writer, err)
		return
	}
	allowed := false
	for _, plugin := range visible {
		if plugin.Manifest.ID == id {
			allowed = true
			break
		}
	}
	if !allowed {
		FailError(c.Writer, service.ForbiddenError("无权访问该插件包"))
		return
	}
	data, fileName, err := service.PluginPackage(id)
	if err != nil {
		FailError(c.Writer, err)
		return
	}
	if fileName == "" {
		fileName = id + ".yingce-plugin"
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("Content-Disposition", "attachment; filename=\""+strings.ReplaceAll(fileName, "\"", "")+"\"")
	c.Data(http.StatusOK, "application/zip", data)
}

func pluginToggleGin(enabled bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		user, ok := service.UserFromContext(c.Request.Context())
		if !ok || user.Role != model.UserRoleAdmin {
			FailWithStatus(c.Writer, http.StatusUnauthorized, "未登录或权限不足")
			return
		}
		state, err := service.AdminSetPluginPlatformAvailability(user, c.Param("id"), enabled)
		if err != nil {
			FailError(c.Writer, err)
			return
		}
		OK(c.Writer, map[string]any{"state": state})
	}
}

func pluginActivationGin(c *gin.Context) {
	user, ok := service.UserFromContext(c.Request.Context())
	if !ok {
		FailWithStatus(c.Writer, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		Fail(c.Writer, "请求体格式不正确")
		return
	}
	state, err := service.SetUserPluginEnabled(user, c.Param("id"), body.Enabled)
	if err != nil {
		FailError(c.Writer, err)
		return
	}
	OK(c.Writer, map[string]any{"state": state})
}

func pluginUninstallGin(c *gin.Context) {
	user, ok := service.UserFromContext(c.Request.Context())
	if !ok || user.Role != model.UserRoleAdmin {
		FailWithStatus(c.Writer, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	if err := service.UninstallPluginForAdmin(user, c.Param("id")); err != nil {
		FailError(c.Writer, err)
		return
	}
	OK(c.Writer, map[string]any{"deleted": true})
}

func adminRequestProtocolsGin(c *gin.Context) {
	user, _ := service.UserFromContext(c.Request.Context())
	items, err := service.AdminRequestProtocols(user)
	if err != nil {
		FailError(c.Writer, err)
		return
	}
	OK(c.Writer, map[string]any{"protocols": items})
}

func adminRequestProtocolCheckGin(c *gin.Context) {
	user, _ := service.UserFromContext(c.Request.Context())
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 3*protocol.PluginManifestMaxBytes)
	var request service.RequestProtocolCheck
	if err := c.ShouldBindJSON(&request); err != nil {
		Fail(c.Writer, "请求体格式不正确")
		return
	}
	result, err := service.AdminCheckRequestProtocol(c.Request.Context(), user, request)
	if err != nil {
		FailError(c.Writer, err)
		return
	}
	OK(c.Writer, result)
}

func adminRequestProtocolPublishGin(c *gin.Context) {
	user, _ := service.UserFromContext(c.Request.Context())
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 3*protocol.PluginManifestMaxBytes)
	var request service.PublishRequestProtocolRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		Fail(c.Writer, "请求体格式不正确")
		return
	}
	result, err := service.AdminPublishRequestProtocol(c.Request.Context(), user, request)
	if err != nil {
		FailError(c.Writer, err)
		return
	}
	OK(c.Writer, map[string]any{"protocol": result})
}