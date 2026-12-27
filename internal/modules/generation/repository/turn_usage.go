package repository

import (
	"strings"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
)

// TurnMediaUsage 统计同一账号同一 Agent 轮次已创建的收费媒体生成任务数与规范视频秒数。
// 仅计媒体生成任务，cloud_agent 文本/视频分析模型步不计入生成任务数或视频生成秒数。
func (store *Store) TurnMediaUsage(userID, agentTurnID string) (tasks int, videoSeconds int, err error) {
	userID = strings.TrimSpace(userID)
	agentTurnID = strings.TrimSpace(agentTurnID)
	if userID == "" || agentTurnID == "" {
		return 0, 0, nil
	}
	var row struct {
		Tasks        int64
		VideoSeconds int64
	}
	err = store.DB().Model(&generationmodel.Task{}).
		Select("COUNT(*) AS tasks, COALESCE(SUM(video_seconds),0) AS video_seconds").
		Where("user_id = ? AND agent_turn_id = ? AND execution_kind <> ? AND type IN ?",
			userID, agentTurnID, generationdto.ExecutionKindAgentDraft, []string{"canvas_image", "canvas_video", "canvas_audio", "video"}).
		Scan(&row).Error
	if err != nil {
		return 0, 0, err
	}
	return int(row.Tasks), int(row.VideoSeconds), nil
}

// AttachTaskTrustedTurn 在建单事务内将受信 Agent 轮次号与规范视频秒数回写到指定用户任务。
func (store *Store) AttachTaskTrustedTurn(userID, taskID, turnID string, videoSeconds int) error {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return nil
	}
	updates := map[string]any{}
	if turnID != "" {
		updates["agent_turn_id"] = turnID
	}
	if videoSeconds > 0 {
		updates["video_seconds"] = videoSeconds
	}
	if len(updates) == 0 {
		return nil
	}
	return store.DB().Model(&generationmodel.Task{}).
		Where("id = ? AND user_id = ?", taskID, strings.TrimSpace(userID)).
		Updates(updates).Error
}
