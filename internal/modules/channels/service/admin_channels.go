package service

import (
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	"mfncanvas/internal/platform/kernel"
	mediaconfig "mfncanvas/internal/shared/mediaconfig"
)

const (
	AdminChannelExportFormat       = "mfncanvas.system-channels"
	AdminChannelExportVersion      = 1
	ChannelAPIKeyUpdateModeAppend  = "append"
	ChannelAPIKeyUpdateModeReplace = "replace"
)

// AdminChannelView 管理端脱敏渠道视图：永远不输出明文 apiKey / uploadApiKey，仅通过布尔标记与密钥池摘要回显状态。
type AdminChannelView struct {
	ID                  string                               `json:"id"`
	APIFormat           string                               `json:"apiFormat"`
	Name                string                               `json:"name"`
	BaseURL             string                               `json:"baseUrl"`
	APIKey              string                               `json:"apiKey"`
	HasAPIKey           bool                                 `json:"hasApiKey"`
	KeySelectionMode    string                               `json:"keySelectionMode"`
	KeyPool             *channelsdto.ChannelKeyPoolSummary   `json:"keyPool,omitempty"`
	UploadAPIKey        string                               `json:"uploadApiKey,omitempty"`
	HasUploadAPIKey     bool                                 `json:"hasUploadApiKey"`
	Models              []string                             `json:"models"`
	InventoryModelCount int                                  `json:"inventoryModelCount"`
	EnabledModelCount   int                                  `json:"enabledModelCount"`
	Timeout             int                                  `json:"timeout"`
	Enabled             bool                                 `json:"enabled"`
	Remark              string                               `json:"remark"`
	BridgeID            string                               `json:"bridgeId,omitempty"`
	MediaTransport      *mediaconfig.ReferenceMediaTransport `json:"mediaTransport,omitempty"`
	SortOrder           int                                  `json:"sortOrder"`
	CreatedAt           time.Time                            `json:"createdAt"`
	UpdatedAt           time.Time                            `json:"updatedAt"`
}

// AdminChannelCreateInput 单条新建系统渠道入参（apiKey 支持多行粘贴批量创建多把 Key）。
type AdminChannelCreateInput struct {
	Name             string                               `json:"name"`
	APIFormat        string                               `json:"apiFormat"`
	BaseURL          string                               `json:"baseUrl"`
	APIKey           string                               `json:"apiKey"`
	APIKeys          []string                             `json:"apiKeys,omitempty"`
	KeySelectionMode string                               `json:"keySelectionMode,omitempty"`
	UploadAPIKey     string                               `json:"uploadApiKey,omitempty"`
	Timeout          int                                  `json:"timeout"`
	Enabled          *bool                                `json:"enabled,omitempty"`
	Remark           string                               `json:"remark"`
	BridgeID         string                               `json:"bridgeId,omitempty"`
	MediaTransport   *mediaconfig.ReferenceMediaTransport `json:"mediaTransport,omitempty"`
	SortOrder        *int                                 `json:"sortOrder,omitempty"`
}

// AdminChannelUpdateInput 单条更新系统渠道入参，强制要求携带 expectedUpdatedAt 乐观锁版本。
type AdminChannelUpdateInput struct {
	ExpectedUpdatedAt time.Time                            `json:"expectedUpdatedAt"`
	Name              *string                              `json:"name,omitempty"`
	APIFormat         *string                              `json:"apiFormat,omitempty"`
	BaseURL           *string                              `json:"baseUrl,omitempty"`
	APIKey            *string                              `json:"apiKey,omitempty"`
	APIKeys           []string                             `json:"apiKeys,omitempty"`
	APIKeyUpdateMode  string                               `json:"apiKeyUpdateMode,omitempty"`
	ClearAPIKey       bool                                 `json:"clearApiKey,omitempty"`
	KeySelectionMode  *string                              `json:"keySelectionMode,omitempty"`
	UploadAPIKey      *string                              `json:"uploadApiKey,omitempty"`
	ClearUploadAPIKey bool                                 `json:"clearUploadApiKey,omitempty"`
	Timeout           *int                                 `json:"timeout,omitempty"`
	Enabled           *bool                                `json:"enabled,omitempty"`
	Remark            *string                              `json:"remark,omitempty"`
	BridgeID          *string                              `json:"bridgeId,omitempty"`
	MediaTransport    *mediaconfig.ReferenceMediaTransport `json:"mediaTransport,omitempty"`
	SortOrder         *int                                 `json:"sortOrder,omitempty"`
}

// AdminChannelExportPayload 无密钥系统渠道导出包，可安全跨环境迁移。
type AdminChannelExportPayload struct {
	Format     string                   `json:"format"`
	Version    int                      `json:"version"`
	ExportedAt time.Time                `json:"exportedAt"`
	Channels   []AdminChannelExportItem `json:"channels"`
}

