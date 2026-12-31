package protocol

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// Capability is the kind of model operation handled by a protocol adapter.
type Capability string

const (
	CapabilityText  Capability = "text"
	CapabilityImage Capability = "image"
	CapabilityVideo Capability = "video"
	CapabilityAudio Capability = "audio"
)

// Surface describes where an installed protocol may be selected.
type Surface string

const (
	SurfaceAdminSystemChannel Surface = "admin.system-channel"
	SurfaceCanvas             Surface = "canvas"
	SurfaceCreation           Surface = "creation"
	SurfaceAgent              Surface = "agent"
)

type Status string

const (
	StatusPending    Status = "pending"
	StatusProcessing Status = "processing"
	StatusSucceeded  Status = "succeeded"
	StatusFailed     Status = "failed"
	StatusCancelled  Status = "cancelled"
)

type MediaReference struct {
	ID        string         `json:"id,omitempty"`
	URL       string         `json:"url,omitempty"`
	DataURL   string         `json:"dataUrl,omitempty"`
	Kind      string         `json:"kind,omitempty"`
	Role      string         `json:"role,omitempty"`
	MIMEType  string         `json:"mimeType,omitempty"`
	Name      string         `json:"name,omitempty"`
	Order     int            `json:"order,omitempty"`
	Weight    float64        `json:"weight,omitempty"`
	Metadata  map[string]any `json:"metadata,omitempty"`
	Ephemeral bool           `json:"ephemeral,omitempty"`
}

// OutputOptions is the provider-neutral output contract. GenerationRequest still
// mirrors common fields at the top level for host callers; manifests receive
// both projections and should prefer request.output.
type OutputOptions struct {
	Count         int            `json:"count,omitempty"`
	Duration      int            `json:"duration,omitempty"`
	AspectRatio   string         `json:"aspectRatio,omitempty"`
	Width         int            `json:"width,omitempty"`
	Height        int            `json:"height,omitempty"`
	Resolution    string         `json:"resolution,omitempty"`
	Quality       string         `json:"quality,omitempty"`
	FPS           float64        `json:"fps,omitempty"`
	GenerateAudio bool           `json:"generateAudio,omitempty"`
	Watermark     bool           `json:"watermark,omitempty"`
	Format        string         `json:"format,omitempty"`
	Options       map[string]any `json:"options,omitempty"`
}

type Message struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

// GenerationRequest is the platform contract shared by canvas, creation and agent.
// Provider-specific fields belong in Extra and are never interpreted by the host.
type GenerationRequest struct {
	Capability      Capability                `json:"capability,omitempty"`
	Model           string                    `json:"model"`
	Prompt          string                    `json:"prompt,omitempty"`
	Instructions    string                    `json:"instructions,omitempty"`
	Messages        []Message                 `json:"messages,omitempty"`
	Inputs          []MediaReference          `json:"inputs,omitempty"`
	Images          []MediaReference          `json:"images,omitempty"`
	Videos          []MediaReference          `json:"videos,omitempty"`
	Audios          []MediaReference          `json:"audios,omitempty"`
	Duration        int                       `json:"duration,omitempty"`
	AspectRatio     string                    `json:"aspectRatio,omitempty"`
	Resolution      string                    `json:"resolution,omitempty"`
	Quality         string                    `json:"quality,omitempty"`
	GenerateAudio   bool                      `json:"generateAudio,omitempty"`
	Watermark       bool                      `json:"watermark,omitempty"`
	ImageCount      int                       `json:"imageCount,omitempty"`
	Operation       string                    `json:"operation,omitempty"`
	Output          OutputOptions             `json:"output,omitempty"`
	ProviderOptions map[string]map[string]any `json:"providerOptions,omitempty"`
	ImageParameters map[string]any            `json:"imageParameters,omitempty"`
	VideoDraft      *VideoDraftRequest        `json:"videoDraft,omitempty"`
	// InterfaceType 是宿主解析后的协议接口（如 claude-api、chat-completion），
	// 不是供应商字段。宿主用它对参考素材做协议适配（如 Anthropic 线用 image 块），
	// 插件模板不应读取它。
	InterfaceType string `json:"-"`
	// BaseURL 是宿主解析后的上游基础地址，仅供宿主判断线格式（如识别 Anthropic 兼容网关），
	// 不序列化、不进供应商 body。
	BaseURL string `json:"-"`
	// LinePath 是宿主/插件解析后的创建端点路径（如 /v1/messages），仅供宿主判断线格式。
	LinePath string         `json:"-"`
	Extra    map[string]any `json:"extra,omitempty"`
}

