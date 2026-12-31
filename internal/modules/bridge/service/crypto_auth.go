// Package service 承载 bridge 模块的纯业务规则、密码学验签、能力脱敏、四维状态机、12 节点映射与技能模板（零 GORM / 零 HTTP 耦合）。
package service

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	bridgedto "mfncanvas/internal/modules/bridge/dto"
	"mfncanvas/internal/platform/kernel"
)

const (
	// PairingRateLimitPerWindow 是单 IP 在 10 分钟窗口内允许发起设备码配对的上限。
	PairingRateLimitPerWindow = 20
	// PairingRateWindow 是设备配对请求频率统计时间窗。
	PairingRateWindow = 10 * time.Minute
	// ProofTimestampSkewSec 是 Ed25519 挑战签名允许的最大时钟偏差（±120 秒）。
	ProofTimestampSkewSec = 120
)

// archtest:immutable 只读授权令牌与回调 state 格式校验正则。
var (
	authorizeTokenRegex = regexp.MustCompile(`^mfaz_[A-Za-z0-9_-]{24,96}$`)
	callbackStateRegex  = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)
)

// FeatureDisabledError 返回统一的本地连接功能未开启 403 业务错误。
func FeatureDisabledError() *kernel.AppError {
	return &kernel.AppError{
		Status:    http.StatusForbidden,
		Reason:    bridgedto.ReasonFeatureDisabled,
		Message:   "本地连接功能暂未开放",
		Retryable: false,
	}
}

// BusinessConflictError 构造携带机器可读 reason 的 409 冲突错误。
func BusinessConflictError(reason, message string) *kernel.AppError {
	return &kernel.AppError{
		Status:  http.StatusConflict,
		Reason:  kernel.ErrorReason(reason),
		Message: message,
	}
}

// NewPrefixedID 生成带指定业务表前缀的无横杠随机主键（如 brd_、brj_、bra_）。
func NewPrefixedID(prefix string) string {
	raw := strings.ReplaceAll(uuid.NewString(), "-", "")
	return prefix + raw
}

// GenerateOpaqueToken 生成带前缀的高熵 URL 安全随机令牌（如 mfdc_、mfba_、mfbr_、mbup_）。
func GenerateOpaqueToken(prefix string, byteLen int) (string, error) {
	if byteLen <= 0 {
		byteLen = 32
	}
	buf := make([]byte, byteLen)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return prefix + base64.RawURLEncoding.EncodeToString(buf), nil
}

// ValidateAuthorizeToken 校验独立浏览器授权页一次性令牌格式（mfaz_ 高熵 URL 安全串）。
func ValidateAuthorizeToken(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if !authorizeTokenRegex.MatchString(trimmed) {
		return "", kernel.BadRequest("授权链接参数无效，请从客户端重新发起连接")
	}
	return trimmed, nil
}

// ValidateLoopbackCallback 严格校验本机 OAuth 回调地址与防 CSRF state：
// 仅放行纯 IP Loopback（127.0.0.1 或 [::1]）、http 协议、显式非特权端口 1024..65535 与精确路径 /callback，
// 禁止 localhost、外网域名、用户信息、查询串与 Fragment，彻底杜绝开放重定向与 SSRF。
func ValidateLoopbackCallback(rawURL, rawState string) (string, string, error) {
	trimmedURL := strings.TrimSpace(rawURL)
	trimmedState := strings.TrimSpace(rawState)
	if trimmedURL == "" {
		if trimmedState != "" {
			return "", "", kernel.BadRequest("未提供 callbackUrl 时不得单独传递 callbackState")
		}
		return "", "", nil
	}
	if !callbackStateRegex.MatchString(trimmedState) {
		return "", "", kernel.BadRequest("callbackState 格式无效（需为 16~128 位 URL 安全字符）")
	}
	parsed, err := url.Parse(trimmedURL)
	if err != nil || parsed.Scheme != "http" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", "", kernel.BadRequest("callbackUrl 必须为无查询参数的标准 http://127.0.0.1:<port>/callback 地址")
	}
	if parsed.Path != "/callback" {
		return "", "", kernel.BadRequest("callbackUrl 路径必须严格为 /callback")
	}
	host, portStr, err := net.SplitHostPort(parsed.Host)
	if err != nil {
		return "", "", kernel.BadRequest("callbackUrl 必须包含显式端口号")
	}
	ip := net.ParseIP(host)
	if ip == nil || (!ip.Equal(net.ParseIP("127.0.0.1")) && !ip.Equal(net.ParseIP("::1"))) {
		return "", "", kernel.BadRequest("安全策略仅允许纯 IP Loopback（127.0.0.1 或 [::1]）回调地址")
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1024 || port > 65535 {
		return "", "", kernel.BadRequest("callbackUrl 端口必须在 1024~65535 之间")
	}
	canonical := "http://" + net.JoinHostPort(host, strconv.Itoa(port)) + "/callback"
	return canonical, trimmedState, nil
}