// AdminChannelExportItem 单个渠道导出条目（严格不包含 APIKey/UploadAPIKey 等任何敏感密钥）。
type AdminChannelExportItem struct {
	Name           string                               `json:"name"`
	APIFormat      string                               `json:"apiFormat"`
	BaseURL        string                               `json:"baseUrl"`
	Timeout        int                                  `json:"timeout"`
	Enabled        bool                                 `json:"enabled"`
	Remark         string                               `json:"remark,omitempty"`
	BridgeID       string                               `json:"bridgeId,omitempty"`
	MediaTransport *mediaconfig.ReferenceMediaTransport `json:"mediaTransport,omitempty"`
	SortOrder      int                                  `json:"sortOrder"`
	Models         []AdminChannelModelSaveInput         `json:"models"`
}

// AdminChannelImportResult 安全增量导入结果汇总（绝不删除未在导入包中出现的现有渠道）。
type AdminChannelImportResult struct {
	CreatedChannels []string `json:"createdChannels"`
	UpdatedChannels []string `json:"updatedChannels"`
	SavedModels     int      `json:"savedModels"`
	Warnings        []string `json:"warnings"`
	Errors          []string `json:"errors"`
}

// ToAdminChannelView 将已解密的渠道 DTO 脱敏为管理端响应视图。
func ToAdminChannelView(ch channelsdto.ModelChannel) AdminChannelView {
	normalized := NormalizeModelChannel(ch)
	models := normalized.Models
	if models == nil {
		models = []string{}
	}
	return AdminChannelView{
		ID:                  normalized.ID,
		APIFormat:           normalized.APIFormat,
		Name:                normalized.Name,
		BaseURL:             normalized.BaseURL,
		APIKey:              "",
		HasAPIKey:           strings.TrimSpace(ch.APIKey) != "" || len(ch.Keys) > 0,
		KeySelectionMode:    NormalizeKeySelectionMode(normalized.KeySelectionMode),
		UploadAPIKey:        "",
		HasUploadAPIKey:     strings.TrimSpace(ch.UploadAPIKey) != "",
		Models:              models,
		InventoryModelCount: normalized.InventoryModelCount,
		EnabledModelCount:   normalized.EnabledModelCount,
		Timeout:             normalized.Timeout,
		Enabled:             normalized.Enabled,
		Remark:              normalized.Remark,
		BridgeID:            normalized.BridgeID,
		MediaTransport:      normalized.MediaTransport,
		SortOrder:           normalized.SortOrder,
		CreatedAt:           normalized.CreatedAt,
		UpdatedAt:           normalized.UpdatedAt,
	}
}

// ValidateChannelBasics 校验渠道名称、目录协议格式与接口地址；返回规范化后的字段值。
func ValidateChannelBasics(name, apiFormat, baseURL string) (string, string, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 160 {
		return "", "", "", kernel.BadRequest("渠道名称不能为空且不能超过 160 个字符")
	}
	rawFormat := strings.ToLower(strings.TrimSpace(apiFormat))
	if rawFormat != "" && rawFormat != ChannelAPIFormatOpenAI && rawFormat != ChannelAPIFormatGemini {
		return "", "", "", kernel.BadRequest("目录协议格式仅支持 openai 或 gemini")
	}
	normalizedFormat := NormalizeChannelAPIFormat(rawFormat)
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return "", "", "", kernel.BadRequest("请输入接口地址")
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || strings.TrimSpace(parsed.Host) == "" {
		return "", "", "", kernel.BadRequest("接口地址必须是合法的 http 或 https URL")
	}
	return name, normalizedFormat, baseURL, nil
}

// SameChannelBaseURL 判断两个渠道接口地址在规范化协议、主机、默认端口（:80/:443）与末尾斜杠后是否完全一致。
// 修改 baseUrl 时严禁沿用旧加密密钥，防止将隐藏密钥重定向泄漏到其他主机。
func SameChannelBaseURL(left, right string) bool {
	a := canonicalChannelBaseURL(left)
	b := canonicalChannelBaseURL(right)
	return a != "" && a == b
}

func canonicalChannelBaseURL(raw string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return ""
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return trimmed
	}
	parsed.Scheme = strings.ToLower(parsed.Scheme)
	hostname := strings.ToLower(parsed.Hostname())
	port := parsed.Port()
	if (parsed.Scheme == "http" && port == "80") || (parsed.Scheme == "https" && port == "443") {
		port = ""
	}
	if port != "" {
		if strings.Contains(hostname, ":") {
			parsed.Host = "[" + hostname + "]:" + port
		} else {
			parsed.Host = hostname + ":" + port
		}
	} else {
		if strings.Contains(hostname, ":") {
			parsed.Host = "[" + hostname + "]"
		} else {
			parsed.Host = hostname
		}
	}
	return strings.TrimRight(parsed.String(), "/")
}

// DuplicateChannelName 为深拷贝渠道生成带“副本”后缀且长度合规的新名称。
func DuplicateChannelName(name string) string {
	const suffix = " - 副本"
	base := []rune(strings.TrimSpace(name))
	if len(base) == 0 {
		base = []rune("系统渠道")
	}
	maxBase := 160 - len([]rune(suffix))
	if len(base) > maxBase {
		base = base[:maxBase]
	}
	return string(base) + suffix
}
