package service

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	usersdto "mfncanvas/internal/modules/users/dto"
	audit "mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
)

// SalesSettingsGateway 是 billing 读写销售开关的窄端口，由 settings 模块/装配层实现。
type SalesSettingsGateway interface {
	ReadPaymentSales() (billingdto.PaymentSalesFlags, error)
	SaveMembershipSales(enabled bool) (billingdto.MembershipSalesSetting, error)
	SaveStorageSales(enabled bool) (billingdto.StorageSalesSetting, error)
}

// UserAccountDirectory 是 billing 查询用户基础信息与用户组存在性的窄端口。
type UserAccountDirectory interface {
	UserByID(userID string) (billingdto.UserIdentity, bool, error)
	UserGroupExists(code string) (bool, error)
}

// MembershipPaymentSource 是 payment 模块公开查询的窄端口。
type MembershipPaymentSource interface {
	ListMembershipPeriods(userID string, limit int) ([]billingdto.MembershipPeriod, error)
	EffectiveMembershipGroup(userID string, at time.Time) (code string, endsAt string, ok bool, err error)
}

// MembershipDeps 是 MembershipService 的显式依赖。
type MembershipDeps struct {
	Settings SalesSettingsGateway
	Users    UserAccountDirectory
	Payment  MembershipPaymentSource
	Now      func() time.Time
}

// MembershipService 负责会员状态展示、销售开关与会员卡维护（写 topup_products）。
type MembershipService struct {
	store *gorm.DB
	deps  MembershipDeps
}

func NewMembershipService(store *gorm.DB, deps MembershipDeps) MembershipService {
	return MembershipService{store: store, deps: deps}
}

func (svc MembershipService) now() time.Time {
	if svc.deps.Now != nil {
		return svc.deps.Now()
	}
	return time.Now().UTC()
}

func (svc MembershipService) flags() (billingdto.PaymentSalesFlags, error) {
	if svc.deps.Settings == nil {
		return billingdto.PaymentSalesFlags{}, errors.New("销售设置读取端口未配置")
	}
	return svc.deps.Settings.ReadPaymentSales()
}

// GetMembershipStatus 组合销售开关、用户有效组、会员时间段与四卡列表。
func (svc MembershipService) GetMembershipStatus(actor usersdto.Actor) (billingdto.MembershipStatusView, error) {
	flags, err := svc.flags()
	if err != nil {
		return billingdto.MembershipStatusView{}, err
	}
	now := svc.now()
	baseGroup := "default"
	user, ok := billingdto.UserIdentity{}, false
	if svc.deps.Users != nil {
		user, ok, err = svc.deps.Users.UserByID(actor.ID)
		if err != nil {
			return billingdto.MembershipStatusView{}, err
		}
		if ok && strings.TrimSpace(user.UserGroup) != "" {
			baseGroup = strings.TrimSpace(user.UserGroup)
		}
	}
	periods := []billingdto.MembershipPeriod{}
	if ok && svc.deps.Payment != nil {
		loaded, loadErr := svc.deps.Payment.ListMembershipPeriods(user.ID, 20)
		if loadErr != nil {
			return billingdto.MembershipStatusView{}, loadErr
		}
		if loaded != nil {
			periods = loaded
		}
	}
	effective, endsAt := "", ""
	if ok {
		effective, endsAt, err = svc.effectiveGroupCode(user, baseGroup, now)
		if err != nil {
			return billingdto.MembershipStatusView{}, err
		}
	}
	allCards := membershipCardViews(MembershipCardsFromProducts(svc.store))
	cards := make([]billingdto.MembershipCardView, 0, len(allCards))
	for _, card := range allCards {
		if flags.MembershipEnabled && card.Enabled {
			cards = append(cards, card)
		}
	}
	return billingdto.MembershipStatusView{
		SalesEnabled:        flags.MembershipEnabled,
		StorageSalesEnabled: flags.StorageEnabled,
		BaseGroup:           baseGroup,
		EffectiveGroup:      effective,
		EndsAt:              endsAt,
		Periods:             periods,
		Cards:               cards,
		AllCards:            allCards,
	}, nil
}

