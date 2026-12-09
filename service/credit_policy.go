package service

import (
	"mfncanvas/model"
	"mfncanvas/repository"
)

func GetCreditPolicy() (model.CreditPolicy, error) {
	return repository.GetCreditPolicy()
}

func SaveCreditPolicy(policy model.CreditPolicy) (model.CreditPolicy, error) {
	if policy.DefaultMultiplierBPS <= 0 {
		policy.DefaultMultiplierBPS = 10000
	}
	if policy.ModelMultiplierBPS == nil {
		policy.ModelMultiplierBPS = map[string]int64{}
	}
	if err := repository.SaveCreditPolicy(policy); err != nil {
		return model.CreditPolicy{}, err
	}
	return repository.GetCreditPolicy()
}
