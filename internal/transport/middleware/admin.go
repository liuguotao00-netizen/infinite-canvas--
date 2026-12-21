package middleware

import (
	"context"

	"mfncanvas/internal/modules/auth/sessionhttp"
	userssvc "mfncanvas/internal/modules/users/service"

	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/httpx"
	"mfncanvas/internal/platform/kernel"
	"net/http"

	"github.com/gin-gonic/gin"

	"mfncanvas/internal/shared/workspace"
)

type CurrentUser func(context.Context, string) (usersdto.AuthUser, bool)

// AdminAuth 先按严格规则解析 Bearer/Cookie，再校验会话有效与管理员角色。
func AdminAuth(lookup CurrentUser, c *gin.Context) {
	user, err := authenticateRequest(lookup, c.Request)
	if err != nil {
		c.Abort()
		httpx.FailError(c.Writer, err)
		return
	}
	if user.ID == "" {
		c.Abort()
		httpx.FailError(c.Writer, sessionhttp.UnauthorizedTokenError())
		return
	}
	if user.Role != usersdto.UserRoleAdmin {
		c.Abort()
		err := kernel.Forbidden("权限不足")
		err.Reason = kernel.ReasonForbidden
		httpx.FailError(c.Writer, err)
		return
	}
	c.Request = c.Request.WithContext(workspace.WithUserID(userssvc.WithUser(c.Request.Context(), user), user.ID))
	c.Next()
}

func UserAuth(lookup CurrentUser, c *gin.Context) {
	user, err := authenticateRequest(lookup, c.Request)
	if err != nil {
		c.Abort()
		httpx.FailError(c.Writer, err)
		return
	}
	if user.ID == "" || user.Role == usersdto.UserRoleGuest {
		c.Abort()
		httpx.FailError(c.Writer, sessionhttp.UnauthorizedTokenError())
		return
	}
	c.Request = c.Request.WithContext(workspace.WithUserID(userssvc.WithUser(c.Request.Context(), user), user.ID))
	c.Next()
}

// OptionalAuth 仅用于公开只读端点：缺失凭据按游客放行，但带了非法 Bearer 同样返回 401，不静默降级。
func OptionalAuth(lookup CurrentUser, c *gin.Context) {
	user, err := authenticateRequest(lookup, c.Request)
	if err != nil {
		c.Abort()
		httpx.FailError(c.Writer, err)
		return
	}
	if user.ID != "" {
		c.Request = c.Request.WithContext(workspace.WithUserID(userssvc.WithUser(c.Request.Context(), user), user.ID))
	}
	c.Next()
}

func NotFoundJSON(c *gin.Context) {
	httpx.FailWithStatus(c.Writer, http.StatusNotFound, "接口不存在")
}

func authenticateRequest(lookup CurrentUser, r *http.Request) (usersdto.AuthUser, error) {
	token, _, err := sessionhttp.ParseRequestToken(r)
	if err != nil {
		return usersdto.AuthUser{}, err
	}
	if token == "" {
		return usersdto.AuthUser{}, nil
	}
	user, ok := lookup(r.Context(), token)
	if !ok {
		return usersdto.AuthUser{}, sessionhttp.UnauthorizedTokenError()
	}
	return user, nil
}
