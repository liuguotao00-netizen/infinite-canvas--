package handler

import (
	"encoding/json"
	"net/http"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/service"
)

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	DeviceID string `json:"deviceId"`
}

type saveUserRequest struct {
	ID                 string           `json:"id"`
	Username           string           `json:"username"`
	Password           string           `json:"password"`
	Phone              string           `json:"phone"`
	Role               model.UserRole   `json:"role"`
	Status             model.UserStatus `json:"status"`
	AllowCustomChannel bool             `json:"allowCustomChannel"`
	UserGroup          string           `json:"userGroup"`
}

func Register(w http.ResponseWriter, r *http.Request) {
	var request registerAccountRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	if request.Password != request.ConfirmPassword {
		Fail(w, "两次输入的密码不一致")
		return
	}
	meta := requestMeta(r)
	meta.DeviceID = strings.TrimSpace(firstNonEmpty(request.DeviceID, meta.DeviceID))
	session, err := service.RegisterAccount(request.Username, request.Password, request.Phone, request.Code, strings.TrimSpace(request.SmsTicket), request.Agreed, meta)
	if err != nil {
		FailError(w, err)
		return
	}
	OKAuthSession(w, r, session)
}

func Login(w http.ResponseWriter, r *http.Request) {
	var request loginRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	meta := requestMeta(r)
	meta.DeviceID = strings.TrimSpace(firstNonEmpty(request.DeviceID, meta.DeviceID))
	session, err := service.LoginByPassword(request.Username, request.Password, meta)
	if err != nil {
		FailError(w, err)
		return
	}
	OKAuthSession(w, r, session)
}

func AdminLogin(w http.ResponseWriter, r *http.Request) {
	var request loginRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	meta := requestMeta(r)
	session, err := service.LoginByPassword(request.Username, request.Password, meta)
	if err != nil {
		FailError(w, err)
		return
	}
	if session.User.Role != model.UserRoleAdmin {
		Fail(w, "需要管理员权限")
		return
	}
	OKAuthSession(w, r, session)
}

func CurrentUser(w http.ResponseWriter, r *http.Request) {
	if user, ok := service.UserFromContext(r.Context()); ok && strings.TrimSpace(user.ID) != "" && user.Role != model.UserRoleGuest {
		SyncAccessTokenCookieFromBearer(w, r)
		OK(w, user)
		return
	}
	OK(w, service.GuestUser())
}

func AdminUsers(w http.ResponseWriter, r *http.Request) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	result, err := service.ListAdminUsers(actor, parseQuery(r), r.URL.Query().Get("role"), r.URL.Query().Get("group"))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminSaveUser(w http.ResponseWriter, r *http.Request) {
	var request saveUserRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	user, err := service.SaveUser(model.User{
		ID:                 request.ID,
		Username:           request.Username,
		Phone:              request.Phone,
		Role:               request.Role,
		Status:             request.Status,
		AllowCustomChannel: request.AllowCustomChannel,
		UserGroup:          request.UserGroup,
	}, request.Password)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, user)
}

func AdminCreditLogs(w http.ResponseWriter, r *http.Request) {
	logs, err := service.ListAdminWalletLedger(parseQuery(r))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, logs)
}

func AdminDeleteUser(w http.ResponseWriter, r *http.Request, id string) {
	if err := service.DeleteUser(id); err != nil {
		FailError(w, err)
		return
	}
	OK(w, true)
}

func AdminRevokeUserSessions(w http.ResponseWriter, r *http.Request, id string) {
	if err := service.RevokeUserSessions(id, ""); err != nil {
		FailError(w, err)
		return
	}
	OK(w, true)
}
