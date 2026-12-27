package plugins

import (
	"io"
	adminapp "mfncanvas/internal/modules/admin/application"
	adminservice "mfncanvas/internal/modules/admin/service"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/modules/users/service/eagle"
	"mfncanvas/internal/platform/httpx"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/protocol"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

func (endpoints Endpoints) RegisterPluginRoutes(api *gin.RouterGroup) {
	api.GET("/plugins/status", endpoints.pluginStatusGin)
	plugins := api.Group("/plugins", endpoints.pluginCenterMiddleware())
	plugins.GET("", endpoints.pluginListGin)
	plugins.GET("/catalog", endpoints.pluginCatalogGin)
	plugins.POST("", endpoints.pluginInstallGin)
	endpoints.registerEaglePluginRoutes(plugins)
	plugins.GET("/:id/package", endpoints.pluginPackageGin)
	plugins.PUT("/:id/activation", endpoints.pluginActivationGin)
	plugins.DELETE("/:id", endpoints.pluginUninstallGin)
}

func (endpoints Endpoints) registerEaglePluginRoutes(plugins *gin.RouterGroup) {
	plugins.GET("/eagle/library", endpoints.eagleLibraryGin)
	plugins.GET("/eagle/items", endpoints.eagleItemsGin)
	plugins.GET("/eagle/items/:itemId/file", endpoints.eagleItemFileGin)
	plugins.GET("/eagle/items/:itemId/thumbnail", endpoints.eagleItemThumbnailGin)
	plugins.POST("/eagle/items", endpoints.eagleAddItemGin)
	plugins.POST("/eagle/folders", endpoints.eagleCreateFolderGin)
}

func (endpoints Endpoints) requireEaglePlugin(c *gin.Context) (AuthUser, bool) {
	user, ok := endpoints.UserFromContext(c.Request.Context())
	if !ok {
		httpx.FailWithStatus(c.Writer, http.StatusUnauthorized, "未登录或权限不足")
		return AuthUser{}, false
	}
	if err := endpoints.PluginRoutesUseCases.RequirePluginForUser(user.ID, adminservice.PluginEagleAssetConnector); err != nil {
		httpx.FailError(c.Writer, err)
		return AuthUser{}, false
	}
	return user, true
}

func (endpoints Endpoints) eagleLibraryGin(c *gin.Context) {
	if _, ok := endpoints.requireEaglePlugin(c); !ok {
		return
	}
	library, err := eagle.GetEagleLibrary(c.Request.Context(), c.Query("baseUrl"))
	if err != nil {
		httpx.FailError(c.Writer, err)
		return
	}
	library.LibraryPath = ""
	httpx.OK(c.Writer, eagleLibraryResponse{Library: library})
}

func (endpoints Endpoints) eagleItemsGin(c *gin.Context) {
	if _, ok := endpoints.requireEaglePlugin(c); !ok {
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "60"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	items, err := eagle.EagleItems(c.Request.Context(), c.Query("baseUrl"), eagle.EagleItemQuery{FolderID: c.Query("folderId"), Keyword: c.Query("keyword"), Limit: limit, Offset: offset})
	if err != nil {
		httpx.FailError(c.Writer, err)
		return
	}
	httpx.OK(c.Writer, eagleItemsResponse{Items: items})
}

func (endpoints Endpoints) eagleItemFileGin(c *gin.Context) {
	if _, ok := endpoints.requireEaglePlugin(c); !ok {
		return
	}
	file, err := eagle.OpenEagleItemFile(c.Request.Context(), c.Query("baseUrl"), c.Param("itemId"))
	if err != nil {
		httpx.FailError(c.Writer, err)
		return
	}
	defer file.Body.Close()
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": file.Name})
	if disposition == "" {
		disposition = "attachment"
	}
	c.Header("Content-Disposition", disposition)
	c.DataFromReader(http.StatusOK, file.Size, file.MimeType, file.Body, nil)
}

func (endpoints Endpoints) eagleItemThumbnailGin(c *gin.Context) {
	if _, ok := endpoints.requireEaglePlugin(c); !ok {
		return
	}
	file, err := eagle.OpenEagleItemThumbnail(c.Request.Context(), c.Query("baseUrl"), c.Param("itemId"))
	if err != nil {
		httpx.FailError(c.Writer, err)
		return
	}
	defer file.Body.Close()
	c.Header("Cache-Control", "private, max-age=60")
	c.Header("X-Content-Type-Options", "nosniff")
	c.DataFromReader(http.StatusOK, file.Size, file.MimeType, file.Body, nil)
}

const maxEagleAddItemBodyBytes int64 = 32 << 20

func (endpoints Endpoints) eagleAddItemGin(c *gin.Context) {
	if _, ok := endpoints.requireEaglePlugin(c); !ok {
		return
	}
	var request eagle.EagleAddItemRequest
	if err := httpx.DecodeJSONWithLimit(c.Writer, c.Request, &request, maxEagleAddItemBodyBytes); err != nil {
		return
	}
	item, err := eagle.AddEagleItem(c.Request.Context(), c.Query("baseUrl"), request)
	if err != nil {
		httpx.FailError(c.Writer, err)
		return
	}
	httpx.OK(c.Writer, eagleItemResponse{Item: item})
}

func (endpoints Endpoints) eagleCreateFolderGin(c *gin.Context) {
	if _, ok := endpoints.requireEaglePlugin(c); !ok {
		return
	}
	var request struct {
		Name     string `json:"name"`
		ParentID string `json:"parentId"`
	}
	if err := httpx.DecodeJSONWithLimit(c.Writer, c.Request, &request, 16<<10); err != nil {
		return
	}
	if err := eagle.CreateEagleFolder(c.Request.Context(), c.Query("baseUrl"), request.Name, request.ParentID); err != nil {
		httpx.FailError(c.Writer, err)
		return
	}
	httpx.OK(c.Writer, createdResponse{Created: true})
}

func (endpoints Endpoints) RegisterRequestProtocolAdminRoutes(admin *gin.RouterGroup) {
	admin.GET("/request-protocols", endpoints.adminRequestProtocolsGin)
	admin.POST("/request-protocols/check", endpoints.adminRequestProtocolCheckGin)
	admin.POST("/request-protocols", endpoints.adminRequestProtocolPublishGin)
}

func (endpoints Endpoints) pluginCenterMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		user, ok := endpoints.UserFromContext(c.Request.Context())
		if !ok {
			httpx.FailWithStatus(c.Writer, http.StatusUnauthorized, "未登录或权限不足")
			c.Abort()
			return
		}
		if err := endpoints.PluginRoutesUseCases.RequirePluginCenterAccess(user.Actor()); err != nil {
			httpx.FailError(c.Writer, err)
			c.Abort()
			return
		}
		c.Next()
	}
}

