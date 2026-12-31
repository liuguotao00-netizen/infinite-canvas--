package protocol

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

func ValidPaymentMethodID(value string) bool {
	if len(value) == 0 || len(value) > 32 {
		return false
	}
	for index, char := range value {
		if (char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') {
			continue
		}
		if index > 0 && (char == '-' || char == '_') {
			continue
		}
		return false
	}
	return true
}

func manifestHasConfigField(manifest Manifest, name string) bool {
	for _, field := range manifest.Configuration.Fields {
		if field.Name == name {
			return true
		}
	}
	return false
}

func normalizeManifest(manifest *Manifest) error {
	if manifest == nil {
		return fmt.Errorf("plugin manifest is missing")
	}
	if len(manifest.Contributes.Providers) == 0 {
		manifest.Metadata.Execution = manifest.Runtime.Backend
		return nil
	}
	return normalizeManifestForProvider(manifest, 0)
}

func normalizeManifestForProvider(manifest *Manifest, index int) error {
	if manifest == nil || index < 0 || index >= len(manifest.Contributes.Providers) {
		return fmt.Errorf("plugin provider contribution is missing")
	}
	provider := manifest.Contributes.Providers[index]
	manifest.Metadata.PluginID = manifest.Metadata.ID
	manifest.Metadata.ID = provider.ID
	manifest.Metadata.Categories = provider.Capabilities
	manifest.Metadata.Scopes = provider.Scopes
	manifest.Metadata.Parameters = provider.Parameters
	manifest.Metadata.ImageParameters = provider.ImageParameters
	manifest.Metadata.VideoReferences = provider.VideoReferences
	manifest.Metadata.VideoModes = provider.VideoModes
	manifest.Metadata.VideoOutputs = provider.VideoOutputs
	manifest.Metadata.VideoDrafts = provider.VideoDrafts
	manifest.Metadata.Create = operationSummary(provider.Create)
	manifest.Metadata.Agent = operationSummaryPtr(provider.Agent)
	manifest.Metadata.Poll = operationSummaryPtr(provider.Poll)
	manifest.Metadata.PollIntervalSeconds = 0
	if provider.Poll != nil && provider.Poll.IntervalSeconds != nil {
		manifest.Metadata.PollIntervalSeconds = *provider.Poll.IntervalSeconds
	}
	manifest.Metadata.Cancel = operationSummaryPtr(provider.Cancel)
	manifest.Metadata.ContentType = provider.Create.ContentType
	manifest.Metadata.TextWire, manifest.Metadata.AgentWire = "", ""
	if hasCapability(provider.Capabilities, CapabilityText) {
		manifest.Metadata.TextWire = TextWireForPath(provider.Create.Path)
		if provider.Agent != nil {
			manifest.Metadata.AgentWire = AgentWireForPath(provider.Agent.Path)
			if manifest.Metadata.AgentWire == "" {
				return fmt.Errorf("provider %q declares agent operation with unsupported wire path %q", provider.ID, provider.Agent.Path)
			}
		}
	}
	manifest.Metadata.Auth = provider.Auth
	manifest.Metadata.DeclaredProviderOptionKeys = extractDeclaredProviderOptionKeys(provider)
	manifest.Metadata.DisallowsAudioWithoutVisual = provider.DisallowsAudioWithoutVisual || detectDisallowsAudioWithoutVisual(provider.Validations)
	manifest.Metadata.RequiresPublicMediaURLs = provider.RequiresPublicMediaURLs
	manifest.Metadata.PrefersPublicMediaURLs = detectPrefersPublicMediaURLs(provider, manifest.Metadata.TextWire)
	manifest.Metadata.DetachedPolling = provider.DetachedPolling
	manifest.Metadata.IdempotentCreate = provider.IdempotentCreate
	manifest.Metadata.Kind = provider.Kind
	manifest.Metadata.Execution = manifest.Runtime.Backend
	manifest.Create = provider.Create
	manifest.FinalizeDraft = provider.FinalizeDraft
	manifest.Receipt = provider.Receipt
	manifest.Upload = provider.Upload
	manifest.Agent = provider.Agent
	manifest.Poll = provider.Poll
	manifest.Cancel = provider.Cancel
	manifest.ResultOperation = provider.Result
	manifest.Response = provider.Response
	manifest.AgentResponse = provider.AgentResponse
	manifest.Auth = provider.Auth
	manifest.Validations = provider.Validations
	manifest.RequestBindings = provider.RequestBindings
	return nil
}

func hasNonProviderContribution(contributes ManifestContributions) bool {
	if len(contributes.SMSProviders) > 0 {
		return true
	}
	return len(contributes.PaymentProviders) > 0 || len(contributes.Workflows) > 0 || len(contributes.CanvasNodes) > 0 || len(contributes.Transforms) > 0 || len(contributes.Commands) > 0 || len(contributes.AssetSources) > 0 || len(contributes.UsageObservers) > 0 || len(contributes.AICapabilities) > 0 || len(contributes.Agents) > 0 || len(contributes.ImportExport) > 0
}

