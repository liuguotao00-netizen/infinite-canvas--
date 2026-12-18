package handler

import (
	"encoding/json"
	"net/http"
	"strings"

	"mfncanvas/internal/middleware"
	"mfncanvas/internal/model"
	"mfncanvas/internal/service"
)

type sendSmsRequest struct {
	Phone       string `json:"phone"`
	Scene       string `json:"scene"`
	CaptchaID   string `json:"captchaId"`
	CaptchaCode string `json:"captchaCode"`
	DeviceID    string `json:"deviceId"`
}

type smsLoginRequest struct {
	Phone    string `json:"phone"`
	Code     string `json:"code"`
	DeviceID string `json:"deviceId"`
}

type registerAccountRequest struct {
	Username        string `json:"username"`
	Password        string `json:"password"`
	Phone           string `json:"phone"`
	Code            string `json:"code"`
	SmsTicket       string `json:"smsTicket"`
	Agreed          bool   `json:"agreed"`
	ConfirmPassword string `json:"confirmPassword"`
	DeviceID        string `json:"deviceId"`
}

type resetPasswordRequest struct {
	Phone           string `json:"phone"`
	Code            string `json:"code"`
	SmsTicket       string `json:"smsTicket"`
	NewPassword     string `json:"newPassword"`
	ConfirmPassword string `json:"confirmPassword"`
	DeviceID        string `json:"deviceId"`
}

type smsVerifyRequest struct {
	Phone    string `json:"phone"`
	Scene    string `json:"scene"`
	Code     string `json:"code"`
	DeviceID string `json:"deviceId"`
}

type refreshRequest struct {
	RefreshToken string `json:"refreshToken"`
	DeviceID     string `json:"deviceId"`
}

func AuthCaptcha(w http.ResponseWriter, r *http.Request) {
	scene := model.VerificationScene(r.URL.Query().Get("scene"))
	if scene == "" {
		scene = model.SceneLogin
	}
	if !model.ValidVerificationScene(scene) {
		Fail(w, "无效的验证码场景")
		return
	}
	id, image, expiresIn, err := service.CreateCaptcha(scene)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, captchaResponse{ID: id, Image: image, ExpiresIn: expiresIn})
}

func AuthSmsVerify(w http.ResponseWriter, r *http.Request) {
	var request smsVerifyRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	meta := requestMeta(r)
	meta.DeviceID = strings.TrimSpace(firstNonEmpty(request.DeviceID, meta.DeviceID))
	scene := model.VerificationScene(strings.TrimSpace(request.Scene))
	if scene == model.SceneLogin {
		Fail(w, "请使用短信登录接口")
		return
	}
	if !model.ValidVerificationScene(scene) {
		Fail(w, "无效的验证码场景")
		return
	}
	ticket, expiresIn, err := service.VerifySmsAndIssueTicket(scene, request.Phone, request.Code, meta)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, smsTicketResponse{SmsTicket: ticket, ExpiresInSeconds: expiresIn})
}

func AuthSendSms(w http.ResponseWriter, r *http.Request) {
	var request sendSmsRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	meta := requestMeta(r)
	meta.DeviceID = strings.TrimSpace(firstNonEmpty(request.DeviceID, meta.DeviceID))
	scene := model.VerificationScene(strings.TrimSpace(request.Scene))
	requestID, retryAfter, err := service.SendSmsCode(scene, request.Phone, request.CaptchaID, request.CaptchaCode, meta)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, smsSendResponse{RequestID: requestID, RetryAfterSeconds: retryAfter})
}

func AuthSmsLogin(w http.ResponseWriter, r *http.Request) {
	var request smsLoginRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	meta := requestMeta(r)
	meta.DeviceID = strings.TrimSpace(firstNonEmpty(request.DeviceID, meta.DeviceID))
	session, err := service.LoginBySms(request.Phone, request.Code, meta)
	if err != nil {
		FailError(w, err)
		return
	}
	OKAuthSession(w, r, session)
}

func AuthPasswordReset(w http.ResponseWriter, r *http.Request) {
	var request resetPasswordRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	if request.NewPassword != request.ConfirmPassword {
		Fail(w, "两次输入的密码不一致")
		return
	}
	meta := requestMeta(r)
	meta.DeviceID = strings.TrimSpace(firstNonEmpty(request.DeviceID, meta.DeviceID))
	if err := service.ResetPassword(request.Phone, request.Code, strings.TrimSpace(request.SmsTicket), request.NewPassword, meta); err != nil {
		FailError(w, err)
		return
	}
	OK(w, true)
}

func AuthRefresh(w http.ResponseWriter, r *http.Request) {
	var request refreshRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	meta := requestMeta(r)
	meta.DeviceID = strings.TrimSpace(firstNonEmpty(request.DeviceID, meta.DeviceID))
	session, err := service.RefreshSession(request.RefreshToken, meta)
	if err != nil {
		FailError(w, err)
		return
	}
	OKAuthSession(w, r, session)
}

func AuthLogout(w http.ResponseWriter, r *http.Request) {
	user, ok := service.UserFromContext(r.Context())
	if !ok {
		middleware.ClearAccessTokenCookie(w)
		Fail(w, "未登录")
		return
	}
	token := middleware.AccessTokenFromHTTPRequest(r)
	sessionID, ok := service.SessionIDFromToken(token)
	if !ok {
		middleware.ClearAccessTokenCookie(w)
		Fail(w, "登录状态无效")
		return
	}
	if err := service.LogoutSession(sessionID); err != nil {
		FailError(w, err)
		return
	}
	_ = user
	middleware.ClearAccessTokenCookie(w)
	OK(w, true)
}

func AuthSmsStatus(w http.ResponseWriter, r *http.Request) {
	requestID := strings.TrimSpace(r.URL.Query().Get("requestId"))
	record, ok, err := service.SmsSendRecordByRequestID(requestID)
	if err != nil {
		FailError(w, err)
		return
	}
	if !ok {
		Fail(w, "发送记录不存在")
		return
	}
	OK(w, smsStatusResponse{
		RequestID: record.RequestID,
		Status:    string(record.Status),
		Error:     record.LastError,
	})
}
