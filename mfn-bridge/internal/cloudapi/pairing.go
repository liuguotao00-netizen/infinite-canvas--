package cloudapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"time"

	"mfncanvas/bridge/internal/identity"
	"mfncanvas/bridge/internal/protocol"
)

// PairingSession 保存一次正在进行中的浏览器 OAuth 设备授权会话上下文。
type PairingSession struct {
	Origin        string                 `json:"serverOrigin"`
	DeviceCode    string                 `json:"deviceCode"`
	AuthorizeURL  string                 `json:"authorizeUrl"`
	IntervalSec   int                    `json:"interval"`
	KeyThumbprint string                 `json:"keyThumbprint"`
	PublicKey     string                 `json:"-"`
	InstanceID    string                 `json:"-"`
	Bundle        *identity.SecretBundle `json:"-"`
}

// InitiatePairing 请求 POST /api/bridge/device-authorizations 创建浏览器 OAuth 授权会话。
// callbackURL / callbackState 非空时启用本机纯 IP Loopback 毫秒级回调模式；留空用于无头远程模式。
func InitiatePairing(
	ctx context.Context,
	store *identity.Store,
	serverOrigin, deviceName, clientVersion, callbackURL, callbackState string,
) (*PairingSession, error) {
	origin := ResolveServerOrigin(serverOrigin)
	if !strings.HasPrefix(origin, "http://") && !strings.HasPrefix(origin, "https://") {
		return nil, &APIError{
			StatusCode: http.StatusBadRequest,
			Reason:     "INVALID_ARGS",
			Message:    "服务地址必须以 http:// 或 https:// 开头",
		}
	}
	if strings.TrimSpace(deviceName) == "" {
		if hn, err := os.Hostname(); err == nil && hn != "" {
			deviceName = hn
		} else {
			deviceName = "我的电脑"
		}
	}
	pub, thumb, instID, bundle, _, err := store.EnsureKeypair(origin)
	if err != nil {
		return nil, err
	}
	payload := map[string]any{
		"deviceInstanceId": instID,
		"deviceName":       deviceName,
		"platform":         runtime.GOOS,
		"arch":             runtime.GOARCH,
		"clientVersion":    clientVersion,
		"publicKey":        pub,
		"serverInstance":   origin,
	}
	if strings.TrimSpace(callbackURL) != "" {
		payload["callbackUrl"] = strings.TrimSpace(callbackURL)
		payload["callbackState"] = strings.TrimSpace(callbackState)
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+"/api/bridge/device-authorizations", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var env struct {
		Code   int    `json:"code"`
		Reason string `json:"reason"`
		Msg    string `json:"msg"`
		Data   struct {
			DeviceCode    string `json:"deviceCode"`
			AuthorizeURL  string `json:"authorizeUrl"`
			Interval      int    `json:"interval"`
			KeyThumbprint string `json:"keyThumbprint"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 || env.Code != 0 {
		return nil, &APIError{StatusCode: resp.StatusCode, Code: env.Code, Reason: env.Reason, Message: env.Msg}
	}
	fp := env.Data.KeyThumbprint
	if fp == "" {
		fp = thumb
	}
	verifiedURI, err := validateSameOriginVerificationURI(origin, env.Data.AuthorizeURL)
	if err != nil {
		return nil, err
	}
	return &PairingSession{
		Origin:        origin,
		DeviceCode:    env.Data.DeviceCode,
		AuthorizeURL:  verifiedURI,
		IntervalSec:   max(env.Data.Interval, 3),
		KeyThumbprint: fp,
		PublicKey:     pub,
		InstanceID:    instID,
		Bundle:        bundle,
	}, nil
}

// validateSameOriginVerificationURI 强制校验服务端返回的授权页链接与配置的 serverOrigin 完全同源（同 Scheme + 同 Host），
// 且协议仅允许 http/https，彻底阻断恶意服务端通过响应诱导客户端打开任意本地文件或跨站钓鱼页。
func validateSameOriginVerificationURI(serverOrigin, rawURI string) (string, error) {
	base, err := url.Parse(strings.TrimSpace(serverOrigin))
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return "", fmt.Errorf("无效的服务端地址: %q", serverOrigin)
	}
	trimmed := strings.TrimSpace(rawURI)
	if trimmed == "" {
		return "", fmt.Errorf("服务端未返回有效的授权确认链接")
	}
	if strings.HasPrefix(trimmed, "/") && !strings.HasPrefix(trimmed, "//") {
		trimmed = strings.TrimRight(serverOrigin, "/") + trimmed
	}
	target, err := url.Parse(trimmed)
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" {
		return "", fmt.Errorf("安全策略拒绝非法协议的授权链接: %q", rawURI)
	}
	if !strings.EqualFold(base.Scheme, target.Scheme) || !strings.EqualFold(base.Host, target.Host) {
		return "", fmt.Errorf("安全策略拒绝跨源授权链接（期望 %s://%s，收到 %s://%s）", base.Scheme, base.Host, target.Scheme, target.Host)
	}
	return target.String(), nil
}

// CompletePairing 等待用户完成浏览器授权并兑换落盘设备凭证：
// - 若传入 loopback，则优先通过本机 127.0.0.1 回调毫秒级即时唤醒换票；
// - 同时并行保留低频（3s）Ed25519 私钥签名兜底轮询，防止 WSL/沙盒浏览器拦截 loopback 导致卡死，并原生支持 --no-browser 无头模式。
func CompletePairing(ctx context.Context, store *identity.Store, sess *PairingSession, loopback *LoopbackCallbackServer) error {
	interval := time.Duration(max(sess.IntervalSec, 3)) * time.Second
	deadline := time.Now().Add(protocol.PairingSessionTTL)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	var cbCh <-chan LoopbackCallbackResult
	if loopback != nil {
		cbCh = loopback.ResultCh()
	}

	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case cb := <-cbCh:
			if cb.ErrCode != "" {
				return fmt.Errorf("用户在网页端拒绝了授权请求")
			}
			done, err := exchangeTokenOnce(ctx, store, sess, cb.Code)
			if err != nil {
				return err
			}
			if done {
				return nil
			}
		case <-ticker.C:
			done, err := exchangeTokenOnce(ctx, store, sess, "")
			if err != nil {
				return err
			}
			if done {
				return nil
			}
		}
	}
	return fmt.Errorf("等待浏览器授权超时")
}

func exchangeTokenOnce(ctx context.Context, store *identity.Store, sess *PairingSession, authCode string) (bool, error) {
	ts := time.Now().UTC().Unix()
	sig, err := store.Sign(sess.Bundle, protocol.PairingExchangeMessage(sess.DeviceCode, sess.Origin, ts))
	if err != nil {
		return false, err
	}
	payload := map[string]any{
		"deviceCode": sess.DeviceCode,
		"publicKey":  sess.PublicKey,
		"timestamp":  ts,
		"signature":  sig,
	}
	if strings.TrimSpace(authCode) != "" {
		payload["authCode"] = strings.TrimSpace(authCode)
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sess.Origin+"/api/bridge/device-authorizations/token", bytes.NewReader(body))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		if strings.TrimSpace(authCode) != "" {
			return false, err
		}
		return false, nil
	}
	var env struct {
		Code   int    `json:"code"`
		Reason string `json:"reason"`
		Msg    string `json:"msg"`
		Data   struct {
			Status          string `json:"status"`
			DeviceID        string `json:"deviceId"`
			DeviceName      string `json:"deviceName"`
			AccessToken     string `json:"accessToken"`
			RefreshToken    string `json:"refreshToken"`
			UserID          string `json:"userId"`
			Username        string `json:"username"`
			UserDisplayName string `json:"userDisplayName"`
			UserEmail       string `json:"userEmail"`
		} `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&env)
	_ = resp.Body.Close()
	if env.Code != 0 {
		return false, fmt.Errorf("%s", env.Msg)
	}
	switch env.Data.Status {
	case "pending":
		return false, nil
	case "approved":
		sess.Bundle.AccessToken = env.Data.AccessToken
		sess.Bundle.RefreshToken = env.Data.RefreshToken
		if _, err := store.SaveSecrets(sess.Origin, sess.Bundle); err != nil {
			return false, err
		}
		thumb, _ := protocol.KeyThumbprint(sess.PublicKey)
		if err := store.SaveBinding(&identity.ServerBinding{
			ServerOrigin:     sess.Origin,
			DeviceID:         env.Data.DeviceID,
			DeviceName:       env.Data.DeviceName,
			UserID:           env.Data.UserID,
			Username:         env.Data.Username,
			UserDisplayName:  env.Data.UserDisplayName,
			UserEmail:        env.Data.UserEmail,
			DeviceInstanceID: sess.InstanceID,
			PublicKey:        sess.PublicKey,
			KeyThumbprint:    thumb,
			PairedAt:         time.Now().UTC(),
		}); err != nil {
			return false, err
		}
		return true, nil
	case "denied":
		return false, fmt.Errorf("用户在网页端拒绝了授权请求")
	case "expired":
		return false, fmt.Errorf("授权链接已过期，请重新发起连接")
	default:
		return false, nil
	}
}
