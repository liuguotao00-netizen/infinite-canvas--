package initschema

// PaymentProviderConfig 不可变配置版本；订单钉住 ProviderID + Version，密钥加密存放。
type PaymentProviderConfig struct {
	ID                string `json:"id" gorm:"primaryKey;size:64"`
	ProviderID        string `json:"providerId" gorm:"size:80;uniqueIndex:idx_payment_provider_version,priority:1"`
	PluginID          string `json:"pluginId" gorm:"size:120"`
	PluginVersion     string `json:"pluginVersion" gorm:"size:40"`
	Version           int64  `json:"version" gorm:"uniqueIndex:idx_payment_provider_version,priority:2"`
	Enabled           bool   `json:"enabled"`
	CloseAfterMinutes int    `json:"closeAfterMinutes"`
	ConfigDigest      string `json:"configDigest" gorm:"size:64;index"`
	ConfigCipher      string `json:"-" gorm:"type:text"`
	SummaryJSON       string `json:"summaryJson" gorm:"type:text"`
	CreatedAt         string `json:"createdAt" gorm:"size:64;index"`
}

// PaymentReconciliationRun 对账批次（查单补履约或日账单）。
type PaymentReconciliationRun struct {
	ID             string `json:"id" gorm:"primaryKey;size:64"`
	ProviderID     string `json:"providerId" gorm:"size:80;index"`
	ConfigID       string `json:"configId" gorm:"size:64;index"`
	BillDate       string `json:"billDate" gorm:"size:10;index"`
	Kind           string `json:"kind" gorm:"size:24;index"` // trade_bill
	Status         string `json:"status" gorm:"size:24;index"`
	Scanned        int    `json:"scanned"`
	Paid           int    `json:"paid"`
	Closed         int    `json:"closed"`
	Failed         int    `json:"failed"`
	MatchItems     int    `json:"matchItems"`
	RecoveredItems int    `json:"recoveredItems"`
	Error          string `json:"error,omitempty" gorm:"size:1000"`
	StartedAt      string `json:"startedAt" gorm:"size:64"`
	CompletedAt    string `json:"completedAt,omitempty" gorm:"size:64"`
	CreatedAt      string `json:"createdAt" gorm:"size:64;index"`
}

// PaymentReconciliationItem 对账明细行。
type PaymentReconciliationItem struct {
	ID              string `json:"id" gorm:"primaryKey;size:64"`
	RunID           string `json:"runId" gorm:"size:64;index"`
	PaymentOrderID  string `json:"paymentOrderId" gorm:"size:64;index"`
	MerchantOrderNo string `json:"merchantOrderNo" gorm:"size:64;index"`
	ProviderID      string `json:"providerId" gorm:"size:80"`
	Result          string `json:"result" gorm:"size:48;index"`
	Detail          string `json:"detail,omitempty" gorm:"size:1000"`
	CreatedAt       string `json:"createdAt" gorm:"size:64"`
}
