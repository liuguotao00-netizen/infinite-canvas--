package model

import "time"

// BridgeDevice 表示用户安装并通过 Ed25519 公钥绑定的单个 mfn-bridge 客户端设备。
// 设备访问与刷新令牌仅保存 SHA-256 哈希；旧刷新令牌重放将触发设备吊销熔断。
type BridgeDevice struct {
	ID                    string     `gorm:"primaryKey;size:80" json:"id"`
	UserID                string     `gorm:"size:64;not null;uniqueIndex:idx_bridge_device_user_inst,priority:1" json:"userId"`
	DeviceInstanceID      string     `gorm:"size:80;not null;uniqueIndex:idx_bridge_device_user_inst,priority:2" json:"deviceInstanceId"`
	KeyThumbprint         string     `gorm:"size:96;not null;index" json:"keyThumbprint"`
	PublicKey             string     `gorm:"size:128;not null" json:"-"`
	Name                  string     `gorm:"size:120;not null" json:"name"`
	Platform              string     `gorm:"size:32;not null" json:"platform"`
	Arch                  string     `gorm:"size:32;not null" json:"arch"`
	ClientVersion         string     `gorm:"size:32;not null" json:"clientVersion"`
	ProtocolVersion       string     `gorm:"size:48;not null" json:"protocolVersion"`
	Status                string     `gorm:"size:24;not null;index" json:"status"`
	Paused                bool       `gorm:"not null;default:false" json:"paused"`
	Description           string     `gorm:"size:240" json:"description,omitempty"`
	MaxConcurrency        int        `gorm:"not null;default:2" json:"maxConcurrency"`
	ConnectionEpoch       int64      `gorm:"not null;default:0" json:"connectionEpoch"`
	CapabilityRevision    int64      `gorm:"not null;default:0" json:"capabilityRevision"`
	GrantRevision         int64      `gorm:"not null;default:0" json:"grantRevision"`
	AccessTokenHash       string     `gorm:"size:64;index" json:"-"`
	AccessTokenExpiresAt  *time.Time `json:"-"`
	RefreshTokenHash      string     `gorm:"size:64;index" json:"-"`
	PrevRefreshTokenHash  string     `gorm:"column:prev_refresh_token_hash;type:varchar(64);not null;default:''" json:"-"`
	RefreshTokenExpiresAt *time.Time `json:"-"`
	RefreshRotatedAt      *time.Time `json:"-"`
	LastSeenAt            *time.Time `json:"lastSeenAt,omitempty"`
	RevokedAt             *time.Time `json:"revokedAt,omitempty"`
	RevokeReason          string     `gorm:"size:120" json:"revokeReason,omitempty"`
	CreatedAt             time.Time  `json:"createdAt"`
	UpdatedAt             time.Time  `json:"updatedAt"`
}

func (BridgeDevice) TableName() string { return "bridge_devices" }

// BridgePairingSession 存储短时效 OAuth 风格浏览器授权会话（仅持久化设备码、授权令牌与一次性回调码的 SHA-256 哈希）。
type BridgePairingSession struct {
	ID                 string     `gorm:"primaryKey;size:80" json:"id"`
	UserID             string     `gorm:"size:64;index" json:"userId,omitempty"`
	DeviceCodeHash     string     `gorm:"size:64;not null;uniqueIndex" json:"-"`
	AuthorizeTokenHash string     `gorm:"size:64;not null;uniqueIndex" json:"-"`
	DeviceInstanceID   string     `gorm:"size:80;not null" json:"deviceInstanceId"`
	DeviceName         string     `gorm:"size:120;not null" json:"deviceName"`
	Platform           string     `gorm:"size:32;not null" json:"platform"`
	Arch               string     `gorm:"size:32;not null" json:"arch"`
	ClientVersion      string     `gorm:"size:32;not null" json:"clientVersion"`
	PublicKey          string     `gorm:"size:128;not null" json:"-"`
	KeyThumbprint      string     `gorm:"size:96;not null;index" json:"keyThumbprint"`
	ServerInstance     string     `gorm:"size:160;not null" json:"serverInstance"`
	CallbackURL        string     `gorm:"size:256;not null;default:''" json:"-"`
	CallbackState      string     `gorm:"size:128;not null;default:''" json:"-"`
	AuthCodeHash       string     `gorm:"size:64;not null;default:''" json:"-"`
	AuthCodeExpiresAt  *time.Time `json:"-"`
	RemoteIPHash       string     `gorm:"size:64;index" json:"-"`
	ApprovedDeviceID   string     `gorm:"size:80" json:"approvedDeviceId,omitempty"`
	ExpiresAt          time.Time  `gorm:"not null;index" json:"expiresAt"`
	ApprovedAt         *time.Time `json:"approvedAt,omitempty"`
	DeniedAt           *time.Time `json:"deniedAt,omitempty"`
	ConsumedAt         *time.Time `json:"consumedAt,omitempty"`
	CreatedAt          time.Time  `json:"createdAt"`
	UpdatedAt          time.Time  `json:"updatedAt"`
}

func (BridgePairingSession) TableName() string { return "bridge_pairing_sessions" }

// BridgeCapabilitySnapshot 保存脱敏后的本机能力与本地 MCP 工具目录快照版本（严禁持久化本机绝对路径与凭据）。
type BridgeCapabilitySnapshot struct {
	ID             string    `gorm:"primaryKey;size:80" json:"id"`
	DeviceID       string    `gorm:"size:80;not null;uniqueIndex:idx_bridge_cap_dev_rev,priority:1" json:"deviceId"`
	UserID         string    `gorm:"size:64;not null;index" json:"userId"`
	Revision       int64     `gorm:"not null;uniqueIndex:idx_bridge_cap_dev_rev,priority:2" json:"revision"`
	GrantRevision  int64     `gorm:"not null;default:0" json:"grantRevision"`
	ManifestDigest string    `gorm:"size:96;not null" json:"manifestDigest"`
	SnapshotJSON   string    `gorm:"type:text;not null" json:"-"`
	ObservedAt     time.Time `gorm:"not null" json:"observedAt"`
	CreatedAt      time.Time `json:"createdAt"`
}

func (BridgeCapabilitySnapshot) TableName() string { return "bridge_capability_snapshots" }
