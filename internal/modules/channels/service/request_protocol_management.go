package service

import (
	"bytes"
	"encoding/json"
	settingssvc "mfncanvas/internal/modules/settings/service"

	"mfncanvas/internal/shared/protocol"
	"regexp"
	"strings"
	"time"
)

type RequestProtocolBinding struct {
	ChannelID       string `json:"channelId"`
	ModelID         string `json:"modelId"`
	ModelKey        string `json:"modelKey"`
	ProtocolRelease string `json:"protocolRelease,omitempty"`
}

type RequestProtocolRelease struct {
	Version  string                   `json:"version"`
	SHA256   string                   `json:"sha256"`
	Current  bool                     `json:"current"`
	Manifest protocol.Manifest        `json:"manifest"`
	Bindings []RequestProtocolBinding `json:"bindings"`
}

type RequestProtocolView struct {
	ID           string                   `json:"id"`
	ProviderID   string                   `json:"providerId"`
	Version      string                   `json:"version"`
	SHA256       string                   `json:"sha256"`
	Source       string                   `json:"source"`
	UpstreamKind string                   `json:"upstreamKind"`
	ReadOnly     bool                     `json:"readOnly"`
	Enabled      bool                     `json:"enabled"`
	UpdatedAt    time.Time                `json:"updatedAt"`
	Manifest     protocol.Manifest        `json:"manifest"`
	Bindings     []RequestProtocolBinding `json:"bindings"`
	Releases     []RequestProtocolRelease `json:"releases"`
}

type RequestProtocolCheck struct {
	Manifest json.RawMessage            `json:"manifest"`
	Request  protocol.GenerationRequest `json:"request"`
	Response json.RawMessage            `json:"response,omitempty"`
	Phase    string                     `json:"phase"`
	TaskID   string                     `json:"taskId,omitempty"`
}

type RequestProtocolCheckResult struct {
	Create   protocol.RequestSpec  `json:"create"`
	Poll     *protocol.RequestSpec `json:"poll,omitempty"`
	Download *protocol.RequestSpec `json:"download,omitempty"`
	Parsed   any                   `json:"parsed,omitempty"`
	Warnings []string              `json:"warnings"`
}

type PublishRequestProtocolRequest struct {
	ID             string               `json:"id"`
	ExpectedSHA256 string               `json:"expectedSha256,omitempty"`
	Check          RequestProtocolCheck `json:"check"`
}

var RequestProtocolIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)

// defaultDeclarativeProtocolPermissions 返回声明式协议默认权限集合。
func defaultDeclarativeProtocolPermissions() []string {
	return []string{"generation.run", "media.read"}
}

func NormalizeDeclarativeProtocolPermissions(permissions []string) []string {
	normalized := make([]string, 0, len(permissions))
	seen := make(map[string]struct{}, len(permissions))
	for _, permission := range permissions {
		trimmed := strings.TrimSpace(permission)
		if trimmed == "" {
			continue
		}
		if _, exists := seen[trimmed]; exists {
			continue
		}
		seen[trimmed] = struct{}{}
		normalized = append(normalized, trimmed)
	}
	if len(normalized) == 0 {
		return append([]string(nil), defaultDeclarativeProtocolPermissions()...)
	}
	return normalized
}

func isSingleDeclarativeProtocolManifest(manifest protocol.Manifest) bool {
	allowed := protocol.ManifestContributions{Providers: manifest.Contributes.Providers}
	actual, _ := json.Marshal(manifest.Contributes)
	expected, _ := json.Marshal(allowed)
	return len(manifest.Contributes.Providers) == 1 && bytes.Equal(actual, expected) &&
		manifest.Entry == "" && len(manifest.Surfaces) == 0 && manifest.Runtime.Web == "" &&
		(manifest.Runtime.Backend == "" || manifest.Runtime.Backend == "declarative")
}

func IsEditableDeclarativeProtocolManifest(manifest protocol.Manifest) bool {
	return isSingleDeclarativeProtocolManifest(manifest) && manifest.Metadata.ID != "" && manifest.Metadata.ID == manifest.Contributes.Providers[0].ID
}

func ManagedRequestProtocol(raw []byte) (protocol.Manifest, protocol.Adapter, error) {
	var manifest protocol.Manifest
	if len(raw) == 0 || len(raw) > protocol.PluginManifestMaxBytes {
		return manifest, nil, settingssvc.BadRequest("请求协议为空或超出大小限制")
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return manifest, nil, settingssvc.BadRequest("请求协议 JSON 无效：" + err.Error())
	}
	// This editor manages declarative request plugins only; executable or UI
	// plugin contributions keep the standard package installation boundary.
	if !isSingleDeclarativeProtocolManifest(manifest) {
		return manifest, nil, settingssvc.BadRequest("请求协议只支持一个声明式请求定义，不能包含可执行代码或其他插件贡献")
	}
	for _, field := range manifest.Configuration.Fields {
		if field.Type == "secret" && field.Default != nil && field.Default != "" {
			return manifest, nil, settingssvc.BadRequest("密钥必须保存在渠道中，不能写入协议默认值")
		}
	}
	provider := manifest.Contributes.Providers[0]
	switch strings.ToLower(strings.TrimSpace(provider.Auth.Type)) {
	case "", "none", "bearer", "basic", "anthropic", "google-api-key", "gemini", "volcengine-v4", "aws-sigv4", "tc3":
	case "header", "api-key", "apikey":
		if strings.TrimSpace(provider.Auth.Header) == "" {
			return manifest, nil, settingssvc.BadRequest("自定义鉴权需要填写请求头名称")
		}
	case "query":
		if strings.TrimSpace(provider.Auth.Query) == "" && strings.TrimSpace(provider.Auth.Field) == "" {
			return manifest, nil, settingssvc.BadRequest("查询参数鉴权需要填写参数名称")
		}
	default:
		return manifest, nil, settingssvc.BadRequest("不支持该鉴权类型")
	}
	operations := []*protocol.ManifestOperation{&provider.Create, provider.FinalizeDraft, provider.Poll, provider.Result, provider.Cancel, provider.Agent}
	if provider.Receipt != nil {
		operations = append(operations, &provider.Receipt.ManifestOperation)
	}
	if provider.Upload != nil {
		operations = append(operations, &provider.Upload.ManifestOperation)
	}
	for _, operation := range operations {
		if operation == nil {
			continue
		}
		for key := range operation.Headers {
			if sensitiveProtocolField(key) {
				return manifest, nil, settingssvc.BadRequest("鉴权请求头请在鉴权方式中配置，密钥由渠道注入")
			}
		}
		for key := range operation.Query {
			if sensitiveProtocolField(key) {
				return manifest, nil, settingssvc.BadRequest("鉴权参数请在鉴权方式中配置，密钥由渠道注入")
			}
		}
	}
	adapters, err := protocol.LoadInstalledProviders(raw)
	if err != nil {
		return manifest, nil, settingssvc.BadRequest("请求协议校验失败：" + err.Error())
	}
	return manifest, adapters[0], nil
}

func sensitiveProtocolField(name string) bool {
	value := strings.ToLower(strings.NewReplacer("-", "", "_", "").Replace(name))
	return value == "authorization" || value == "cookie" || strings.Contains(value, "apikey") ||
		value == "accesskey" || value == "secretkey" || value == "token" || value == "accesstoken"
}
