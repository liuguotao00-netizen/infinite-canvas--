package service

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

const maxTopupCreditsMicrocredits = int64(1_000_000_000) * 1_000_000

type TopupProductRequest struct {
	ID                  string                  `json:"id"`
	Name                string                  `json:"name"`
	Description         string                  `json:"description"`
	Kind                model.TopupProductKind  `json:"kind"`
	AmountFen           int64                   `json:"amountFen"`
	Currency            string                  `json:"currency"`
	CreditsMicrocredits int64                   `json:"creditsMicrocredits"`
	StorageBytes        int64                   `json:"storageBytes"`
	StorageDurationDays int                     `json:"storageDurationDays"`
	Enabled             bool                    `json:"enabled"`
	SortOrder           int                     `json:"sortOrder"`
	SaleStrategy        model.TopupSaleStrategy `json:"saleStrategy"`
	PeriodDays          int                     `json:"periodDays"`
	PeriodPurchaseLimit int                     `json:"periodPurchaseLimit"`
	StockTotal          int64                   `json:"stockTotal"`
	SaleStartAt         *time.Time              `json:"saleStartAt"`
	SaleEndAt           *time.Time              `json:"saleEndAt"`
}

func DecorateTopupProducts(products []model.TopupProduct, now time.Time) []model.TopupProduct {
	for i := range products {
		p := &products[i]
		if p.SaleStrategy == "" {
			p.SaleStrategy = model.TopupSaleStrategyUnlimited
		}
		p.CanPurchase = p.Enabled
		p.SaleStatus = "on_sale"
		if !p.Enabled {
			p.CanPurchase = false
			p.SaleStatus = "disabled"
		} else if p.SaleStrategy == model.TopupSaleStrategyInventory && p.StockRemaining <= 0 {
			p.CanPurchase = false
			p.SaleStatus = "sold_out"
		} else if p.SaleStrategy == model.TopupSaleStrategyTimed {
			if p.SaleStartAt != nil && now.Before(*p.SaleStartAt) {
				p.CanPurchase = false
				p.SaleStatus = "upcoming"
			} else if p.SaleEndAt != nil && !now.Before(*p.SaleEndAt) {
				p.CanPurchase = false
				p.SaleStatus = "ended"
			}
		}
	}
	return products
}

func ListPublicTopupProducts(kind string) ([]model.TopupProduct, error) {
	items, err := repository.ListTopupProducts(kind, false)
	if err != nil {
		return nil, err
	}
	if kind == string(model.TopupProductKindMembership) || kind == string(model.TopupProductKindStorage) {
		settings, err := repository.GetSettings()
		if err != nil {
			return nil, err
		}
		payment := normalizePrivatePaymentSetting(settings.Private.Payment)
		if kind == string(model.TopupProductKindMembership) && !payment.Membership.SalesEnabled {
			return []model.TopupProduct{}, nil
		}
		if kind == string(model.TopupProductKindStorage) && !payment.Storage.SalesEnabled {
			return []model.TopupProduct{}, nil
		}
	}
	return DecorateTopupProducts(items, time.Now()), nil
}

func AdminListTopupProducts(actor model.AuthUser, kind string) ([]model.TopupProduct, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	items, err := repository.ListTopupProducts(kind, true)
	if err != nil {
		return nil, err
	}
	return DecorateTopupProducts(items, time.Now()), nil
}

func AdminSaveTopupProduct(actor model.AuthUser, req TopupProductRequest) (*model.TopupProduct, error) {
	if err := requireAdminAuth(actor); err != nil {
		return nil, err
	}
	existing := (*model.TopupProduct)(nil)
	if id := strings.TrimSpace(req.ID); id != "" {
		got, err := repository.GetTopupProduct(id)
		if err != nil {
			return nil, err
		}
		existing = got
	}
	consumed := int64(0)
	if existing != nil && existing.SaleStrategy == model.TopupSaleStrategyInventory {
		consumed = existing.StockTotal - existing.StockRemaining
		if consumed < 0 {
			consumed = 0
		}
	}
	if req.Kind == model.TopupProductKindMembership {
		return nil, errors.New("会员商品请使用「会员卡」管理接口保存")
	}
	if existing != nil && existing.Kind == model.TopupProductKindMembership {
		return nil, errors.New("会员商品请使用「会员卡」管理接口保存")
	}
	if existing != nil && req.Kind != "" && existing.Kind != "" && req.Kind != existing.Kind {
		return nil, errors.New("商品类型创建后不能修改，请新建商品")
	}
	if existing != nil {
		req.Kind = existing.Kind
		req.ID = existing.ID
	}
	item, err := topupProductFromRequest(req, consumed)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		item.ID = newID("prod")
		item.CreatedAt = now()
	} else {
		item.CreatedAt = existing.CreatedAt
	}
	item.UpdatedAt = now()
	if err := repository.SaveTopupProduct(item); err != nil {
		return nil, err
	}
	out := DecorateTopupProducts([]model.TopupProduct{*item}, time.Now())
	return &out[0], nil
}

