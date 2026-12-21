package team

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	usersservice "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/shared/billingrules"
)

var (
	ErrTeamWalletForbidden = errors.New("无权操作团队算力")
	ErrTeamWalletAmount    = errors.New("划拨金额无效或余额不足")
	ErrTeamWalletConflict  = errors.New("幂等键已用于不同的算力操作")
)

func CreateTeam(db *gorm.DB, ownerID, name string) (*Team, *TeamMembership, error) {

	var err error
	now := time.Now().UTC().Format(time.RFC3339)
	team := &Team{ID: "team-" + uuid.NewString(), Name: name, OwnerUserID: ownerID, Status: TeamStatusActive, CreatedAt: now, UpdatedAt: now}
	member := &TeamMembership{ID: "tm-" + uuid.NewString(), TeamID: team.ID, UserID: ownerID, Role: TeamRoleOwner, Status: TeamStatusActive, CreatedAt: now}
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(team).Error; err != nil {
			return err
		}
		if err := tx.Create(member).Error; err != nil {
			return err
		}
		return openTeamAccounts(tx, team.ID, member.ID, now)
	})
	return team, member, err
}

func ListTeamsForUser(db *gorm.DB, userID string) ([]Team, error) {

	var err error
	var memberships []TeamMembership
	if err := db.Where("user_id = ? AND status = ?", userID, TeamStatusActive).Find(&memberships).Error; err != nil {
		return nil, err
	}
	if len(memberships) == 0 {
		return []Team{}, nil
	}
	ids := make([]string, 0, len(memberships))
	for _, item := range memberships {
		ids = append(ids, item.TeamID)
	}
	var teams []Team
	err = db.Where("id IN ? AND status = ?", ids, TeamStatusActive).Find(&teams).Error
	return teams, err
}

func TeamMembershipForUser(db *gorm.DB, teamID, userID string) (*TeamMembership, error) {

	var err error
	var member TeamMembership
	err = db.Where("team_id = ? AND user_id = ? AND status = ?", teamID, userID, TeamStatusActive).First(&member).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrTeamWalletForbidden
	}
	return &member, err
}

type TeamWalletView struct {
	PoolAvailableMicrocredits int64                     `json:"poolAvailableMicrocredits"`
	MyAccount                 billingdto.CreditAccount  `json:"myAccount"`
	Pool                      *billingdto.CreditAccount `json:"pool,omitempty"`
	Members                   []TeamMembership          `json:"members,omitempty"`
}

func TeamWallet(db *gorm.DB, member *TeamMembership, owner bool) (*TeamWalletView, error) {

	var mine billingdto.CreditAccount
	if err := db.First(&mine, "id = ?", TeamMemberAccountID(member.ID)).Error; err != nil {
		return nil, err
	}
	var pool billingdto.CreditAccount
	if err := db.First(&pool, "id = ?", TeamPoolAccountID(member.TeamID)).Error; err != nil {
		return nil, err
	}
	view := &TeamWalletView{MyAccount: mine, PoolAvailableMicrocredits: pool.AvailableMicrocredits}
	if !owner {
		return view, nil
	}
	view.Pool = &pool
	var members []TeamMembership
	if err := db.Where("team_id = ? AND status = ?", member.TeamID, TeamStatusActive).Find(&members).Error; err != nil {
		return nil, err
	}
	view.Members = members
	return view, nil
}

func TransferTeamCredits(db *gorm.DB, actorID, teamID, membershipID, operation string, amount int64, key string) (*CreditTransfer, error) {
	if amount <= 0 || key == "" {
		return nil, ErrTeamWalletAmount
	}
	hash := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%d", operation, membershipID, amount)))
	requestHash := hex.EncodeToString(hash[:])

	var err error
	var transfer *CreditTransfer
	err = db.Transaction(func(tx *gorm.DB) error {
		var team Team
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&team, "id = ?", teamID).Error; err != nil {
			return ErrTeamWalletForbidden
		}
		if team.Status != TeamStatusActive || team.OwnerUserID != actorID {
			return ErrTeamWalletForbidden
		}
		var existing CreditTransfer
		err := tx.Where("team_id = ? AND actor_user_id = ? AND idempotency_key = ?", teamID, actorID, key).First(&existing).Error
		if err == nil {
			if existing.RequestHash != requestHash {
				return ErrTeamWalletConflict
			}
			transfer = &existing
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var member TeamMembership
		if operation == "allocate" || operation == "reclaim" {
			if err := tx.First(&member, "id = ? AND team_id = ? AND status = ?", membershipID, teamID, TeamStatusActive).Error; err != nil {
				return ErrTeamWalletForbidden
			}
		}
		poolID := TeamPoolAccountID(teamID)
		var sourceID, targetID string
		switch operation {
		case "fund":
			personal, err := lockCreditAccount(tx, actorID)
			if err != nil {
				return err
			}
			sourceID, targetID = personal.ID, poolID
		case "withdraw":
			personal, err := lockCreditAccount(tx, actorID)
			if err != nil {
				return err
			}
			sourceID, targetID = poolID, personal.ID
		case "allocate":
			sourceID, targetID = poolID, TeamMemberAccountID(member.ID)
		case "reclaim":
			sourceID, targetID = TeamMemberAccountID(member.ID), poolID
		default:
			return ErrTeamWalletForbidden
		}
		now := time.Now().UTC().Format(time.RFC3339)
		if err := moveGeneral(tx, sourceID, targetID, amount, now, teamID, actorID, operation, key); err != nil {
			return err
		}
		transfer = &CreditTransfer{
			ID: "xfer-" + uuid.NewString(), TeamID: teamID, ActorUserID: actorID, Operation: operation,
			SourceAccountID: sourceID, TargetAccountID: targetID, AmountMicrocredits: amount,
			IdempotencyKey: key, RequestHash: requestHash, CreatedAt: now,
		}
		return tx.Create(transfer).Error
	})
	return transfer, err
}

