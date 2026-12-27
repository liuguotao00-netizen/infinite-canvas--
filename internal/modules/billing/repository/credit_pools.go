package repository

import (
	"errors"
	"fmt"
	"math/big"
	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	"mfncanvas/internal/shared/billingrules"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PoolHold 预扣快照，写在 billing_order 上，不再单独落表。
type PoolHold struct {
	UserID        string
	AccountID     string
	Preferred     billingdto.CreditPool
	Amount        int64
	FromPreferred int64
	FromGeneral   int64
}

// LockCreditAccountInTx 在指定事务内按用户锁定或创建个人算力账户，供同模块/团队骨架复用同一账户锁。
func LockCreditAccountInTx(tx *gorm.DB, userID string) (*billingdto.CreditAccount, error) {
	return lockCreditAccount(tx, userID)
}

func lockCreditAccount(tx *gorm.DB, userID string) (*billingdto.CreditAccount, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, errors.New("积分账户缺少用户标识")
	}
	id := billingdto.PersonalAccountID(userID)
	var row billingmodel.CreditAccount
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND user_id = ? AND kind = ?", id, userID, billingdto.CreditAccountPersonal).First(&row).Error
	if err == nil {
		account := billingdto.CreditAccount(row)
		return &account, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	row = billingmodel.CreditAccount{
		ID: id, UserID: userID, Kind: billingdto.CreditAccountPersonal, CreatedAt: now, UpdatedAt: now,
	}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		return nil, err
	}
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND user_id = ? AND kind = ?", id, userID, billingdto.CreditAccountPersonal).First(&row).Error; err != nil {
		return nil, fmt.Errorf("积分账户身份约束冲突: %w", err)
	}
	account := billingdto.CreditAccount(row)
	return &account, nil
}

func applyPoolDelta(account *billingdto.CreditAccount, pool billingdto.CreditPool, availableDelta, reservedDelta int64) error {
	return applyPoolDeltaOpts(account, pool, availableDelta, reservedDelta, false)
}

// applyCheckedDelta 对账户字段做受检加减，禁止静默溢出或产生负余额。
func applyCheckedDelta(field *int64, delta int64) error {
	next, err := billingrules.AddInt64(*field, delta)
	if err != nil {
		return err
	}
	*field = next
	return nil
}

func applyPoolDeltaOpts(account *billingdto.CreditAccount, pool billingdto.CreditPool, availableDelta, reservedDelta int64, allowGeneralOverdraft bool) error {
	if account == nil {
		return errors.New("积分账户不存在")
	}
	switch pool {
	case billingdto.CreditPoolImage:
		if err := applyCheckedDelta(&account.ImageAvailableMicrocredits, availableDelta); err != nil {
			return err
		}
		if err := applyCheckedDelta(&account.ImageReservedMicrocredits, reservedDelta); err != nil {
			return err
		}
		if account.ImageAvailableMicrocredits < 0 || account.ImageReservedMicrocredits < 0 {
			return fmt.Errorf("image pool insufficient")
		}
	case billingdto.CreditPoolVideo:
		if err := applyCheckedDelta(&account.VideoAvailableMicrocredits, availableDelta); err != nil {
			return err
		}
		if err := applyCheckedDelta(&account.VideoReservedMicrocredits, reservedDelta); err != nil {
			return err
		}
		if account.VideoAvailableMicrocredits < 0 || account.VideoReservedMicrocredits < 0 {
			return fmt.Errorf("video pool insufficient")
		}
	default:
		if err := applyCheckedDelta(&account.AvailableMicrocredits, availableDelta); err != nil {
			return err
		}
		if err := applyCheckedDelta(&account.ReservedMicrocredits, reservedDelta); err != nil {
			return err
		}
		if account.ReservedMicrocredits < 0 {
			return fmt.Errorf("general pool insufficient")
		}
		// 仅在扣减可用余额（availableDelta < 0）且不允许透支时拦截负余额；
		// 任何正向加款/退款/释放预占（availableDelta >= 0）无条件放行，避免欠费账户永久死锁。
		if availableDelta < 0 && !allowGeneralOverdraft && account.AvailableMicrocredits < 0 {
			return fmt.Errorf("general pool insufficient")
		}
	}
	return nil
}

