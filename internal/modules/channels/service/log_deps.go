package service

import (
	"gorm.io/gorm"

	channelsrepository "mfncanvas/internal/modules/channels/repository"
)

// LogPriceTier 是日志成本估算需要的价格档窄投影。
type LogPriceTier struct {
	Enabled                          bool
	PriceConfigured                  bool
	Currency                         string
	UnitPriceMicrocredits            int64
	InputTokenPriceMicrocredits      int64
	OutputTokenPriceMicrocredits     int64
	CachedTokenPriceMicrocredits     int64
	CacheWriteTokenPriceMicrocredits int64
}

// HistoricalSystemChannelNames 返回历史渠道 ID 到名称的映射，供日志展示补全渠道名。
func HistoricalSystemChannelNames(store *gorm.DB) (map[string]string, error) {
	channels, err := channelsrepository.NewStore(store).HistoricalSystemChannelReferences()
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(channels))
	for _, channel := range channels {
		out[channel.ID] = channel.Name
	}
	return out, nil
}

// ChannelPriceTiersForLog 读取指定渠道模型的价格档，供日志成本估算。
func ChannelPriceTiersForLog(store *gorm.DB, channelID, modelKey string) ([]LogPriceTier, error) {
	row, found, err := channelsrepository.NewStore(store).GetChannelModel(channelID, modelKey)
	if err != nil || !found {
		return nil, err
	}
	if err := channelsrepository.NewStore(store).AttachChannelModelPriceTiers(&row); err != nil {
		return nil, err
	}
	currency := row.PriceCurrency
	out := make([]LogPriceTier, 0, len(row.PriceTiers))
	for _, tier := range row.PriceTiers {
		out = append(out, LogPriceTier{
			Enabled: tier.Enabled, PriceConfigured: tier.PriceConfigured, Currency: currency,
			UnitPriceMicrocredits:            tier.UnitPriceMicrocredits,
			InputTokenPriceMicrocredits:      tier.InputTokenPriceMicrocredits,
			OutputTokenPriceMicrocredits:     tier.OutputTokenPriceMicrocredits,
			CachedTokenPriceMicrocredits:     tier.CachedTokenPriceMicrocredits,
			CacheWriteTokenPriceMicrocredits: tier.CacheWriteTokenPriceMicrocredits,
		})
	}
	return out, nil
}