// effectiveGroupCode 解析会员有效用户组；支付会员读取失败必须显式向上返回错误，禁止降级回落基础组。
func (svc MembershipService) effectiveGroupCode(user billingdto.UserIdentity, baseGroup string, now time.Time) (string, string, error) {
	code := strings.TrimSpace(user.UserGroup)
	if code == "" {
		code = "default"
	}
	if svc.deps.Payment != nil {
		groupCode, groupEnd, ok, err := svc.deps.Payment.EffectiveMembershipGroup(user.ID, now)
		if err != nil {
			return "", "", err
		}
		if ok {
			return groupCode, groupEnd, nil
		}
	}
	endsAt := ""
	if strings.TrimSpace(user.MembershipUntil) != "" {
		if until, err := time.Parse(time.RFC3339, user.MembershipUntil); err == nil && now.Before(until) && code != "default" {
			endsAt = user.MembershipUntil
		}
	}
	return code, endsAt, nil
}

// AdminSaveMembershipSales 更新会员销售总开关并写审计。
func (svc MembershipService) AdminSaveMembershipSales(actor usersdto.Actor, enabled bool) (billingdto.MembershipSalesSetting, error) {
	if err := requireCreditAdmin(actor); err != nil {
		return billingdto.MembershipSalesSetting{}, err
	}
	if svc.deps.Settings == nil {
		return billingdto.MembershipSalesSetting{}, errors.New("销售设置写入端口未配置")
	}
	setting, err := svc.deps.Settings.SaveMembershipSales(enabled)
	if err != nil {
		return billingdto.MembershipSalesSetting{}, err
	}
	if err := audit.AppendAdminAudit(svc.store, actor.ID, "membership.sales", "membership", "sales", "更新会员销售开关", map[string]any{"enabled": enabled}); err != nil {
		return billingdto.MembershipSalesSetting{}, err
	}
	return setting, nil
}

// AdminSaveStorageSales 更新存储扩容销售总开关并写审计。
func (svc MembershipService) AdminSaveStorageSales(actor usersdto.Actor, enabled bool) (billingdto.StorageSalesSetting, error) {
	if err := requireCreditAdmin(actor); err != nil {
		return billingdto.StorageSalesSetting{}, err
	}
	if svc.deps.Settings == nil {
		return billingdto.StorageSalesSetting{}, errors.New("销售设置写入端口未配置")
	}
	setting, err := svc.deps.Settings.SaveStorageSales(enabled)
	if err != nil {
		return billingdto.StorageSalesSetting{}, err
	}
	if err := audit.AppendAdminAudit(svc.store, actor.ID, "storage.sales", "storage", "sales", "更新存储销售开关", map[string]any{"enabled": enabled}); err != nil {
		return billingdto.StorageSalesSetting{}, err
	}
	return setting, nil
}