// VideoDraftRequest is populated by the host. A blank task ID creates a draft.
type VideoDraftRequest struct {
	Create bool   `json:"create"`
	TaskID string `json:"taskId"`
}

type VideoDraftCapability struct {
	Resolution       string   `json:"resolution"`
	FinalResolutions []string `json:"finalResolutions"`
	ReferenceOnly    bool     `json:"referenceOnly,omitempty"`
}

type RequestContext struct {
	BaseURL string
	Request GenerationRequest
}

type PollContext struct {
	BaseURL  string
	Model    string
	Request  GenerationRequest
	TaskID   string
	Metadata map[string]any
}

type RequestSpec struct {
	Method      string              `json:"method"`
	Path        string              `json:"path"`
	OriginPath  bool                `json:"originPath,omitempty"`
	ContentType string              `json:"contentType"`
	Headers     map[string]string   `json:"headers,omitempty"`
	Query       map[string][]string `json:"query,omitempty"`
	Body        any                 `json:"body,omitempty"`
	Files       []RequestFilePart   `json:"files,omitempty"`
	Auth        ManifestAuth        `json:"auth,omitempty"`
}

type RequestFilePart struct {
	Name      string         `json:"name"`
	Filename  string         `json:"filename,omitempty"`
	MIMEType  string         `json:"mimeType,omitempty"`
	Reference MediaReference `json:"reference"`
}

type CreateResult struct {
	TaskID  string  `json:"taskId,omitempty"`
	Status  Status  `json:"status"`
	Result  *Result `json:"result,omitempty"`
	Message string  `json:"message,omitempty"`
	// Stage 是上游给出的可读排队/生成阶段（如“候车 · 前面 3 条”），只用于展示。
	Stage string `json:"stage,omitempty"`
	// QueueAhead 是排在本任务前面的条数；-1 表示上游没有给出。
	QueueAhead int `json:"queueAhead,omitempty"`
}

type PollResult struct {
	TaskID     string  `json:"taskId,omitempty"`
	Status     Status  `json:"status"`
	Result     *Result `json:"result,omitempty"`
	Message    string  `json:"message,omitempty"`
	Stage      string  `json:"stage,omitempty"`
	QueueAhead int     `json:"queueAhead,omitempty"`
}

type Result struct {
	Images    []MediaReference `json:"images,omitempty"`
	Videos    []MediaReference `json:"videos,omitempty"`
	Audios    []MediaReference `json:"audios,omitempty"`
	Text      string           `json:"text,omitempty"`
	Reasoning string           `json:"reasoning,omitempty"`
	Usage     map[string]any   `json:"usage,omitempty"`
}

type Parameter struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Required    bool     `json:"required,omitempty"`
	Description string   `json:"description,omitempty"`
	Values      []string `json:"values,omitempty"`
	Mapping     string   `json:"mapping,omitempty"`
}