// BuildLoopbackRedirectURL 构造服务端权威的本机回调重定向地址（携带一次性 code 或 error 与 state）。
func BuildLoopbackRedirectURL(callbackURL, state, authCode, errCode string) string {
	if strings.TrimSpace(callbackURL) == "" || strings.TrimSpace(state) == "" {
		return ""
	}
	q := url.Values{}
	q.Set("state", state)
	if strings.TrimSpace(errCode) != "" {
		q.Set("error", strings.TrimSpace(errCode))
	} else if strings.TrimSpace(authCode) != "" {
		q.Set("code", strings.TrimSpace(authCode))
	}
	return callbackURL + "?" + q.Encode()
}

// HashToken 计算任意敏感令牌的 SHA-256 小写十六进制摘要（数据库只存哈希不存明文）。
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// HashRemoteIP 计算客户端 IP 的单向散列，用于匿名配对限流统计而不落盘明文 IP。
func HashRemoteIP(ip string) string {
	sum := sha256.Sum256([]byte("mfn-bridge-ip:" + strings.TrimSpace(ip)))
	return hex.EncodeToString(sum[:16])
}

// DecodePublicKey 解码 Base64 编码的 32 字节 Ed25519 公钥。
func DecodePublicKey(pubKeyB64 string) (ed25519.PublicKey, error) {
	trimmed := strings.TrimSpace(pubKeyB64)
	raw, err := decodeFlexibleBase64(trimmed)
	if err != nil {
		return nil, errors.New("invalid ed25519 public key encoding")
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, errors.New("invalid ed25519 public key length")
	}
	return ed25519.PublicKey(raw), nil
}

// KeyThumbprint 计算面向人工核对的 Ed25519 公钥短指纹（sha256:<32hex>）。
func KeyThumbprint(pubKeyB64 string) (string, error) {
	pub, err := DecodePublicKey(pubKeyB64)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(pub)
	return "sha256:" + hex.EncodeToString(sum[:16]), nil
}

// ValidateProofTimestamp 校验设备签名时间戳位于服务端当前时间 ±120s 窗口内。
func ValidateProofTimestamp(ts int64, now time.Time) bool {
	diff := now.UTC().Unix() - ts
	return diff <= ProofTimestampSkewSec && diff >= -ProofTimestampSkewSec
}

// PairingExchangeMessage 构造配对兑换令牌的 Ed25519 域隔离签名原文。
func PairingExchangeMessage(deviceCode, serverInstance string, timestamp int64) []byte {
	return []byte("mfn-bridge-pair/v1\x00" + deviceCode + "\x00" + serverInstance + "\x00" + strconv.FormatInt(timestamp, 10))
}

// TokenRefreshMessage 构造刷新令牌的 Ed25519 域隔离签名原文。
func TokenRefreshMessage(deviceID, refreshTokenHash string, timestamp int64) []byte {
	return []byte("mfn-bridge-refresh/v1\x00" + deviceID + "\x00" + refreshTokenHash + "\x00" + strconv.FormatInt(timestamp, 10))
}

// ConnectProofMessage 构造 WSS 反向通道握手的 Ed25519 域隔离签名原文。
func ConnectProofMessage(deviceID, accessTokenHash string, timestamp int64) []byte {
	return []byte("mfn-bridge-connect/v1\x00" + deviceID + "\x00" + accessTokenHash + "\x00" + strconv.FormatInt(timestamp, 10))
}

// ArtifactDownloadMessage 构造跨机产物下载链接的 HMAC-SHA256 域隔离签名原文。
func ArtifactDownloadMessage(artifactID, targetDeviceID string, expUnix int64) []byte {
	return []byte("mfn-bridge-dl/v1\x00" + artifactID + "\x00" + targetDeviceID + "\x00" + strconv.FormatInt(expUnix, 10))
}

