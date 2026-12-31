// Package cloudapi 实现带 401 单飞 Ed25519 自动签名续期重放的云端 API 客户端、设备配对流与工作上下文管理。
package cloudapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"mfncanvas/bridge/internal/identity"
	"mfncanvas/bridge/internal/protocol"
)

const (
	ExitOK                 = 0
	ExitGeneralError       = 1
	ExitInvalidArgs        = 2
	ExitAuthRequired       = 3
	ExitRevisionConflict   = 4
	ExitInsufficientCredit = 5
)

// APIError 表示来自云端工作台或设备鉴权层的结构化错误（对齐后端 code/reason/msg 信封）。
type APIError struct {
	StatusCode int
	Code       int
	Reason     string
	Message    string
}

func (e *APIError) Error() string {
	if e == nil {
		return ""
	}
	if e.Reason != "" {
		return fmt.Sprintf("%s (%s)", e.Message, e.Reason)
	}
	return e.Message
}

func (e *APIError) ExitCode() int {
	if e == nil {
		return ExitOK
	}
	upper := strings.ToUpper(e.Reason)
	if e.StatusCode == http.StatusUnauthorized || e.StatusCode == http.StatusForbidden ||
		strings.Contains(upper, "UNAUTHORIZED") ||
		strings.Contains(upper, "UNPAIRED") {
		return ExitAuthRequired
	}
	if e.StatusCode == http.StatusConflict || strings.Contains(upper, "CONFLICT") {
		return ExitRevisionConflict
	}
	if e.StatusCode == http.StatusPaymentRequired || strings.Contains(upper, "CREDIT") || strings.Contains(upper, "BUDGET") {
		return ExitInsufficientCredit
	}
	if e.StatusCode == http.StatusBadRequest {
		return ExitInvalidArgs
	}
	return ExitGeneralError
}

func ExitCodeOf(err error) int {
	if err == nil {
		return ExitOK
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.ExitCode()
	}
	return ExitGeneralError
}

type SkillFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// SkillBundle 是 GET /api/bridge/download/skill-bundle.json 返回的多文件技能包载荷。
type SkillBundle struct {
	Version      string      `json:"version"`
	Name         string      `json:"name"`
	ServerOrigin string      `json:"serverOrigin"`
	Files        []SkillFile `json:"files"`
}

type Client struct {
	store     *identity.Store
	http      *http.Client
	refreshMu sync.Mutex
}

func New(store *identity.Store) *Client {
	return &Client{
		store: store,
		http:  &http.Client{Timeout: 45 * time.Second},
	}
}

func (c *Client) Binding() (*identity.ServerBinding, error) {
	b, err := c.store.LoadBinding()
	if err != nil || b == nil || strings.TrimSpace(b.DeviceID) == "" || strings.TrimSpace(b.ServerOrigin) == "" {
		return nil, &APIError{
			StatusCode: http.StatusUnauthorized,
			Reason:     "DEVICE_UNPAIRED",
			Message:    "尚未绑定没烦恼工作台账号，请先运行 `mfn login --server <工作台域名>` 或在桌面客户端完成绑定",
		}
	}
	return b, nil
}

func (c *Client) loadAuth() (*identity.ServerBinding, *identity.SecretBundle, error) {
	b, err := c.Binding()
	if err != nil {
		return nil, nil, err
	}
	sec, _, err := c.store.LoadSecrets(b.ServerOrigin)
	if err != nil || sec == nil || strings.TrimSpace(sec.AccessToken) == "" {
		return nil, nil, &APIError{
			StatusCode: http.StatusUnauthorized,
			Reason:     "CREDENTIALS_MISSING",
			Message:    "设备访问凭证不可用，请重新运行 `mfn login` 绑定账号",
		}
	}
	return b, sec, nil
}

