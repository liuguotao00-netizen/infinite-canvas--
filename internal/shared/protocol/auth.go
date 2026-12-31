// 声明式协议与内置渠道出站鉴权的唯一权威实现：
// 统一覆盖 Bearer / Header / Query / Basic / Anthropic / Gemini、Volcengine-V4、AWS-SigV4 与腾讯云 TC3 签名。
// 双密钥签名协议唯一认 "AK:SK" 组合凭据格式，彻底消除历史 SecretKey 双字段分支。

package protocol

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"

	"mfncanvas/internal/platform/kernel"
)

// maxAuthPayloadBytes 限制协议签名时读取请求体的最大字节数（16 MiB），防止异常超大请求体导致 OOM。
const maxAuthPayloadBytes int64 = 16 << 20

// SplitAccessSecretPair 解析唯一规范的 "AK:SK" 组合密钥，按首个冒号安全拆分。
func SplitAccessSecretPair(apiKey string) (accessKey, secretKey string, ok bool) {
	trimmed := strings.TrimSpace(apiKey)
	idx := strings.IndexByte(trimmed, ':')
	if idx <= 0 || idx >= len(trimmed)-1 {
		return "", "", false
	}
	ak := strings.TrimSpace(trimmed[:idx])
	sk := strings.TrimSpace(trimmed[idx+1:])
	if ak == "" || sk == "" {
		return "", "", false
	}
	return ak, sk, true
}

// ApplyBuiltinFormatAuth 按渠道内置 apiFormat 或协议类型写入标准出站鉴权头。
// 支持 openai / gemini / anthropic / claude-api / gemini-veo / gemini-image 及默认 Bearer。
// 入口统一防御 req == nil 或 req.URL == nil，避免无效请求触发空指针异常。
func ApplyBuiltinFormatAuth(req *http.Request, formatOrProtocol, apiKey string) {
	if req == nil || req.URL == nil {
		return
	}
	key := strings.TrimSpace(apiKey)
	if key == "" {
		return
	}
	switch strings.ToLower(strings.TrimSpace(formatOrProtocol)) {
	case "gemini", "google-api-key", "gemini-veo", "gemini-image":
		req.Header.Set("x-goog-api-key", key)
	case "anthropic", "claude-api":
		req.Header.Set("x-api-key", key)
		if req.Header.Get("anthropic-version") == "" {
			req.Header.Set("anthropic-version", "2023-06-01")
		}
	default:
		req.Header.Set("Authorization", "Bearer "+key)
	}
}

