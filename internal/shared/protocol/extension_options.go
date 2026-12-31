// 声明式协议扩展选项绑定器与元数据推导：
// 彻底取代宿主按厂商/协议 ID switch-case 的硬编码逻辑，完全依据协议 Manifest 声明的选项键集自动映射。

package protocol

import (
	"encoding/json"
	"sort"
	"strings"
)

// VideoExtensionValues 承载画布、独立视频工作台与 Agent 传入的视频一等扩展选项。
type VideoExtensionValues struct {
	PromptExtend    *bool
	OutputFormat    string
	CameraFixed     *bool
	ReturnLastFrame *bool
}

// promptExtendCandidateKeys 按优先级返回各视频协议常见的提示词智能优化字段名（纯函数无包级可变状态）。
func promptExtendCandidateKeys() []string {
	return []string{"prompt_extend", "prompt_optimizer", "promptExtend"}
}

// BindDeclaredVideoExtensions 依据协议 Metadata 已声明的 ProviderOptions 键集合自动映射视频扩展项：
// - PromptExtend 自动匹配协议已声明的 "prompt_extend" | "prompt_optimizer" | "promptExtend"；
// - OutputFormat / CameraFixed / ReturnLastFrame 仅在协议声明对应键时写入，不污染未声明协议；
// - 已有用户显式传入的同键配置优先保留，不覆盖。
func BindDeclaredVideoExtensions(req *GenerationRequest, meta Metadata, ext VideoExtensionValues) {
	if req == nil {
		return
	}
	namespace := strings.TrimSpace(meta.ID)
	if namespace == "" {
		namespace = strings.TrimSpace(req.InterfaceType)
	}
	if namespace == "" {
		return
	}
	ensure := func() map[string]any {
		if req.ProviderOptions == nil {
			req.ProviderOptions = make(map[string]map[string]any)
		}
		if req.ProviderOptions[namespace] == nil {
			req.ProviderOptions[namespace] = make(map[string]any)
		}
		return req.ProviderOptions[namespace]
	}

	if ext.PromptExtend != nil {
		for _, candidate := range promptExtendCandidateKeys() {
			if meta.HasDeclaredProviderOption(candidate) {
				opts := ensure()
				if _, exists := opts[candidate]; !exists {
					opts[candidate] = *ext.PromptExtend
				}
				break
			}
		}
	}
	if format := strings.TrimSpace(ext.OutputFormat); format != "" && meta.HasDeclaredProviderOption("output_format") {
		opts := ensure()
		if _, exists := opts["output_format"]; !exists {
			opts["output_format"] = format
		}
	}
	if ext.CameraFixed != nil && meta.HasDeclaredProviderOption("camera_fixed") {
		opts := ensure()
		if _, exists := opts["camera_fixed"]; !exists {
			opts["camera_fixed"] = *ext.CameraFixed
		}
	}
	if ext.ReturnLastFrame != nil && meta.HasDeclaredProviderOption("return_last_frame") {
		opts := ensure()
		if _, exists := opts["return_last_frame"]; !exists {
			opts["return_last_frame"] = *ext.ReturnLastFrame
		}
	}
}

// BindDeclaredImageResponseFormat 依据协议声明能力自动写入或清理 providerOptions.<id>.response_format，
// 彻底取代宿主中针对 grok-image / openai-image 的厂商硬编码分支。
func BindDeclaredImageResponseFormat(req *GenerationRequest, meta Metadata, configuredFormat string) {
	if req == nil {
		return
	}
	namespace := strings.TrimSpace(meta.ID)
	if namespace == "" {
		namespace = strings.TrimSpace(req.InterfaceType)
	}
	if namespace == "" || !meta.HasDeclaredProviderOption("response_format") {
		return
	}
	options := make(map[string]any)
	for name, value := range req.ProviderOptions[namespace] {
		options[name] = value
	}
	if responseFormat := strings.TrimSpace(configuredFormat); responseFormat != "" {
		options["response_format"] = responseFormat
	} else {
		delete(options, "response_format")
	}
	if req.ProviderOptions == nil {
		req.ProviderOptions = make(map[string]map[string]any)
	}
	if len(options) > 0 {
		req.ProviderOptions[namespace] = options
	} else {
		delete(req.ProviderOptions, namespace)
	}
}