func (c *Client) resolveURL(origin, apiPath string) string {
	base := strings.TrimRight(strings.TrimSpace(origin), "/")
	if strings.HasPrefix(apiPath, "http://") || strings.HasPrefix(apiPath, "https://") {
		return apiPath
	}
	if strings.HasPrefix(apiPath, "/api/") {
		return base + apiPath
	}
	if !strings.HasPrefix(apiPath, "/") {
		apiPath = "/" + apiPath
	}
	return base + "/api/bridge/v1" + apiPath
}

func (c *Client) DoRaw(ctx context.Context, method, apiPath string, body any) (json.RawMessage, error) {
	var bodyBytes []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		bodyBytes = b
	}

	b, sec, err := c.loadAuth()
	if err != nil {
		return nil, err
	}
	raw, status, err := c.executeJSON(ctx, method, c.resolveURL(b.ServerOrigin, apiPath), sec.AccessToken, bodyBytes)
	if err != nil && status == http.StatusUnauthorized {
		if refreshed, rErr := c.refreshAccessToken(ctx, b, sec.AccessToken); rErr == nil && refreshed != "" {
			raw, _, err = c.executeJSON(ctx, method, c.resolveURL(b.ServerOrigin, apiPath), refreshed, bodyBytes)
		}
	}
	return raw, err
}

func (c *Client) DoJSON(ctx context.Context, method, apiPath string, body any, out any) error {
	raw, err := c.DoRaw(ctx, method, apiPath, body)
	if err != nil {
		return err
	}
	if out == nil || len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	return json.Unmarshal(raw, out)
}

func (c *Client) executeJSON(ctx context.Context, method, fullURL, token string, bodyBytes []byte) (json.RawMessage, int, error) {
	var r io.Reader
	if len(bodyBytes) > 0 {
		r = bytes.NewReader(bodyBytes)
	}
	req, err := http.NewRequestWithContext(ctx, method, fullURL, r)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if len(bodyBytes) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return parseEnvelope(resp.StatusCode, raw)
}

func parseEnvelope(statusCode int, raw []byte) (json.RawMessage, int, error) {
	var env struct {
		Code   int             `json:"code"`
		Msg    string          `json:"msg"`
		Reason string          `json:"reason"`
		Data   json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		msg := strings.TrimSpace(string(raw))
		if len(msg) > 200 {
			msg = msg[:200] + "..."
		}
		return nil, statusCode, &APIError{
			StatusCode: statusCode,
			Message:    fmt.Sprintf("服务响应解析失败 (HTTP %d): %s", statusCode, msg),
		}
	}
	if statusCode >= 400 || env.Code != 0 {
		msg := strings.TrimSpace(env.Msg)
		if msg == "" {
			msg = fmt.Sprintf("请求失败 (HTTP %d)", statusCode)
		}
		return nil, statusCode, &APIError{
			StatusCode: statusCode,
			Code:       env.Code,
			Reason:     env.Reason,
			Message:    msg,
		}
	}
	return env.Data, statusCode, nil
}

// EnsureFreshAccessToken 作为客户端全仓唯一的令牌刷新入口（供 CLI、localmcp 与 WSS transport 共同复用）。
func (c *Client) EnsureFreshAccessToken(ctx context.Context, failedToken string) (string, error) {
	b, err := c.Binding()
	if err != nil {
		return "", err
	}
	return c.refreshAccessToken(ctx, b, failedToken)
}