// AdminSaveMembershipCard 保存固定四卡之一（week/month/quarter/year）到 topup_products。
func (svc MembershipService) AdminSaveMembershipCard(actor usersdto.Actor, term string, card billingdto.MembershipCard) (billingdto.MembershipCard, error) {
	if err := requireCreditAdmin(actor); err != nil {
		return billingdto.MembershipCard{}, err
	}
	term = strings.TrimSpace(term)
	days := billingdto.MembershipTermDays(term)
	if days <= 0 {
		return billingdto.MembershipCard{}, kernel.BadRequest("无效的会员卡期限")
	}
	groupCode := strings.TrimSpace(card.MembershipGroup)
	if groupCode == "" {
		return billingdto.MembershipCard{}, kernel.BadRequest("请绑定会员用户组")
	}
	if svc.deps.Users == nil {
		return billingdto.MembershipCard{}, errors.New("用户组查询端口未配置")
	}
	exists, err := svc.deps.Users.UserGroupExists(groupCode)
	if err != nil {
		return billingdto.MembershipCard{}, err
	}
	if !exists {
		return billingdto.MembershipCard{}, kernel.NewBusinessError(kernel.ReasonMembershipGroupMissing, "会员用户组不存在")
	}
	if card.AmountFen <= 0 {
		return billingdto.MembershipCard{}, kernel.BadRequest("价格无效")
	}
	currency := strings.ToUpper(strings.TrimSpace(card.Currency))
	if currency == "" {
		currency = "CNY"
	}
	if currency != "CNY" && currency != "USD" && currency != "CREDITS" && currency != "credits" {
		return billingdto.MembershipCard{}, kernel.BadRequest("币种无效")
	}
	if currency == "CREDITS" {
		currency = "credits"
	}
	name := strings.TrimSpace(card.Name)
	if name == "" {
		name = map[string]string{"week": "周卡", "month": "月卡", "quarter": "季卡", "year": "年卡"}[term]
	}
	nowAt := kernel.Now()
	item := &billingdto.TopupProduct{
		ID: billingdto.MembershipProductID(term), Name: name, Kind: billingdto.TopupProductKindMembership,
		AmountFen: int64(card.AmountFen), Currency: currency, CreditsMicrocredits: card.CreditsMicrocredits,
		MembershipGroup: groupCode, MembershipDays: days, Enabled: card.Enabled,
		SaleStrategy: billingdto.TopupSaleStrategyUnlimited, SortOrder: days, UpdatedAt: nowAt,
	}
	existing, err := billingrepository.NewStore(svc.store).GetTopupProduct(item.ID)
	if err != nil {
		return billingdto.MembershipCard{}, err
	}
	if existing != nil {
		if existing.SaleStrategy == billingdto.TopupSaleStrategyInventory {
			return billingdto.MembershipCard{}, kernel.BadRequest("会员卡不支持库存销售策略")
		}
		item.CreatedAt = existing.CreatedAt
		item.SaleStrategy = billingdto.TopupSaleStrategyUnlimited
		item.PeriodDays = existing.PeriodDays
		item.PeriodPurchaseLimit = existing.PeriodPurchaseLimit
		item.SaleStartAt = existing.SaleStartAt
		item.SaleEndAt = existing.SaleEndAt
	} else {
		item.CreatedAt = nowAt
	}
	if err := svc.store.Transaction(func(tx *gorm.DB) error {
		if err := billingrepository.NewStore(tx).SaveTopupProduct(item); err != nil {
			return err
		}
		return audit.AppendAdminAudit(tx, actor.ID, "membership.card.save", "topup_product", item.ID, "保存会员卡", map[string]any{"term": term, "group": groupCode})
	}); err != nil {
		return billingdto.MembershipCard{}, err
	}
	return MembershipCardFromProduct(*item), nil
}

// GetMembershipCard 返回可售卖的指定期限会员卡。
func (svc MembershipService) GetMembershipCard(term string) (*billingdto.MembershipCard, error) {
	flags, err := svc.flags()
	if err != nil {
		return nil, err
	}
	if !flags.MembershipEnabled {
		return nil, kernel.BadRequest("会员销售已关闭")
	}
	item, err := billingrepository.NewStore(svc.store).GetTopupProduct(billingdto.MembershipProductID(term))
	if err != nil {
		return nil, err
	}
	if item == nil || !item.Enabled {
		return nil, kernel.NotFound("会员卡不可用")
	}
	card := MembershipCardFromProduct(*item)
	return &card, nil
}

func membershipCardViews(cards []billingdto.MembershipCard) []billingdto.MembershipCardView {
	out := make([]billingdto.MembershipCardView, 0, len(cards))
	for _, card := range cards {
		out = append(out, billingdto.MembershipCardView{
			Term: card.Term, Enabled: card.Enabled, Currency: card.Currency, AmountFen: card.AmountFen,
			MembershipGroup: card.MembershipGroup, CreditsMicrocredits: card.CreditsMicrocredits,
			DurationDays: card.DurationDays, Name: card.Name,
		})
	}
	return out
}

// TopupDeps 是 TopupService 的显式依赖。
type TopupDeps struct {
	Settings SalesSettingsGateway
	Now      func() time.Time
}

// TopupService 负责充值/存储/会员商品的管理端与公开列表/保存/删除。
type TopupService struct {
	store *gorm.DB
	deps  TopupDeps
}

func NewTopupService(store *gorm.DB, deps TopupDeps) TopupService {
	return TopupService{store: store, deps: deps}
}

