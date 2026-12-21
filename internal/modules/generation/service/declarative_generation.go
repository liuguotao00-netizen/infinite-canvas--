package service

import (
	settingssvc "mfncanvas/internal/modules/settings/service"

	channelsservice "mfncanvas/internal/modules/channels/service"

	"encoding/json"

	"strings"
)

// generationInputFromTaskJSON 从任务 InputJSON 还原 channelsservice.Input，并丢掉 _exec 信封。
func GenerationInputFromTaskJSON(rawJSON, mode string) (channelsservice.Input, error) {
	payload := ParseTaskInputMap(rawJSON)
	delete(payload, taskExecEnvelopeKey)
	encoded, err := json.Marshal(payload)
	if err != nil {
		return channelsservice.Input{}, settingssvc.BadRequest("任务参数无效")
	}
	var input channelsservice.Input
	if err := json.Unmarshal(encoded, &input); err != nil {
		return channelsservice.Input{}, settingssvc.BadRequest("任务参数无效")
	}
	channelsservice.HoistConfigImageParameters(&input, payload)
	if strings.TrimSpace(mode) != "" {
		input.Mode = strings.TrimSpace(mode)
	}
	return input, nil
}
