package service

import (
	"strings"

	"mfncanvas/internal/model"
)

var miniMaxModels = [...]string{
	"MiniMax-H3",
	"speech-2.8-hd", "speech-2.8-turbo",
	"speech-2.6-hd", "speech-2.6-turbo",
	"speech-02-hd", "speech-02-turbo",
	"speech-01-hd", "speech-01-turbo",
}

func IsMiniMaxChannel(channel model.ModelChannel) bool {
	for _, key := range channel.Models {
		if IsMiniMaxTTSModelName(key) || strings.EqualFold(strings.TrimSpace(key), miniMaxModels[0]) {
			return true
		}
	}
	return false
}

func IsMiniMaxTTSModelName(modelName string) bool {
	value := strings.ToLower(strings.TrimSpace(modelName))
	for _, item := range miniMaxModels[1:] {
		if value == item {
			return true
		}
	}
	return false
}