// poolLedgerStep 描述单池原子资金变更及其对应的账本流水模板。
// 按步骤依次施加到已锁定账户并即时采集该池中间快照，确保多池分拆与同池多步变更
// （如结算核销预占后再退回多余预占）的每条流水严格满足 prev + delta == after 数学守恒。
type poolLedgerStep struct {
	Pool                  billingdto.CreditPool
	AvailableDelta        int64
	ReservedDelta         int64
	AmountMicrocredits    int64
	AllowGeneralOverdraft bool
	InsufficientPool      billingdto.CreditPool
	Entry                 billingdto.CreditLedgerEntry
}

// newPoolLedgerID 按账户行锁单调版本号与同事务步骤号生成字典序递增的流水 ID，
// 保证同一秒内跨事务及同事务多步骤按 (created_at, id) 排序与实际余额演进顺序完全一致。
func newPoolLedgerID(accountVersion int64, stepIndex int) string {
	if accountVersion < 0 {
		accountVersion = 0
	}
	if stepIndex < 0 {
		stepIndex = 0
	}
	raw := strings.ReplaceAll(uuid.NewString(), "-", "")
	return fmt.Sprintf("credit-%012d-%02d-%s", accountVersion, stepIndex, raw[:8])
}

func cloneLedgerTemplate(base billingdto.CreditLedgerEntry, clearID bool) billingdto.CreditLedgerEntry {
	if clearID {
		base.ID = ""
	}
	return base
}

func poolAvailableBalance(account *billingdto.CreditAccount, pool billingdto.CreditPool) int64 {
	if account == nil {
		return 0
	}
	switch NormalizePool(string(pool)) {
	case billingdto.CreditPoolImage:
		return account.ImageAvailableMicrocredits
	case billingdto.CreditPoolVideo:
		return account.VideoAvailableMicrocredits
	default:
		return account.AvailableMicrocredits
	}
}

// planPoolSplit 按“优先扣减首选专用池、不足部分由通用池补足”的唯一规则计算拆分数额。
func planPoolSplit(account *billingdto.CreditAccount, preferred billingdto.CreditPool, amount int64) (fromPreferred, fromGeneral int64) {
	if amount <= 0 {
		return 0, 0
	}
	target := NormalizePool(string(preferred))
	if target != billingdto.CreditPoolGeneral {
		avail := poolAvailableBalance(account, target)
		if avail > 0 {
			fromPreferred = min(amount, avail)
		}
	}
	fromGeneral = amount - fromPreferred
	return fromPreferred, fromGeneral
}

// preparePoolLedgerSteps 按步骤依次修改已锁定账户并立即采样每步对应单池的余额快照；
// 仅在存在非零余额变动时递增 account.Version 并持久化 credit_accounts，调用方随后落库返回流水。
func preparePoolLedgerSteps(tx *gorm.DB, account *billingdto.CreditAccount, now string, steps []poolLedgerStep) ([]billingdto.CreditLedgerEntry, error) {
	if account == nil {
		return nil, errors.New("积分账户不存在")
	}
	if strings.TrimSpace(now) == "" {
		now = time.Now().UTC().Format(time.RFC3339)
	}
	hasDelta := false
	for _, step := range steps {
		if step.AvailableDelta != 0 || step.ReservedDelta != 0 {
			hasDelta = true
			break
		}
	}
	if hasDelta {
		account.UpdatedAt = now
		account.Version++
	}
	entries := make([]billingdto.CreditLedgerEntry, 0, len(steps))
	for i, step := range steps {
		pool := NormalizePool(string(step.Pool))
		if step.AvailableDelta != 0 || step.ReservedDelta != 0 {
			if err := applyPoolDeltaOpts(account, pool, step.AvailableDelta, step.ReservedDelta, step.AllowGeneralOverdraft); err != nil {
				if step.InsufficientPool != "" {
					return nil, insufficientPoolCreditsError(step.InsufficientPool)
				}
				return nil, err
			}
		}
		entry := step.Entry
		entry.Pool = string(pool)
		if entry.UserID == "" {
			entry.UserID = account.UserID
		}
		if entry.AccountID == "" {
			entry.AccountID = account.ID
		}
		// 显式覆写本步分拆金额，避免调用方模板残留总金额导致多池分拆流水账实不符。
		entry.AmountMicrocredits = step.AmountMicrocredits
		billingdto.FillCreditLedger(&entry, account, step.AvailableDelta, step.ReservedDelta)
		if entry.ID == "" {
			entry.ID = newPoolLedgerID(account.Version, i)
		}
		if entry.CreatedAt == "" {
			entry.CreatedAt = now
		}
		entries = append(entries, entry)
	}
	if hasDelta {
		accountRow := billingmodel.CreditAccount(*account)
		if err := tx.Save(&accountRow).Error; err != nil {
			return nil, err
		}
	}
	return entries, nil
}

