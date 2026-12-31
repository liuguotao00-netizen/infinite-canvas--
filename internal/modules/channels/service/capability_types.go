package service

import (
	settingsdto "mfncanvas/internal/modules/settings/dto"
	"mfncanvas/internal/platform/outbound"
)

// Input 是画布生成任务的统一输入合同。
type Input struct {
	Mode            string  `json:"mode"`
	Operation       string  `json:"operation,omitempty"`
	Prompt          string  `json:"prompt"`
	Config          Config  `json:"config"`
	ReferenceImages []Media `json:"referenceImages"`
	ReferenceVideos []Media `json:"referenceVideos"`
	ReferenceAudios []Media `json:"referenceAudios"`
	// Messages 是 canvas_text 的唯一消息来源，支持结构化内容分片与工具调用上下文。
	Messages         []TextMessage          `json:"messages"`
	SystemPrompt     string                 `json:"systemPrompt,omitempty"`
	Tools            []map[string]any       `json:"tools,omitempty"`
	ToolChoice       any                    `json:"toolChoice,omitempty"`
	ResponseFormat   map[string]any         `json:"responseFormat,omitempty"`
	PromptCacheKey   string                 `json:"promptCacheKey,omitempty"`
	AgentTurn        *AgentTurnBudget       `json:"agentTurn,omitempty"`
	Mask             *Media                 `json:"mask"`
	Metadata         map[string]interface{} `json:"metadata"`
	TextOptions      TextOptions            `json:"textOptions"`
	ImageCapability  *ImageCapabilityConfig `json:"-"`
	ImageParameters  map[string]any         `json:"imageParameters,omitempty"`
	StreamText       bool                   `json:"-"`
	MaxOutputTokens  int                    `json:"-"`
	OnTextDelta      func(string)           `json:"-"`
	OnReasoningDelta func(string)           `json:"-"`
	VideoCapability  *VideoCapabilityConfig `json:"-"`
	// ProtocolPinned 为真时，上游模型键和能力合同来自任务准入时的协议绑定。
	ProtocolPinned bool `json:"-"`
	// ReleaseWithdrawn 为真时，绑定的发行包已不能用来新建上游任务。
	ReleaseWithdrawn bool `json:"-"`
}

type TextOptions struct {
	ThinkingLevel string `json:"thinkingLevel,omitempty"`
}

// AgentTurnBudget 是画布 Agent 单轮预算，TurnID 用于后端累计本轮所有内部任务费用。
type AgentTurnBudget struct {
	TurnID     string  `json:"turnId"`
	MaxCredits float64 `json:"maxCredits,omitempty"`
}

// TextMessage 是协议无关的文本/Agent 消息。Content 支持字符串或结构化 parts 数组
// （text / image_url / video_url / audio_url）。
type TextMessage struct {
	Role             string           `json:"role"`
	Content          any              `json:"content"`
	ToolCalls        []TextToolCall   `json:"toolCalls,omitempty"`
	ToolCallID       string           `json:"toolCallId,omitempty"`
	Name             string           `json:"name,omitempty"`
	ReasoningContent string           `json:"reasoningContent,omitempty"`
	ResponseItems    []map[string]any `json:"responseItems,omitempty"`
}

// TextToolCall 是消息内的工具调用，Arguments 保留上游 JSON 字符串或对象形态。
type TextToolCall struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Arguments        any    `json:"arguments"`
	ThoughtSignature string `json:"thoughtSignature,omitempty"`
}