// extractDeclaredProviderOptionKeys 从协议的 Create（含 Body / Headers / Query / Path / PathTemplate /
// ContentTypeTemplate / Files）/ RequestBindings / Parameters / ImageParameters 声明中扫描出
// providerOptions.<provider.ID>.<key> 键集（支持 [a-zA-Z0-9_-]+，刻意跳过 Validations 以免将拒单规则误判为支持）。
func extractDeclaredProviderOptionKeys(provider ManifestProvider) []string {
	providerID := strings.TrimSpace(provider.ID)
	if providerID == "" {
		return nil
	}
	prefix := "providerOptions." + providerID + "."
	seen := make(map[string]struct{})
	collectFromString := func(s string) {
		rest := s
		for {
			idx := strings.Index(rest, prefix)
			if idx < 0 {
				return
			}
			rest = rest[idx+len(prefix):]
			end := 0
			for end < len(rest) {
				ch := rest[end]
				if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '-' {
					end++
					continue
				}
				break
			}
			if end > 0 {
				seen[rest[:end]] = struct{}{}
			}
			rest = rest[end:]
		}
	}
	var walk func(any)
	walk = func(node any) {
		switch typed := node.(type) {
		case string:
			collectFromString(typed)
		case map[string]any:
			for _, v := range typed {
				walk(v)
			}
		case []any:
			for _, v := range typed {
				walk(v)
			}
		}
	}
	walk(provider.Create.Body)
	walk(provider.Create.Headers)
	walk(provider.Create.Query)
	walk(provider.Create.Path)
	walk(provider.Create.PathTemplate)
	walk(provider.Create.ContentTypeTemplate)
	for _, file := range provider.Create.Files {
		walk(file.Source)
		walk(file.Filename)
		walk(file.MIMEType)
	}
	for _, binding := range provider.RequestBindings {
		walk(binding.Value)
	}
	for _, param := range provider.Parameters {
		collectFromString(param.Mapping)
	}
	for _, param := range provider.ImageParameters {
		collectFromString(param.Binding)
	}
	if len(seen) == 0 {
		return nil
	}
	keys := make([]string, 0, len(seen))
	for k := range seen {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// detectPrefersPublicMediaURLs 依据协议 Manifest 声明自动推导是否优先传递媒体 URL（替代宿主按协议 ID 硬编码白名单）：
// 1. 协议显式声明 prefersPublicMediaUrls 时以声明为准；
// 2. 强制要求公网 URL 的协议天然优先 URL；
// 3. 声明 create.files（multipart 二进制文件上传）的协议无需优先 URL；
// 4. 标准 JSON 文本协议（非 Google Gemini 内联格式）优先传媒体 URL；
// 5. JSON 创建体含 inlineData / inline_data（原生 base64）不优先 URL，其余引用 request.images/videos/audios/inputs 或 .url 的协议优先 URL。
func detectPrefersPublicMediaURLs(provider ManifestProvider, textWire string) bool {
	if provider.PrefersPublicMediaURLs != nil {
		return *provider.PrefersPublicMediaURLs
	}
	if provider.RequiresPublicMediaURLs {
		return true
	}
	if len(provider.Create.Files) > 0 {
		return false
	}
	if wire := strings.TrimSpace(textWire); wire != "" {
		return wire != "gemini-generate-content"
	}
	if provider.Create.Body == nil {
		return false
	}
	raw, err := json.Marshal(provider.Create.Body)
	if err != nil {
		return false
	}
	body := string(raw)
	if strings.Contains(body, `"inlineData"`) || strings.Contains(body, `"inline_data"`) {
		return false
	}
	return strings.Contains(body, `"request.images"`) ||
		strings.Contains(body, `"request.videos"`) ||
		strings.Contains(body, `"request.audios"`) ||
		strings.Contains(body, `"request.inputs"`) ||
		strings.Contains(body, `.url"`)
}

// detectDisallowsAudioWithoutVisual 识别声明式校验规则中是否声明了“有参考音频时必须同时提供参考图片或参考视频”的约束。
func detectDisallowsAudioWithoutVisual(validations []ManifestValidation) bool {
	for _, rule := range validations {
		raw, err := json.Marshal(rule.Assert)
		if err != nil {
			continue
		}
		expr := string(raw)
		if strings.Contains(expr, `"request.audios"`) &&
			strings.Contains(expr, `"request.images"`) &&
			strings.Contains(expr, `"request.videos"`) &&
			strings.Contains(expr, `"$eq"`) &&
			strings.Contains(expr, `"$gt"`) &&
			strings.Contains(expr, `"$or"`) {
			return true
		}
	}
	return false
}
