package protocol

// Capability is the kind of model operation handled by a protocol adapter.
type ManifestRuntime struct {
	Backend      string `json:"backend,omitempty"`
	BackendEntry string `json:"backendEntry,omitempty"`
	CommandHint  string `json:"commandHint,omitempty"`
	Web          string `json:"web,omitempty"`
}

type ManifestConfiguration struct {
	Fields []ManifestField `json:"fields,omitempty"`
}

type ManifestField struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Label       string   `json:"label,omitempty"`
	Required    bool     `json:"required,omitempty"`
	Secret      bool     `json:"secret,omitempty"`
	Default     any      `json:"default,omitempty"`
	Description string   `json:"description,omitempty"`
	Values      []string `json:"values,omitempty"`
}

type ManifestContributions struct {
	SMSProviders     []ManifestSMSProvider     `json:"smsProviders,omitempty"`
	Providers        []ManifestProvider        `json:"providers,omitempty"`
	PaymentProviders []ManifestPaymentProvider `json:"paymentProviders,omitempty"`
	Workflows        []ManifestWorkflow        `json:"workflows,omitempty"`
	CanvasNodes      []ManifestCanvasNode      `json:"canvasNodes,omitempty"`
	Transforms       []ManifestTransform       `json:"transforms,omitempty"`
	Commands         []ManifestCommand         `json:"commands,omitempty"`
	AssetSources     []string                  `json:"assetSources,omitempty"`
	UsageObservers   []string                  `json:"usageObservers,omitempty"`
	AICapabilities   []string                  `json:"aiCapabilities,omitempty"`
	Agents           []string                  `json:"agents,omitempty"`
	ImportExport     []string                  `json:"importExport,omitempty"`
}

type ManifestSMSProvider struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type ManifestPaymentProvider struct {
	ID                  string                      `json:"id"`
	Label               string                      `json:"label"`
	Icon                string                      `json:"icon"`
	CheckoutMode        string                      `json:"checkoutMode"`
	ExpiryPolicy        ManifestPaymentExpiryPolicy `json:"expiryPolicy"`
	IdentityFields      []string                    `json:"identityFields,omitempty"`
	NotificationSuccess ManifestPaymentResponse     `json:"notificationSuccess,omitempty"`
	NotificationFailure ManifestPaymentResponse     `json:"notificationFailure,omitempty"`
	// Methods 是渠道内可选支付方式的目录（名称和图标）。MethodsField 指向保存已启用方式的配置字段，
	// 值为逗号分隔的方式 ID，可写成 id:名称 增加目录外的方式；为空时目录中的方式全部启用。
	Methods      []ManifestPaymentMethod `json:"methods,omitempty"`
	MethodsField string                  `json:"methodsField,omitempty"`
}

type ManifestPaymentMethod struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Icon  string `json:"icon,omitempty"`
}

type ManifestPaymentExpiryPolicy struct {
	DefaultMinutes int `json:"defaultMinutes"`
	MinMinutes     int `json:"minMinutes"`
	MaxMinutes     int `json:"maxMinutes"`
}

type ManifestPaymentResponse struct {
	Status      int    `json:"status,omitempty"`
	ContentType string `json:"contentType,omitempty"`
	Body        string `json:"body,omitempty"`
}

type ManifestProvider struct {
	ID                          string                          `json:"id"`
	Label                       string                          `json:"label"`
	Description                 string                          `json:"description,omitempty"`
	Kind                        ProviderKind                    `json:"kind,omitempty"`
	Capabilities                []Capability                    `json:"capabilities"`
	Scopes                      []Surface                       `json:"scopes"`
	BaseURL                     string                          `json:"baseUrl,omitempty"`
	RequiresPublicMediaURLs     bool                            `json:"requiresPublicMediaUrls,omitempty"`
	PrefersPublicMediaURLs      *bool                           `json:"prefersPublicMediaUrls,omitempty"`
	DetachedPolling             bool                            `json:"detachedPolling,omitempty"`
	IdempotentCreate            bool                            `json:"idempotentCreate,omitempty"`
	DisallowsAudioWithoutVisual bool                            `json:"disallowsAudioWithoutVisual,omitempty"`
	Auth                        ManifestAuth                    `json:"auth,omitempty"`
	Parameters                  []Parameter                     `json:"parameters,omitempty"`
	ImageParameters             []ImageParameter                `json:"imageParameters,omitempty"`
	VideoReferences             *VideoReferenceContract         `json:"videoReferences,omitempty"`
	VideoModes                  VideoModelModes                 `json:"videoModes,omitempty"`
	VideoOutputs                map[string]VideoOutputLimit     `json:"videoOutputs,omitempty"`
	VideoDrafts                 map[string]VideoDraftCapability `json:"videoDrafts,omitempty"`
	Validations                 []ManifestValidation            `json:"validations,omitempty"`
	RequestBindings             []ManifestBinding               `json:"requestBindings,omitempty"`
	Create                      ManifestOperation               `json:"create"`
	FinalizeDraft               *ManifestOperation              `json:"finalizeDraft,omitempty"`
	Receipt                     *ManifestReceipt                `json:"receipt,omitempty"`
	Upload                      *ManifestUpload                 `json:"upload,omitempty"`
	Agent                       *ManifestOperation              `json:"agent,omitempty"`
	Poll                        *ManifestOperation              `json:"poll,omitempty"`
	Cancel                      *ManifestOperation              `json:"cancel,omitempty"`
	Result                      *ManifestOperation              `json:"result,omitempty"`
	Response                    ManifestResponse                `json:"response"`
	AgentResponse               *ManifestAgentResponse          `json:"agentResponse,omitempty"`
}

type ManifestAuth struct {
	Type        string `json:"type"`
	Field       string `json:"field"`
	SecretField string `json:"secretField,omitempty"`
	Header      string `json:"header,omitempty"`
	Prefix      string `json:"prefix,omitempty"`
	Query       string `json:"query,omitempty"`
	Username    string `json:"username,omitempty"`
	Service     string `json:"service,omitempty"`
	Region      string `json:"region,omitempty"`
}

type ManifestValidation struct {
	Assert  any    `json:"assert"`
	Message string `json:"message"`
}

type ManifestBinding struct {
	Name  string `json:"name"`
	Value any    `json:"value"`
}

type VideoModelModes map[string]map[string]VideoModeLimit

type VideoOutputLimit struct {
	Resolutions   []string `json:"resolutions"`
	MinSeconds    int      `json:"minSeconds"`
	MaxSeconds    int      `json:"maxSeconds"`
	GenerateAudio *bool    `json:"generateAudio,omitempty"`
}

type VideoModeLimit struct {
	MaxImages  int      `json:"maxImages"`
	InputRoles []string `json:"inputRoles"`
	Ratios     []string `json:"ratios"`
}

type ManifestWorkflow struct {
	ID         string         `json:"id"`
	Label      string         `json:"label"`
	ProviderID string         `json:"providerId"`
	Capability Capability     `json:"capability"`
	Parameters []Parameter    `json:"parameters"`
	Defaults   map[string]any `json:"defaults,omitempty"`
}

type ManifestCanvasNode struct {
	ID           string         `json:"id"`
	Label        string         `json:"label"`
	DefaultTitle string         `json:"defaultTitle"`
	DefaultSize  map[string]int `json:"defaultSize"`
	Schema       map[string]any `json:"schema"`
	Renderer     string         `json:"renderer"`
}

type ManifestTransform struct {
	ID      string `json:"id"`
	Input   string `json:"input"`
	Output  string `json:"output"`
	Runtime string `json:"runtime"`
}

type ManifestCommand struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}