type Metadata struct {
	PluginID                string                          `json:"-"`
	ID                      string                          `json:"id"`
	Version                 string                          `json:"version"`
	Name                    string                          `json:"name"`
	Vendor                  string                          `json:"vendor"`
	Description             string                          `json:"description,omitempty"`
	Categories              []Capability                    `json:"categories"`
	Scopes                  []Surface                       `json:"scopes"`
	Parameters              []Parameter                     `json:"parameters,omitempty"`
	ImageParameters         []ImageParameter                `json:"imageParameters,omitempty"`
	VideoReferences         *VideoReferenceContract         `json:"videoReferences,omitempty"`
	VideoModes              VideoModelModes                 `json:"videoModes,omitempty"`
	VideoOutputs            map[string]VideoOutputLimit     `json:"videoOutputs,omitempty"`
	VideoDrafts             map[string]VideoDraftCapability `json:"videoDrafts,omitempty"`
	Create                  string                          `json:"-"`
	Agent                   string                          `json:"-"`
	Poll                    string                          `json:"-"`
	PollIntervalSeconds     int                             `json:"-"`
	Cancel                  string                          `json:"-"`
	ContentType             string                          `json:"-"`
	Documentation           string                          `json:"documentation,omitempty"`
	Enabled                 bool                            `json:"enabled"`
	Installable             bool                            `json:"installable"`
	Execution               string                          `json:"-"`
	RequiresPublicMediaURLs bool                            `json:"-"`
	// PrefersPublicMediaURLs 表示协议优先使用可访问媒体 URL（由 manifest 显式声明或创建请求结构自动推导）。
	PrefersPublicMediaURLs bool `json:"-"`
	// DetachedPolling 表示上游可能排队数小时：提交后释放 worker，由任务调度按间隔回查原任务。
	DetachedPolling bool `json:"-"`
	// IdempotentCreate 表示 create 以宿主幂等键作为上游任务 ID，同一键重复提交不会重复扣费，可安全重试。
	IdempotentCreate  bool   `json:"-"`
	UnavailableReason string `json:"-"`
	// Kind 区分生成类与处理类 provider；处理类以输入媒体为主体，不要求 prompt。
	Kind ProviderKind `json:"kind,omitempty"`
	// TextWire / AgentWire 是 create / agent 声明路径对应的宿主已知文本线格式（见 textwire.go），
	// 只对文本 provider 计算；为空表示请求和响应完全按插件自己的映射处理。
	TextWire  string `json:"-"`
	AgentWire string `json:"-"`
	// Auth 是插件声明的鉴权方式，只包含字段名和请求头写法，不含任何密钥值。
	Auth ManifestAuth `json:"-"`
	// DeclaredProviderOptionKeys 记录当前协议在 Create / RequestBindings / Parameters / ImageParameters 中
	// 实际声明消费的 providerOptions.<id>.<key> 键集合（已去重排序），供宿主数据驱动绑定扩展参数。
	DeclaredProviderOptionKeys []string `json:"-"`
	// DisallowsAudioWithoutVisual 表示该视频协议不支持纯音频或仅文本+音频（必须同时包含参考图片或参考视频）。
	DisallowsAudioWithoutVisual bool `json:"-"`
}

// HasDeclaredProviderOption 判断当前协议是否声明消费了指定的 providerOptions 键名。
func (m Metadata) HasDeclaredProviderOption(key string) bool {
	target := strings.TrimSpace(key)
	if target == "" {
		return false
	}
	for _, declared := range m.DeclaredProviderOptionKeys {
		if declared == target {
			return true
		}
	}
	return false
}

// ProviderKind 描述 provider 的业务形态。空值等同 generation。
type ProviderKind string

const (
	ProviderKindGeneration ProviderKind = "generation"
	ProviderKindProcessing ProviderKind = "processing"
)

// IsProcessing 判断 provider 是否为处理类（画质增强、字幕擦除、插帧等）。
func (k ProviderKind) IsProcessing() bool { return k == ProviderKindProcessing }

// Manifest is the single plugin contract. A plugin may contribute providers,
// workflows, canvas nodes and other capabilities from the same package; the
// runtime chooses an execution engine per contribution without changing the
// public manifest shape.
type Manifest struct {
	APIVersion    string                `json:"apiVersion"`
	Metadata      Metadata              `json:"-"`
	Entry         string                `json:"entry,omitempty"`
	Surfaces      []string              `json:"surfaces,omitempty"`
	Runtime       ManifestRuntime       `json:"runtime,omitempty"`
	Permissions   []string              `json:"permissions,omitempty"`
	Configuration ManifestConfiguration `json:"configuration,omitempty"`
	Contributes   ManifestContributions `json:"contributes"`
	// These fields are the normalized provider projection used by the runtime.
	// They are never serialized; provider execution is described only under
	// contributes.providers.
	Create          ManifestOperation      `json:"-"`
	FinalizeDraft   *ManifestOperation     `json:"-"`
	Receipt         *ManifestReceipt       `json:"-"`
	Upload          *ManifestUpload        `json:"-"`
	Agent           *ManifestOperation     `json:"-"`
	Poll            *ManifestOperation     `json:"-"`
	Cancel          *ManifestOperation     `json:"-"`
	ResultOperation *ManifestOperation     `json:"-"`
	Response        ManifestResponse       `json:"-"`
	AgentResponse   *ManifestAgentResponse `json:"-"`
	Auth            ManifestAuth           `json:"-"`
	Validations     []ManifestValidation   `json:"-"`
	RequestBindings []ManifestBinding      `json:"-"`
}

