package service

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"strings"
	"time"

	storagedto "mfncanvas/internal/modules/storage/dto"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/secret"
	"mfncanvas/internal/platform/storage"
)

// StorageSettingError 是存储设置校验错误：Message 可安全展示给管理员。
type StorageSettingError struct {
	Message string
}

func (e StorageSettingError) Error() string       { return e.Message }
func (e StorageSettingError) SafeMessage() string { return e.Message }

// ProviderSecureHash 生成稳定的 provider ID 摘要。
func ProviderSecureHash(parts []string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:])[:16]
}

const (
	EncryptedSecretPrefix = secret.CipherPrefix

	StorageTestTicketPrefix = "v1."
	StorageTestTicketTTL    = 15 * time.Minute
	StorageTestTicketDomain = "storage-test-ticket"
	// StorageTestTicketHost 是平台存储设置连接测试票据绑定的唯一主机标识。
	StorageTestTicketHost = "platform"
)

// StorageTestTicketPayload 是对象存储连接测试票据载荷。
type StorageTestTicketPayload struct {
	Digest    string `json:"d"`
	KeyDigest string `json:"k"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
	Host      string `json:"h"`
}

// StorageEffectiveMode 根据是否存在可用云存储返回公开模式。
func StorageEffectiveMode(setting storagedto.PrivateStorageSetting) string {
	if HasAdminStorageProvider(setting) {
		return "server_s3"
	}
	// 无云存储时默认本机资源/本地盘，不再停留在旧模式。
	return "server_local"
}

// HasAdminStorageProvider 判断是否存在启用且配置完整的对象存储。
func HasAdminStorageProvider(setting storagedto.PrivateStorageSetting) bool {
	for _, provider := range setting.Providers {
		if provider.Enabled && StorageProviderConfigured(provider) {
			return true
		}
	}
	return false
}

// StorageProviderConfigured 判断对象存储是否具备最小可用配置。
func StorageProviderConfigured(provider storagedto.StorageProvider) bool {
	if provider.SecretError != "" {
		return false
	}
	if provider.Endpoint == "" {
		return false
	}
	switch provider.Type {
	case storagedto.StorageProviderTypeS3:
		return provider.Bucket != "" && provider.AccessKeyID != "" && provider.SecretAccessKey != ""
	default:
		return false
	}
}

// NormalizePrivateStorageSetting 补齐存储配置默认值并归一化 provider。
func NormalizePrivateStorageSetting(setting storagedto.PrivateStorageSetting) storagedto.PrivateStorageSetting {
	if setting.Mode == "" {
		setting.Mode = "server_local"
	}
	if setting.AllowPrivateProxy == nil {
		// 安全默认：私网源站代理必须显式开启，不能因配置缺省放行。
		enabled := false
		setting.AllowPrivateProxy = &enabled
	}
	if setting.CapacityLimitBytes < 0 {
		setting.CapacityLimitBytes = 0
	}
	if setting.LocalOffloadBudgetBytes <= 0 {
		setting.LocalOffloadBudgetBytes = 10 << 30
	}
	if setting.OffloadEnabled == nil {
		enabled := true
		setting.OffloadEnabled = &enabled
	}
	setting.CapacityCheck = normalizeStorageCapacityCheckSetting(setting.CapacityCheck)
	setting.ServerPublicBaseURL = strings.TrimRight(strings.TrimSpace(setting.ServerPublicBaseURL), "/")
	if setting.Providers == nil {
		setting.Providers = []storagedto.StorageProvider{}
	}
	for i := range setting.Providers {
		setting.Providers[i] = NormalizeStorageProvider(setting.Providers[i])
	}
	setting.Mode = StorageEffectiveMode(setting)
	return setting
}

func normalizeStorageCapacityCheckSetting(setting storagedto.StorageCapacityCheckSetting) storagedto.StorageCapacityCheckSetting {
	if setting.Cron == "" {
		setting.Cron = "0 */6 * * *"
	}
	if setting.Enabled == nil {
		enabled := false
		setting.Enabled = &enabled
	}
	return setting
}

// NormalizeStorageProvider 归一化单个对象存储 provider。
func NormalizeStorageProvider(provider storagedto.StorageProvider) storagedto.StorageProvider {
	if provider.SecretError != "" {
		// 保留原始密文与错误标记，避免无关保存覆盖损坏凭据。
	} else {
		provider.SecretAccessKey = strings.TrimSpace(provider.SecretAccessKey)
		provider.SessionToken = strings.TrimSpace(provider.SessionToken)
	}
	provider.Name = strings.TrimSpace(provider.Name)
	provider.Vendor = strings.ToLower(strings.TrimSpace(provider.Vendor))
	provider.Type = strings.ToLower(strings.TrimSpace(provider.Type))
	if provider.Type == "" {
		provider.Type = storagedto.StorageProviderTypeS3
	}
	if provider.Vendor == "" && provider.Type == storagedto.StorageProviderTypeS3 {
		provider.Vendor = storagedto.StorageVendorS3
	}
	provider.Endpoint = strings.TrimRight(strings.TrimSpace(provider.Endpoint), "/")
	provider.Bucket = strings.TrimSpace(provider.Bucket)
	provider.AccessKeyID = strings.TrimSpace(provider.AccessKeyID)
	provider.PathPrefix = strings.Trim(strings.TrimSpace(provider.PathPrefix), "/")
	if provider.PathPrefix == "" {
		provider.PathPrefix = storage.DefaultPathPrefix
	}
	provider.SessionToken = strings.TrimSpace(provider.SessionToken)
	provider.S3Preset = strings.ToLower(strings.TrimSpace(provider.S3Preset))
	if provider.S3Preset == "" {
		provider.S3Preset = "custom"
	}
	if provider.Type == storagedto.StorageProviderTypeS3 && provider.Region == "" &&
		provider.Vendor != storagedto.StorageVendorVolcengine &&
		provider.Vendor != storagedto.StorageVendorTencent &&
		provider.Vendor != storagedto.StorageVendorQiniu {
		provider.Region = "auto"
	}
	if provider.Type == storagedto.StorageProviderTypeS3 {
		provider = ApplyVendorLocation(provider)
	}
	if provider.ID == "" {
		provider.ID = StableStorageProviderID(provider)
	}
	return provider
}

// ApplyVendorLocation 按厂商补全默认端点与寻址方式。
func ApplyVendorLocation(provider storagedto.StorageProvider) storagedto.StorageProvider {
	vendor := strings.ToLower(strings.TrimSpace(provider.Vendor))
	provider.Region = strings.TrimSpace(provider.Region)
	provider.Endpoint = strings.TrimRight(strings.TrimSpace(provider.Endpoint), "/")
	provider.Bucket = strings.TrimSpace(provider.Bucket)
	switch vendor {
	case storagedto.StorageVendorTencent:
		if provider.Endpoint == "" && provider.Region != "" {
			provider.Endpoint = "https://cos." + provider.Region + ".myqcloud.com"
		}
	case storagedto.StorageVendorVolcengine:
		provider.Region, provider.Endpoint = storage.NormalizeVolcengineTOSLocation(provider.Region, provider.Endpoint, provider.Bucket)
		provider.PathStyle = false
		provider.BucketInHost = false
	case storagedto.StorageVendorAliyun:
		if provider.Endpoint == "" && strings.HasPrefix(provider.Region, "oss-") {
			provider.Endpoint = "https://" + provider.Region + ".aliyuncs.com"
		}
		provider.BucketInHost = true
	case storagedto.StorageVendorQiniu:
		provider.Region, provider.Endpoint = storage.NormalizeQiniuLocation(provider.Region, provider.Endpoint)
	case storagedto.StorageVendorS3:
		if provider.PathStyle {
			provider.BucketInHost = false
		}
	}
	return provider
}

// StableStorageProviderID 生成稳定的存储 provider ID。
func StableStorageProviderID(provider storagedto.StorageProvider) string {
	return "storage-" + ProviderSecureHash([]string{provider.OwnerUserID, provider.Type, provider.Name, provider.Endpoint, provider.Bucket, provider.PathPrefix})
}

// ValidateEnabledStorageProviderTypes 校验 provider 类型白名单与启用数量。
func ValidateEnabledStorageProviderTypes(providers []storagedto.StorageProvider) error {
	enabled := 0
	for _, provider := range providers {
		if provider.Type != storagedto.StorageProviderTypeS3 {
			return StorageSettingError{Message: "仅支持 S3 兼容对象存储"}
		}
		if provider.Enabled {
			enabled++
		}
	}
	if enabled > 1 {
		return StorageSettingError{Message: "只能启用一个对象存储配置"}
	}
	return nil
}

// ValidateServerPublicBaseURL 校验服务器本地存储访问地址。
func ValidateServerPublicBaseURL(value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return StorageSettingError{Message: "服务器本地存储需要填写服务器访问地址"}
	}
	parsed, err := parseHTTPBaseURL(value)
	if err != nil {
		return err
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return StorageSettingError{Message: "服务器访问地址只支持 HTTP 或 HTTPS"}
	}
	if parsed.User != nil {
		return StorageSettingError{Message: "服务器访问地址不能包含认证信息"}
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return StorageSettingError{Message: "服务器访问地址不能包含查询参数或片段"}
	}
	if path := strings.TrimRight(parsed.Path, "/"); strings.HasSuffix(path, "/api") {
		return StorageSettingError{Message: "服务器访问地址请填写站点根地址，不要包含 /api"}
	}
	return nil
}

// ValidateEnabledStorageDraft 校验启用中的对象存储草稿。
func ValidateEnabledStorageDraft(provider storagedto.StorageProvider) error {
	provider = ApplyVendorLocation(NormalizeStorageProvider(provider))
	vendor := strings.ToLower(strings.TrimSpace(provider.Vendor))
	if !storage.SupportedProvider(vendor) {
		return StorageSettingError{Message: "不支持的存储厂商"}
	}
	if !storage.SupportedS3Preset(provider.S3Preset) {
		return StorageSettingError{Message: "S3 预设无效"}
	}
	if strings.TrimSpace(provider.Bucket) == "" {
		return StorageSettingError{Message: "请填写对象存储 Bucket"}
	}
	if strings.TrimSpace(provider.Endpoint) == "" {
		switch vendor {
		case storagedto.StorageVendorTencent:
			return StorageSettingError{Message: "请填写腾讯云 COS Region 或 Endpoint"}
		case storagedto.StorageVendorQiniu:
			return StorageSettingError{Message: "请填写七牛云 S3 兼容 Endpoint（如 https://s3.cn-east-1.qiniucs.com）"}
		case storagedto.StorageVendorVolcengine:
			return StorageSettingError{Message: "请填写火山引擎 TOS Region 或 Endpoint"}
		case storagedto.StorageVendorS3:
			return StorageSettingError{Message: "请填写 S3 Endpoint 服务根 URL"}
		default:
			return StorageSettingError{Message: "请填写阿里云 OSS Endpoint"}
		}
	}
	if vendor == storagedto.StorageVendorS3 && strings.TrimSpace(provider.Region) == "" {
		return StorageSettingError{Message: "请填写 S3 Region"}
	}
	if vendor == storagedto.StorageVendorQiniu && strings.TrimSpace(provider.Region) == "" {
		return StorageSettingError{Message: "请填写七牛云 Kodo Region（如 cn-east-1）"}
	}
	if vendor == storagedto.StorageVendorVolcengine {
		if strings.TrimSpace(provider.Region) == "" {
			return StorageSettingError{Message: "请填写火山引擎 TOS Region"}
		}
		if err := storage.ValidateVolcengineTOSLocation(provider.Region, provider.Endpoint); err != nil {
			return StorageSettingError{Message: err.Error()}
		}
	}
	if _, err := storage.ValidateStorageEndpoint(provider.Endpoint); err != nil {
		return StorageSettingError{Message: err.Error()}
	}
	if strings.TrimSpace(provider.AccessKeyID) == "" {
		return StorageSettingError{Message: "请填写 Access Key ID"}
	}
	if strings.TrimSpace(provider.SecretAccessKey) == "" {
		return StorageSettingError{Message: "请填写 Secret Access Key"}
	}
	if provider.SecretError != "" {
		return StorageSettingError{Message: provider.SecretError}
	}
	return nil
}

// storageProviderSecretInheritable 判定草稿是否允许继承已保存的隐藏凭据：
// 一旦修改 Endpoint、Vendor 或 Type，严禁继续继承旧 SecretAccessKey/SessionToken，防止 SSRF 窃取密钥。
func storageProviderSecretInheritable(draft, saved storagedto.StorageProvider) bool {
	draft = NormalizeStorageProvider(draft)
	saved = NormalizeStorageProvider(saved)
	if draft.Vendor != saved.Vendor || draft.Type != saved.Type {
		return false
	}
	return draft.Endpoint != "" && strings.EqualFold(draft.Endpoint, saved.Endpoint)
}

// storageProviderConnectionEqual 比较两个对象存储配置的全部连接关键字段是否完全一致。
func storageProviderConnectionEqual(a, b storagedto.StorageProvider) bool {
	a = NormalizeStorageProvider(a)
	b = NormalizeStorageProvider(b)
	return a.Vendor == b.Vendor &&
		a.Type == b.Type &&
		strings.EqualFold(a.Endpoint, b.Endpoint) &&
		a.Bucket == b.Bucket &&
		a.Region == b.Region &&
		a.AccessKeyID == b.AccessKeyID &&
		hmac.Equal([]byte(a.SecretAccessKey), []byte(b.SecretAccessKey)) &&
		hmac.Equal([]byte(a.SessionToken), []byte(b.SessionToken)) &&
		a.PathStyle == b.PathStyle
}

func hasMatchingSavedEnabledProvider(incoming storagedto.StorageProvider, saved storagedto.PrivateStorageSetting) bool {
	for _, item := range saved.Providers {
		if !item.Enabled || !StorageProviderConfigured(item) {
			continue
		}
		if storageProviderConnectionEqual(incoming, item) {
			return true
		}
	}
	return false
}

func hasEnabledStorageProvider(setting storagedto.PrivateStorageSetting) bool {
	for _, provider := range setting.Providers {
		if provider.Enabled {
			return true
		}
	}
	return false
}

// ValidateAdminStorageSettings 按实质连接变更规则校验存储配置：
// 若启用中的 provider 连接关键字段与数据库中已保存的启用 provider 完全一致，则放行保存无需重新测试；
// 仅当连接关键字段发生实质变更或新启用云存储时强校验短时连接测试票据。
func ValidateAdminStorageSettings(storageSetting storagedto.PrivateStorageSetting, saved *storagedto.PrivateStorageSetting, defaultPublicBaseURL string) error {
	if !hasEnabledStorageProvider(storageSetting) {
		base := strings.TrimSpace(storageSetting.ServerPublicBaseURL)
		if base == "" {
			base = strings.TrimSpace(defaultPublicBaseURL)
		}
		return ValidateServerPublicBaseURL(base)
	}
	if strings.TrimSpace(storageSetting.ServerPublicBaseURL) != "" {
		if err := ValidateServerPublicBaseURL(storageSetting.ServerPublicBaseURL); err != nil {
			return err
		}
	}
	// 票据 Host 必须匹配平台测试（platform）或当前 PUBLIC_BASE_URL 主机，防止跨主机重放。
	expectedHosts := []string{StorageTestTicketHost}
	if parsed, err := url.Parse(strings.TrimSpace(defaultPublicBaseURL)); err == nil && parsed.Hostname() != "" {
		expectedHosts = append(expectedHosts, parsed.Hostname())
	}
	for _, provider := range storageSetting.Providers {
		if !provider.Enabled {
			continue
		}
		if err := ValidateEnabledStorageDraft(provider); err != nil {
			return err
		}
		if saved != nil && hasMatchingSavedEnabledProvider(provider, *saved) {
			continue
		}
		if !StorageProviderTestMatches(provider, time.Now().UTC(), expectedHosts...) {
			return StorageSettingError{Message: "对象存储尚未通过连接测试或测试票据已过期，请重新测试连接"}
		}
	}
	return nil
}

// EncryptStorageProviderSecrets 加密 provider 凭据（空值与已加密值保持不变）。
func EncryptStorageProviderSecrets(provider storagedto.StorageProvider) (storagedto.StorageProvider, error) {
	if provider.SecretError != "" {
		return provider, nil
	}
	var err error
	if provider.SecretAccessKey, err = EncryptStorageSecret(provider.SecretAccessKey); err != nil {
		return provider, err
	}
	if provider.SessionToken, err = EncryptStorageSecret(provider.SessionToken); err != nil {
		return provider, err
	}
	return provider, nil
}

// EncryptStorageSecret 加密单个存储密钥。
func EncryptStorageSecret(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || strings.HasPrefix(value, EncryptedSecretPrefix) {
		return value, nil
	}
	encrypted, err := secret.EncryptFor(secret.DomainStorageProviderSecret, value)
	if err != nil {
		return "", StorageSettingError{Message: "存储凭据加密失败，请检查加密密钥配置"}
	}
	return encrypted, nil
}

// EncryptStorageSettings 在持久化边界加密全部 provider 凭据。

// DecryptStorageSecret 解密单个存储密钥；非当前密文格式一律拒绝（不做旧明文兼容）。
func DecryptStorageSecret(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if !strings.HasPrefix(value, EncryptedSecretPrefix) {
		return "", StorageSettingError{Message: "存储凭据不是加密格式（旧明文不兼容），请重新填写并连接测试"}
	}
	plain, err := secret.DecryptFor(secret.DomainStorageProviderSecret, value)
	if err != nil {
		return "", StorageSettingError{Message: "存储凭据解密失败，请重新填写并连接测试"}
	}
	return plain, nil
}

// DecryptStorageProviderSecrets 解密 provider 凭据；失败时写入 SecretError 并保留原始密文供诊断。
func DecryptStorageProviderSecrets(provider storagedto.StorageProvider) storagedto.StorageProvider {
	secretKey, err := DecryptStorageSecret(provider.SecretAccessKey)
	if err != nil {
		provider.SecretError = err.Error()
	} else {
		provider.SecretAccessKey = secretKey
	}
	sessionToken, tokenErr := DecryptStorageSecret(provider.SessionToken)
	if tokenErr != nil {
		if provider.SecretError == "" {
			provider.SecretError = tokenErr.Error()
		}
	} else {
		provider.SessionToken = sessionToken
	}
	return provider
}

// EncryptPrivateStorageSetting 加密存储配置中的全部 provider 凭据（storage 模块容量回写复用）。
func EncryptPrivateStorageSetting(setting storagedto.PrivateStorageSetting) (storagedto.PrivateStorageSetting, error) {
	if len(setting.Providers) == 0 {
		return setting, nil
	}
	providers := make([]storagedto.StorageProvider, len(setting.Providers))
	for i, provider := range setting.Providers {
		encrypted, err := EncryptStorageProviderSecrets(provider)
		if err != nil {
			return setting, err
		}
		providers[i] = encrypted
	}
	setting.Providers = providers
	return setting, nil
}

// StorageConfigKeyDigest 是当前加密密钥的摘要，用于票据绑定密钥轮换。
func StorageConfigKeyDigest() string {
	sum := sha256.Sum256([]byte(config.Cfg.DataEncryptKey))
	return hex.EncodeToString(sum[:16])
}

// StorageConnectionLocationDigest 计算不含密钥的连接位置摘要。
func StorageConnectionLocationDigest(provider storagedto.StorageProvider) string {
	provider = NormalizeStorageProvider(provider)
	payload := strings.Join([]string{
		provider.Vendor,
		provider.Type,
		provider.S3Preset,
		provider.Endpoint,
		provider.Region,
		provider.Bucket,
		boolString(provider.BucketInHost),
		boolString(provider.PathStyle),
		strings.Trim(strings.TrimSpace(provider.PathPrefix), "/"),
	}, "\x00")
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

// StorageProviderTestDigest 把连接位置与密钥/令牌一起摘要，票据必须与当前草稿完全一致。
func StorageProviderTestDigest(provider storagedto.StorageProvider) string {
	provider = NormalizeStorageProvider(provider)
	payload := strings.Join([]string{
		StorageConnectionLocationDigest(provider),
		provider.AccessKeyID,
		provider.SecretAccessKey,
		provider.SessionToken,
	}, "\x00")
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

// IssueStorageTestTicket 签发连接测试票据（绑定规范化 provider 摘要、密钥摘要、签发/过期时间与主机）。
func IssueStorageTestTicket(provider storagedto.StorageProvider, host string, now time.Time) string {
	provider = NormalizeStorageProvider(provider)
	payload := StorageTestTicketPayload{
		Digest:    StorageProviderTestDigest(provider),
		KeyDigest: StorageConfigKeyDigest(),
		IssuedAt:  now.Unix(),
		ExpiresAt: now.Add(StorageTestTicketTTL).Unix(),
		Host:      strings.ToLower(strings.TrimSpace(host)),
	}
	raw, _ := json.Marshal(payload)
	encoded := base64.RawURLEncoding.EncodeToString(raw)
	sig, err := secret.HMAC(StorageTestTicketDomain, []byte(encoded))
	if err != nil || sig == "" {
		return ""
	}
	return StorageTestTicketPrefix + encoded + "." + sig
}

// ValidateStorageTestTicket 校验签名、有效期、密钥摘要与规范化 provider 摘要。
func ValidateStorageTestTicket(provider storagedto.StorageProvider, ticket string, now time.Time, expectedHosts ...string) bool {
	ticket = strings.TrimSpace(ticket)
	if !strings.HasPrefix(ticket, StorageTestTicketPrefix) {
		return false
	}
	rest := strings.TrimPrefix(ticket, StorageTestTicketPrefix)
	parts := strings.Split(rest, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return false
	}
	expected, err := secret.HMAC(StorageTestTicketDomain, []byte(parts[0]))
	if err != nil || expected == "" || !hmac.Equal([]byte(expected), []byte(parts[1])) {
		return false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return false
	}
	var payload StorageTestTicketPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return false
	}
	// 票据绑定签发 Host（非空且为合法主机标识）；可选 expectedHosts 非空时要求精确匹配，防止跨主机重放。
	if payload.KeyDigest != StorageConfigKeyDigest() || !validStorageTestTicketHost(payload.Host) {
		return false
	}
	if len(expectedHosts) > 0 {
		matched := false
		for _, expected := range expectedHosts {
			if expected = strings.TrimSpace(expected); expected != "" && strings.EqualFold(expected, payload.Host) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	if payload.IssuedAt <= 0 || payload.ExpiresAt <= payload.IssuedAt || now.Unix() > payload.ExpiresAt {
		return false
	}
	normalized := NormalizeStorageProvider(provider)
	return hmac.Equal([]byte(payload.Digest), []byte(StorageProviderTestDigest(normalized)))
}

// StorageProviderTestMatches 校验保存请求携带的短时测试票据；expectedHosts 非空时要求票据 Host 精确匹配。
func StorageProviderTestMatches(provider storagedto.StorageProvider, now time.Time, expectedHosts ...string) bool {
	if strings.TrimSpace(provider.TestTicket) == "" {
		return false
	}
	return ValidateStorageTestTicket(provider, provider.TestTicket, now, expectedHosts...)
}

// validStorageTestTicketHost 校验票据 Host 为非空、无 scheme/路径/端口的主机标识。
func validStorageTestTicketHost(host string) bool {
	host = strings.TrimSpace(host)
	if host == "" || len(host) > 255 || strings.ContainsAny(host, "/?#@ \t\r\n") {
		return false
	}
	return true
}

func parseHTTPBaseURL(value string) (*url.URL, error) {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, StorageSettingError{Message: "服务器访问地址必须是完整的 http/https 地址"}
	}
	return parsed, nil
}

func boolString(value bool) string {
	if value {
		return "1"
	}
	return "0"
}
