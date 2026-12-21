package team

import "strings"

// 团队钱包域模型已落库，当前不挂用户 API；后续接产品时复用账户 Kind 与划转仓储。

func TeamContentKey(teamID string) string { return "t:" + teamID }

func TeamIDFromContentKey(key string) (string, bool) { return strings.CutPrefix(key, "t:") }

const (
	TeamStatusActive = "active"
	TeamRoleOwner    = "owner"
	TeamRoleMember   = "member"
)

func (Team) TableName() string { return "teams" }

type Team struct {
	ID          string `json:"id" gorm:"primaryKey;size:64"`
	Name        string `json:"name" gorm:"size:120"`
	OwnerUserID string `json:"ownerUserId" gorm:"size:64;index"`
	Status      string `json:"status" gorm:"size:24;index"`
	CreatedAt   string `json:"createdAt" gorm:"size:64"`
	UpdatedAt   string `json:"updatedAt" gorm:"size:64"`
}

func (TeamMembership) TableName() string { return "team_memberships" }

type TeamMembership struct {
	ID        string `json:"id" gorm:"primaryKey;size:64"`
	TeamID    string `json:"teamId" gorm:"size:64;index;uniqueIndex:idx_team_member,priority:1"`
	UserID    string `json:"userId" gorm:"size:64;index;uniqueIndex:idx_team_member,priority:2"`
	Role      string `json:"role" gorm:"size:24"`
	Status    string `json:"status" gorm:"size:24;index"`
	CreatedAt string `json:"createdAt" gorm:"size:64"`
}

func (CreditTransfer) TableName() string { return "credit_transfers" }

type CreditTransfer struct {
	ID                 string `json:"id" gorm:"primaryKey;size:64"`
	TeamID             string `json:"teamId" gorm:"size:64;index;uniqueIndex:idx_team_transfer_key,priority:1"`
	ActorUserID        string `json:"actorUserId" gorm:"size:64;uniqueIndex:idx_team_transfer_key,priority:2"`
	Operation          string `json:"operation" gorm:"size:32"`
	SourceAccountID    string `json:"sourceAccountId" gorm:"size:80"`
	TargetAccountID    string `json:"targetAccountId" gorm:"size:80"`
	AmountMicrocredits int64  `json:"amountMicrocredits"`
	IdempotencyKey     string `json:"idempotencyKey" gorm:"size:160;uniqueIndex:idx_team_transfer_key,priority:3"`
	RequestHash        string `json:"-" gorm:"size:64"`
	CreatedAt          string `json:"createdAt" gorm:"size:64"`
}

func TeamPoolAccountID(teamID string) string {
	return "team_pool:" + teamID
}

func TeamMemberAccountID(membershipID string) string {
	return "team_member:" + membershipID
}
