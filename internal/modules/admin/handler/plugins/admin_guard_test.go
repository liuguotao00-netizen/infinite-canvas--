package plugins

import (
	"context"
	"encoding/json"
	adminapp "mfncanvas/internal/modules/admin/application"
	"mfncanvas/internal/shared/protocol"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestAdminOnlyPluginRoutesSeparateUnauthenticatedFromForbidden(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		name   string
		user   AuthUser
		loaded bool
		want   int
	}{
		{"未登录", AuthUser{}, false, http.StatusUnauthorized},
		{"非管理员", AuthUser{ID: "u1", Role: "user"}, true, http.StatusForbidden},
	}
	for _, tc := range cases {
		endpoints := Endpoints{UserFromContext: func(context.Context) (AuthUser, bool) { return tc.user, tc.loaded }}
		for name, handler := range map[string]gin.HandlerFunc{"install": endpoints.pluginInstallGin, "uninstall": endpoints.pluginUninstallGin} {
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
			handler(c)
			if recorder.Code != tc.want {
				t.Fatalf("%s/%s status=%d want %d", tc.name, name, recorder.Code, tc.want)
			}
		}
	}
}

func TestEagleAddItemAllowsPayloadAboveDefault1MiBLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	endpoints := Endpoints{
		UserFromContext: func(context.Context) (AuthUser, bool) {
			return AuthUser{ID: "u1", Role: "user"}, true
		},
		PluginRoutesUseCases: PluginRoutesUseCases{
			RequirePluginForUser: func(userID, pluginID string) error { return nil },
		},
	}
	// 构造 >1 MiB（1.5 MiB）但 <32 MiB 的非法协议 JSON 载荷，验证不再在 1 MiB 处触发 MaxBytesError，
	// 而是成功完成 JSON 解码并进入业务逻辑校验（提示只接受图片/视频/音频数据）。
	payload := `{"url":"http://not-data-url","name":"demo","annotation":"` + strings.Repeat("a", (1<<20)+(512<<10)) + `"}`
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/plugins/eagle/items", strings.NewReader(payload))
	c.Request.Header.Set("Content-Type", "application/json")
	endpoints.eagleAddItemGin(c)

	body := recorder.Body.String()
	if strings.Contains(body, "超过大小限制") {
		t.Fatalf("eagleAddItemGin must not be capped by 1 MiB DecodeJSON default, got body=%s", body)
	}
	if !strings.Contains(body, "写入 Eagle 只接受图片") {
		t.Fatalf("expected business validation after >1MiB JSON decode, got status=%d body=%s", recorder.Code, body)
	}
}

func TestPluginCatalogFiltersAdminOnlyItemsForRegularUsers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	allItems := []adminapp.PluginProviderCatalogItem{
		{
			ID:                "internal-admin-proto",
			Name:              "内部系统渠道协议",
			Scopes:            []protocol.Surface{protocol.SurfaceAdminSystemChannel},
			Enabled:           true,
			UnavailableReason: "",
			Releases:          []adminapp.ProviderReleaseOption{{Create: "POST /internal"}},
		},
		{
			ID:                "mixed-proto",
			Name:              "双端协议",
			Scopes:            []protocol.Surface{protocol.SurfaceAdminSystemChannel, protocol.SurfaceCanvas},
			Enabled:           true,
			UnavailableReason: "secret-internal-reason",
			Releases:          []adminapp.ProviderReleaseOption{{Create: "POST /mixed"}},
		},
		{
			ID:                "disabled-canvas-proto",
			Name:              "已停用画布协议",
			Scopes:            []protocol.Surface{protocol.SurfaceCanvas},
			Enabled:           false,
			UnavailableReason: "disabled",
		},
	}

	makeEndpoints := func(user AuthUser, loggedIn bool) Endpoints {
		return Endpoints{
			UserFromContext: func(context.Context) (AuthUser, bool) { return user, loggedIn },
			PluginRoutesUseCases: PluginRoutesUseCases{
				PluginProviderCatalog: func(scope, capability string, includeUnavailable bool) []adminapp.PluginProviderCatalogItem {
					var out []adminapp.PluginProviderCatalogItem
					for _, item := range allItems {
						if !includeUnavailable && !item.Enabled {
							continue
						}
						if scope != "" {
							matched := false
							for _, s := range item.Scopes {
								if string(s) == scope {
									matched = true
									break
								}
							}
							if !matched {
								continue
							}
						}
						out = append(out, item)
					}
					return out
				},
			},
		}
	}

	decodeProviders := func(t *testing.T, rec *httptest.ResponseRecorder) []adminapp.PluginProviderCatalogItem {
		t.Helper()
		var resp struct {
			Data struct {
				Providers []adminapp.PluginProviderCatalogItem `json:"providers"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode body=%s err=%v", rec.Body.String(), err)
		}
		return resp.Data.Providers
	}

	// 1. 普通用户显式请求 scope=admin.system-channel：必须返回空列表。
	userEP := makeEndpoints(AuthUser{ID: "u1", Role: "user"}, true)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/plugins/catalog?scope=admin.system-channel", nil)
	userEP.pluginCatalogGin(c)
	if rec.Code != http.StatusOK || len(decodeProviders(t, rec)) != 0 {
		t.Fatalf("regular user requesting admin.system-channel must get empty list, status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 2. 普通用户不传 scope：绝不返回仅 admin.system-channel 项、停用项、Releases 或 admin scope 标签。
	rec = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/plugins/catalog", nil)
	userEP.pluginCatalogGin(c)
	got := decodeProviders(t, rec)
	if len(got) != 1 || got[0].ID != "mixed-proto" {
		t.Fatalf("expected only enabled user-visible item, got %+v", got)
	}
	if len(got[0].Releases) != 0 || got[0].UnavailableReason != "" {
		t.Fatalf("user catalog item leaked admin metadata: %+v", got[0])
	}
	for _, s := range got[0].Scopes {
		if s == protocol.SurfaceAdminSystemChannel {
			t.Fatalf("admin.system-channel scope must be stripped for regular user: %+v", got[0].Scopes)
		}
	}

	// 3. 管理员访问默认目录：正常包含 admin.system-channel 协议。
	adminEP := makeEndpoints(AuthUser{ID: "a1", Role: "admin"}, true)
	rec = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/plugins/catalog", nil)
	adminEP.pluginCatalogGin(c)
	adminGot := decodeProviders(t, rec)
	if len(adminGot) != 2 {
		t.Fatalf("admin catalog should retain admin.system-channel items, got %+v", adminGot)
	}
}