type Config struct {
	ChannelID             string                    `json:"channelId"`
	ChannelModelKey       string                    `json:"channelModelKey,omitempty"`
	PriceTierID           string                    `json:"priceTierId,omitempty"`
	ProviderModelKey      string                    `json:"providerModelKey,omitempty"`
	APIFormat             string                    `json:"apiFormat"`
	InterfaceType         string                    `json:"interfaceType"`
	BaseURL               string                    `json:"baseUrl"`
	APIKey                string                    `json:"apiKey"`
	Headers               []outbound.OutboundHeader `json:"headers"`
	Model                 string                    `json:"model"`
	Size                  string                    `json:"size"`
	Quality               string                    `json:"quality"`
	ImageResolution       string                    `json:"imageResolution,omitempty"`
	TransparentBackground string                    `json:"transparentBackground"`
	Count                 string                    `json:"count"`
	VideoSeconds          string                    `json:"videoSeconds"`
	VQuality              string                    `json:"vquality"`
	VideoGenerateAudio    string                    `json:"videoGenerateAudio"`
	VideoWatermark        string                    `json:"videoWatermark"`
	VideoPromptExtend     string                    `json:"videoPromptExtend,omitempty"`
	VideoOutputFormat     string                    `json:"videoOutputFormat,omitempty"`
	VideoCameraFixed      string                    `json:"videoCameraFixed,omitempty"`
	VideoReturnLastFrame  string                    `json:"videoReturnLastFrame,omitempty"`
	ArkPrivateAssetUpload string                    `json:"videoArkPrivateAssetUpload"`
	AudioVoice            string                    `json:"audioVoice"`
	AudioFormat           string                    `json:"audioFormat"`
	AudioSpeed            string                    `json:"audioSpeed"`
	AudioInstructions     string                    `json:"audioInstructions"`
	AudioMode             string                    `json:"audioMode"`
	AudioLanguage         string                    `json:"audioLanguage"`
	AudioDialect          string                    `json:"audioDialect"`
	SystemPrompt          string                    `json:"systemPrompt"`
	CapabilityConfig      *ModelCapabilityConfig    `json:"capabilityConfig"`
	// ResolvedMediaTransport 由渠道设置和模型能力合成，任务 JSON 不能覆盖。
	ResolvedMediaTransport ReferenceMediaTransport `json:"-"`
	WorkflowID             string                  `json:"workflowId"`
	WebappID               string                  `json:"webappId"`
	WorkflowJSON           map[string]interface{}  `json:"workflowJson"`
	WorkflowFields         []WorkflowField         `json:"workflowFields"`
	RunningHubUseWallet    bool                    `json:"runningHubUseWallet"`
	RunningHubWalletKey    string                  `json:"runningHubWalletApiKey"`
	RunningHubUploadKey    string                  `json:"runningHubUploadApiKey"`
}

