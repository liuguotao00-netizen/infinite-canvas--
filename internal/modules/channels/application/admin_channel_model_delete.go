package application

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/kernel"
)

// DeleteAdminChannelModels 删除渠道模型；仍被前台模型线路或进行中任务占用时拒绝且不删除任何项。
func (svc Service) DeleteAdminChannelModels(actor Actor, channelID string, ids []string, taskUsage func(tx *gorm.DB, ids []string) (int64, error)) (int64, error) {
	store := svc.store
	if err := requireAdminChannelActor(actor); err != nil {
		return 0, err
	}
	channelID = strings.TrimSpace(channelID)
	if _, err := adminSystemChannel(store, channelID); err != nil {
		return 0, err
	}
	modelIDs, err := channelsrepository.NormalizeAdminChannelModelDeleteIDs(ids)
	if err != nil {
		if err.Error() == "empty selection" {
			return 0, kernel.BadRequest("请至少选择一个要删除的渠道模型")
		}
		if err.Error() == "too many ids" {
			return 0, kernel.BadRequest("单次最多删除 100 个渠道模型")
		}
		return 0, kernel.BadRequest(err.Error())
	}
	var deleted int64
	err = svc.mutateCatalog(actor, "channel_model.delete", "channel_model", channelID, "删除渠道模型", map[string]any{"ids": modelIDs}, func(tx *gorm.DB) error {
		var err error
		if deleted, err = channelsrepository.NewStore(tx).DeleteChannelModels(taskUsage, channelID, modelIDs, time.Now()); err != nil {
			return err
		}
		return channelssvc.RefreshChannelModelsCache(tx, channelID)
	})
	if conflictErr := channelModelInUseConflictError(err, "所选渠道模型中存在"); conflictErr != nil {
		return 0, conflictErr
	}
	if errors.Is(err, channelsrepository.ErrChannelModelInUse) {
		return 0, kernel.NewBusinessError(kernel.ReasonConflict, "所选渠道模型中有模型仍被前台模型供应线路或进行中任务使用，本次未删除任何模型")
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, kernel.BadRequest("所选渠道模型中存在已删除或不属于当前渠道的记录，请刷新后重试")
	}
	return deleted, err
}