// refreshAccessToken 在进程内互斥锁 + 跨进程文件锁 (~/.mfn-bridge/refresh.lock) 保护下执行单源 Ed25519 签名轮换：
// 1. 加锁后先重读密钥库，若兄弟进程已完成刷新则直接复用新令牌（零网络请求）；
// 2. 若服务端返回 HTTP 409（并发 5s 宽限窗），退避重读一次密钥库，彻底避免多进程并发刷新触发重放吊销。
func (c *Client) refreshAccessToken(ctx context.Context, binding *identity.ServerBinding, failedToken string) (string, error) {
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()

	fl, err := acquireRefreshFileLock(c.store.Dir())
	if err != nil {
		return "", fmt.Errorf("获取刷新锁失败: %w", err)
	}
	defer fl.release()

	latest, _, err := c.store.LoadSecrets(binding.ServerOrigin)
	if err != nil {
		return "", err
	}
	if latest.AccessToken != "" && latest.AccessToken != failedToken {
		return latest.AccessToken, nil
	}
	if strings.TrimSpace(latest.RefreshToken) == "" || strings.TrimSpace(latest.PrivateKeyB64) == "" {
		return "", &APIError{
			StatusCode: http.StatusUnauthorized,
			Reason:     "REFRESH_TOKEN_MISSING",
			Message:    "设备刷新凭证缺失，请重新执行 `mfn login`",
		}
	}

	staleRefresh := latest.RefreshToken
	ts := time.Now().UTC().Unix()
	msg := protocol.TokenRefreshMessage(binding.DeviceID, protocol.HashToken(staleRefresh), ts)
	sig, err := c.store.Sign(latest, msg)
	if err != nil {
		return "", err
	}
	payload, _ := json.Marshal(map[string]any{
		"deviceId":     binding.DeviceID,
		"refreshToken": staleRefresh,
		"timestamp":    ts,
		"signature":    sig,
	})
	url := strings.TrimRight(binding.ServerOrigin, "/") + "/api/bridge/device-tokens/refresh"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	data, statusCode, err := parseEnvelope(resp.StatusCode, raw)
	if err != nil {
		// 命中服务端 5s 宽限窗 409 refresh_token_rotated_retry：退避等待兄弟进程落盘后重读密钥库。
		if statusCode == http.StatusConflict {
			timer := time.NewTimer(150 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return "", ctx.Err()
			case <-timer.C:
			}
			if reloaded, _, rErr := c.store.LoadSecrets(binding.ServerOrigin); rErr == nil &&
				reloaded != nil && reloaded.AccessToken != "" &&
				(reloaded.AccessToken != failedToken || reloaded.RefreshToken != staleRefresh) {
				return reloaded.AccessToken, nil
			}
		}
		return "", err
	}
	var rotated struct {
		AccessToken  string `json:"accessToken"`
		RefreshToken string `json:"refreshToken"`
	}
	if err := json.Unmarshal(data, &rotated); err != nil {
		return "", err
	}
	if rotated.AccessToken == "" || rotated.RefreshToken == "" {
		return "", errors.New("refresh response missing tokens")
	}
	latest.AccessToken = rotated.AccessToken
	latest.RefreshToken = rotated.RefreshToken
	if _, err := c.store.SaveSecrets(binding.ServerOrigin, latest); err != nil {
		return "", err
	}
	return rotated.AccessToken, nil
}

func (c *Client) Download(ctx context.Context, apiPath, destPath string) (string, int64, error) {
	b, sec, err := c.loadAuth()
	if err != nil {
		return "", 0, err
	}
	fullURL := c.resolveURL(b.ServerOrigin, apiPath)
	doReq := func(tok string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		return (&http.Client{Timeout: 5 * time.Minute}).Do(req)
	}
	resp, err := doReq(sec.AccessToken)
	if err != nil {
		return "", 0, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		_ = resp.Body.Close()
		if refreshed, rErr := c.refreshAccessToken(ctx, b, sec.AccessToken); rErr == nil && refreshed != "" {
			resp, err = doReq(refreshed)
			if err != nil {
				return "", 0, err
			}
		} else {
			return "", 0, &APIError{StatusCode: http.StatusUnauthorized, Message: "设备访问凭证已过期，请重新登录"}
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_, _, parseErr := parseEnvelope(resp.StatusCode, raw)
		return "", 0, parseErr
	}

	target := strings.TrimSpace(destPath)
	if target == "" {
		target = "."
	}
	if info, statErr := os.Stat(target); statErr == nil && info.IsDir() {
		name := parseDispositionFilename(resp.Header.Get("Content-Disposition"))
		if name == "" {
			name = "resource.bin"
		}
		target = filepath.Join(target, filepath.Base(name))
	} else {
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return "", 0, err
		}
	}
	tmp := target + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return "", 0, err
	}
	n, err := io.Copy(f, resp.Body)
	closeErr := f.Close()
	if err != nil {
		_ = os.Remove(tmp)
		return "", 0, err
	}
	if closeErr != nil {
		_ = os.Remove(tmp)
		return "", 0, closeErr
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return "", 0, err
	}
	return target, n, nil
}