func createPoolLedgerEntries(tx *gorm.DB, entries []billingdto.CreditLedgerEntry) error {
	for i := range entries {
		row := billingmodel.CreditLedgerEntry(entries[i])
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
}

// buildSettlePoolSteps 是结算核销预占、超预占补扣与多余预占退回的唯一分拆规则：
// 先核销各池 reserved；超预占补差（supplement > 0）优先扣减用户首选专用池可用余额，
// 仍有缺口才从通用池扣减或记账透支，最后逐池退回多余预占，保证同池连续步骤逐步守恒。
func buildSettlePoolSteps(account *billingdto.CreditAccount, hold PoolHold, actualMicro int64, allowGeneralOverdraft bool, consumeTemplate billingdto.CreditLedgerEntry, refundTemplate *billingdto.CreditLedgerEntry) []poolLedgerStep {
	if actualMicro < 0 {
		actualMicro = 0
	}
	preferred := NormalizePool(string(hold.Preferred))
	usePref := min(hold.FromPreferred, actualMicro)
	remainActual := actualMicro - usePref
	useGen := min(hold.FromGeneral, remainActual)
	supplement := remainActual - useGen
	suppPref, suppGen := planPoolSplit(account, preferred, supplement)
	refundPref := hold.FromPreferred - usePref
	refundGen := hold.FromGeneral - useGen

	steps := make([]poolLedgerStep, 0, 4)
	consumeCount := 0
	if usePref > 0 || suppPref > 0 {
		steps = append(steps, poolLedgerStep{
			Pool: preferred, AvailableDelta: -suppPref, ReservedDelta: -usePref, AmountMicrocredits: -(usePref + suppPref),
			Entry: cloneLedgerTemplate(consumeTemplate, consumeCount > 0),
		})
		consumeCount++
	}
	if useGen > 0 || suppGen > 0 {
		insufficient := billingdto.CreditPool("")
		if !allowGeneralOverdraft && suppGen > 0 {
			insufficient = preferred
		}
		steps = append(steps, poolLedgerStep{
			Pool: billingdto.CreditPoolGeneral, AvailableDelta: -suppGen, ReservedDelta: -useGen,
			AmountMicrocredits: -(useGen + suppGen), AllowGeneralOverdraft: allowGeneralOverdraft,
			InsufficientPool: insufficient,
			Entry:            cloneLedgerTemplate(consumeTemplate, consumeCount > 0),
		})
		consumeCount++
	}
	if consumeCount == 0 && consumeTemplate.Type != "" {
		steps = append(steps, poolLedgerStep{
			Pool: preferred, AmountMicrocredits: 0,
			Entry: cloneLedgerTemplate(consumeTemplate, false),
		})
	}
	if refundTemplate != nil {
		refundCount := 0
		if refundPref > 0 {
			steps = append(steps, poolLedgerStep{
				Pool: preferred, AvailableDelta: refundPref, ReservedDelta: -refundPref, AmountMicrocredits: refundPref,
				Entry: cloneLedgerTemplate(*refundTemplate, refundCount > 0),
			})
			refundCount++
		}
		if refundGen > 0 {
			steps = append(steps, poolLedgerStep{
				Pool: billingdto.CreditPoolGeneral, AvailableDelta: refundGen, ReservedDelta: -refundGen, AmountMicrocredits: refundGen,
				Entry: cloneLedgerTemplate(*refundTemplate, refundCount > 0),
			})
		}
	}
	return steps
}

func settlePoolHoldInTx(tx *gorm.DB, hold PoolHold, actualMicro int64, allowGeneralOverdraft bool) (*billingdto.CreditAccount, error) {
	if hold.FromPreferred == 0 && hold.FromGeneral == 0 && actualMicro <= 0 {
		return lockHoldAccount(tx, hold)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	account, err := lockHoldAccount(tx, hold)
	if err != nil {
		return nil, err
	}
	refundMarker := billingdto.CreditLedgerEntry{}
	steps := buildSettlePoolSteps(account, hold, actualMicro, allowGeneralOverdraft, billingdto.CreditLedgerEntry{}, &refundMarker)
	hasDelta := false
	for _, step := range steps {
		if step.AvailableDelta == 0 && step.ReservedDelta == 0 {
			continue
		}
		hasDelta = true
		if err := applyPoolDeltaOpts(account, step.Pool, step.AvailableDelta, step.ReservedDelta, step.AllowGeneralOverdraft); err != nil {
			if step.InsufficientPool != "" {
				return nil, insufficientPoolCreditsError(step.InsufficientPool)
			}
			return nil, err
		}
	}
	if hasDelta {
		account.UpdatedAt = now
		account.Version++
		accountRow := billingmodel.CreditAccount(*account)
		if err := tx.Save(&accountRow).Error; err != nil {
			return nil, err
		}
	}
	return account, nil
}

// DeductExactPoolCreditsWithLedger 严格仅扣减指定算力池的可用余额并写账本，
// 目标池余额不足时直接报错，绝不回退串扣 general 通用池；用于管理员负向调账等精确池扣减场景。
func (store *Store) DeductExactPoolCreditsWithLedger(userID string, pool billingdto.CreditPool, micro int64, entry billingdto.CreditLedgerEntry) (*billingdto.CreditAccount, error) {
	if micro <= 0 {
		return store.GetOrCreateCreditAccount(userID)
	}
	targetPool := NormalizePool(string(pool))
	db := store.DB()
	var account *billingdto.CreditAccount
	err := db.Transaction(func(tx *gorm.DB) error {
		locked, txErr := lockCreditAccount(tx, userID)
		if txErr != nil {
			return txErr
		}
		if err := applyPoolDelta(locked, targetPool, -micro, 0); err != nil {
			return insufficientPoolCreditsError(targetPool)
		}
		now := time.Now().UTC().Format(time.RFC3339)
		locked.UpdatedAt = now
		locked.Version++
		lockedRow := billingmodel.CreditAccount(*locked)
		if err := tx.Save(&lockedRow).Error; err != nil {
			return err
		}
		account = locked
		entry.UserID = userID
		if entry.AccountID == "" {
			entry.AccountID = locked.ID
		}
		if entry.Type == "" {
			entry.Type = billingdto.CreditLedgerAdminAdjust
		}
		entry.Pool = string(targetPool)
		if entry.AmountMicrocredits == 0 {
			entry.AmountMicrocredits = -micro
		}
		billingdto.FillCreditLedger(&entry, account, -micro, 0)
		if entry.ID == "" {
			entry.ID = newPoolLedgerID(locked.Version, 0)
		}
		if entry.CreatedAt == "" {
			entry.CreatedAt = now
		}
		entryRow := billingmodel.CreditLedgerEntry(entry)
		return tx.Create(&entryRow).Error
	})
	return account, err
}

// ConsumePoolCreditsWithLedger 直接按首选池优先、通用池补足扣减可用算力并分池写入守恒 consume 账本（同一事务）。
func (store *Store) ConsumePoolCreditsWithLedger(userID string, preferred billingdto.CreditPool, micro int64, entry billingdto.CreditLedgerEntry) (*billingdto.CreditAccount, error) {
	if micro <= 0 {
		return store.GetOrCreateCreditAccount(userID)
	}
	targetPreferred := NormalizePool(string(preferred))
	db := store.DB()
	var account *billingdto.CreditAccount
	err := db.Transaction(func(tx *gorm.DB) error {
		locked, txErr := lockCreditAccount(tx, userID)
		if txErr != nil {
			return txErr
		}
		fromPreferred, fromGeneral := planPoolSplit(locked, targetPreferred, micro)
		if fromGeneral > 0 && fromGeneral > locked.AvailableMicrocredits {
			return insufficientPoolCreditsError(targetPreferred)
		}
		now := time.Now().UTC().Format(time.RFC3339)
		entry.UserID = userID
		if entry.AccountID == "" {
			entry.AccountID = locked.ID
		}
		if entry.Type == "" {
			entry.Type = billingdto.CreditLedgerConsume
		}
		steps := make([]poolLedgerStep, 0, 2)
		if fromPreferred > 0 {
			steps = append(steps, poolLedgerStep{
				Pool: targetPreferred, AvailableDelta: -fromPreferred, AmountMicrocredits: -fromPreferred,
				InsufficientPool: targetPreferred, Entry: cloneLedgerTemplate(entry, false),
			})
		}
		if fromGeneral > 0 {
			steps = append(steps, poolLedgerStep{
				Pool: billingdto.CreditPoolGeneral, AvailableDelta: -fromGeneral, AmountMicrocredits: -fromGeneral,
				InsufficientPool: targetPreferred, Entry: cloneLedgerTemplate(entry, len(steps) > 0),
			})
		}
		entries, stepErr := preparePoolLedgerSteps(tx, locked, now, steps)
		if stepErr != nil {
			return stepErr
		}
		if err := createPoolLedgerEntries(tx, entries); err != nil {
			return err
		}
		account = locked
		return nil
	})
	return account, err
}

func AccountAvailableCredits(account *billingdto.CreditAccount) float64 {
	if account == nil {
		return 0
	}
	total := new(big.Int)
	for _, value := range []int64{account.AvailableMicrocredits, account.ImageAvailableMicrocredits, account.VideoAvailableMicrocredits} {
		total.Add(total, big.NewInt(value))
	}
	credits, _ := new(big.Float).Quo(new(big.Float).SetInt(total), big.NewFloat(float64(billingdto.CreditScale))).Float64()
	return credits
}

func NormalizePool(pool string) billingdto.CreditPool {
	switch strings.ToLower(strings.TrimSpace(pool)) {
	case string(billingdto.CreditPoolImage):
		return billingdto.CreditPoolImage
	case string(billingdto.CreditPoolVideo):
		return billingdto.CreditPoolVideo
	default:
		return billingdto.CreditPoolGeneral
	}
}

func lockHoldAccount(tx *gorm.DB, hold PoolHold) (*billingdto.CreditAccount, error) {
	if hold.AccountID != "" {
		return lockAccountByID(tx, hold.AccountID)
	}
	return lockCreditAccount(tx, hold.UserID)
}

func lockAccountByID(tx *gorm.DB, id string) (*billingdto.CreditAccount, error) {
	var row billingmodel.CreditAccount
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, "id = ?", id).Error
	account := billingdto.CreditAccount(row)
	return &account, err
}

func buildChargeAvailableSteps(account *billingdto.CreditAccount, order *billingdto.BillingOrder, micro int64, template billingdto.CreditLedgerEntry) []poolLedgerStep {
	preferred := NormalizePool(order.Pool)
	if micro <= 0 {
		return []poolLedgerStep{{
			Pool: preferred, AmountMicrocredits: 0, Entry: cloneLedgerTemplate(template, false),
		}}
	}
	fromPreferred, fromGeneral := planPoolSplit(account, preferred, micro)
	steps := make([]poolLedgerStep, 0, 2)
	if fromPreferred > 0 {
		steps = append(steps, poolLedgerStep{
			Pool: preferred, AvailableDelta: -fromPreferred, AmountMicrocredits: -fromPreferred,
			InsufficientPool: preferred, Entry: cloneLedgerTemplate(template, false),
		})
	}
	if fromGeneral > 0 {
		steps = append(steps, poolLedgerStep{
			Pool: billingdto.CreditPoolGeneral, AvailableDelta: -fromGeneral, AmountMicrocredits: -fromGeneral,
			InsufficientPool: preferred, Entry: cloneLedgerTemplate(template, len(steps) > 0),
		})
	}
	return steps
}

func HoldFromOrder(order *billingdto.BillingOrder) PoolHold {
	if order == nil {
		return PoolHold{}
	}
	return PoolHold{
		UserID:        order.UserID,
		AccountID:     order.BillingAccountID,
		Preferred:     NormalizePool(order.Pool),
		Amount:        order.ReservedAmountMicrocredits,
		FromPreferred: order.FromPreferredMicro,
		FromGeneral:   order.FromGeneralMicro,
	}
}
