// 声明式协议插件的鉴权：Bearer/Header/Query、Volcengine V4、AWS SigV4 与腾讯云 TC3 签名。

package service

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/kernel"
	"net/http"
	"sort"
	"strings"
	"time"
)

// maxProtocolAuthPayloadBytes 限制协议签名时读取请求体的最大字节数（16 MiB），防止异常超大请求体导致 OOM。
const maxProtocolAuthPayloadBytes int64 = 16 << 20

func ProtocolRequestPayload(req *http.Request) ([]byte, error) {
	if req == nil || req.Body == nil {
		return nil, nil
	}
	var reader io.ReadCloser
	var err error
	if req.GetBody != nil {
		reader, err = req.GetBody()
	} else {
		reader = req.Body
	}
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(reader, maxProtocolAuthPayloadBytes+1))
	if req.GetBody != nil {
		_ = reader.Close()
	} else if err == nil && int64(len(data)) <= maxProtocolAuthPayloadBytes {
		req.Body = io.NopCloser(bytes.NewReader(data))
	}
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxProtocolAuthPayloadBytes {
		return nil, kernel.BadRequest("协议签名请求体超过大小限制")
	}
	return data, nil
}

func ProtocolCanonicalHeaders(req *http.Request) (string, string) {
	values := map[string]string{"host": strings.ToLower(req.URL.Host)}
	for name, entries := range req.Header {
		lower := strings.ToLower(strings.TrimSpace(name))
		if lower == "authorization" || lower == "user-agent" || lower == "content-length" || lower == "expect" {
			continue
		}
		cleaned := make([]string, 0, len(entries))
		for _, entry := range entries {
			cleaned = append(cleaned, strings.Join(strings.Fields(entry), " "))
		}
		values[lower] = strings.Join(cleaned, ",")
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var canonical strings.Builder
	for _, key := range keys {
		canonical.WriteString(key)
		canonical.WriteByte(':')
		canonical.WriteString(values[key])
		canonical.WriteByte('\n')
	}
	return canonical.String(), strings.Join(keys, ";")
}

func ProtocolHMAC(key []byte, value string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(value))
	return mac.Sum(nil)
}

func ProtocolSHA256Hex(value []byte) string {
	hash := sha256.Sum256(value)
	return hex.EncodeToString(hash[:])
}

func ProtocolCredentialField(config channelssvc.ProtocolChannelConfig, field string) string {
	if protocolCredentialFieldIsSecret(field) {
		return strings.TrimSpace(config.SecretKey)
	}
	return strings.TrimSpace(config.APIKey)
}

func protocolCredentialFieldIsSecret(field string) bool {
	switch strings.ToLower(strings.TrimSpace(field)) {
	case "secretkey", "secret_key", "secret":
		return true
	default:
		return false
	}
}

// SignProtocolVolcengineV4 按火山引擎 V4 HMAC-SHA256 签名规范为出站请求签名，
// 并带请求体大小上限保护，消除对重型第三方签名 SDK 的依赖。
func SignProtocolVolcengineV4(req *http.Request, accessKey, secretKey, region, serviceName string, now time.Time) error {
	if req == nil || req.URL == nil {
		return errors.New("火山引擎 V4 鉴权缺少有效请求")
	}
	accessKey = strings.TrimSpace(accessKey)
	secretKey = strings.TrimSpace(secretKey)
	serviceName = strings.TrimSpace(serviceName)
	if accessKey == "" || secretKey == "" {
		return errors.New("火山引擎 V4 鉴权需要 Access Key 和 Secret Key")
	}
	if serviceName == "" {
		return errors.New("火山引擎 V4 鉴权缺少 service")
	}
	region = strings.TrimSpace(region)
	if region == "" {
		region = "cn-north-1"
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	query := req.URL.Query()
	req.URL.RawQuery = query.Encode()
	if req.URL.Path == "" {
		req.URL.Path = "/"
	}
	payload, err := ProtocolRequestPayload(req)
	if err != nil {
		return err
	}
	bodyHash := ProtocolSHA256Hex(payload)
	formatDate := now.Format("20060102T150405Z")
	dateStamp := formatDate[:8]

	host := req.Host
	if host == "" {
		host = req.URL.Host
	}
	contentType := req.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "application/x-www-form-urlencoded; charset=utf-8"
	}
	req.Header.Set("Host", host)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("X-Date", formatDate)
	req.Header.Set("X-Content-Sha256", bodyHash)

	canonicalHeaders, signedHeaders := volcengineV4CanonicalHeaders(req.Header, host)
	canonicalQuery := strings.ReplaceAll(query.Encode(), "+", "%20")
	canonicalRequest := strings.Join([]string{
		req.Method,
		volcengineV4NormURI(req.URL.Path),
		canonicalQuery,
		canonicalHeaders,
		signedHeaders,
		bodyHash,
	}, "\n")
	scope := strings.Join([]string{dateStamp, region, serviceName, "request"}, "/")
	stringToSign := strings.Join([]string{
		"HMAC-SHA256",
		formatDate,
		scope,
		ProtocolSHA256Hex([]byte(canonicalRequest)),
	}, "\n")
	kDate := ProtocolHMAC([]byte(secretKey), dateStamp)
	kRegion := ProtocolHMAC(kDate, region)
	kService := ProtocolHMAC(kRegion, serviceName)
	kSigning := ProtocolHMAC(kService, "request")
	signature := hex.EncodeToString(ProtocolHMAC(kSigning, stringToSign))
	req.Header.Set("Authorization", fmt.Sprintf("HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s", accessKey, scope, signedHeaders, signature))
	return nil
}

func volcengineV4CanonicalHeaders(header http.Header, fallbackHost string) (string, string) {
	signMap := make(map[string]string, len(header)+1)
	keys := make([]string, 0, len(header)+1)
	seen := make(map[string]struct{}, len(header)+1)
	for name, values := range header {
		lower := strings.ToLower(name)
		if lower != "content-type" && lower != "content-md5" && lower != "host" && lower != "x-security-token" && !strings.HasPrefix(lower, "x-") {
			continue
		}
		val := ""
		if len(values) > 0 {
			val = strings.TrimSpace(values[0])
		}
		if lower == "host" {
			if val == "" {
				val = strings.TrimSpace(fallbackHost)
			}
			val = stripVolcengineDefaultPort(val)
		}
		if _, dup := seen[lower]; !dup {
			seen[lower] = struct{}{}
			keys = append(keys, lower)
		}
		signMap[lower] = val
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, key := range keys {
		b.WriteString(key)
		b.WriteByte(':')
		b.WriteString(signMap[key])
		b.WriteByte('\n')
	}
	return b.String(), strings.Join(keys, ";")
}

func stripVolcengineDefaultPort(host string) string {
	if idx := strings.IndexByte(host, ':'); idx >= 0 {
		port := host[idx+1:]
		if port == "80" || port == "443" {
			return host[:idx]
		}
	}
	return host
}

func volcengineV4NormURI(uri string) string {
	parts := strings.Split(uri, "/")
	for i := range parts {
		parts[i] = volcengineV4EncodePathFrag(parts[i])
	}
	return strings.Join(parts, "/")
}

func volcengineV4EncodePathFrag(s string) string {
	const upperHex = "0123456789ABCDEF"
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		isUnreserved := ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z') || ('0' <= c && c <= '9') || c == '-' || c == '_' || c == '.' || c == '~'
		if !isUnreserved {
			b.WriteByte('%')
			b.WriteByte(upperHex[c>>4])
			b.WriteByte(upperHex[c&15])
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}
