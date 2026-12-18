package handler

import (
	"encoding/json"
	"net/http"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/service"
)

type setupPasswordBody struct {
	Password        string `json:"password"`
	ConfirmPassword string `json:"confirmPassword"`
	CurrentPassword string `json:"currentPassword"`
}

type bindPhoneBody struct {
	NewPhone string `json:"newPhone"`
	NewCode  string `json:"newCode"`
	OldCode  string `json:"oldCode"`
}

type deleteAccountBody struct {
	Code string `json:"code"`
}

type sendBoundSmsBody struct {
	Scene       string `json:"scene"`
	CaptchaID   string `json:"captchaId"`
	CaptchaCode string `json:"captchaCode"`
	DeviceID    string `json:"deviceId"`
}

func AuthSendBoundSms(w http.ResponseWriter, r *http.Request) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录")
		return
	}
	var body sendBoundSmsBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	meta := requestMeta(r)
	meta.DeviceID = strings.TrimSpace(firstNonEmpty(body.DeviceID, meta.DeviceID))
	scene := model.VerificationScene(strings.TrimSpace(body.Scene))
	requestID, retryAfter, err := service.SendSmsCodeToBoundUser(user.ID, scene, body.CaptchaID, body.CaptchaCode, meta)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, smsSendResponse{RequestID: requestID, RetryAfterSeconds: retryAfter})
}

func AuthSetupPassword(w http.ResponseWriter, r *http.Request) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录")
		return
	}
	var body setupPasswordBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	if body.Password != body.ConfirmPassword {
		Fail(w, "两次输入的密码不一致")
		return
	}
	token := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	sessionID, _ := service.SessionIDFromToken(token)
	if err := service.SetupPassword(user.ID, body.Password, body.CurrentPassword, sessionID); err != nil {
		FailError(w, err)
		return
	}
	OK(w, true)
}

func AuthBindPhone(w http.ResponseWriter, r *http.Request) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录")
		return
	}
	var body bindPhoneBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	if err := service.BindPhone(user.ID, body.NewPhone, body.NewCode, body.OldCode); err != nil {
		FailError(w, err)
		return
	}
	OK(w, true)
}

func AuthDeleteAccount(w http.ResponseWriter, r *http.Request) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录")
		return
	}
	var body deleteAccountBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	if err := service.DeleteAccount(user.ID, body.Code); err != nil {
		FailError(w, err)
		return
	}
	OK(w, true)
}

func AuthSessions(w http.ResponseWriter, r *http.Request) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录")
		return
	}
	token := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	sessionID, _ := service.SessionIDFromToken(token)
	sessions, err := service.ListSessions(user.ID, sessionID)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, sessions)
}

func AuthRevokeSession(w http.ResponseWriter, r *http.Request, sessionID string) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录")
		return
	}
	if err := service.RevokeSession(user.ID, sessionID); err != nil {
		FailError(w, err)
		return
	}
	OK(w, true)
}

func AuthRevokeOtherSessions(w http.ResponseWriter, r *http.Request) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		Fail(w, "未登录")
		return
	}
	token := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	sessionID, _ := service.SessionIDFromToken(token)
	if err := service.RevokeUserSessions(user.ID, sessionID); err != nil {
		FailError(w, err)
		return
	}
	OK(w, true)
}