func AdminDeleteTopupProduct(actor model.AuthUser, id string) error {
	if err := requireAdminAuth(actor); err != nil {
		return err
	}
	item, err := repository.GetTopupProduct(id)
	if err != nil {
		return err
	}
	if item == nil {
		return errors.New("商品不存在")
	}
	if item.Kind == model.TopupProductKindMembership {
		return errors.New("会员卡不能删除")
	}
	return repository.DeleteTopupProduct(id)
}

func topupProductFromRequest(req TopupProductRequest, consumed int64) (*model.TopupProduct, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" || utf8.RuneCountInString(name) > 120 {
		return nil, errors.New("商品名称不能为空且不能超过 120 个字符")
	}
	currency := strings.ToUpper(strings.TrimSpace(req.Currency))
	if currency == "" {
		currency = "CNY"
	}
	if currency != "CNY" && currency != "USD" {
		return nil, errors.New("售价货币无效")
	}
	if req.AmountFen <= 0 || req.AmountFen > 100_000_000 {
		return nil, errors.New("售价必须为 0.01 至 1,000,000")
	}
	kind := req.Kind
	if kind == "" {
		kind = model.TopupProductKindCredits
	}
	if kind != model.TopupProductKindCredits && kind != model.TopupProductKindStorage && kind != model.TopupProductKindMembership {
		return nil, errors.New("商品类型无效")
	}
	switch kind {
	case model.TopupProductKindStorage:
		if req.CreditsMicrocredits != 0 {
			return nil, errors.New("存储商品不能发放算力")
		}
		if req.StorageBytes < 1<<30 {
			return nil, errors.New("扩容容量至少 1 GB")
		}
		if req.StorageDurationDays < 0 || req.StorageDurationDays > 3650 {
			return nil, errors.New("有效天数无效")
		}
	case model.TopupProductKindMembership:
		// filled by membership save
	default:
		if req.StorageBytes != 0 || req.StorageDurationDays != 0 {
			return nil, errors.New("算力商品不能设置存储空间")
		}
		if req.CreditsMicrocredits <= 0 || req.CreditsMicrocredits > maxTopupCreditsMicrocredits {
			return nil, errors.New("到账算力必须为 0.000001 至 10 亿")
		}
	}
	strategy := req.SaleStrategy
	if strategy == "" {
		strategy = model.TopupSaleStrategyUnlimited
	}
	if strategy != model.TopupSaleStrategyUnlimited && strategy != model.TopupSaleStrategyPeriodic && strategy != model.TopupSaleStrategyInventory && strategy != model.TopupSaleStrategyTimed {
		return nil, errors.New("上架策略无效")
	}
	if strategy == model.TopupSaleStrategyPeriodic && (req.PeriodDays <= 0 || req.PeriodDays > 3650 || req.PeriodPurchaseLimit <= 0 || req.PeriodPurchaseLimit > 100000) {
		return nil, errors.New("周期性商品需设置有效的周期天数和购买次数")
	}
	if strategy == model.TopupSaleStrategyInventory && req.StockTotal <= 0 {
		return nil, errors.New("库存性商品库存必须大于 0")
	}
	if strategy == model.TopupSaleStrategyTimed && (req.SaleStartAt == nil || req.SaleEndAt == nil || !req.SaleEndAt.After(*req.SaleStartAt)) {
		return nil, errors.New("限时商品必须设置有效的发售和结束时间")
	}
	stockRemaining := int64(0)
	if strategy == model.TopupSaleStrategyInventory {
		sold, err := repository.CountProductInventorySold(strings.TrimSpace(req.ID))
		if err != nil {
			return nil, err
		}
		if sold > req.StockTotal {
			return nil, errors.New("库存不能低于已占用数量")
		}
		if req.StockTotal < sold {
			return nil, errors.New("库存不能低于已售数量")
		}
		stockRemaining = req.StockTotal - sold
		_ = consumed
	}
	return &model.TopupProduct{
		ID: strings.TrimSpace(req.ID), Name: name, Description: strings.TrimSpace(req.Description),
		Kind: kind, AmountFen: req.AmountFen, Currency: currency, CreditsMicrocredits: req.CreditsMicrocredits,
		StorageBytes: req.StorageBytes, StorageDurationDays: req.StorageDurationDays,
		Enabled: req.Enabled, SortOrder: req.SortOrder, SaleStrategy: strategy,
		PeriodDays: req.PeriodDays, PeriodPurchaseLimit: req.PeriodPurchaseLimit,
		StockTotal: req.StockTotal, StockRemaining: stockRemaining,
		SaleStartAt: req.SaleStartAt, SaleEndAt: req.SaleEndAt,
	}, nil
}
