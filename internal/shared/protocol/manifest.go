package protocol

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

type ManifestOperation struct {
	Method              string             `json:"method"`
	Path                string             `json:"path"`
	IntervalSeconds     *int               `json:"intervalSeconds,omitempty"`
	PathTemplate        any                `json:"pathTemplate,omitempty"`
	OriginPath          bool               `json:"originPath,omitempty"`
	ContentType         string             `json:"contentType,omitempty"`
	ContentTypeTemplate any                `json:"contentTypeTemplate,omitempty"`
	Headers             map[string]any     `json:"headers,omitempty"`
	Query               map[string]any     `json:"query,omitempty"`
	Body                any                `json:"body,omitempty"`
	Files               []ManifestFilePart `json:"files,omitempty"`
}

// ManifestUpload 声明“先上传素材、再按上游素材 ID 引用”的前置步骤。宿主在 create 之前
// 对 Kinds 内的每个输入媒体执行一次该请求（模板里可用 media.* 引用当前媒体），
// 用 ID 表达式从响应取出上游素材 ID，写入 media.uploadId 供 create 模板引用。
// 恢复已有上游任务时不会重复上传。
type ManifestUpload struct {
	ManifestOperation
	Kinds []string `json:"kinds"`
	ID    any      `json:"id"`
}

type ManifestReceipt struct {
	ManifestOperation
	ReceiptPolicy
	TaskID any `json:"taskId"`
	State  any `json:"state"`
}

type ReceiptPolicy struct {
	PendingConflictCode string `json:"pendingConflictCode,omitempty"`
	RetryAfterNotFound  bool   `json:"retryAfterNotFound,omitempty"`
}

type ManifestFilePart struct {
	Name     string `json:"name"`
	Source   any    `json:"source"`
	Filename any    `json:"filename,omitempty"`
	MIMEType any    `json:"mimeType,omitempty"`
}

type ManifestResponse struct {
	TaskIDPaths     []string `json:"taskIdPaths,omitempty"`
	StatusPaths     []string `json:"statusPaths,omitempty"`
	ErrorPaths      []string `json:"errorPaths,omitempty"`
	MessagePaths    []string `json:"messagePaths,omitempty"`
	TextPaths       []string `json:"textPaths,omitempty"`
	ReasoningPaths  []string `json:"reasoningPaths,omitempty"`
	ResultURLPaths  []string `json:"resultUrlPaths,omitempty"`
	ResultPaths     []string `json:"resultPaths,omitempty"`
	ResultKind      string   `json:"resultKind,omitempty"`
	ResultEphemeral bool     `json:"resultEphemeral,omitempty"`
	// BinaryPayload 表示 create 同步返回二进制媒体（如 /audio/speech 的音频流）。
	// 声明式解析会把整个响应体包装为对应能力的单个媒体结果，不做 JSON 路径提取。
	BinaryPayload bool `json:"binaryPayload,omitempty"`
	// StreamedJSONAudio 表示 create 返回由连续 JSON 对象组成的 HTTP chunked 音频流；
	// 每个对象可携带 data（Base64 音频片段）、code/message 和 usage。
	StreamedJSONAudio bool `json:"streamedJsonAudio,omitempty"`
	TaskID            any  `json:"taskId,omitempty"`
	Status            any  `json:"status,omitempty"`
	Message           any  `json:"message,omitempty"`
	// Stage 映射上游可读的排队/生成阶段文案，宿主只用于任务进度展示。
	Stage any `json:"stage,omitempty"`
	// QueueAhead 映射排在本任务前面的条数；分离式回查据此拉长回查间隔，减少长队列下的无效查询。
	QueueAhead any `json:"queueAhead,omitempty"`
	Text       any `json:"text,omitempty"`
	Reasoning  any `json:"reasoning,omitempty"`
	Images     any `json:"images,omitempty"`
	Videos     any `json:"videos,omitempty"`
	Audios     any `json:"audios,omitempty"`
	Usage      any `json:"usage,omitempty"`
}

