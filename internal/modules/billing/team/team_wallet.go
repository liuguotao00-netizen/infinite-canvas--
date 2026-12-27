package team

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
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

	var mineRow billingmodel.CreditAccount
	if err := db.First(&mineRow, "id = ?", TeamMemberAccountID(member.ID)).Error; err != nil {
		return nil, err
	}
	var poolRow billingmodel.CreditAccount
	if err := db.First(&poolRow, "id = ?", TeamPoolAccountID(member.TeamID)).Error; err != nil {
		return nil, err
	}
	mine := billingdto.CreditAccount(mineRow)
	pool := billingdto.CreditAccount(poolRow)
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
		now := time.Now().UTC().Format(time.RFC3339)
		poolID := TeamPoolAccountID(teamID)
		var sourceID, targetID string
		sourceUserID, targetUserID := actorID, actorID
		switch operation {
		case "fund":
			personalID, err := ensurePersonalCreditAccount(tx, actorID, now)
			if err != nil {
				return err
			}
			sourceID, targetID = personalID, poolID
		case "withdraw":
			personalID, err := ensurePersonalCreditAccount(tx, actorID, now)
			if err != nil {
				return err
			}
			sourceID, targetID = poolID, personalID
		case "allocate":
			sourceID, targetID = poolID, TeamMemberAccountID(member.ID)
			targetUserID = member.UserID
		case "reclaim":
			sourceID, targetID = TeamMemberAccountID(member.ID), poolID
			sourceUserID = member.UserID
		default:
			return ErrTeamWalletForbidden
		}
		if err := moveGeneral(tx, sourceID, targetID, sourceUserID, targetUserID, amount, now, teamID, actorID, operation, key); err != nil {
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
	pool := billingmodel.CreditAccount{ID: TeamPoolAccountID(teamID), Kind: billingdto.CreditAccountTeamPool, TeamID: teamID, CreatedAt: now, UpdatedAt: now}
	member := billingmodel.CreditAccount{ID: TeamMemberAccountID(membershipID), Kind: billingdto.CreditAccountTeamMember, TeamID: teamID, MembershipID: membershipID, CreatedAt: now, UpdatedAt: now}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&pool).Error; err != nil {
		return err
	}
	return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&member).Error
}

// ensurePersonalCreditAccount 仅幂等确保个人账户行存在（不提前加行锁），
// 真实行锁统一在 moveGeneral 内按 account_id 字典序获取，避免双向划转 AB-BA 死锁。
func ensurePersonalCreditAccount(tx *gorm.DB, userID, now string) (string, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return "", errors.New("积分账户缺少用户标识")
	}
	id := billingdto.PersonalAccountID(userID)
	row := billingmodel.CreditAccount{
		ID: id, UserID: userID, Kind: billingdto.CreditAccountPersonal, CreatedAt: now, UpdatedAt: now,
	}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		return "", err
	}
	return id, nil
}

func moveGeneral(tx *gorm.DB, sourceID, targetID, sourceUserID, targetUserID string, amount int64, now, teamID, actorID, operation, key string) error {
	if sourceID == "" || targetID == "" || sourceID == targetID {
		return ErrTeamWalletAmount
	}
	// 锁定多个算力账户时始终按 account_id 字典序加锁，彻底消除互相划转 AB-BA 死锁。
	firstID, secondID := sourceID, targetID
	if secondID < firstID {
		firstID, secondID = secondID, firstID
	}
	var first, second billingmodel.CreditAccount
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&first, "id = ?", firstID).Error; err != nil {
		return err
	}
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&second, "id = ?", secondID).Error; err != nil {
		return err
	}
	source, target := &first, &second
	if sourceID != firstID {
		source, target = &second, &first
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
	if err := tx.Save(source).Error; err != nil {
		return err
	}
	if err := tx.Save(target).Error; err != nil {
		return err
	}
	// 写入双边账本流水：转出方负向流水 + 收款方正向流水，分别绑定各自 account_id / user_id 与独立唯一 reference_key。
	if strings.TrimSpace(source.UserID) != "" {
		sourceUserID = strings.TrimSpace(source.UserID)
	}
	if strings.TrimSpace(sourceUserID) == "" {
		sourceUserID = actorID
	}
	if strings.TrimSpace(target.UserID) != "" {
		targetUserID = strings.TrimSpace(target.UserID)
	}
	if strings.TrimSpace(targetUserID) == "" {
		targetUserID = actorID
	}
	refBase := "team:" + teamID + ":" + key + ":" + operation
	refOut := refBase + ":out"
	refIn := refBase + ":in"
	outRaw := strings.ReplaceAll(uuid.NewString(), "-", "")
	inRaw := strings.ReplaceAll(uuid.NewString(), "-", "")
	outLog := billingdto.CreditLedgerEntry{
		ID:     fmt.Sprintf("credit-%012d-00-%s", source.Version, outRaw[:8]),
		UserID: sourceUserID, AccountID: source.ID,
		Type: billingdto.CreditLedgerTeamTransfer, AmountMicrocredits: -amount,
		Pool: string(billingdto.CreditPoolGeneral), ReferenceKey: &refOut,
		Note: operation + " (转出)", CreatedAt: now,
	}
	sourceDTO := billingdto.CreditAccount(*source)
	billingdto.FillCreditLedger(&outLog, &sourceDTO, -amount, 0)
	outRow := billingmodel.CreditLedgerEntry(outLog)
	if err := tx.Create(&outRow).Error; err != nil {
		return err
	}
	inLog := billingdto.CreditLedgerEntry{
		ID:     fmt.Sprintf("credit-%012d-01-%s", target.Version, inRaw[:8]),
		UserID: targetUserID, AccountID: target.ID,
		Type: billingdto.CreditLedgerTeamTransfer, AmountMicrocredits: amount,
		Pool: string(billingdto.CreditPoolGeneral), ReferenceKey: &refIn,
		Note: operation + " (转入)", CreatedAt: now,
	}
	targetDTO := billingdto.CreditAccount(*target)
	billingdto.FillCreditLedger(&inLog, &targetDTO, amount, 0)
	inRow := billingmodel.CreditLedgerEntry(inLog)
	return tx.Create(&inRow).Error
}
