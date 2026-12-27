package dto

type SmsSendStatus string

const (
	SmsSendStatusPending SmsSendStatus = "pending"
	SmsSendStatusSent    SmsSendStatus = "sent"
	SmsSendStatusFailed  SmsSendStatus = "failed"
)

// SmsSendRecord 短信发送记录，手机号只保存密文与脱敏号。
type SmsSendRecord struct {
	ID            string        `json:"id"`
	RequestID     string        `json:"requestId"`
	UserID        string        `json:"userId"`
	PhoneMasked   string        `json:"phoneMasked"`
	PhoneCipher   string        `json:"-"`
	Scene         string        `json:"scene"`
	Provider      string        `json:"provider"`
	TemplateID    string        `json:"templateId"`
	Status        SmsSendStatus `json:"status"`
	Attempts      int           `json:"attempts"`
	LastErrorCode string        `json:"lastErrorCode"`
	LastError     string        `json:"lastError"`
	LatencyMs     int64         `json:"latencyMs"`
	IP            string        `json:"ip"`
	DeviceID      string        `json:"deviceId"`
	CreatedAt     string        `json:"createdAt"`
	UpdatedAt     string        `json:"updatedAt"`
}

// SmsSendStats 短信发送统计。
type SmsSendStats struct {
	TodayTotal    int64 `json:"todayTotal"`
	TodaySent     int64 `json:"todaySent"`
	TodayFailed   int64 `json:"todayFailed"`
	TodayPending  int64 `json:"todayPending"`
	SuccessRate   int   `json:"successRate"`
	AliyunFailed  int64 `json:"aliyunFailed"`
	TencentFailed int64 `json:"tencentFailed"`
}