type Media struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Type       string `json:"type"`
	Role       string `json:"role,omitempty"`
	DataURL    string `json:"dataUrl"`
	URL        string `json:"url"`
	StorageKey string `json:"storageKey"`
	MimeType   string `json:"mimeType"`
	Bytes      int64  `json:"bytes"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	DurationMs int64  `json:"durationMs"`
}

// WorkflowField 是云端工作流字段描述。完整工作流执行仍在 service。
type WorkflowField struct {
	ID               string        `json:"id"`
	NodeID           string        `json:"nodeId"`
	ClassType        string        `json:"classType,omitempty"`
	FieldName        string        `json:"fieldName"`
	Value            interface{}   `json:"value,omitempty"`
	FieldValue       interface{}   `json:"fieldValue,omitempty"`
	FieldType        string        `json:"fieldType,omitempty"`
	Label            string        `json:"label,omitempty"`
	Role             string        `json:"role,omitempty"`
	SafeToOverride   *bool         `json:"safeToOverride,omitempty"`
	OptionsSource    string        `json:"optionsSource,omitempty"`
	Options          []interface{} `json:"options,omitempty"`
	Min              interface{}   `json:"min,omitempty"`
	Max              interface{}   `json:"max,omitempty"`
	Step             interface{}   `json:"step,omitempty"`
	RandomEnabled    bool          `json:"randomEnabled,omitempty"`
	Enabled          *bool         `json:"enabled,omitempty"`
	Source           string        `json:"source,omitempty"`
	SourceIndex      int           `json:"sourceIndex,omitempty"`
	ImageOrder       int           `json:"imageOrder,omitempty"`
	Required         bool          `json:"required,omitempty"`
	SourceAutomatic  *bool         `json:"sourceAutomatic,omitempty"`
	sourceConfigured bool
}

// SourceConfigured 暴露反序列化期间的来源配置标记，供 service 工作流逻辑使用。
func (f WorkflowField) SourceConfigured() bool { return f.sourceConfigured }

// SetSourceConfigured 供 service 在归一化路径写入来源配置标记。
func (f *WorkflowField) SetSourceConfigured(v bool) { f.sourceConfigured = v }

// ReferenceMediaTransport 声明参考素材发送方式（url / base64 / protocol / inherit）。
type ReferenceMediaTransport struct {
	Image string `json:"image,omitempty"`
	Audio string `json:"audio,omitempty"`
	Video string `json:"video,omitempty"`
}

// ModelCapabilityConfig 是模型能力声明，不包含供应商字段名。
type ModelCapabilityConfig struct {
	MediaTransport *ReferenceMediaTransport  `json:"mediaTransport,omitempty"`
	Version        int                       `json:"version"`
	Text           *TextCapabilityConfig     `json:"text,omitempty"`
	Image          *ImageCapabilityConfig    `json:"image,omitempty"`
	Video          *VideoCapabilityConfig    `json:"video,omitempty"`
	Workflow       *WorkflowCapabilityConfig `json:"workflow,omitempty"`
}

// WorkflowCapabilityConfig 是渠道模型上的工作流库存。执行身份用 channel model 的 providerModelKey / modelKey。
type WorkflowCapabilityConfig struct {
	Kind          string                             `json:"kind,omitempty"` // workflow | app
	Fields        []settingsdto.WorkflowFieldMapping `json:"fields,omitempty"`
	WorkflowJSON  map[string]any                     `json:"workflowJson,omitempty"`
	WorkflowGraph map[string]any                     `json:"workflowGraph,omitempty"`
}

// PublicWorkflowCapability 是前台模型与逻辑模型安全投影的工作流能力契约：
// 仅暴露 kind 与 enabled != false 的字段定义，严禁携带 workflowJson / workflowGraph 等底层节点图拓扑。
type PublicWorkflowCapability struct {
	Kind   string                             `json:"kind,omitempty"` // workflow | app
	Fields []settingsdto.WorkflowFieldMapping `json:"fields,omitempty"`
}

// CloneSanitizedPublicWorkflow 克隆供前台模型目录返回的脱敏工作流能力配置：
// 强制清空 WorkflowJSON 与 WorkflowGraph，仅保留 Kind 与 enabled != false 的字段契约（全仓单一权威脱敏实现）。
func CloneSanitizedPublicWorkflow(src *WorkflowCapabilityConfig) *WorkflowCapabilityConfig {
	if src == nil {
		return nil
	}
	fields := cloneEnabledWorkflowFields(src.Fields)
	return &WorkflowCapabilityConfig{
		Kind:          src.Kind,
		Fields:        fields,
		WorkflowJSON:  nil,
		WorkflowGraph: nil,
	}
}

// SanitizePublicWorkflowCapability 将工作流配置投影为不含 workflowJson/workflowGraph 的强类型脱敏结构。
func SanitizePublicWorkflowCapability(src *WorkflowCapabilityConfig) *PublicWorkflowCapability {
	sanitized := CloneSanitizedPublicWorkflow(src)
	if sanitized == nil {
		return nil
	}
	return &PublicWorkflowCapability{
		Kind:   sanitized.Kind,
		Fields: sanitized.Fields,
	}
}

func cloneEnabledWorkflowFields(src []settingsdto.WorkflowFieldMapping) []settingsdto.WorkflowFieldMapping {
	fields := make([]settingsdto.WorkflowFieldMapping, 0, len(src))
	for _, field := range src {
		if field.Enabled != nil && !*field.Enabled {
			continue
		}
		copied := field
		if field.Options != nil {
			copied.Options = append([]any(nil), field.Options...)
		}
		if field.Enabled != nil {
			v := *field.Enabled
			copied.Enabled = &v
		}
		if field.SafeToOverride != nil {
			v := *field.SafeToOverride
			copied.SafeToOverride = &v
		}
		if field.SourceAutomatic != nil {
			v := *field.SourceAutomatic
			copied.SourceAutomatic = &v
		}
		fields = append(fields, copied)
	}
	return fields
}

type TextCapabilityConfig struct {
	Streaming           *bool               `json:"streaming,omitempty"`
	ContextWindowTokens int                 `json:"contextWindowTokens,omitempty"`
	MaxOutputTokens     int                 `json:"maxOutputTokens,omitempty"`
	References          TextReferenceConfig `json:"references"`
	Thinking            *TextThinkingConfig `json:"thinking,omitempty"`
}

// TextThinkingConfig 文本思考声明。Preset 只用于后台回显，保存时展开为 mode/switch/intensity。
type TextThinkingConfig struct {
	Preset    string                  `json:"preset,omitempty"`
	Mode      string                  `json:"mode"`
	Levels    []string                `json:"levels,omitempty"`
	Default   string                  `json:"default,omitempty"`
	Switch    ThinkingSwitchConfig    `json:"switch"`
	Intensity ThinkingIntensityConfig `json:"intensity"`
}

type ThinkingSwitchConfig struct {
	Kind    string `json:"kind"`
	OnValue string `json:"onValue,omitempty"`
}

type ThinkingIntensityConfig struct {
	Kind    string            `json:"kind"`
	Field   string            `json:"field,omitempty"`
	Values  map[string]string `json:"values,omitempty"`
	Budgets map[string]int    `json:"budgets,omitempty"`
}

type TextReferenceConfig struct {
	PromptMaxChars int   `json:"promptMaxChars"`
	MaxImages      int   `json:"maxImages"`
	MaxImageBytes  int64 `json:"maxImageBytes"`
	MaxVideos      int   `json:"maxVideos"`
	MaxVideoBytes  int64 `json:"maxVideoBytes"`
}

type ImageCapabilityConfig struct {
	Parameters            []ImageProtocolParameter `json:"parameters,omitempty"`
	References            ImageReferenceConfig     `json:"references"`
	Size                  ImageSizeConfig          `json:"size"`
	Resolution            ImageResolutionConfig    `json:"resolution"`
	Quality               ImageQualityConfig       `json:"quality"`
	TransparentBackground VideoBooleanConfig       `json:"transparentBackground"`
	ResponseFormat        ParameterSupport         `json:"responseFormat"`
	OutputFormat          ParameterSupport         `json:"outputFormat"`
	MaxOutputs            int                      `json:"maxOutputs"`
	// ResolutionUsesQuality 表示分辨率档位写在 quality 上（Gemini Images）。
	ResolutionUsesQuality bool `json:"resolutionUsesQuality,omitempty"`
}

// ImageProtocolParameter 与协议 manifest imageParameters 同构，供生成参数声明。
type ImageProtocolParameter struct {
	Name        string   `json:"name"`
	Label       string   `json:"label"`
	Type        string   `json:"type"`
	Description string   `json:"description,omitempty"`
	Values      []any    `json:"values,omitempty"`
	Min         *float64 `json:"min,omitempty"`
	Max         *float64 `json:"max,omitempty"`
	Step        *float64 `json:"step,omitempty"`
	MaxLength   int      `json:"maxLength,omitempty"`
	Default     any      `json:"default,omitempty"`
	Required    bool     `json:"required,omitempty"`
	Pricing     bool     `json:"pricing,omitempty"`
	Binding     string   `json:"binding,omitempty"`
	Encoding    string   `json:"encoding,omitempty"`
	Models      []string `json:"models,omitempty"`
	Enabled     *bool    `json:"enabled,omitempty"`
}

type ImageResolutionConfig struct {
	Supported bool     `json:"supported"`
	Values    []string `json:"values"`
	Default   string   `json:"default"`
}

type ImageReferenceConfig struct {
	PromptMaxChars int   `json:"promptMaxChars"`
	MaxImages      int   `json:"maxImages"`
	MaxImageBytes  int64 `json:"maxImageBytes"`
	MaskSupported  bool  `json:"maskSupported"`
}

type ImageSizeConfig struct {
	Parameter   string            `json:"parameter"`
	Values      []string          `json:"values"`
	Default     string            `json:"default"`
	AllowCustom bool              `json:"allowCustom"`
	Presets     []ImageSizePreset `json:"presets,omitempty"`
	DefaultTier string            `json:"defaultTier,omitempty"`
}

type ImageSizePreset struct {
	Tier   string `json:"tier"`
	Ratio  string `json:"ratio"`
	Size   string `json:"size"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