// ManifestAgentResponse describes the provider response shape for a
// tool-capable text request. Tool call paths are resolved against each item in
// ToolCallsPath.
type ManifestAgentResponse struct {
	Text                   any      `json:"text,omitempty"`
	Reasoning              any      `json:"reasoning,omitempty"`
	TextPaths              []string `json:"textPaths,omitempty"`
	ReasoningPaths         []string `json:"reasoningPaths,omitempty"`
	ToolCallsPath          string   `json:"toolCallsPath,omitempty"`
	ToolCallIDPaths        []string `json:"toolCallIdPaths,omitempty"`
	ToolCallNamePaths      []string `json:"toolCallNamePaths,omitempty"`
	ToolCallArgsPaths      []string `json:"toolCallArgumentsPaths,omitempty"`
	ToolCallSignaturePaths []string `json:"toolCallThoughtSignaturePaths,omitempty"`
}

// LoadInstalledProviders loads every declarative provider contribution from one
// plugin package. Provider execution has a single track: only declarative
// manifests are executable; the legacy host-bound handwritten adapter path is
// intentionally not supported. The package remains the lifecycle and permission
// unit while providers are separate execution entries in the runtime index.
func LoadInstalledProviders(data []byte) ([]Adapter, error) {
	manifest, err := decodeManifest(data)
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(strings.TrimSpace(manifest.Runtime.Backend), "host:") {
		return nil, fmt.Errorf("plugin %q uses unsupported host execution backend; providers must be declarative", manifest.Metadata.ID)
	}
	if len(manifest.Contributes.Providers) == 0 {
		adapter, err := loadDeclarativeManifest(manifest)
		if err != nil {
			return nil, err
		}
		return []Adapter{adapter}, nil
	}
	result := make([]Adapter, 0, len(manifest.Contributes.Providers))
	for index := range manifest.Contributes.Providers {
		adapter, err := loadDeclarativeManifestProvider(manifest, index)
		if err != nil {
			return nil, err
		}
		result = append(result, adapter)
	}
	return result, nil
}

func LoadManifest(data []byte) (Adapter, error) {
	manifest, err := decodeManifest(data)
	if err != nil {
		return nil, err
	}
	return loadDeclarativeManifest(manifest)
}

func decodeManifest(data []byte) (Manifest, error) {
	var manifest Manifest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return Manifest{}, fmt.Errorf("decode plugin manifest: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return Manifest{}, fmt.Errorf("decode plugin manifest: multiple JSON values")
		}
		return Manifest{}, fmt.Errorf("decode plugin manifest: %w", err)
	}
	if err := ValidateManifest(manifest); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

func loadDeclarativeManifest(manifest Manifest) (Adapter, error) {
	manifest.Runtime.Backend = "declarative"
	if err := normalizeManifest(&manifest); err != nil {
		return nil, err
	}
	return manifestAdapter{manifest: manifest}, nil
}

func loadDeclarativeManifestProvider(manifest Manifest, index int) (Adapter, error) {
	manifest.Runtime.Backend = "declarative"
	if err := normalizeManifestForProvider(&manifest, index); err != nil {
		return nil, err
	}
	return manifestAdapter{manifest: manifest}, nil
}