func (svc TopupService) now() time.Time {
	if svc.deps.Now != nil {
		return svc.deps.Now()
	}
	return time.Now()
}

// ListPublicTopupProducts 公开商品列表：按销售开关过滤会员/存储商品并装饰售卖状态。
func (svc TopupService) ListPublicTopupProducts(kind string) ([]billingdto.TopupProduct, error) {
	items, err := billingrepository.NewStore(svc.store).ListTopupProducts(kind, false)
	if err != nil {
		return nil, err
	}
	// 无论是否传 kind 都必须应用销售总开关，否则不带 kind 的请求可绕过会员/存储销售关闭。
	if svc.deps.Settings == nil {
		return nil, errors.New("销售设置读取端口未配置")
	}
	flags, err := svc.deps.Settings.ReadPaymentSales()
	if err != nil {
		return nil, err
	}
	visible := make([]billingdto.TopupProduct, 0, len(items))
	for _, item := range items {
		if item.Kind == billingdto.TopupProductKindMembership && !flags.MembershipEnabled {
			continue
		}
		if item.Kind == billingdto.TopupProductKindStorage && !flags.StorageEnabled {
			continue
		}
		visible = append(visible, item)
	}
	items = visible
	return DecorateTopupProducts(items, svc.now()), nil
}

// AdminListTopupProducts 管理端商品列表（包含禁用）。
func (svc TopupService) AdminListTopupProducts(actor usersdto.Actor, kind string) ([]billingdto.TopupProduct, error) {
	if err := requireCreditAdmin(actor); err != nil {
		return nil, err
	}
	items, err := billingrepository.NewStore(svc.store).ListTopupProducts(kind, true)
	if err != nil {
		return nil, err
	}
	return DecorateTopupProducts(items, svc.now()), nil
}

// AdminSaveTopupProduct 新建/更新普通充值商品；会员商品必须走会员卡接口。
func (svc TopupService) AdminSaveTopupProduct(actor usersdto.Actor, req TopupProductRequest) (*billingdto.TopupProduct, error) {
	if err := requireCreditAdmin(actor); err != nil {
		return nil, err
	}
	existing := (*billingdto.TopupProduct)(nil)
	if id := strings.TrimSpace(req.ID); id != "" {
		got, err := billingrepository.NewStore(svc.store).GetTopupProduct(id)
		if err != nil {
			return nil, err
		}
		existing = got
	}
	if req.Kind == billingdto.TopupProductKindMembership {
		return nil, kernel.BadRequest("会员商品请使用「会员卡」管理接口保存")
	}
	if existing != nil && existing.Kind == billingdto.TopupProductKindMembership {
		return nil, kernel.BadRequest("会员商品请使用「会员卡」管理接口保存")
	}
	if existing != nil && req.Kind != "" && existing.Kind != "" && req.Kind != existing.Kind {
		return nil, kernel.Conflict("商品类型创建后不能修改，请新建商品")
	}
	if existing != nil {
		req.Kind = existing.Kind
		req.ID = existing.ID
	}
	item, err := svc.topupProductFromRequest(req)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		item.ID = kernel.PrefixedID("prod")
		item.CreatedAt = kernel.Now()
	} else {
		item.CreatedAt = existing.CreatedAt
	}
	item.UpdatedAt = kernel.Now()
	if err := billingrepository.NewStore(svc.store).SaveTopupProduct(item); err != nil {
		return nil, err
	}
	out := DecorateTopupProducts([]billingdto.TopupProduct{*item}, svc.now())
	return &out[0], nil
}

// AdminDeleteTopupProduct 删除普通商品；会员卡不允许删除。
func (svc TopupService) AdminDeleteTopupProduct(actor usersdto.Actor, id string) error {
	if err := requireCreditAdmin(actor); err != nil {
		return err
	}
	item, err := billingrepository.NewStore(svc.store).GetTopupProduct(id)
	if err != nil {
		return err
	}
	if item == nil {
		return kernel.NotFound("商品不存在")
	}
	if item.Kind == billingdto.TopupProductKindMembership {
		return kernel.BadRequest("会员卡不能删除")
	}
	return billingrepository.NewStore(svc.store).DeleteTopupProduct(id)
}