func (endpoints Endpoints) pluginStatusGin(c *gin.Context) {
	user, ok := endpoints.UserFromContext(c.Request.Context())
	if !ok {
		httpx.FailWithStatus(c.Writer, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	states, err := endpoints.PluginRoutesUseCases.PluginStatesForUser(user.Actor())
	if err != nil {
		httpx.FailError(c.Writer, err)
		return
	}
	statuses, err := endpoints.PluginRoutesUseCases.WorkflowPluginStatusesForUser(user.ID)
	if err != nil {
		httpx.FailError(c.Writer, err)
		return
	}
	httpx.OK(c.Writer, pluginStatusesResponse{Statuses: statuses, States: states})
}

func (endpoints Endpoints) pluginListGin(c *gin.Context) {
	user, ok := endpoints.UserFromContext(c.Request.Context())
	if !ok {
		httpx.FailWithStatus(c.Writer, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	plugins, err := endpoints.PluginRoutesUseCases.PluginsForUser(user.Actor())
	if err != nil {
		httpx.FailError(c.Writer, err)
		return
	}
	states, err := endpoints.PluginRoutesUseCases.PluginStatesForUser(user.Actor())
	if err != nil {
		httpx.FailError(c.Writer, err)
		return
	}
	httpx.OK(c.Writer, pluginsResponse{Plugins: plugins, States: states})
}

func (endpoints Endpoints) pluginCatalogGin(c *gin.Context) {
	user, ok := endpoints.UserFromContext(c.Request.Context())
	if !ok {
		httpx.FailWithStatus(c.Writer, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	capability := strings.TrimSpace(c.Query("capability"))
	if user.Role == "admin" {
		scope := strings.TrimSpace(c.DefaultQuery("scope", string(protocol.SurfaceAdminSystemChannel)))
		// 影策同构：管理端 system-channel 目录需含不可用项，由前端再筛 enabled。
		includeUnavailable := scope == string(protocol.SurfaceAdminSystemChannel)
		httpx.OK(c.Writer, pluginProvidersResponse{Providers: endpoints.PluginRoutesUseCases.PluginProviderCatalog(scope, capability, includeUnavailable)})
		return
	}
	scope := strings.TrimSpace(c.Query("scope"))
	if scope == string(protocol.SurfaceAdminSystemChannel) {
		httpx.OK(c.Writer, pluginProvidersResponse{Providers: []adminapp.PluginProviderCatalogItem{}})
		return
	}
	providers := endpoints.PluginRoutesUseCases.PluginProviderCatalog(scope, capability, false)
	httpx.OK(c.Writer, pluginProvidersResponse{Providers: adminapp.FilterUserPluginProviderCatalog(providers)})
}

func (endpoints Endpoints) pluginInstallGin(c *gin.Context) {
	user, ok := endpoints.requireAdminUser(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, protocol.PluginPackageMaxBytes)
	var data []byte
	var err error
	fileName := ""
	if strings.HasPrefix(strings.ToLower(c.GetHeader("Content-Type")), "multipart/form-data") {
		file, header, fileErr := c.Request.FormFile("file")
		if fileErr != nil {
			httpx.Fail(c.Writer, "缺少插件文件")
			return
		}
		defer file.Close()
		fileName = header.Filename
		data, err = io.ReadAll(io.LimitReader(file, protocol.PluginPackageMaxBytes+1))
	} else {
		data, err = io.ReadAll(io.LimitReader(c.Request.Body, protocol.PluginPackageMaxBytes+1))
	}
	if err != nil || len(data) > protocol.PluginPackageMaxBytes {
		httpx.Fail(c.Writer, "插件包读取失败或超过大小限制")
		return
	}
	plugin, err := endpoints.PluginRoutesUseCases.InstallPluginForAdmin(user.Actor(), data, fileName)
	if err != nil {
		httpx.FailError(c.Writer, err)
		return
	}
	httpx.OK(c.Writer, pluginResponse{Plugin: plugin})
}

func (endpoints Endpoints) pluginPackageGin(c *gin.Context) {
	user, ok := endpoints.UserFromContext(c.Request.Context())
	if !ok {
		httpx.FailWithStatus(c.Writer, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	id := c.Param("id")
	visible, err := endpoints.PluginRoutesUseCases.PluginsForUser(user.Actor())
	if err != nil {
		httpx.FailError(c.Writer, err)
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
		httpx.FailError(c.Writer, kernel.Forbidden("无权访问该插件包"))
		return
	}
	data, fileName, err := endpoints.PluginRoutesUseCases.PluginPackage(id)
	if err != nil {
		httpx.FailError(c.Writer, err)
		return
	}
	if fileName == "" {
		fileName = id + ".yingce-plugin"
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("Content-Disposition", "attachment; filename=\""+strings.ReplaceAll(fileName, "\"", "")+"\"")
	c.Header("Content-Type", "application/zip")
	c.Header("Content-Length", strconv.Itoa(len(data)))
	c.Writer.WriteHeader(http.StatusOK)
	_, _ = c.Writer.Write(data)
}

func (endpoints Endpoints) pluginActivationGin(c *gin.Context) {
	user, ok := endpoints.UserFromContext(c.Request.Context())
	if !ok {
		httpx.FailWithStatus(c.Writer, http.StatusUnauthorized, "未登录或权限不足")
		return
	}
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := httpx.DecodeJSON(c.Writer, c.Request, &body); err != nil {
		return
	}
	state, err := endpoints.PluginRoutesUseCases.SetUserPluginEnabled(user.Actor(), c.Param("id"), body.Enabled)
	if err != nil {
		httpx.FailError(c.Writer, err)
		return
	}
	httpx.OK(c.Writer, pluginStateResponse{State: state})
}

func (endpoints Endpoints) pluginUninstallGin(c *gin.Context) {
	user, ok := endpoints.requireAdminUser(c)
	if !ok {
		return
	}
	if err := endpoints.PluginRoutesUseCases.UninstallPluginForAdmin(user.Actor(), c.Param("id")); err != nil {
		httpx.FailError(c.Writer, err)
		return
	}
	httpx.OK(c.Writer, deletedResponse{Deleted: true})
}

func (endpoints Endpoints) adminRequestProtocolsGin(c *gin.Context) {
	user, _ := endpoints.UserFromContext(c.Request.Context())
	items, err := endpoints.PluginRoutesUseCases.AdminRequestProtocols(user.Actor())
	if err != nil {
		httpx.FailError(c.Writer, err)
		return
	}
	httpx.OK(c.Writer, requestProtocolsResponse{Protocols: items})
}

func (endpoints Endpoints) adminRequestProtocolCheckGin(c *gin.Context) {
	user, _ := endpoints.UserFromContext(c.Request.Context())
	var request channelssvc.RequestProtocolCheck
	if err := httpx.DecodeJSONWithLimit(c.Writer, c.Request, &request, 3*protocol.PluginManifestMaxBytes); err != nil {
		return
	}
	result, err := endpoints.PluginRoutesUseCases.AdminCheckRequestProtocol(c.Request.Context(), user.Actor(), request)
	if err != nil {
		httpx.FailError(c.Writer, err)
		return
	}
	httpx.OK(c.Writer, result)
}

func (endpoints Endpoints) adminRequestProtocolPublishGin(c *gin.Context) {
	user, _ := endpoints.UserFromContext(c.Request.Context())
	var request channelssvc.PublishRequestProtocolRequest
	if err := httpx.DecodeJSONWithLimit(c.Writer, c.Request, &request, 3*protocol.PluginManifestMaxBytes); err != nil {
		return
	}
	result, err := endpoints.PluginRoutesUseCases.AdminPublishRequestProtocol(c.Request.Context(), user.Actor(), request)
	if err != nil {
		httpx.FailError(c.Writer, err)
		return
	}
	httpx.OK(c.Writer, requestProtocolResponse{Protocol: result})
}

// requireAdminUser 区分未登录（401）与已登录但非管理员（403），失败时已写响应。
func (endpoints Endpoints) requireAdminUser(c *gin.Context) (AuthUser, bool) {
	user, ok := endpoints.UserFromContext(c.Request.Context())
	if !ok {
		httpx.FailWithStatus(c.Writer, http.StatusUnauthorized, "未登录")
		return AuthUser{}, false
	}
	if user.Role != "admin" {
		httpx.FailWithStatus(c.Writer, http.StatusForbidden, "权限不足")
		return AuthUser{}, false
	}
	return user, true
}
