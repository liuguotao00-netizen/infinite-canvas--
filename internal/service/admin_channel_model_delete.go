package service

import (
	"errors"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"

	"gorm.io/gorm"
)

func DeleteAdminChannelModels(actor model.AuthUser, channelID string, ids []string) (int64, error) {
	if actor.Role != model.UserRoleAdmin {
		return 0, ForbiddenError("需要管理员权限")
	}
	channelID = strings.TrimSpace(channelID)
	if _, err := adminSystemChannel(channelID); err != nil {
		return 0, err
	}
	modelIDs, err := repository.NormalizeAdminChannelModelDeleteIDs(ids)
	if err != nil {
		if err.Error() == "empty selection" {
			return 0, BadAuthRequest("请至少选择一个要删除的渠道模型")
		}
		if err.Error() == "too many ids" {
			return 0, BadAuthRequest("单次最多删除 100 个渠道模型")
		}
		return 0, BadAuthRequest(err.Error())
	}
	deleted, err := repository.DeleteChannelModels(channelID, modelIDs, time.Now())
	if errors.Is(err, repository.ErrChannelModelInUse) {
		return 0, BadAuthRequest("所选渠道模型中有模型仍被前台模型供应线路或进行中任务使用，本次未删除任何模型")
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, BadAuthRequest("所选渠道模型中存在已删除或不属于当前渠道的记录，请刷新后重试")
	}
	if err == nil {
		_ = refreshChannelModelsCache(channelID)
	}
	return deleted, err
}
