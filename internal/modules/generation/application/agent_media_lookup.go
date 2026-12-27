package application

import (
	"context"
	"errors"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
)

// AgentMediaTaskID 只定位当前用户、项目和节点的同一尝试，拒绝缺失或歧义，不创建或重新提交任务。
func (svc Service) AgentMediaTaskID(ctx context.Context, userID, projectID, nodeID, attemptID string) (string, error) {
	if userID == "" || projectID == "" || nodeID == "" || attemptID == "" {
		return "", errors.New("缺少媒体任务归属")
	}
	tasks, err := generationrepository.NewStore(svc.store).FindVisibleTasksByClientTaskID(ctx, userID, attemptID, 2)
	if err != nil {
		return "", err
	}
	if len(tasks) != 1 {
		return "", errors.New("生成任务尚未绑定或归属不唯一，请核对后再操作")
	}
	exec := generationsvc.ParseTaskExecEnvelope(tasks[0].InputJSON)
	if exec.Source != "agent" || exec.SourceID != projectID || exec.NodeID != nodeID {
		return "", errors.New("任务归属不匹配")
	}
	return tasks[0].ID, nil
}