type ImageQualityConfig struct {
	Supported bool     `json:"supported"`
	Values    []string `json:"values"`
	Default   string   `json:"default"`
}

type ParameterSupport struct {
	Supported bool   `json:"supported"`
	Default   string `json:"default,omitempty"`
}

type VideoCapabilityConfig struct {
	References        VideoReferenceConfig      `json:"references"`
	Duration          VideoDurationConfig       `json:"duration"`
	DurationSupported *bool                     `json:"durationSupported,omitempty"`
	Ratios            []string                  `json:"ratios"`
	DefaultRatio      string                    `json:"defaultRatio"`
	Resolutions       []string                  `json:"resolutions"`
	DefaultResolution string                    `json:"defaultResolution"`
	FixedScreenSpec   *VideoScreenSpecConfig    `json:"fixedScreenSpec,omitempty"`
	GenerateAudio     VideoBooleanConfig        `json:"generateAudio"`
	Watermark         VideoBooleanConfig        `json:"watermark"`
	PromptExtend      VideoBooleanConfig        `json:"promptExtend,omitempty"`
	CameraFixed       VideoBooleanConfig        `json:"cameraFixed,omitempty"`
	ReturnLastFrame   VideoBooleanConfig        `json:"returnLastFrame,omitempty"`
	OutputFormat      *VideoOutputFormatConfig  `json:"outputFormat,omitempty"`
	Operations        []string                  `json:"operations"`
	DefaultOperation  string                    `json:"defaultOperation"`
	ModeLimits        map[string]VideoModeLimit `json:"modeLimits,omitempty"`
	Draft             *VideoDraftCapability     `json:"draft,omitempty"`
	Processing        *VideoProcessingConfig    `json:"processing,omitempty"`
}

