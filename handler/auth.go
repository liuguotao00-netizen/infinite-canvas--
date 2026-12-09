package handler

import (
	"encoding/json"
	"net/http"
	"strings"

	"mfncanvas/model"
	"mfncanvas/service"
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

type adjustUserCreditsRequest struct {
	Credits float64 `json:"credits"`
}

func Register(w http.ResponseWriter, r *http.Request) {
	var request registerAccountRequest
	_ = json.NewDecoder(r.Body).Decode(&request)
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
	OK(w, session)
}

func Login(w http.ResponseWriter, r *http.Request) {
	var request loginRequest
	_ = json.NewDecoder(r.Body).Decode(&request)
	meta := requestMeta(r)
	meta.DeviceID = strings.TrimSpace(firstNonEmpty(request.DeviceID, meta.DeviceID))
	session, err := service.LoginByPassword(request.Username, request.Password, meta)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, session)
}

func AdminLogin(w http.ResponseWriter, r *http.Request) {
	var request loginRequest
	_ = json.NewDecoder(r.Body).Decode(&request)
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
	OK(w, session)
}

func CurrentUser(w http.ResponseWriter, r *http.Request) {
	if user, ok := service.UserFromContext(r.Context()); ok {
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
	_ = json.NewDecoder(r.Body).Decode(&request)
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

func AdminAdjustUserCredits(w http.ResponseWriter, r *http.Request, id string) {
	var request adjustUserCreditsRequest
	_ = json.NewDecoder(r.Body).Decode(&request)
	user, err := service.AdjustUserCredits(id, request.Credits)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, user)
}

func AdminCreditLogs(w http.ResponseWriter, r *http.Request) {
	logs, err := service.ListCreditLogs(parseQuery(r))
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, logs)
}

func AdminSaveCreditLog(w http.ResponseWriter, r *http.Request) {
	var log model.CreditLog
	_ = json.NewDecoder(r.Body).Decode(&log)
	result, err := service.SaveCreditLog(log)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func AdminDeleteCreditLog(w http.ResponseWriter, r *http.Request, id string) {
	if err := service.DeleteCreditLog(id); err != nil {
		FailError(w, err)
		return
	}
	OK(w, true)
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