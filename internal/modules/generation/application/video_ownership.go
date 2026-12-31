package application

import (
	"gorm.io/gorm"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
)

// UserOwnsVideoTask 供 AI 视频内容代理在转发上游前校验任务归属，防止跨用户借用渠道凭据下载他人视频。
func (svc Service) UserOwnsVideoTask(userID, id string) (bool, error) {
	return generationrepository.NewStore(svc.store).UserOwnsVideoTask(userID, id)
}

// ResolveOwnedVideoTaskTarget 校验视频任务归属并返回代理转发所需的权威渠道/单 Key/模型与上游任务号，
// 确保多 Key 池下视频内容代理按原任务选定的同一把 Key 向供应商拉流。
func (svc Service) ResolveOwnedVideoTaskTarget(userID, id string) (generationdto.VideoProxyTarget, bool, error) {
	return generationrepository.NewStore(svc.store).ResolveOwnedVideoTaskTarget(userID, id)
}

// CountActiveTasksUsingChannelKey 统计绑定指定渠道 API Key 的在途任务（queued/running）数量，
// 供 bootstrap 注入 channels 删 Key 409 占用守卫。
func CountActiveTasksUsingChannelKey(store *gorm.DB, keyID string) (int64, error) {
	return generationrepository.CountActiveTasksUsingChannelKey(store, keyID)
}