func operationSummary(operation ManifestOperation) string {
	path := strings.ReplaceAll(operation.Path, "{{model}}", "{model}")
	path = strings.ReplaceAll(path, "{{taskId}}", "{task_id}")
	return strings.ToUpper(operation.Method) + " " + path
}

func operationSummaryPtr(operation *ManifestOperation) string {
	if operation == nil {
		return ""
	}
	return operationSummary(*operation)
}

func validateManifestOperation(operation ManifestOperation, allowPollInterval bool) error {
	if seconds := operation.IntervalSeconds; seconds != nil {
		if !allowPollInterval {
			return fmt.Errorf("intervalSeconds is only supported on a non-detached declarative video poll operation")
		}
		if *seconds < 5 || *seconds > 300 {
			return fmt.Errorf("intervalSeconds must be between 5 and 300")
		}
	}
	method := strings.ToUpper(strings.TrimSpace(operation.Method))
	if method != http.MethodGet && method != http.MethodPost && method != http.MethodDelete && method != http.MethodPut {
		return fmt.Errorf("unsupported HTTP method %q", operation.Method)
	}
	if operation.PathTemplate == nil && !isRelativePath(operation.Path) {
		return fmt.Errorf("path must be relative: %q", operation.Path)
	}
	contentType := strings.ToLower(strings.TrimSpace(strings.Split(defaultValue(operation.ContentType, "application/json"), ";")[0]))
	switch contentType {
	case "application/json", "multipart/form-data", "application/x-www-form-urlencoded", "application/octet-stream", "":
	default:
		return fmt.Errorf("unsupported content type %q", operation.ContentType)
	}
	if len(operation.Files) > 0 && operation.ContentTypeTemplate == nil && contentType != "multipart/form-data" {
		return fmt.Errorf("file parts require multipart/form-data")
	}
	for _, file := range operation.Files {
		if strings.TrimSpace(file.Name) == "" || file.Source == nil {
			return fmt.Errorf("multipart file part requires name and source")
		}
	}
	return nil
}

func manifestError(payload map[string]any, paths ...string) bool {
	for _, path := range paths {
		value := pathValue(payload, path)
		switch typed := value.(type) {
		case nil:
			continue
		case string:
			switch strings.ToLower(strings.TrimSpace(typed)) {
			case "", "0", "ok", "success", "succeeded", "true":
				continue
			default:
				return true
			}
		case float64:
			if typed == 0 {
				continue
			}
			return true
		case float32:
			if typed == 0 {
				continue
			}
			return true
		case int, int8, int16, int32, int64:
			if reflectValueIsZero(typed) {
				continue
			}
			return true
		case uint, uint8, uint16, uint32, uint64:
			if reflectValueIsZero(typed) {
				continue
			}
			return true
		default:
			return true
		}
	}
	return false
}

func reflectValueIsZero(value any) bool {
	switch typed := value.(type) {
	case int:
		return typed == 0
	case int8:
		return typed == 0
	case int16:
		return typed == 0
	case int32:
		return typed == 0
	case int64:
		return typed == 0
	case uint:
		return typed == 0
	case uint8:
		return typed == 0
	case uint16:
		return typed == 0
	case uint32:
		return typed == 0
	case uint64:
		return typed == 0
	default:
		return false
	}
}

// firstPathJSONValue keeps scalar response fields string-like while allowing
// providers to return tool arguments as an object instead of a JSON string.
// The platform tool contract always stores arguments as JSON text.
func firstPathJSONValue(payload map[string]any, paths ...string) string {
	for _, path := range paths {
		value := pathValue(payload, path)
		switch typed := value.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				return strings.TrimSpace(typed)
			}
		case nil:
			continue
		default:
			encoded, err := json.Marshal(typed)
			if err == nil && len(encoded) > 0 {
				return string(encoded)
			}
		}
	}
	return ""
}

func isRelativePath(path string) bool {
	parsed, err := url.Parse(strings.TrimSpace(path))
	return err == nil && parsed.Path != "" && strings.HasPrefix(parsed.Path, "/") && !strings.HasPrefix(parsed.Path, "//") && parsed.Host == "" && parsed.User == nil && parsed.Scheme == ""
}

func validManifestIdentifier(value string) bool {
	if len(value) == 0 || len(value) > 96 {
		return false
	}
	for index, char := range value {
		if (char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') || char == '-' || char == '_' || char == '.' {
			if index == 0 && (char == '-' || char == '_' || char == '.') {
				return false
			}
			continue
		}
		return false
	}
	return true
}
