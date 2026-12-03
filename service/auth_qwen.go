package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"mfncanvas/config"
	"mfncanvas/model"
	"mfncanvas/repository"
)

type qwenTokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
	TokenType    string `json:"token_type"`
	TokenUse     string `json:"token_use"`
	Error        string `json:"error"`
	ErrorDesc    string `json:"error_description"`
	Message      string `json:"message"`
	Msg          string `json:"msg"`
}

type qwenUserInfoResponse struct {
	Sub     string `json:"sub"`
	OrgID   string `json:"org_id"`
	Name    string `json:"name"`
	Picture string `json:"picture"`
	Error   string `json:"error"`
	Message string `json:"message"`
	Msg     string `json:"msg"`
}

// UsesQwenBilling 千问免登用户的算力走宿主 MCP 定价，跳过自有算力账本。
func UsesQwenBilling(user model.User) bool {
	return strings.TrimSpace(user.QwenSub) != ""
}

// UsesQwenBillingAuth 基于公开用户信息判断。
func UsesQwenBillingAuth(user model.AuthUser) bool {
	return user.QwenLinked
}

// ExchangeQwenAuthorizationCode 用授权码换票并建立本地会话。
func ExchangeQwenAuthorizationCode(code string, meta SessionMeta) (model.AuthSession, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return model.AuthSession{}, safeMessageError{message: "缺少授权码"}
	}
	appID := strings.TrimSpace(config.Cfg.QwenOpenAppID)
	secret := strings.TrimSpace(config.Cfg.QwenOpenAppSecret)
	if appID == "" || secret == "" {
		return model.AuthSession{}, safeMessageError{message: "未配置千问开放平台应用凭据"}
	}
	token, err := exchangeQwenAccessToken(appID, secret, code)
	if err != nil {
		return model.AuthSession{}, err
	}
	info, err := fetchQwenUserInfo(token.AccessToken)
	if err != nil {
		return model.AuthSession{}, err
	}
	sub := strings.TrimSpace(info.Sub)
	if sub == "" {
		return model.AuthSession{}, safeMessageError{message: "千问用户身份无效"}
	}
	user, err := upsertQwenUser(sub, info, token)
	if err != nil {
		return model.AuthSession{}, err
	}
	if user.Status == model.UserStatusBan {
		return model.AuthSession{}, safeMessageError{message: "账号已被禁用"}
	}
	recordLoginLog(user.ID, user.Username, "qwen", "success", "", meta)
	return newSession(user, meta)
}

func upsertQwenUser(sub string, info qwenUserInfoResponse, token qwenTokenResponse) (model.User, error) {
	timestamp := now()
	expiresAt := ""
	if token.ExpiresIn > 0 {
		expiresAt = time.Now().Add(time.Duration(token.ExpiresIn) * time.Second).UTC().Format(time.RFC3339)
	}
	user, ok, err := repository.GetUserByQwenSub(sub)
	if err != nil {
		return model.User{}, err
	}
	displayName := strings.TrimSpace(info.Name)
	if displayName == "" {
		displayName = "千问用户"
	}
	if !ok {
		username, err := uniqueQwenUsername(sub, displayName)
		if err != nil {
			return model.User{}, err
		}
		user = model.User{
			ID:               newID("user"),
			Username:         username,
			Role:             model.UserRoleUser,
			Status:           model.UserStatusActive,
			QwenSub:          sub,
			QwenOrgID:        strings.TrimSpace(info.OrgID),
			QwenAccessToken:  token.AccessToken,
			QwenRefreshToken: token.RefreshToken,
			QwenTokenExpires: expiresAt,
			AvatarURL:        strings.TrimSpace(info.Picture),
			LastLoginAt:      timestamp,
			CreatedAt:        timestamp,
			UpdatedAt:        timestamp,
		}
		return repository.SaveUser(user)
	}
	user.QwenOrgID = strings.TrimSpace(firstNonEmpty(info.OrgID, user.QwenOrgID))
	user.QwenAccessToken = token.AccessToken
	if token.RefreshToken != "" {
		user.QwenRefreshToken = token.RefreshToken
	}
	user.QwenTokenExpires = expiresAt
	if pic := strings.TrimSpace(info.Picture); pic != "" {
		user.AvatarURL = pic
	}
	user.LastLoginAt = timestamp
	user.UpdatedAt = timestamp
	return repository.SaveUser(user)
}