func ValidateManifest(manifest Manifest) error {
	seenSMS := map[string]bool{}
	for _, provider := range manifest.Contributes.SMSProviders {
		if !validManifestIdentifier(provider.ID) || strings.TrimSpace(provider.Label) == "" || seenSMS[provider.ID] {
			return fmt.Errorf("invalid or duplicate SMS provider contribution")
		}
		seenSMS[provider.ID] = true
	}
	if version := strings.TrimSpace(manifest.APIVersion); version != "yingce.plugin/v1" && version != "yingce.plugin/v2" {
		return fmt.Errorf("unsupported protocol manifest apiVersion %q", manifest.APIVersion)
	}
	if strings.TrimSpace(manifest.Metadata.ID) == "" || strings.TrimSpace(manifest.Metadata.Version) == "" {
		return fmt.Errorf("protocol manifest metadata requires id and version")
	}
	if strings.TrimSpace(manifest.Metadata.Name) == "" {
		return fmt.Errorf("protocol manifest metadata requires name")
	}
	if !validManifestIdentifier(manifest.Metadata.ID) {
		return fmt.Errorf("protocol manifest metadata id is invalid")
	}
	if len(manifest.Metadata.Name) > 160 || len(manifest.Metadata.Vendor) > 120 {
		return fmt.Errorf("protocol manifest metadata name or vendor is too long")
	}
	if len(manifest.Contributes.Providers) == 0 && !hasNonProviderContribution(manifest.Contributes) {
		return fmt.Errorf("plugin must declare at least one contribution")
	}
	backend := strings.TrimSpace(manifest.Runtime.Backend)
	switch backend {
	case "", "declarative":
	case "rpc":
		if len(manifest.Contributes.Providers) > 0 {
			return fmt.Errorf("provider contributions must declare the declarative backend")
		}
	case "trusted-backend":
		if len(manifest.Contributes.Providers) > 0 {
			return fmt.Errorf("provider contributions must declare the declarative backend")
		}
	default:
		return fmt.Errorf("unsupported plugin backend %q", backend)
	}
	if len(manifest.Contributes.Providers) == 0 {
		return validatePaymentProviderContributions(manifest)
	}
	providerIDs := make(map[string]struct{}, len(manifest.Contributes.Providers))
	for index, provider := range manifest.Contributes.Providers {
		if strings.TrimSpace(provider.ID) == "" || strings.TrimSpace(provider.Label) == "" || !validManifestIdentifier(provider.ID) {
			return fmt.Errorf("provider contribution %d requires a valid id and label", index)
		}
		if _, exists := providerIDs[provider.ID]; exists {
			return fmt.Errorf("duplicate provider contribution %q", provider.ID)
		}
		providerIDs[provider.ID] = struct{}{}
		if err := ValidateImageParameters(provider.ImageParameters); err != nil {
			return fmt.Errorf("provider %q image parameters: %w", provider.ID, err)
		}
		if rule := provider.VideoReferences; rule != nil {
			if !hasCapability(provider.Capabilities, CapabilityVideo) || !rule.valid() {
				return fmt.Errorf("provider %q has an invalid videoReferences contract", provider.ID)
			}
		}
		for _, parameter := range provider.ImageParameters {
			if parameter.Binding == "" {
				return fmt.Errorf("provider %q image parameter %s requires a binding", provider.ID, parameter.Name)
			}
			if strings.HasPrefix(parameter.Binding, "providerOptions.") && !strings.HasPrefix(parameter.Binding, "providerOptions."+provider.ID+".") {
				return fmt.Errorf("provider %q image parameter %s must use its own namespace", provider.ID, parameter.Name)
			}
		}
		if len(provider.Capabilities) == 0 || len(provider.Scopes) == 0 {
			return fmt.Errorf("provider contribution %q requires capabilities and scopes", provider.ID)
		}
		switch provider.Kind {
		case "", ProviderKindGeneration:
		case ProviderKindProcessing:
			if len(provider.Capabilities) != 1 || provider.Capabilities[0] == CapabilityText {
				return fmt.Errorf("processing provider %q must declare exactly one media capability", provider.ID)
			}
		default:
			return fmt.Errorf("unsupported provider kind %q", provider.Kind)
		}
		for _, capability := range provider.Capabilities {
			if capability != CapabilityText && capability != CapabilityImage && capability != CapabilityVideo && capability != CapabilityAudio {
				return fmt.Errorf("unsupported protocol capability %q", capability)
			}
		}
		for _, scope := range provider.Scopes {
			switch scope {
			case SurfaceAdminSystemChannel, SurfaceCanvas, SurfaceCreation, SurfaceAgent:
			default:
				return fmt.Errorf("unsupported protocol scope %q", scope)
			}
		}
		if err := validateManifestOperation(provider.Create, false); err != nil {
			return fmt.Errorf("provider %q create operation: %w", provider.ID, err)
		}
		if receipt := provider.Receipt; receipt != nil {
			if !provider.IdempotentCreate || provider.Poll == nil || !strings.EqualFold(receipt.Method, http.MethodGet) || receipt.TaskID == nil || receipt.State == nil {
				return fmt.Errorf("provider %q receipt requires idempotentCreate, poll, GET, taskId and state mappings", provider.ID)
			}
			if err := validateManifestOperation(receipt.ManifestOperation, false); err != nil {
				return fmt.Errorf("provider %q receipt operation: %w", provider.ID, err)
			}
		}
		if provider.Agent != nil {
			if err := validateManifestOperation(*provider.Agent, false); err != nil {
				return fmt.Errorf("provider %q agent operation: %w", provider.ID, err)
			}
			if provider.AgentResponse == nil {
				return fmt.Errorf("provider %q agent response mapping is required when agent operation is declared", provider.ID)
			}
		}
		if provider.Poll != nil {
			backend := strings.TrimSpace(manifest.Runtime.Backend)
			allowInterval := (backend == "" || backend == "declarative") && !provider.DetachedPolling && hasCapability(provider.Capabilities, CapabilityVideo)
			if err := validateManifestOperation(*provider.Poll, allowInterval); err != nil {
				return fmt.Errorf("provider %q poll operation: %w", provider.ID, err)
			}
		}
		if provider.DetachedPolling && provider.Poll == nil {
			return fmt.Errorf("provider %q detachedPolling requires a poll operation", provider.ID)
		}
		if provider.Upload != nil {
			if err := validateManifestOperation(provider.Upload.ManifestOperation, false); err != nil {
				return fmt.Errorf("provider %q upload operation: %w", provider.ID, err)
			}
			if provider.Upload.ID == nil || len(provider.Upload.Kinds) == 0 {
				return fmt.Errorf("provider %q upload operation requires kinds and id mapping", provider.ID)
			}
			for _, kind := range provider.Upload.Kinds {
				if kind != "image" && kind != "video" && kind != "audio" {
					return fmt.Errorf("provider %q upload kind %q is unsupported", provider.ID, kind)
				}
			}
		}
		if provider.Cancel != nil {
			if err := validateManifestOperation(*provider.Cancel, false); err != nil {
				return fmt.Errorf("provider %q cancel operation: %w", provider.ID, err)
			}
		}
		if provider.Result != nil {
			if err := validateManifestOperation(*provider.Result, false); err != nil {
				return fmt.Errorf("provider %q result operation: %w", provider.ID, err)
			}
		}
		bindingNames := make(map[string]bool, len(provider.RequestBindings))
		if provider.FinalizeDraft != nil {
			if len(provider.VideoDrafts) == 0 {
				return fmt.Errorf("provider %q must declare video drafts to override finalization", provider.ID)
			}
			if err := validateManifestOperation(*provider.FinalizeDraft, false); err != nil {
				return fmt.Errorf("provider %q draft finalization: %w", provider.ID, err)
			}
		}
		for modelID, draft := range provider.VideoDrafts {
			if strings.TrimSpace(modelID) == "" || !hasCapability(provider.Capabilities, CapabilityVideo) ||
				strings.TrimSpace(draft.Resolution) == "" || len(draft.FinalResolutions) == 0 {
				return fmt.Errorf("provider %q has invalid video draft limits for %q", provider.ID, modelID)
			}
			seen := map[string]bool{strings.ToLower(strings.TrimSpace(draft.Resolution)): true}
			for _, resolution := range draft.FinalResolutions {
				key := strings.ToLower(strings.TrimSpace(resolution))
				if key == "" || seen[key] {
					return fmt.Errorf("provider %q has invalid final video resolution for %q", provider.ID, modelID)
				}
				seen[key] = true
			}
		}
		for modelID, output := range provider.VideoOutputs {
			if len(provider.VideoModes[modelID]) == 0 || output.MinSeconds < 1 || output.MaxSeconds < output.MinSeconds || len(output.Resolutions) == 0 {
				return fmt.Errorf("provider %q has invalid video output limits for %q", provider.ID, modelID)
			}
		}
		for modelID, modes := range provider.VideoModes {
			if strings.TrimSpace(modelID) == "" || len(modes) == 0 || !hasCapability(provider.Capabilities, CapabilityVideo) {
				return fmt.Errorf("provider %q has invalid video modes for %q", provider.ID, modelID)
			}
			for operation, limits := range modes {
				if strings.TrimSpace(operation) == "" || limits.MaxImages < 0 || limits.Ratios == nil {
					return fmt.Errorf("provider %q has invalid video mode %q for %q", provider.ID, operation, modelID)
				}
			}
		}
		for _, binding := range provider.RequestBindings {
			if strings.TrimSpace(binding.Name) == "" || strings.ContainsAny(binding.Name, ".[] ") || binding.Value == nil || bindingNames[binding.Name] {
				return fmt.Errorf("provider %q has invalid or duplicate request binding %q", provider.ID, binding.Name)
			}
			bindingNames[binding.Name] = true
		}
		for ruleIndex, rule := range provider.Validations {
			if rule.Assert == nil || strings.TrimSpace(rule.Message) == "" {
				return fmt.Errorf("provider %q validation %d requires assert and message", provider.ID, ruleIndex)
			}
		}
	}
	return validatePaymentProviderContributions(manifest)
}

