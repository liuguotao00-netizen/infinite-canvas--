package dto

const (
	StorageProviderTypeS3    = "s3"
	StorageProviderTypeLocal = "local"

	StorageVendorLocal      = "local"
	StorageVendorVolcengine = "volcengine"
	StorageVendorAliyun     = "aliyun"
	StorageVendorTencent    = "tencent"
	StorageVendorQiniu      = "qiniu"
	StorageVendorS3         = "s3"
)

// StorageProvider 是存储 provider 的 canonical DTO（storage 模块唯一归属）。
// 管理端响应通过显式视图脱敏，SecretAccessKey/SessionToken 不会直接输出。
type StorageProvider struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	Vendor            string `json:"vendor,omitempty"`
	Type              string `json:"type"`
	Endpoint          string `json:"endpoint"`
	Region            string `json:"region"`
	Bucket            string `json:"bucket"`
	BucketInHost      bool   `json:"bucketInHost,omitempty"`
	AccessKeyID       string `json:"accessKeyId"`
	SecretAccessKey   string `json:"secretAccessKey"`
	SessionToken      string `json:"sessionToken,omitempty"`
	S3Preset          string `json:"s3Preset,omitempty"`
	PathStyle         bool   `json:"pathStyle,omitempty"`
	PathPrefix        string `json:"pathPrefix"`
	Enabled           bool   `json:"enabled"`
	OwnerUserID       string `json:"ownerUserId"`
	CapacityBytes     int64  `json:"capacityBytes"`
	CapacityCheckedAt string `json:"capacityCheckedAt"`
	CapacityExceeded  bool   `json:"capacityExceeded"`
	TestTicket        string `json:"testTicket,omitempty"`
	// SecretError 仅用于服务端校验错误传递，不进入持久化或响应。
	SecretError string `json:"-"`
	// 管理端回显的凭据存在标记：保存请求可能原样回传，解码时接受但不会持久化。
	HasSecretAccessKey bool `json:"hasSecretAccessKey,omitempty"`
	HasSessionToken    bool `json:"hasSessionToken,omitempty"`
	// ClearSessionToken 仅用于保存/测试请求显式清空旧 STS 临时令牌（切回永久 AK/SK），不持久化。
	ClearSessionToken bool `json:"clearSessionToken,omitempty"`
}

type StorageCapacityCheckSetting struct {
	Enabled *bool  `json:"enabled"`
	Cron    string `json:"cron"`
}

// PrivateStorageSetting 是私有存储配置快照（storage 设置表持久化与运行时唯一类型）。
type PrivateStorageSetting struct {
	Mode                    string                      `json:"mode"`
	ServerPublicBaseURL     string                      `json:"serverPublicBaseUrl"`
	AllowPrivateProxy       *bool                       `json:"allowPrivateProxy"`
	LocalOffloadBudgetBytes int64                       `json:"localOffloadBudgetBytes"`
	OffloadEnabled          *bool                       `json:"offloadEnabled"`
	Providers               []StorageProvider           `json:"providers"`
	CapacityCheck           StorageCapacityCheckSetting `json:"capacityCheck"`
	CapacityLimitBytes      int64                       `json:"capacityLimitBytes"`
}

// AdminStorageProviderView 在持久化 provider 字段之上附加 hasSecretAccessKey/hasSessionToken，
// 这两个标记只根据当前密文是否存在实时计算，绝不写入持久化模型。
type AdminStorageProviderView struct {
	StorageProvider
	HasSecretAccessKey bool `json:"hasSecretAccessKey,omitempty"`
	HasSessionToken    bool `json:"hasSessionToken,omitempty"`
}

// AdminPrivateStorageSettingView 是管理端存储配置响应；凭据永不返回。
type AdminPrivateStorageSettingView struct {
	Mode                    string                      `json:"mode"`
	ServerPublicBaseURL     string                      `json:"serverPublicBaseUrl"`
	AllowPrivateProxy       *bool                       `json:"allowPrivateProxy"`
	LocalOffloadBudgetBytes int64                       `json:"localOffloadBudgetBytes"`
	OffloadEnabled          *bool                       `json:"offloadEnabled"`
	Providers               []AdminStorageProviderView  `json:"providers"`
	CapacityCheck           StorageCapacityCheckSetting `json:"capacityCheck"`
	CapacityLimitBytes      int64                       `json:"capacityLimitBytes"`
}

type RuntimeResourcePolicy struct {
	ResourceUploadMB        int64 `json:"resourceUploadMB"`
	GeneratedFileMB         int64 `json:"generatedFileMB"`
	DailyUploadMB           int64 `json:"dailyUploadMB"`
	StoredFileGB            int64 `json:"storedFileGB"`
	StructuredDataMB        int64 `json:"structuredDataMB"`
	TaskDataGB              int64 `json:"taskDataGB"`
	AssetCount              int64 `json:"assetCount"`
	CanvasCount             int64 `json:"canvasCount"`
	TaskCount               int64 `json:"taskCount"`
	APICallLogCount         int64 `json:"apiCallLogCount"`
	RecycleBinRetentionDays int   `json:"recycleBinRetentionDays"`
	AgentHistoryMB          int64 `json:"agentHistoryMB"`
	AgentHistoryGlobalMB    int64 `json:"agentHistoryGlobalMB"`
}

type RuntimeStoragePolicy struct {
	TransferTimeoutSeconds      int   `json:"transferTimeoutSeconds"`
	AccessURLTTLSeconds         int   `json:"accessURLTTLSeconds"`
	ProviderAccessURLTTLSeconds int   `json:"providerAccessURLTTLSeconds"`
	NonSeekableBufferMB         int64 `json:"nonSeekableBufferMB"`
	ErrorBodyKB                 int64 `json:"errorBodyKB"`
}

type RuntimePolicy struct {
	Resource RuntimeResourcePolicy `json:"resource"`
	Storage  RuntimeStoragePolicy  `json:"storage"`
}

// PublicStorageConfig 公开存储配置响应。
type PublicStorageConfig struct {
	Mode           string `json:"mode"`
	AgentHistoryMB int64  `json:"agentHistoryMB"`
}

// CreditAccountPublic 是算力账户公开投影；字段与原 billing 模型 JSON 契约一致。
type CreditAccountPublic struct {
	AvailableMicrocredits      int64 `json:"availableMicrocredits"`
	ReservedMicrocredits       int64 `json:"reservedMicrocredits"`
	ImageAvailableMicrocredits int64 `json:"imageAvailableMicrocredits"`
	ImageReservedMicrocredits  int64 `json:"imageReservedMicrocredits"`
	VideoAvailableMicrocredits int64 `json:"videoAvailableMicrocredits"`
	VideoReservedMicrocredits  int64 `json:"videoReservedMicrocredits"`
}
