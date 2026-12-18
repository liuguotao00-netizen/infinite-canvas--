package service

import (
	"errors"
	"mfncanvas/internal/service/audit"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// MembershipStatusView 用户端会员状态视图。
type MembershipStatusView struct {
	SalesEnabled        bool                     `json:"salesEnabled"`
	StorageSalesEnabled bool                     `json:"storageSalesEnabled"`
	BaseGroup           string                   `json:"baseGroup"`
	EffectiveGroup      string                   `json:"effectiveGroup"`
	EndsAt              string                   `json:"endsAt"`
	Periods             []model.MembershipPeriod `json:"periods"`
	Cards               []model.MembershipCard   `json:"cards"`
	AllCards            []model.MembershipCard   `json:"allCards"`
}

func GetMembershipStatus(actor model.AuthUser) (MembershipStatusView, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return MembershipStatusView{}, err
	}
	payment := normalizePrivatePaymentSetting(settings.Private.Payment)
	user, ok, err := repository.GetUserByID(actor.ID)
	if err != nil {
		return MembershipStatusView{}, err
	}
	baseGroup := model.DefaultUserGroupCode
	periods := []model.MembershipPeriod{}
	if ok {
		if g := strings.TrimSpace(user.UserGroup); g != "" {
			baseGroup = g
		}
		periods, _ = repository.ListMembershipPeriodsFromPaymentOrders(user.ID, 20)
	}
	effective, endsAt := "", ""
	if ok {
		effective, endsAt = EffectiveUserGroupCode(user, time.Now().UTC())
	}
	allCards := membershipCardsFromProducts()
	cards := make([]model.MembershipCard, 0)
	for _, card := range allCards {
		if payment.Membership.SalesEnabled && card.Enabled {
			cards = append(cards, card)
		}
	}
	return MembershipStatusView{
		SalesEnabled:        payment.Membership.SalesEnabled,
		StorageSalesEnabled: payment.Storage.SalesEnabled,
		BaseGroup:           baseGroup,
		EffectiveGroup:      effective,
		EndsAt:              endsAt,
		Periods:             periods,
		Cards:               cards,
		AllCards:            allCards,
	}, nil
}

func AdminSaveMembershipSales(actor model.AuthUser, enabled bool) (model.MembershipSalesSetting, error) {
	if err := requireAdminAuth(actor); err != nil {
		return model.MembershipSalesSetting{}, err
	}
	settings, err := repository.GetSettings()
	if err != nil {
		return model.MembershipSalesSetting{}, err
	}
	settings = normalizeSettings(settings)
	settings.Private.Payment.Membership.SalesEnabled = enabled
	settings.Private.Payment.Membership = normalizeMembershipSalesSetting(settings.Private.Payment.Membership)
	if _, err := saveSettings(settings, now()); err != nil {
		return model.MembershipSalesSetting{}, err
	}
	_ = audit.AppendAdminAudit(actor.ID, "membership.sales", "membership", "sales", "更新会员销售开关", map[string]any{"enabled": enabled})
	return settings.Private.Payment.Membership, nil
}

func AdminSaveStorageSales(actor model.AuthUser, enabled bool) (model.StorageSalesSetting, error) {
	if err := requireAdminAuth(actor); err != nil {
		return model.StorageSalesSetting{}, err
	}
	settings, err := repository.GetSettings()
	if err != nil {
		return model.StorageSalesSetting{}, err
	}
	settings = normalizeSettings(settings)
	settings.Private.Payment.Storage.SalesEnabled = enabled
	if _, err := saveSettings(settings, now()); err != nil {
		return model.StorageSalesSetting{}, err
	}
	_ = audit.AppendAdminAudit(actor.ID, "storage.sales", "storage", "sales", "更新存储销售开关", map[string]any{"enabled": enabled})
	return settings.Private.Payment.Storage, nil
}