func validatePaymentProviderContributions(manifest Manifest) error {
	seen := make(map[string]struct{}, len(manifest.Contributes.PaymentProviders))
	for index, provider := range manifest.Contributes.PaymentProviders {
		provider.ID = strings.TrimSpace(provider.ID)
		if provider.ID == "" || strings.TrimSpace(provider.Label) == "" || !validManifestIdentifier(provider.ID) {
			return fmt.Errorf("payment provider contribution %d requires a valid id and label", index)
		}
		if _, exists := seen[provider.ID]; exists {
			return fmt.Errorf("duplicate payment provider contribution %q", provider.ID)
		}
		seen[provider.ID] = struct{}{}
		if strings.TrimSpace(provider.Icon) == "" {
			return fmt.Errorf("payment provider contribution %q requires an icon", provider.ID)
		}
		switch provider.CheckoutMode {
		case "qr_code", "redirect":
		default:
			return fmt.Errorf("payment provider contribution %q has unsupported checkout mode %q", provider.ID, provider.CheckoutMode)
		}
		policy := provider.ExpiryPolicy
		if policy.MinMinutes <= 0 || policy.DefaultMinutes < policy.MinMinutes || policy.MaxMinutes < policy.DefaultMinutes {
			return fmt.Errorf("payment provider contribution %q has invalid expiry policy", provider.ID)
		}
		for _, field := range provider.IdentityFields {
			if strings.TrimSpace(field) == "" || len(field) > 80 {
				return fmt.Errorf("payment provider contribution %q has invalid identity field %q", provider.ID, field)
			}
		}
		for _, response := range []ManifestPaymentResponse{provider.NotificationSuccess, provider.NotificationFailure} {
			if response.Status < 0 || response.Status > 599 {
				return fmt.Errorf("payment provider contribution %q has invalid notification response status", provider.ID)
			}
		}
		methods := make(map[string]struct{}, len(provider.Methods))
		for _, method := range provider.Methods {
			if !ValidPaymentMethodID(method.ID) || strings.TrimSpace(method.Label) == "" {
				return fmt.Errorf("payment provider contribution %q has invalid method %q", provider.ID, method.ID)
			}
			if _, exists := methods[method.ID]; exists {
				return fmt.Errorf("payment provider contribution %q has duplicate method %q", provider.ID, method.ID)
			}
			methods[method.ID] = struct{}{}
		}
		if field := strings.TrimSpace(provider.MethodsField); field != "" && !manifestHasConfigField(manifest, field) {
			return fmt.Errorf("payment provider contribution %q methods field %q is not a configuration field", provider.ID, field)
		}
	}
	return nil
}

// ValidPaymentMethodID 限定支付方式 ID 为 1-32 位小写字母、数字、- 或 _，且以字母或数字开头；
// 该值会原样作为渠道下单参数，宿主据此拒绝任意字符串。