// ApplyManifestAuth 按声明式协议 ManifestAuth 写入鉴权头、Query 参数或执行 V4/SigV4/TC3 请求签名。
// 所有生成出站、媒体下载同源鉴权与 AI 代理转发共用本唯一实现。
// 当协议显式声明需要凭据的鉴权类型但解析出的凭据为空时，直接返回明确错误，避免发送空鉴权头或空查询参数。
func ApplyManifestAuth(req *http.Request, apiKey string, auth ManifestAuth, now time.Time) error {
	if req == nil || req.URL == nil {
		return errors.New("缺少有效 HTTP 请求 URL")
	}
	typeName := strings.ToLower(strings.TrimSpace(auth.Type))
	if typeName == "" {
		if key := strings.TrimSpace(apiKey); key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		return nil
	}
	credential := resolveManifestCredentialField(apiKey, auth.Field)
	defaultString := func(value, fallback string) string {
		if strings.TrimSpace(value) == "" {
			return fallback
		}
		return strings.TrimSpace(value)
	}
	switch typeName {
	case "none":
		return nil
	case "bearer":
		if credential == "" {
			return errors.New("插件 bearer 鉴权缺少有效凭据")
		}
		header := defaultString(auth.Header, "Authorization")
		prefix := auth.Prefix
		if prefix == "" {
			prefix = "Bearer "
		}
		req.Header.Set(header, prefix+credential)
		return nil
	case "header", "api-key", "apikey":
		header := strings.TrimSpace(auth.Header)
		if header == "" {
			return errors.New("插件 header 鉴权缺少 header 名称")
		}
		if credential == "" {
			return errors.New("插件 header 鉴权缺少有效凭据")
		}
		req.Header.Set(header, auth.Prefix+credential)
		return nil
	case "query":
		name := defaultString(auth.Query, strings.TrimSpace(auth.Field))
		if name == "" {
			return errors.New("插件 query 鉴权缺少参数名")
		}
		if credential == "" {
			return errors.New("插件 query 鉴权缺少有效凭据")
		}
		query := req.URL.Query()
		query.Set(name, auth.Prefix+credential)
		req.URL.RawQuery = query.Encode()
		return nil
	case "basic":
		username := strings.TrimSpace(auth.Username)
		password := ""
		if ak, sk, ok := SplitAccessSecretPair(apiKey); ok && username == "" {
			username, password = ak, sk
		} else {
			if username == "" {
				username = credential
			}
			password = resolveManifestCredentialField(apiKey, auth.SecretField)
		}
		if strings.TrimSpace(apiKey) == "" || username == "" || (strings.TrimSpace(auth.Username) != "" && password == "") {
			return errors.New("插件 basic 鉴权缺少有效凭据")
		}
		req.SetBasicAuth(username, password)
		return nil
	case "anthropic":
		if credential == "" {
			return errors.New("插件 anthropic 鉴权缺少有效凭据")
		}
		req.Header.Set(defaultString(auth.Header, "x-api-key"), credential)
		if req.Header.Get("anthropic-version") == "" {
			req.Header.Set("anthropic-version", "2023-06-01")
		}
		return nil
	case "google-api-key", "gemini":
		if credential == "" {
			return errors.New("插件 gemini 鉴权缺少有效凭据")
		}
		req.Header.Set(defaultString(auth.Header, "x-goog-api-key"), credential)
		return nil
	case "volcengine-v4":
		ak, secret, _ := SplitAccessSecretPair(apiKey)
		return SignVolcengineV4(req, ak, secret, defaultString(auth.Region, "cn-north-1"), strings.TrimSpace(auth.Service), now)
	case "aws-sigv4":
		ak, secret, _ := SplitAccessSecretPair(apiKey)
		return signAWSV4(req, ak, secret, auth, now)
	case "tc3":
		ak, secret, _ := SplitAccessSecretPair(apiKey)
		return signTC3(req, ak, secret, auth, now)
	default:
		return fmt.Errorf("插件声明了尚未启用的鉴权驱动 %s", auth.Type)
	}
}

func resolveManifestCredentialField(apiKey, field string) string {
	switch strings.ToLower(strings.TrimSpace(field)) {
	case "secretkey", "secret_key", "secret":
		if _, sk, ok := SplitAccessSecretPair(apiKey); ok {
			return sk
		}
		return ""
	default:
		return strings.TrimSpace(apiKey)
	}
}

// RequestPayload 在不超过 maxAuthPayloadBytes 的前提下安全读取并回卷 HTTP 请求体供签名哈希使用。
func RequestPayload(req *http.Request) ([]byte, error) {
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
	data, err := io.ReadAll(io.LimitReader(reader, maxAuthPayloadBytes+1))
	if req.GetBody != nil {
		_ = reader.Close()
	} else if err == nil && int64(len(data)) <= maxAuthPayloadBytes {
		req.Body = io.NopCloser(bytes.NewReader(data))
	}
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxAuthPayloadBytes {
		return nil, kernel.BadRequest("协议签名请求体超过大小限制")
	}
	return data, nil
}

// SignVolcengineV4 按火山引擎 V4 HMAC-SHA256 签名规范为出站请求签名。
func SignVolcengineV4(req *http.Request, accessKey, secretKey, region, serviceName string, now time.Time) error {
	if req == nil || req.URL == nil {
		return errors.New("缺少有效 HTTP 请求 URL")
	}
	accessKey = strings.TrimSpace(accessKey)
	secretKey = strings.TrimSpace(secretKey)
	serviceName = strings.TrimSpace(serviceName)
	if accessKey == "" || secretKey == "" {
		return errors.New("火山引擎 V4 鉴权需要按 AK:SK 格式配置 Access Key 和 Secret Key")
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
	payload, err := RequestPayload(req)
	if err != nil {
		return err
	}
	bodyHash := authSHA256Hex(payload)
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
		authSHA256Hex([]byte(canonicalRequest)),
	}, "\n")
	kDate := authHMAC([]byte(secretKey), dateStamp)
	kRegion := authHMAC(kDate, region)
	kService := authHMAC(kRegion, serviceName)
	kSigning := authHMAC(kService, "request")
	signature := hex.EncodeToString(authHMAC(kSigning, stringToSign))
	req.Header.Set("Authorization", fmt.Sprintf("HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s", accessKey, scope, signedHeaders, signature))
	return nil
}

