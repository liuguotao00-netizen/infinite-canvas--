package repository

import (
	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
)

func toBillingOrderDTO(row billingmodel.BillingOrder) billingdto.BillingOrder {
	return billingdto.BillingOrder{
		ID:                               row.ID,
		UserID:                           row.UserID,
		RequestHash:                      row.RequestHash,
		BillingAccountID:                 row.BillingAccountID,
		IdempotencyKey:                   row.IdempotencyKey,
		ModelKey:                         row.ModelKey,
		ChannelID:                        row.ChannelID,
		TierID:                           row.TierID,
		PriceVersion:                     row.PriceVersion,
		GroupCode:                        row.GroupCode,
		Capability:                       row.Capability,
		Pool:                             row.Pool,
		PricePolicy:                      row.PricePolicy,
		BillingMode:                      row.BillingMode,
		PriceCurrency:                    row.PriceCurrency,
		ReferenceVideoBilled:             row.ReferenceVideoBilled,
		BusinessQuantity:                 row.BusinessQuantity,
		ReferenceVideoSeconds:            row.ReferenceVideoSeconds,
		UnitPriceMicrocredits:            row.UnitPriceMicrocredits,
		InputTokenPriceMicrocredits:      row.InputTokenPriceMicrocredits,
		OutputTokenPriceMicrocredits:     row.OutputTokenPriceMicrocredits,
		MultiplierBasisPoints:            row.MultiplierBasisPoints,
		Quantity:                         row.Quantity,
		ReservedAmountMicrocredits:       row.ReservedAmountMicrocredits,
		ActualAmountMicrocredits:         row.ActualAmountMicrocredits,
		RefundedAmountMicrocredits:       row.RefundedAmountMicrocredits,
		AmountMicrocredits:               row.AmountMicrocredits,
		Status:                           row.Status,
		FromPreferredMicro:               row.FromPreferredMicro,
		FromGeneralMicro:                 row.FromGeneralMicro,
		TeamID:                           row.TeamID,
		MembershipID:                     row.MembershipID,
		TaskID:                           row.TaskID,
		AgentTurnID:                      row.AgentTurnID,
		ChargeLimitSet:                   row.ChargeLimitSet,
		ChargeLimitMicrocredits:          row.ChargeLimitMicrocredits,
		AuthorizedHoldLimitMicrocredits:  row.AuthorizedHoldLimitMicrocredits,
		UncappedAmountMicrocredits:       row.UncappedAmountMicrocredits,
		CachedTokenPriceMicrocredits:     row.CachedTokenPriceMicrocredits,
		CacheWriteTokenPriceMicrocredits: row.CacheWriteTokenPriceMicrocredits,
		TokenPriceRulesJSON:              row.TokenPriceRulesJSON,
		TokenPriceRule:                   row.TokenPriceRule,
		InputTokens:                      row.InputTokens,
		OutputTokens:                     row.OutputTokens,
		CachedTokens:                     row.CachedTokens,
		CacheWriteTokens:                 row.CacheWriteTokens,
		VideoFormulaTokens:               row.VideoFormulaTokens,
		ImageInputImages:                 row.ImageInputImages,
		ImageMaxOutputImages:             row.ImageMaxOutputImages,
		UsageSource:                      row.UsageSource,
		UsageAvailable:                   row.UsageAvailable,
		ErrorText:                        row.ErrorText,
		ProviderRequestID:                row.ProviderRequestID,
		ImagePricingJSON:                 row.ImagePricingJSON,
		ImageUsageJSON:                   row.ImageUsageJSON,
		Note:                             row.Note,
		Scene:                            row.Scene,
		PriceSelectorJSON:                row.PriceSelectorJSON,
		CurrencyRateMicrocredits:         row.CurrencyRateMicrocredits,
		ResolvedBy:                       row.ResolvedBy,
		ResolutionNote:                   row.ResolutionNote,
		RefundedAt:                       row.RefundedAt,
		CreatedAt:                        row.CreatedAt,
		UpdatedAt:                        row.UpdatedAt,
		SettledAt:                        row.SettledAt,
		BillingCostSnapshot:              billingdto.BillingCostSnapshot(row.BillingCostSnapshot),
	}
}

