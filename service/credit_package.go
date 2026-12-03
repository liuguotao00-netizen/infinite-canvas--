package service

import (
	"errors"
	"strings"

	"mfncanvas/model"
	"mfncanvas/repository"
)

func ListCreditPackages(q model.Query) (model.CreditPackageList, error) {
	items, total, err := repository.ListCreditPackages(q, false)
	if err != nil {
		return model.CreditPackageList{}, err
	}
	return model.CreditPackageList{Items: items, Total: int(total)}, nil
}

func ListEnabledCreditPackages() ([]model.CreditPackage, error) {
	q := model.Query{Page: 1, PageSize: model.MaxPageSize}
	items, _, err := repository.ListCreditPackages(q, true)
	return items, err
}

func SaveCreditPackage(item model.CreditPackage) (model.CreditPackage, error) {
	item.Name = strings.TrimSpace(item.Name)
	if item.Name == "" {
		return item, errors.New("请输入套餐名称")
	}
	if item.Credits < 0 || item.BonusCredits < 0 {
		return item, errors.New("算力不能为负数")
	}
	if item.PayPriceCents < 0 || item.OriginalPriceCents < 0 {
		return item, errors.New("价格不能为负数")
	}
	if item.ValidDays < 0 {
		return item, errors.New("有效天数不能为负数")
	}
	item.Credits = normalizeCredits(item.Credits)
	item.BonusCredits = normalizeCredits(item.BonusCredits)
	timestamp := now()
	if item.ID == "" {
		item.ID = newID("pkg")
		item.CreatedAt = timestamp
	}
	item.UpdatedAt = timestamp
	return repository.SaveCreditPackage(item)
}

func GetCreditPackage(id string) (model.CreditPackage, error) {
	item, ok, err := repository.GetCreditPackageByID(id)
	if err != nil {
		return item, err
	}
	if !ok {
		return item, errors.New("套餐不存在")
	}
	return item, nil
}