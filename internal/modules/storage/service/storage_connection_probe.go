package service

// StorageConnectionTestResult 对象存储连接测试结果；testTicket 供保存配置时一次性校验，不落库。
type StorageConnectionTestResult struct {
	OK         bool   `json:"ok"`
	Message    string `json:"message"`
	TestTicket string `json:"testTicket,omitempty"`
}
