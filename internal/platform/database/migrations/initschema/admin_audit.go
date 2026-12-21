package initschema

// AdminAuditEvent 管理操作审计流水（只增）。
type AdminAuditEvent struct {
	ID           string `json:"id" gorm:"primaryKey"`
	ActorUserID  string `json:"actorUserId" gorm:"index;size:64"`
	Action       string `json:"action" gorm:"index;size:64"`
	TargetType   string `json:"targetType" gorm:"size:32"`
	TargetID     string `json:"targetId" gorm:"size:64;index"`
	Summary      string `json:"summary" gorm:"size:500"`
	MetadataJSON string `json:"metadataJson" gorm:"type:text"`
	CreatedAt    string `json:"createdAt" gorm:"size:64;index"`
}
