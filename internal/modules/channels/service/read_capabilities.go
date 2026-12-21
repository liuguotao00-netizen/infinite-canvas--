package service

import (
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"

	"gorm.io/gorm"
)

func GetModelChannel(store *gorm.DB, id string) (channelsdto.ModelChannel, bool, error) {
	return channelsrepository.NewStore(store).GetModelChannel(id)
}

func GetChannelModel(store *gorm.DB, channelID, modelKey string) (channelsdto.ChannelModel, bool, error) {
	return channelsrepository.NewStore(store).GetChannelModel(channelID, modelKey)
}

func GetChannelModelByID(store *gorm.DB, id string) (channelsdto.ChannelModel, bool, error) {
	return channelsrepository.NewStore(store).GetChannelModelByID(id)
}

func AttachChannelModelPriceTiers(store *gorm.DB, item *channelsdto.ChannelModel) error {
	return channelsrepository.NewStore(store).AttachChannelModelPriceTiers(item)
}