const (
	VideoProcessingFPSKeepSource           = "keep_source"
	VideoProcessingFPSUserSelect           = "user_select"
	DefaultVideoProcessingMaxSourceSeconds = 180
	VideoProcessingOperationEnhance        = "enhance"
	VideoProcessingOperationDepth          = "depth"
	MediaKitDepthMaxSourceSeconds          = 600
)

type VideoProcessingConfig struct {
	FPSPolicy        string `json:"fpsPolicy"`
	FPSOptions       []int  `json:"fpsOptions,omitempty"`
	MaxSourceSeconds int    `json:"maxSourceSeconds,omitempty"`
}

// VideoOutputFormatConfig 声明视频模型的输出容器格式能力（如 mp4/mov）。
type VideoOutputFormatConfig struct {
	Supported bool     `json:"supported"`
	Values    []string `json:"values,omitempty"`
	Default   string   `json:"default,omitempty"`
}

type VideoScreenSpecConfig struct {
	Ratios            []string `json:"ratios"`
	DefaultRatio      string   `json:"defaultRatio"`
	Resolutions       []string `json:"resolutions"`
	DefaultResolution string   `json:"defaultResolution"`
}

// VideoDraftCapability 是协议为该型号声明的草稿预览分辨率和成片分辨率。
type VideoDraftCapability struct {
	Resolution       string   `json:"resolution"`
	FinalResolutions []string `json:"finalResolutions"`
	ReferenceOnly    bool     `json:"referenceOnly,omitempty"`
}

// VideoModeLimit 是某一生成方式下的画面规格（参考图上限与可用画幅）。
type VideoModeLimit struct {
	MaxImages  int      `json:"maxImages"`
	InputRoles []string `json:"inputRoles,omitempty"`
	Ratios     []string `json:"ratios,omitempty"`
}

type VideoReferenceConfig struct {
	PromptMaxChars              int   `json:"promptMaxChars"`
	MinImages                   int   `json:"minImages"`
	MaxImages                   int   `json:"maxImages"`
	MaxImageBytes               int64 `json:"maxImageBytes"`
	MaxVideos                   int   `json:"maxVideos"`
	MaxVideoBytes               int64 `json:"maxVideoBytes"`
	MaxTotalVideoDuration       *int  `json:"maxTotalVideoDurationSeconds,omitempty"`
	MaxAudios                   int   `json:"maxAudios"`
	MaxAudioBytes               int64 `json:"maxAudioBytes"`
	MaxTotalAudioDuration       *int  `json:"maxTotalAudioDurationSeconds,omitempty"`
	DisallowsAudioWithoutVisual bool  `json:"disallowsAudioWithoutVisual,omitempty"`
}

type VideoDurationConfig struct {
	Selection string `json:"selection"`
	Min       int    `json:"min,omitempty"`
	Max       int    `json:"max,omitempty"`
	Step      int    `json:"step,omitempty"`
	Values    []int  `json:"values,omitempty"`
	Default   int    `json:"default"`
}

type VideoBooleanConfig struct {
	Supported bool `json:"supported"`
	Default   bool `json:"default"`
}