func AddTeamMember(db *gorm.DB, teamID, actorID, userID string) (*TeamMembership, error) {

	var err error
	var created *TeamMembership
	err = db.Transaction(func(tx *gorm.DB) error {
		var team Team
		if err := tx.First(&team, "id = ? AND owner_user_id = ? AND status = ?", teamID, actorID, TeamStatusActive).Error; err != nil {
			return ErrTeamWalletForbidden
		}
		exists, err := usersservice.UserExists(tx, userID)
		if err != nil {
			return err
		}
		if !exists {
			return ErrTeamWalletForbidden
		}
		now := time.Now().UTC().Format(time.RFC3339)
		member := &TeamMembership{ID: "tm-" + uuid.NewString(), TeamID: teamID, UserID: userID, Role: TeamRoleMember, Status: TeamStatusActive, CreatedAt: now}
		if err := tx.Create(member).Error; err != nil {
			return err
		}
		created = member
		return openTeamAccounts(tx, teamID, member.ID, now)
	})
	return created, err
}

func openTeamAccounts(tx *gorm.DB, teamID, membershipID, now string) error {
	pool := billingdto.CreditAccount{ID: TeamPoolAccountID(teamID), Kind: billingdto.CreditAccountTeamPool, TeamID: teamID, CreatedAt: now, UpdatedAt: now}
	member := billingdto.CreditAccount{ID: TeamMemberAccountID(membershipID), Kind: billingdto.CreditAccountTeamMember, TeamID: teamID, MembershipID: membershipID, CreatedAt: now, UpdatedAt: now}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&pool).Error; err != nil {
		return err
	}
	return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&member).Error
}

func moveGeneral(tx *gorm.DB, sourceID, targetID string, amount int64, now, teamID, actorID, operation, key string) error {
	var source, target billingdto.CreditAccount
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&source, "id = ?", sourceID).Error; err != nil {
		return err
	}
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&target, "id = ?", targetID).Error; err != nil {
		return err
	}
	if source.AvailableMicrocredits < amount {
		return ErrTeamWalletAmount
	}
	nextSource, err := billingrules.SubInt64(source.AvailableMicrocredits, amount)
	if err != nil {
		return ErrTeamWalletAmount
	}
	nextTarget, err := billingrules.AddInt64(target.AvailableMicrocredits, amount)
	if err != nil {
		return ErrTeamWalletAmount
	}
	source.AvailableMicrocredits = nextSource
	target.AvailableMicrocredits = nextTarget
	source.UpdatedAt, target.UpdatedAt = now, now
	source.Version++
	target.Version++
	if err := tx.Save(&source).Error; err != nil {
		return err
	}
	if err := tx.Save(&target).Error; err != nil {
		return err
	}
	ref := "team:" + teamID + ":" + key + ":" + operation
	log := billingdto.CreditLedgerEntry{
		ID: "credit-" + uuid.NewString(), UserID: actorID, Type: billingdto.CreditLedgerTeamTransfer,
		AmountMicrocredits: -amount, Pool: string(billingdto.CreditPoolGeneral),
		ReferenceKey: &ref, Note: operation, CreatedAt: now,
	}
	billingdto.FillCreditLedger(&log, &source, -amount, 0)
	return tx.Create(&log).Error
}

func lockCreditAccount(tx *gorm.DB, userID string) (*billingdto.CreditAccount, error) {
	return billingrepository.LockCreditAccountInTx(tx, userID)
}
