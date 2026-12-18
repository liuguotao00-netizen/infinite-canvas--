package service

import (
	"errors"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

const maxLogicalModelTokenPriceMicrocredits = int64(1_000_000) * model.CreditScale

func newLogicalID() (string, error) {
	return uuid.NewString(), nil
}

func getChannelModelForLogicalRoute(id string) (*model.ChannelModel, error) {
	row, found, err := repository.GetChannelModelByID(id)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, gorm.ErrRecordNotFound
	}
	if err := repository.AttachChannelModelPriceTiers(&row); err != nil {
		return nil, err
	}
	return &row, nil
}

func loadAdminSystemChannelChecked(channelID string) (model.ModelChannel, error) {
	return loadAdminSystemChannel(channelID)
}

func normalizedChannelModelCapability(channelModel *model.ChannelModel) (*generation.ModelCapabilityConfig, error) {
	if channelModel == nil {
		return nil, errors.New("渠道模型为空")
	}
	return resolveStoredChannelModelCapability(*channelModel)
}

func validateTokenPrices(capability string, inputPrice, outputPrice, cachedPrice, cacheWritePrice int64) error {
	if inputPrice < 0 || outputPrice < 0 || cachedPrice < 0 || cacheWritePrice < 0 {
		return BadAuthRequest("模型积分价格不能小于 0")
	}
	if capability == "video" && (inputPrice != 0 || cachedPrice != 0 || cacheWritePrice != 0) {
		return BadAuthRequest("视频 Token 仅按视频用量计费，输入和缓存 Token 价格必须为 0")
	}
	if inputPrice > maxLogicalModelTokenPriceMicrocredits || outputPrice > maxLogicalModelTokenPriceMicrocredits || cachedPrice > maxLogicalModelTokenPriceMicrocredits || cacheWritePrice > maxLogicalModelTokenPriceMicrocredits {
		return BadAuthRequest("Token 每百万用量价格不能超过 1,000,000 积分")
	}
	return nil
}