func uniqueQwenUsername(sub string, displayName string) (string, error) {
	base := "qwen_" + sanitizeUsernamePart(displayName)
	if base == "qwen_" {
		base = "qwen_user"
	}
	if len(base) > 40 {
		base = base[:40]
	}
	candidate := base
	for i := 0; i < 20; i++ {
		if i > 0 {
			suffix := sub
			if len(suffix) > 6 {
				suffix = suffix[len(suffix)-6:]
			}
			candidate = fmt.Sprintf("%s_%s%d", base, suffix, i)
			if len(candidate) > 64 {
				candidate = candidate[:64]
			}
		}
		_, exists, err := repository.GetUserByUsername(candidate)
		if err != nil {
			return "", err
		}
		if !exists {
			return candidate, nil
		}
	}
	return "qwen_" + newID("u"), nil
}

func sanitizeUsernamePart(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(value)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func exchangeQwenAccessToken(appID, secret, code string) (qwenTokenResponse, error) {
	return requestQwenAccessToken(map[string]string{
		"grant_type": "authorization_code",
		"app_id":     appID,
		"app_secret": secret,
		"code":       code,
	}, "千问换票失败")
}

func refreshQwenAccessToken(appID, secret, refreshToken string) (qwenTokenResponse, error) {
	return requestQwenAccessToken(map[string]string{
		"grant_type":    "refresh_token",
		"app_id":        appID,
		"app_secret":    secret,
		"refresh_token": refreshToken,
	}, "千问令牌刷新失败")
}

func requestQwenAccessToken(payload map[string]string, failMessage string) (qwenTokenResponse, error) {
	body, _ := json.Marshal(payload)
	req, err := http.NewRequest(http.MethodPost, config.Cfg.QwenOpenAPIOrigin+"/oapi/v1/oauth2/accessToken", bytes.NewReader(body))
	if err != nil {
		return qwenTokenResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return qwenTokenResponse{}, safeMessageError{message: failMessage + "，请稍后重试"}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var result qwenTokenResponse
	_ = json.Unmarshal(raw, &result)
	if resp.StatusCode >= 300 || strings.TrimSpace(result.AccessToken) == "" {
		msg := firstNonEmpty(result.ErrorDesc, result.Message, result.Msg, result.Error, failMessage)
		return qwenTokenResponse{}, safeMessageError{message: msg}
	}
	return result, nil
}

// EnsureQwenAccessToken 在 access_token 临近过期时用 refresh_token 续期（尽力而为）。
func EnsureQwenAccessToken(userID string) {
	user, ok, err := repository.GetUserByID(userID)
	if err != nil || !ok || strings.TrimSpace(user.QwenSub) == "" {
		return
	}
	if strings.TrimSpace(user.QwenAccessToken) != "" && strings.TrimSpace(user.QwenTokenExpires) != "" {
		if expiresAt, parseErr := time.Parse(time.RFC3339, user.QwenTokenExpires); parseErr == nil && time.Until(expiresAt) > 2*time.Minute {
			return
		}
	}
	refresh := strings.TrimSpace(user.QwenRefreshToken)
	appID := strings.TrimSpace(config.Cfg.QwenOpenAppID)
	secret := strings.TrimSpace(config.Cfg.QwenOpenAppSecret)
	if refresh == "" || appID == "" || secret == "" {
		return
	}
	token, err := refreshQwenAccessToken(appID, secret, refresh)
	if err != nil {
		return
	}
	user.QwenAccessToken = token.AccessToken
	if token.RefreshToken != "" {
		user.QwenRefreshToken = token.RefreshToken
	}
	if token.ExpiresIn > 0 {
		user.QwenTokenExpires = time.Now().Add(time.Duration(token.ExpiresIn) * time.Second).UTC().Format(time.RFC3339)
	}
	user.UpdatedAt = now()
	_, _ = repository.SaveUser(user)
}

func fetchQwenUserInfo(accessToken string) (qwenUserInfoResponse, error) {
	req, err := http.NewRequest(http.MethodGet, config.Cfg.QwenOpenAPIOrigin+"/oapi/v1/oauth2/userinfo", nil)
	if err != nil {
		return qwenUserInfoResponse{}, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return qwenUserInfoResponse{}, safeMessageError{message: "获取千问用户信息失败"}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var payload qwenUserInfoResponse
	_ = json.Unmarshal(raw, &payload)
	if resp.StatusCode >= 300 || strings.TrimSpace(payload.Sub) == "" {
		msg := firstNonEmpty(payload.Message, payload.Msg, payload.Error, "获取千问用户信息失败")
		return qwenUserInfoResponse{}, safeMessageError{message: msg}
	}
	return payload, nil
}