func AdminSaveMembershipCard(actor model.AuthUser, term string, card model.MembershipCard) (model.MembershipCard, error) {
	if err := requireAdminAuth(actor); err != nil {
		return model.MembershipCard{}, err
	}
	term = strings.TrimSpace(term)
	days := model.MembershipTermDays(term)
	if days <= 0 {
		return model.MembershipCard{}, errors.New("无效的会员卡期限")
	}
	groupCode := strings.TrimSpace(card.MembershipGroup)
	if groupCode == "" {
		return model.MembershipCard{}, errors.New("请绑定会员用户组")
	}
	group, err := repository.GetUserGroupByCode(groupCode)
	if err != nil {
		return model.MembershipCard{}, err
	}
	if group == nil {
		return model.MembershipCard{}, storageCapacityError{message: "会员用户组不存在", code: "membership_group_missing"}
	}
	if card.AmountFen <= 0 {
		return model.MembershipCard{}, errors.New("价格无效")
	}
	currency := strings.ToUpper(strings.TrimSpace(card.Currency))
	if currency == "" {
		currency = "CNY"
	}
	if currency != "CNY" && currency != "USD" && currency != "CREDITS" && currency != "credits" {
		return model.MembershipCard{}, errors.New("币种无效")
	}
	if currency == "CREDITS" {
		currency = "credits"
	}
	name := strings.TrimSpace(card.Name)
	if name == "" {
		name = map[string]string{"week": "周卡", "month": "月卡", "quarter": "季卡", "year": "年卡"}[term]
	}
	nowAt := now()
	item := &model.TopupProduct{
		ID: model.MembershipProductID(term), Name: name, Kind: model.TopupProductKindMembership,
		AmountFen: int64(card.AmountFen), Currency: currency, CreditsMicrocredits: card.CreditsMicrocredits,
		MembershipGroup: group.Code, MembershipDays: days, Enabled: card.Enabled,
		SaleStrategy: model.TopupSaleStrategyUnlimited, SortOrder: days, UpdatedAt: nowAt,
	}
	existing, err := repository.GetTopupProduct(item.ID)
	if err != nil {
		return model.MembershipCard{}, err
	}
	if existing != nil {
		item.CreatedAt = existing.CreatedAt
		item.StockRemaining = existing.StockRemaining
		item.StockTotal = existing.StockTotal
		item.SaleStrategy = existing.SaleStrategy
		item.PeriodDays = existing.PeriodDays
		item.PeriodPurchaseLimit = existing.PeriodPurchaseLimit
		item.SaleStartAt = existing.SaleStartAt
		item.SaleEndAt = existing.SaleEndAt
		if item.SaleStrategy == "" {
			item.SaleStrategy = model.TopupSaleStrategyUnlimited
		}
	} else {
		item.CreatedAt = nowAt
	}
	if err := repository.SaveTopupProduct(item); err != nil {
		return model.MembershipCard{}, err
	}
	_ = audit.AppendAdminAudit(actor.ID, "membership.card.save", "topup_product", item.ID, "保存会员卡", map[string]any{"term": term, "group": groupCode})
	return membershipCardFromProduct(*item), nil
}

func GetMembershipCard(term string) (*model.MembershipCard, error) {
	settings, err := repository.GetSettings()
	if err != nil {
		return nil, err
	}
	if !normalizePrivatePaymentSetting(settings.Private.Payment).Membership.SalesEnabled {
		return nil, errors.New("会员销售已关闭")
	}
	item, err := repository.GetTopupProduct(model.MembershipProductID(term))
	if err != nil {
		return nil, err
	}
	if item == nil || !item.Enabled {
		return nil, errors.New("会员卡不可用")
	}
	c := membershipCardFromProduct(*item)
	return &c, nil
}

func membershipCardFromProduct(p model.TopupProduct) model.MembershipCard {
	term := strings.TrimPrefix(p.ID, "membership-")
	return model.MembershipCard{
		Term: term, Enabled: p.Enabled, Currency: p.Currency, AmountFen: int(p.AmountFen),
		MembershipGroup: p.MembershipGroup, CreditsMicrocredits: p.CreditsMicrocredits,
		DurationDays: p.MembershipDays, Name: p.Name,
	}
}

func membershipCardsFromProducts() []model.MembershipCard {
	items, err := repository.ListTopupProducts(string(model.TopupProductKindMembership), true)
	if err != nil {
		return model.DefaultMembershipCards()
	}
	byTerm := map[string]model.MembershipCard{}
	for _, item := range items {
		c := membershipCardFromProduct(item)
		byTerm[c.Term] = c
	}
	out := model.DefaultMembershipCards()
	for i, card := range out {
		if got, ok := byTerm[card.Term]; ok {
			out[i] = got
		}
	}
	return out
}