func parseDispositionFilename(cd string) string {
	idx := strings.Index(strings.ToLower(cd), "filename=")
	if idx < 0 {
		return ""
	}
	rest := strings.TrimSpace(cd[idx+len("filename="):])
	rest = strings.Trim(rest, `"`)
	if semi := strings.Index(rest, ";"); semi >= 0 {
		rest = strings.Trim(rest[:semi], `" `)
	}
	return filepath.Base(strings.TrimSpace(rest))
}

// UploadMultipart 使用 io.Pipe 边读文件边流式写出 multipart 请求体，避免大视频整块读入内存导致 OOM。
func (c *Client) UploadMultipart(ctx context.Context, apiPath, fieldName, filePath string, extraFields map[string]string, out any) error {
	b, sec, err := c.loadAuth()
	if err != nil {
		return err
	}
	fullURL := c.resolveURL(b.ServerOrigin, apiPath)
	attempt := func(tok string) (json.RawMessage, int, error) {
		f, err := os.Open(filePath)
		if err != nil {
			return nil, 0, err
		}
		pr, pw := io.Pipe()
		w := multipart.NewWriter(pw)
		contentType := w.FormDataContentType()

		go func() {
			defer f.Close()
			for k, v := range extraFields {
				if strings.TrimSpace(v) != "" {
					if wErr := w.WriteField(k, v); wErr != nil {
						_ = pw.CloseWithError(wErr)
						return
					}
				}
			}
			part, pErr := w.CreateFormFile(fieldName, filepath.Base(filePath))
			if pErr != nil {
				_ = pw.CloseWithError(pErr)
				return
			}
			if _, cErr := io.Copy(part, f); cErr != nil {
				_ = pw.CloseWithError(cErr)
				return
			}
			if cErr := w.Close(); cErr != nil {
				_ = pw.CloseWithError(cErr)
				return
			}
			_ = pw.Close()
		}()

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, fullURL, pr)
		if err != nil {
			_ = pr.Close()
			return nil, 0, err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", contentType)
		resp, err := (&http.Client{Timeout: 5 * time.Minute}).Do(req)
		if err != nil {
			_ = pr.Close()
			return nil, 0, err
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		if err != nil {
			return nil, resp.StatusCode, err
		}
		return parseEnvelope(resp.StatusCode, raw)
	}
	raw, status, err := attempt(sec.AccessToken)
	if err != nil && status == http.StatusUnauthorized {
		if refreshed, rErr := c.refreshAccessToken(ctx, b, sec.AccessToken); rErr == nil && refreshed != "" {
			raw, _, err = attempt(refreshed)
		}
	}
	if err != nil {
		return err
	}
	if out == nil || len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	return json.Unmarshal(raw, out)
}

// FetchSkillBundle 从云端公开接口 GET /api/bridge/download/skill-bundle.json 热拉取多文件技能包。
func FetchSkillBundle(ctx context.Context, serverOrigin string) (*SkillBundle, error) {
	origin := strings.TrimRight(strings.TrimSpace(serverOrigin), "/")
	if origin == "" {
		return nil, errors.New("server origin is empty")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+"/api/bridge/download/skill-bundle.json", nil)
	if err != nil {
		return nil, err
	}
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	data, _, err := parseEnvelope(resp.StatusCode, raw)
	if err != nil {
		return nil, err
	}
	var bundle SkillBundle
	if err := json.Unmarshal(data, &bundle); err != nil {
		return nil, err
	}
	if len(bundle.Files) == 0 {
		return nil, errors.New("empty skill bundle from server")
	}
	return &bundle, nil
}