func (svc TopupService) topupProductFromRequest(req TopupProductRequest) (*billingdto.TopupProduct, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" || utf8.RuneCountInString(name) > 120 {
		return nil, kernel.BadRequest("商品名称不能为空且不能超过 120 个字符")
	}
	currency := strings.ToUpper(strings.TrimSpace(req.Currency))
	if currency == "" {
		currency = "CNY"
	}
	if currency != "CNY" && currency != "USD" {
		return nil, kernel.BadRequest("售价货币无效")
	}
	if req.AmountFen <= 0 || req.AmountFen > 100_000_000 {
		return nil, kernel.BadRequest("售价必须为 0.01 至 1,000,000")
	}
	kind := billingdto.TopupProductKind(strings.TrimSpace(string(req.Kind)))
	if kind != billingdto.TopupProductKindCredits && kind != billingdto.TopupProductKindStorage && kind != billingdto.TopupProductKindMembership {
		return nil, kernel.BadRequest("商品类型无效")
	}
	switch kind {
	case billingdto.TopupProductKindStorage:
		if req.CreditsMicrocredits != 0 {
			return nil, kernel.BadRequest("存储商品不能发放算力")
		}
		if req.StorageBytes < 1<<30 {
			return nil, kernel.BadRequest("扩容容量至少 1 GB")
		}
		if req.StorageDurationDays < 0 || req.StorageDurationDays > 3650 {
			return nil, kernel.BadRequest("有效天数无效")
		}
	case billingdto.TopupProductKindMembership:
	default:
		if req.StorageBytes != 0 || req.StorageDurationDays != 0 {
			return nil, kernel.BadRequest("算力商品不能设置存储空间")
		}
		if req.CreditsMicrocredits <= 0 || req.CreditsMicrocredits > MaxTopupCreditsMicrocredits {
			return nil, kernel.BadRequest("到账算力必须为 0.000001 至 10 亿")
		}
	}
	strategy := req.SaleStrategy
	if strategy == "" {
		strategy = billingdto.TopupSaleStrategyUnlimited
	}
	if strategy != billingdto.TopupSaleStrategyUnlimited && strategy != billingdto.TopupSaleStrategyPeriodic && strategy != billingdto.TopupSaleStrategyInventory && strategy != billingdto.TopupSaleStrategyTimed {
		return nil, kernel.BadRequest("上架策略无效")
	}
	if strategy == billingdto.TopupSaleStrategyPeriodic && (req.PeriodDays <= 0 || req.PeriodDays > 3650 || req.PeriodPurchaseLimit <= 0 || req.PeriodPurchaseLimit > 100000) {
		return nil, kernel.BadRequest("周期性商品需设置有效的周期天数和购买次数")
	}
	if strategy == billingdto.TopupSaleStrategyInventory && req.StockTotal <= 0 {
		return nil, kernel.BadRequest("库存性商品库存必须大于 0")
	}
	if strategy == billingdto.TopupSaleStrategyTimed && (req.SaleStartAt == nil || req.SaleEndAt == nil || !req.SaleEndAt.After(*req.SaleStartAt)) {
		return nil, kernel.BadRequest("限时商品必须设置有效的发售和结束时间")
	}
	// 库存余量在 SaveTopupProduct 锁行内按既有占用计算，不再按已支付订单重算。
	return &billingdto.TopupProduct{
		ID: strings.TrimSpace(req.ID), Name: name, Description: strings.TrimSpace(req.Description),
		Kind: kind, AmountFen: req.AmountFen, Currency: currency, CreditsMicrocredits: req.CreditsMicrocredits,
		StorageBytes: req.StorageBytes, StorageDurationDays: req.StorageDurationDays,
		Enabled: req.Enabled, SortOrder: req.SortOrder, SaleStrategy: strategy,
		PeriodDays: req.PeriodDays, PeriodPurchaseLimit: req.PeriodPurchaseLimit,
		StockTotal: req.StockTotal, StockRemaining: 0,
		SaleStartAt: req.SaleStartAt, SaleEndAt: req.SaleEndAt,
	}, nil
}