// VerifySignature 校验 Base64 编码的 Ed25519 签名。
func VerifySignature(pubKeyB64 string, message []byte, sigB64 string) error {
	pub, err := DecodePublicKey(pubKeyB64)
	if err != nil {
		return err
	}
	sig, err := decodeFlexibleBase64(strings.TrimSpace(sigB64))
	if err != nil {
		return errors.New("invalid signature encoding")
	}
	if len(sig) != ed25519.SignatureSize || !ed25519.Verify(pub, message, sig) {
		return errors.New("invalid ed25519 signature")
	}
	return nil
}

// DeriveArtifactHMACKey 从站点无状态配置密钥（优先 DataEncryptKey，其次 JWTSecret）派生 32 字节 HMAC 密钥，
// 保持主容器完全无状态，绝不在本地文件系统写入 .bridge-artifact-key。
func DeriveArtifactHMACKey(dataEncryptKey, jwtSecret string) ([]byte, error) {
	seed := strings.TrimSpace(dataEncryptKey)
	if seed == "" {
		seed = strings.TrimSpace(jwtSecret)
	}
	if seed == "" {
		seed = "mfncanvas-dev-ephemeral-bridge-artifact-key"
	}
	sum := sha256.Sum256([]byte("mfn-bridge-artifact-hmac/v1:" + seed))
	return sum[:], nil
}

// SignArtifactDownload 生成无状态跨机产物短时效下载 HMAC-SHA256 签名。
func SignArtifactDownload(hmacKey []byte, artifactID, targetDeviceID string, expUnix int64) (string, error) {
	if len(hmacKey) == 0 {
		return "", errors.New("artifact hmac key is empty")
	}
	mac := hmac.New(sha256.New, hmacKey)
	_, _ = mac.Write(ArtifactDownloadMessage(artifactID, targetDeviceID, expUnix))
	return hex.EncodeToString(mac.Sum(nil)), nil
}

// VerifyArtifactDownload 校验跨机产物下载签名与过期时间。
func VerifyArtifactDownload(hmacKey []byte, artifactID, targetDeviceID, sigHex string, expUnix int64, now time.Time) error {
	if expUnix <= now.UTC().Unix() {
		return kernel.Forbidden("产物下载链接已过期")
	}
	expected, err := SignArtifactDownload(hmacKey, artifactID, targetDeviceID, expUnix)
	if err != nil {
		return err
	}
	if !hmac.Equal([]byte(expected), []byte(strings.ToLower(strings.TrimSpace(sigHex)))) {
		return kernel.Forbidden("产物下载签名无效")
	}
	return nil
}

// SanitizeText 裁剪文本空白并按字符数截断，为空时返回 fallback。
func SanitizeText(raw string, maxRunes int, fallback string) string {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return fallback
	}
	runes := []rune(clean)
	if maxRunes > 0 && len(runes) > maxRunes {
		return string(runes[:maxRunes])
	}
	return clean
}

// SanitizeArtifactFilename 过滤跨平台路径穿越与控制字符，提取安全的单个文件名。
func SanitizeArtifactFilename(raw string) string {
	base := filepath.Base(strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/")))
	if base == "" || base == "." || base == ".." {
		return "artifact.bin"
	}
	var b strings.Builder
	for _, r := range base {
		if r == '/' || r == '\\' || r == 0 || r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		return "artifact.bin"
	}
	if runes := []rune(out); len(runes) > 160 {
		ext := filepath.Ext(out)
		out = string(runes[:140]) + ext
	}
	return out
}

// TruncateUTF8Tail 从头部截断超长输出，保留尾部 maxBytes 字节且不破坏 UTF-8 字符边界。
func TruncateUTF8Tail(s string, maxBytes int) (string, bool) {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s, false
	}
	start := len(s) - maxBytes
	for start < len(s) && (s[start]&0xC0) == 0x80 {
		start++
	}
	return s[start:], true
}

func decodeFlexibleBase64(val string) ([]byte, error) {
	for _, enc := range []*base64.Encoding{
		base64.RawStdEncoding,
		base64.StdEncoding,
		base64.RawURLEncoding,
		base64.URLEncoding,
	} {
		if raw, err := enc.DecodeString(val); err == nil {
			return raw, nil
		}
	}
	return nil, errors.New("invalid base64")
}