func toBillingOrderModel(item billingdto.BillingOrder) billingmodel.BillingOrder {
	return billingmodel.BillingOrder{
		ID:                               item.ID,
		UserID:                           item.UserID,
		RequestHash:                      item.RequestHash,
		BillingAccountID:                 item.BillingAccountID,
		IdempotencyKey:                   item.IdempotencyKey,
		ModelKey:                         item.ModelKey,
		ChannelID:                        item.ChannelID,
		TierID:                           item.TierID,
		PriceVersion:                     item.PriceVersion,
		GroupCode:                        item.GroupCode,
		Capability:                       item.Capability,
		Pool:                             item.Pool,
		PricePolicy:                      item.PricePolicy,
		BillingMode:                      item.BillingMode,
		PriceCurrency:                    item.PriceCurrency,
		ReferenceVideoBilled:             item.ReferenceVideoBilled,
		BusinessQuantity:                 item.BusinessQuantity,
		ReferenceVideoSeconds:            item.ReferenceVideoSeconds,
		UnitPriceMicrocredits:            item.UnitPriceMicrocredits,
		InputTokenPriceMicrocredits:      item.InputTokenPriceMicrocredits,
		OutputTokenPriceMicrocredits:     item.OutputTokenPriceMicrocredits,
		MultiplierBasisPoints:            item.MultiplierBasisPoints,
		Quantity:                         item.Quantity,
		ReservedAmountMicrocredits:       item.ReservedAmountMicrocredits,
		ActualAmountMicrocredits:         item.ActualAmountMicrocredits,
		RefundedAmountMicrocredits:       item.RefundedAmountMicrocredits,
		AmountMicrocredits:               item.AmountMicrocredits,
		Status:                           item.Status,
		FromPreferredMicro:               item.FromPreferredMicro,
		FromGeneralMicro:                 item.FromGeneralMicro,
		TeamID:                           item.TeamID,
		MembershipID:                     item.MembershipID,
		TaskID:                           item.TaskID,
		AgentTurnID:                      item.AgentTurnID,
		ChargeLimitSet:                   item.ChargeLimitSet,
		ChargeLimitMicrocredits:          item.ChargeLimitMicrocredits,
		AuthorizedHoldLimitMicrocredits:  item.AuthorizedHoldLimitMicrocredits,
		UncappedAmountMicrocredits:       item.UncappedAmountMicrocredits,
		CachedTokenPriceMicrocredits:     item.CachedTokenPriceMicrocredits,
		CacheWriteTokenPriceMicrocredits: item.CacheWriteTokenPriceMicrocredits,
		TokenPriceRulesJSON:              item.TokenPriceRulesJSON,
		TokenPriceRule:                   item.TokenPriceRule,
		InputTokens:                      item.InputTokens,
		OutputTokens:                     item.OutputTokens,
		CachedTokens:                     item.CachedTokens,
		CacheWriteTokens:                 item.CacheWriteTokens,
		VideoFormulaTokens:               item.VideoFormulaTokens,
		ImageInputImages:                 item.ImageInputImages,
		ImageMaxOutputImages:             item.ImageMaxOutputImages,
		UsageSource:                      item.UsageSource,
		UsageAvailable:                   item.UsageAvailable,
		ErrorText:                        item.ErrorText,
		ProviderRequestID:                item.ProviderRequestID,
		ImagePricingJSON:                 item.ImagePricingJSON,
		ImageUsageJSON:                   item.ImageUsageJSON,
		Note:                             item.Note,
		Scene:                            item.Scene,
		PriceSelectorJSON:                item.PriceSelectorJSON,
		CurrencyRateMicrocredits:         item.CurrencyRateMicrocredits,
		ResolvedBy:                       item.ResolvedBy,
		ResolutionNote:                   item.ResolutionNote,
		RefundedAt:                       item.RefundedAt,
		CreatedAt:                        item.CreatedAt,
		UpdatedAt:                        item.UpdatedAt,
		SettledAt:                        item.SettledAt,
		BillingCostSnapshot:              billingmodel.BillingCostSnapshot(item.BillingCostSnapshot),
	}
}

func toTopupProductDTOs(rows []billingmodel.TopupProduct) []billingdto.TopupProduct {
	items := make([]billingdto.TopupProduct, len(rows))
	for i := range rows {
		items[i] = billingdto.TopupProduct(rows[i])
	}
	return items
}

func toRedeemBatchDTOs(rows []billingmodel.RedeemBatch) []billingdto.RedeemBatch {
	items := make([]billingdto.RedeemBatch, len(rows))
	for i := range rows {
		items[i] = billingdto.RedeemBatch(rows[i])
	}
	return items
}
