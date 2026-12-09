package repository

import (
	"mfncanvas/model"
)

func CountUserTasks(userID string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var image, audio, video int64
	if err := db.Model(&model.CanvasImageTask{}).Where("user_id = ?", userID).Count(&image).Error; err != nil {
		return 0, err
	}
	if err := db.Model(&model.CanvasAudioTask{}).Where("user_id = ?", userID).Count(&audio).Error; err != nil {
		return 0, err
	}
	if err := db.Model(&model.VideoTask{}).Where("user_id = ?", userID).Count(&video).Error; err != nil {
		return 0, err
	}
	return image + audio + video, nil
}

func SumUserTaskBytes(userID string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var total int64
	add := func(query any, args ...any) error {
		var part int64
		if err := db.Raw(query.(string), args...).Scan(&part).Error; err != nil {
			return err
		}
		total += part
		return nil
	}
	if err := add(`SELECT COALESCE(SUM(
		LENGTH(COALESCE(prompt,''))+LENGTH(COALESCE(request_body,''))+LENGTH(COALESCE(response_body,''))+
		LENGTH(COALESCE(error,''))+LENGTH(COALESCE(error_detail,''))+LENGTH(COALESCE(image_url,''))+
		LENGTH(COALESCE(workflow_ref,''))+COALESCE(bytes,0)
	),0) FROM canvas_image_tasks WHERE user_id = ?`, userID); err != nil {
		return 0, err
	}
	if err := add(`SELECT COALESCE(SUM(
		LENGTH(COALESCE(prompt,''))+LENGTH(COALESCE(request_body,''))+LENGTH(COALESCE(response_body,''))+
		LENGTH(COALESCE(error,''))+LENGTH(COALESCE(error_detail,''))+LENGTH(COALESCE(audio_url,''))+
		LENGTH(COALESCE(workflow_ref,''))+COALESCE(bytes,0)
	),0) FROM canvas_audio_tasks WHERE user_id = ?`, userID); err != nil {
		return 0, err
	}
	if err := add(`SELECT COALESCE(SUM(
		LENGTH(COALESCE(request_body,''))+LENGTH(COALESCE(response_body,''))+LENGTH(COALESCE(last_response,''))+
		LENGTH(COALESCE(parameter_translation_snapshot,''))+LENGTH(COALESCE(error,''))+LENGTH(COALESCE(error_detail,''))+
		LENGTH(COALESCE(video_url,''))+LENGTH(COALESCE(workflow_ref,''))
	),0) FROM video_tasks WHERE user_id = ?`, userID); err != nil {
		return 0, err
	}
	if err := add(`SELECT COALESCE(SUM(LENGTH(COALESCE(payload_json,''))),0) FROM image_generation_logs WHERE user_id = ? AND (deleted_at = '' OR deleted_at IS NULL)`, userID); err != nil {
		return 0, err
	}
	if err := add(`SELECT COALESCE(SUM(LENGTH(COALESCE(payload_json,''))),0) FROM video_generation_logs WHERE user_id = ? AND (deleted_at = '' OR deleted_at IS NULL)`, userID); err != nil {
		return 0, err
	}
	if err := add(`SELECT COALESCE(SUM(
		LENGTH(COALESCE(request_body,''))+LENGTH(COALESCE(response_body,''))+LENGTH(COALESCE(error,''))
	),0) FROM ai_call_logs WHERE user_id = ?`, userID); err != nil {
		return 0, err
	}
	return total, nil
}