func signAWSV4(req *http.Request, accessKey, secretKey string, auth ManifestAuth, now time.Time) error {
	if req == nil || req.URL == nil {
		return errors.New("缺少有效 HTTP 请求 URL")
	}
	if strings.TrimSpace(accessKey) == "" || strings.TrimSpace(secretKey) == "" {
		return errors.New("AWS SigV4 鉴权需要按 AK:SK 格式配置 Access Key ID 和 Secret Access Key")
	}
	serviceName := strings.TrimSpace(auth.Service)
	if serviceName == "" {
		serviceName = "bedrock"
	}
	region := strings.TrimSpace(auth.Region)
	if region == "" {
		hostForRegion := requestHostName(req)
		parts := strings.Split(strings.ToLower(hostForRegion), ".")
		for index, part := range parts {
			if strings.HasPrefix(part, serviceName) && index+1 < len(parts) {
				region = parts[index+1]
				break
			}
		}
	}
	if region == "" {
		return errors.New("AWS SigV4 鉴权无法从 Base URL 推断 region，请使用包含区域的 Bedrock Runtime 地址")
	}
	payload, err := RequestPayload(req)
	if err != nil {
		return err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	payloadHash := authSHA256Hex(payload)
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	canonicalHeaders, signedHeaders := authCanonicalHeaders(req)
	path := req.URL.EscapedPath()
	if path == "" {
		path = "/"
	}
	canonicalRequest := strings.Join([]string{
		req.Method, path, req.URL.Query().Encode(), canonicalHeaders, signedHeaders, payloadHash,
	}, "\n")
	scope := strings.Join([]string{dateStamp, region, serviceName, "aws4_request"}, "/")
	stringToSign := strings.Join([]string{"AWS4-HMAC-SHA256", amzDate, scope, authSHA256Hex([]byte(canonicalRequest))}, "\n")
	dateKey := authHMAC([]byte("AWS4"+secretKey), dateStamp)
	regionKey := authHMAC(dateKey, region)
	serviceKey := authHMAC(regionKey, serviceName)
	signingKey := authHMAC(serviceKey, "aws4_request")
	signature := fmt.Sprintf("%x", authHMAC(signingKey, stringToSign))
	req.Header.Set("Authorization", fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s", accessKey, scope, signedHeaders, signature))
	return nil
}

func signTC3(req *http.Request, secretID, secretKey string, auth ManifestAuth, now time.Time) error {
	if req == nil || req.URL == nil {
		return errors.New("缺少有效 HTTP 请求 URL")
	}
	if strings.TrimSpace(secretID) == "" || strings.TrimSpace(secretKey) == "" {
		return errors.New("腾讯云 TC3 鉴权需要按 AK:SK 格式配置 SecretId 和 SecretKey")
	}
	serviceName := strings.TrimSpace(auth.Service)
	if serviceName == "" {
		serviceName = "hunyuan"
	}
	payload, err := RequestPayload(req)
	if err != nil {
		return err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	timestamp := now.Unix()
	dateStamp := now.Format("2006-01-02")
	contentType := joinCanonicalHeaderValues(req.Header.Values("Content-Type"))
	if contentType == "" {
		contentType = "application/json"
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("X-TC-Timestamp", fmt.Sprintf("%d", timestamp))
	if region := strings.TrimSpace(auth.Region); region != "" {
		req.Header.Set("X-TC-Region", region)
	}
	host := strings.ToLower(canonicalRequestHost(req))
	canonicalHeaders := "content-type:" + strings.ToLower(contentType) + "\n" + "host:" + host + "\n"
	signedHeaders := "content-type;host"
	path := req.URL.EscapedPath()
	if path == "" {
		path = "/"
	}
	canonicalRequest := strings.Join([]string{req.Method, path, req.URL.Query().Encode(), canonicalHeaders, signedHeaders, authSHA256Hex(payload)}, "\n")
	scope := dateStamp + "/" + serviceName + "/tc3_request"
	stringToSign := strings.Join([]string{"TC3-HMAC-SHA256", fmt.Sprintf("%d", timestamp), scope, authSHA256Hex([]byte(canonicalRequest))}, "\n")
	secretDate := authHMAC([]byte("TC3"+secretKey), dateStamp)
	secretService := authHMAC(secretDate, serviceName)
	secretSigning := authHMAC(secretService, "tc3_request")
	signature := fmt.Sprintf("%x", authHMAC(secretSigning, stringToSign))
	req.Header.Set("Authorization", fmt.Sprintf("TC3-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s", secretID, scope, signedHeaders, signature))
	return nil
}

// canonicalRequestHost 返回用于签名的规范 Host：优先尊重 req.Host，缺失时回退 req.URL.Host，并安全剥离默认端口。
func canonicalRequestHost(req *http.Request) string {
	host := strings.TrimSpace(req.Host)
	if host == "" && req.URL != nil {
		host = strings.TrimSpace(req.URL.Host)
	}
	scheme := ""
	if req.URL != nil {
		scheme = req.URL.Scheme
	}
	return stripDefaultHostPort(host, scheme)
}

// requestHostName 提取用于区域推断的主机名（不含端口与 IPv6 方括号），优先尊重 req.Host。
func requestHostName(req *http.Request) string {
	host := strings.TrimSpace(req.Host)
	if host != "" {
		if parsedHost, _, err := net.SplitHostPort(host); err == nil {
			return parsedHost
		}
		return strings.Trim(host, "[]")
	}
	if req.URL != nil {
		return req.URL.Hostname()
	}
	return ""
}

// joinCanonicalHeaderValues 按签名规范折叠单个 Header 值的多余空白并以逗号拼接多值 Header。
func joinCanonicalHeaderValues(entries []string) string {
	trimmed := make([]string, 0, len(entries))
	for _, entry := range entries {
		cleaned := strings.Join(strings.Fields(entry), " ")
		if cleaned != "" {
			trimmed = append(trimmed, cleaned)
		}
	}
	return strings.Join(trimmed, ",")
}

func authCanonicalHeaders(req *http.Request) (string, string) {
	values := map[string]string{"host": strings.ToLower(canonicalRequestHost(req))}
	for name, entries := range req.Header {
		lower := strings.ToLower(strings.TrimSpace(name))
		if lower == "host" || lower == "authorization" || lower == "user-agent" || lower == "content-length" || lower == "expect" {
			continue
		}
		values[lower] = joinCanonicalHeaderValues(entries)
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

func authHMAC(key []byte, value string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(value))
	return mac.Sum(nil)
}

func authSHA256Hex(value []byte) string {
	hash := sha256.Sum256(value)
	return hex.EncodeToString(hash[:])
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
		val := joinCanonicalHeaderValues(values)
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

// stripDefaultHostPort 使用 net.SplitHostPort 安全剥离协议默认端口（80/443），正确保留 IPv6 方括号与非默认端口。
func stripDefaultHostPort(host, scheme string) string {
	trimmed := strings.TrimSpace(host)
	h, port, err := net.SplitHostPort(trimmed)
	if err != nil {
		return trimmed
	}
	lowerScheme := strings.ToLower(strings.TrimSpace(scheme))
	isDefault := (lowerScheme == "http" && port == "80") ||
		(lowerScheme == "https" && port == "443") ||
		(lowerScheme == "" && (port == "80" || port == "443"))
	if !isDefault {
		return trimmed
	}
	if strings.Contains(h, ":") {
		return "[" + h + "]"
	}
	return h
}

func stripVolcengineDefaultPort(host string) string {
	return stripDefaultHostPort(host, "")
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
