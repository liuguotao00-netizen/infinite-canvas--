package service

import (
	channelsdto "mfncanvas/internal/modules/channels/dto"

	channelsrepository "mfncanvas/internal/modules/channels/repository"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func NewLogicalID() (string, error) {
	return uuid.NewString(), nil
}

func GetChannelModelForLogicalRoute(store *gorm.DB, id string) (*channelsdto.ChannelModel, error) {
	row, found, err := channelsrepository.NewStore(store).GetChannelModelByID(id)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, gorm.ErrRecordNotFound
	}
	if err := channelsrepository.NewStore(store).AttachChannelModelPriceTiers(&row); err != nil {
		return nil, err
	}
	return &row, nil
}
