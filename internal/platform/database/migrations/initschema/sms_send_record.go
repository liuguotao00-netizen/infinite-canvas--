package initschema

type SmsSendStatus string

const (
	SmsSendStatusPending SmsSendStatus = "pending"
	SmsSendStatusSent    SmsSendStatus = "sent"
	SmsSendStatusFailed  SmsSendStatus = "failed"
)

// SmsSendRecord 短信发送记录，手机号只保存密文与脱敏号。
type SmsSendRecord struct {
	ID            string        `json:"id" gorm:"primaryKey"`
	RequestID     string        `json:"requestId" gorm:"size:64;uniqueIndex"`
	UserID        string        `json:"userId" gorm:"size:64;index"`
	PhoneMasked   string        `json:"phoneMasked" gorm:"size:32"`
	PhoneCipher   string        `json:"-" gorm:"type:text"`
	Scene         string        `json:"scene" gorm:"size:32;index"`
	Provider      string        `json:"provider" gorm:"size:32"`
	TemplateID    string        `json:"templateId" gorm:"size:64"`
	Status        SmsSendStatus `json:"status" gorm:"size:32;index"`
	Attempts      int           `json:"attempts"`
	LastErrorCode string        `json:"lastErrorCode" gorm:"size:64"`
	LastError     string        `json:"lastError" gorm:"size:512"`
	LatencyMs     int64         `json:"latencyMs"`
	IP            string        `json:"ip" gorm:"size:64;index"`
	DeviceID      string        `json:"deviceId" gorm:"size:128"`
	CreatedAt     string        `json:"createdAt" gorm:"size:64;index"`
	UpdatedAt     string        `json:"updatedAt" gorm:"size:64"`
}

// SmsSendRecordList 短信记录分页结果。
type SmsSendRecordList struct {
	Items []SmsSendRecord `json:"items"`
	Total int             `json:"total"`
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