// Manifest JSON is the public plugin contract. Metadata is an internal
// execution projection and is deliberately not a second wire format.
func (m Manifest) MarshalJSON() ([]byte, error) {
	type wire struct {
		APIVersion    string                `json:"apiVersion"`
		ID            string                `json:"id"`
		Name          string                `json:"name"`
		Version       string                `json:"version"`
		Author        string                `json:"author,omitempty"`
		Description   string                `json:"description,omitempty"`
		Documentation string                `json:"documentation,omitempty"`
		Entry         string                `json:"entry,omitempty"`
		Surfaces      []string              `json:"surfaces,omitempty"`
		Enabled       bool                  `json:"enabled"`
		Installable   bool                  `json:"installable,omitempty"`
		Runtime       ManifestRuntime       `json:"runtime,omitempty"`
		Permissions   []string              `json:"permissions,omitempty"`
		Configuration ManifestConfiguration `json:"configuration,omitempty"`
		Contributes   ManifestContributions `json:"contributes"`
	}
	return json.Marshal(wire{APIVersion: m.APIVersion, ID: m.Metadata.ID, Name: m.Metadata.Name, Version: m.Metadata.Version, Author: m.Metadata.Vendor, Description: m.Metadata.Description, Documentation: m.Metadata.Documentation, Entry: m.Entry, Surfaces: m.Surfaces, Enabled: m.Metadata.Enabled, Installable: m.Metadata.Installable, Runtime: m.Runtime, Permissions: m.Permissions, Configuration: m.Configuration, Contributes: m.Contributes})
}

func (m *Manifest) UnmarshalJSON(data []byte) error {
	type wire struct {
		APIVersion    string                `json:"apiVersion"`
		ID            string                `json:"id"`
		Name          string                `json:"name"`
		Version       string                `json:"version"`
		Author        string                `json:"author"`
		Description   string                `json:"description"`
		Documentation string                `json:"documentation"`
		Entry         string                `json:"entry"`
		Surfaces      []string              `json:"surfaces"`
		Enabled       *bool                 `json:"enabled"`
		Installable   bool                  `json:"installable"`
		Runtime       ManifestRuntime       `json:"runtime"`
		Permissions   []string              `json:"permissions"`
		Configuration ManifestConfiguration `json:"configuration"`
		Contributes   ManifestContributions `json:"contributes"`
	}
	var value wire
	// 协议 manifest 采用严格解码：顶层与嵌套声明出现未知字段直接报错，避免拼写错误被静默忽略。
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return fmt.Errorf("protocol manifest contains multiple JSON values")
		}
		return err
	}
	enabled := true
	if value.Enabled != nil {
		enabled = *value.Enabled
	}
	m.APIVersion, m.Entry, m.Surfaces, m.Runtime, m.Permissions, m.Configuration, m.Contributes = value.APIVersion, value.Entry, value.Surfaces, value.Runtime, value.Permissions, value.Configuration, value.Contributes
	m.Metadata = Metadata{ID: value.ID, Name: value.Name, Version: value.Version, Vendor: value.Author, Description: value.Description, Documentation: value.Documentation, Enabled: enabled, Installable: value.Installable}
	return nil
}

func (r RequestSpec) Validate() error {
	if r.Method == "" || r.Path == "" {
		return fmt.Errorf("protocol request spec is incomplete")
	}
	if len(r.Files) > 0 && r.ContentType != "multipart/form-data" {
		return fmt.Errorf("protocol file parts require multipart/form-data")
	}
	return nil
}
