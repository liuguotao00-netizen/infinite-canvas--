package service

import (
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

func channelModelsHaveProtocol(channelID string, match func(string) bool) bool {
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return false
	}
	rows, err := repository.ListChannelModelsByChannelID(channelID)
	if err != nil {
		return false
	}
	for _, row := range rows {
		if match(strings.TrimSpace(row.Protocol)) {
			return true
		}
	}
	return false
}

func IsArkChannel(channel model.ModelChannel) bool {
	return channelModelsHaveProtocol(channel.ID, func(protocol string) bool {
		switch protocol {
		case string(model.ChannelInterfaceVolcengineArkVideo),
			string(model.ChannelInterfaceVolcengineArkAgentPlanVideo),
			string(model.ChannelInterfaceVolcengineArkSeedance25),
			"volcengine-ark-image",
			"volcengine-ark-agent-plan-image":
			return true
		default:
			return false
		}
	})
}

