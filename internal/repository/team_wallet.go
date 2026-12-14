package repository

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"mfncanvas/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrTeamWalletForbidden = errors.New("无权操作团队算力")
	ErrTeamWalletAmount    = errors.New("划拨金额无效或余额不足")
	ErrTeamWalletConflict  = errors.New("幂等键已用于不同的算力操作")
)

func CreateTeam(ownerID, name string) (*model.Team, *model.TeamMembership, error) {
	db, err := DB()
	if err != nil {
		return nil, nil, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	team := &model.Team{ID: "team-" + uuid.NewString(), Name: name, OwnerUserID: ownerID, Status: model.TeamStatusActive, CreatedAt: now, UpdatedAt: now}
	member := &model.TeamMembership{ID: "tm-" + uuid.NewString(), TeamID: team.ID, UserID: ownerID, Role: model.TeamRoleOwner, Status: model.TeamStatusActive, CreatedAt: now}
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

func ListTeamsForUser(userID string) ([]model.Team, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var memberships []model.TeamMembership
	if err := db.Where("user_id = ? AND status = ?", userID, model.TeamStatusActive).Find(&memberships).Error; err != nil {
		return nil, err
	}
	if len(memberships) == 0 {
		return []model.Team{}, nil
	}
	ids := make([]string, 0, len(memberships))
	for _, item := range memberships {
		ids = append(ids, item.TeamID)
	}
	var teams []model.Team
	err = db.Where("id IN ? AND status = ?", ids, model.TeamStatusActive).Find(&teams).Error
	return teams, err
}

func TeamMembershipForUser(teamID, userID string) (*model.TeamMembership, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var member model.TeamMembership
	err = db.Where("team_id = ? AND user_id = ? AND status = ?", teamID, userID, model.TeamStatusActive).First(&member).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrTeamWalletForbidden
	}
	return &member, err
}

type TeamWalletView struct {
	PoolAvailableMicrocredits int64                `json:"poolAvailableMicrocredits"`
	MyAccount                 model.CreditAccount  `json:"myAccount"`
	Pool                      *model.CreditAccount `json:"pool,omitempty"`
	Members                   []model.TeamMembership `json:"members,omitempty"`
}

func TeamWallet(member *model.TeamMembership, owner bool) (*TeamWalletView, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var mine model.CreditAccount
	if err := db.First(&mine, "id = ?", model.TeamMemberAccountID(member.ID)).Error; err != nil {
		return nil, err
	}
	var pool model.CreditAccount
	if err := db.First(&pool, "id = ?", model.TeamPoolAccountID(member.TeamID)).Error; err != nil {
		return nil, err
	}
	view := &TeamWalletView{MyAccount: mine, PoolAvailableMicrocredits: pool.AvailableMicrocredits}
	if !owner {
		return view, nil
	}
	view.Pool = &pool
	var members []model.TeamMembership
	if err := db.Where("team_id = ? AND status = ?", member.TeamID, model.TeamStatusActive).Find(&members).Error; err != nil {
		return nil, err
	}
	view.Members = members
	return view, nil
}

func TransferTeamCredits(actorID, teamID, membershipID, operation string, amount int64, key string) (*model.CreditTransfer, error) {
	if amount <= 0 || key == "" {
		return nil, ErrTeamWalletAmount
	}
	hash := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%d", operation, membershipID, amount)))
	requestHash := hex.EncodeToString(hash[:])
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var transfer *model.CreditTransfer
	err = db.Transaction(func(tx *gorm.DB) error {
		var team model.Team
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&team, "id = ?", teamID).Error; err != nil {
			return ErrTeamWalletForbidden
		}
		if team.Status != model.TeamStatusActive || team.OwnerUserID != actorID {
			return ErrTeamWalletForbidden
		}
		var existing model.CreditTransfer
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
		var member model.TeamMembership
		if operation == "allocate" || operation == "reclaim" {
			if err := tx.First(&member, "id = ? AND team_id = ? AND status = ?", membershipID, teamID, model.TeamStatusActive).Error; err != nil {
				return ErrTeamWalletForbidden
			}
		}
		poolID := model.TeamPoolAccountID(teamID)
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
			sourceID, targetID = poolID, model.TeamMemberAccountID(member.ID)
		case "reclaim":
			sourceID, targetID = model.TeamMemberAccountID(member.ID), poolID
		default:
			return ErrTeamWalletForbidden
		}
		now := time.Now().UTC().Format(time.RFC3339)
		if err := moveGeneral(tx, sourceID, targetID, amount, now, teamID, actorID, operation, key); err != nil {
			return err
		}
		transfer = &model.CreditTransfer{
			ID: "xfer-" + uuid.NewString(), TeamID: teamID, ActorUserID: actorID, Operation: operation,
			SourceAccountID: sourceID, TargetAccountID: targetID, AmountMicrocredits: amount,
			IdempotencyKey: key, RequestHash: requestHash, CreatedAt: now,
		}
		return tx.Create(transfer).Error
	})
	return transfer, err
}

func AddTeamMember(teamID, actorID, userID string) (*model.TeamMembership, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var created *model.TeamMembership
	err = db.Transaction(func(tx *gorm.DB) error {
		var team model.Team
		if err := tx.First(&team, "id = ? AND owner_user_id = ? AND status = ?", teamID, actorID, model.TeamStatusActive).Error; err != nil {
			return ErrTeamWalletForbidden
		}
		var user model.User
		if err := tx.First(&user, "id = ?", userID).Error; err != nil {
			return ErrTeamWalletForbidden
		}
		now := time.Now().UTC().Format(time.RFC3339)
		member := &model.TeamMembership{ID: "tm-" + uuid.NewString(), TeamID: teamID, UserID: userID, Role: model.TeamRoleMember, Status: model.TeamStatusActive, CreatedAt: now}
		if err := tx.Create(member).Error; err != nil {
			return err
		}
		created = member
		return openTeamAccounts(tx, teamID, member.ID, now)
	})
	return created, err
}

func openTeamAccounts(tx *gorm.DB, teamID, membershipID, now string) error {
	pool := model.CreditAccount{ID: model.TeamPoolAccountID(teamID), Kind: model.CreditAccountTeamPool, TeamID: teamID, CreatedAt: now, UpdatedAt: now}
	member := model.CreditAccount{ID: model.TeamMemberAccountID(membershipID), Kind: model.CreditAccountTeamMember, TeamID: teamID, MembershipID: membershipID, CreatedAt: now, UpdatedAt: now}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&pool).Error; err != nil {
		return err
	}
	return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&member).Error
}

func moveGeneral(tx *gorm.DB, sourceID, targetID string, amount int64, now, teamID, actorID, operation, key string) error {
	var source, target model.CreditAccount
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&source, "id = ?", sourceID).Error; err != nil {
		return err
	}
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&target, "id = ?", targetID).Error; err != nil {
		return err
	}
	if source.AvailableMicrocredits < amount {
		return ErrTeamWalletAmount
	}
	source.AvailableMicrocredits -= amount
	target.AvailableMicrocredits += amount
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
	log := model.CreditLedgerEntry{
		ID: "credit-" + uuid.NewString(), UserID: actorID, Type: model.CreditLedgerTeamTransfer,
		AmountMicrocredits: -amount, Pool: string(model.CreditPoolGeneral),
		ReferenceKey: &ref, Note: operation, CreatedAt: now,
	}
	model.FillCreditLedger(&log, &source, -amount, 0)
	return tx.Create(&log).Error
}
