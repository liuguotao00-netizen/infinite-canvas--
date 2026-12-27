package dto

// RuntimePolicySetting 运行时配额与对象存储传输策略（对齐 Yingce RuntimePolicy）。
type RuntimePolicySetting struct {
	Resource RuntimeResourcePolicy `json:"resource"`
	Storage  RuntimeStoragePolicy  `json:"storage"`
}

type RuntimeResourcePolicy struct {
	ResourceUploadMB         int64 `json:"resourceUploadMB"`
	GeneratedFileMB          int64 `json:"generatedFileMB"`
	DailyUploadMB            int64 `json:"dailyUploadMB"`
	StoredFileGB             int64 `json:"storedFileGB"`
	StructuredDataMB         int64 `json:"structuredDataMB"`
	TaskDataGB               int64 `json:"taskDataGB"`
	AssetCount               int64 `json:"assetCount"`
	CanvasCount              int64 `json:"canvasCount"`
	TaskCount                int64 `json:"taskCount"`
	APICallLogCount          int64 `json:"apiCallLogCount"`
	RecycleBinRetentionDays  int   `json:"recycleBinRetentionDays"`
	AgentHistoryMB           int64 `json:"agentHistoryMB"`
	AgentHistoryGlobalMB     int64 `json:"agentHistoryGlobalMB"`
	AgentStepMaxOutputTokens int64 `json:"agentStepMaxOutputTokens"`
	AgentStepTimeoutSeconds  int   `json:"agentStepTimeoutSeconds"`
}

type RuntimeStoragePolicy struct {
	TransferTimeoutSeconds      int   `json:"transferTimeoutSeconds"`
	AccessURLTTLSeconds         int   `json:"accessURLTTLSeconds"`
	ProviderAccessURLTTLSeconds int   `json:"providerAccessURLTTLSeconds"`
	NonSeekableBufferMB         int64 `json:"nonSeekableBufferMB"`
	ErrorBodyKB                 int64 `json:"errorBodyKB"`
}
