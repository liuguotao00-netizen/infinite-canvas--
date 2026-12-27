package application

import generationrepository "mfncanvas/internal/modules/generation/repository"

// UserOwnsVideoTask 供 AI 视频内容代理在转发上游前校验任务归属，防止跨用户借用渠道凭据下载他人视频。
func (svc Service) UserOwnsVideoTask(userID, id string) (bool, error) {
	return generationrepository.NewStore(svc.store).UserOwnsVideoTask(userID, id)
}
