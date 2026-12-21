package service

import (
	"strings"
)

// miniMaxModels 返回 MiniMax 已知模型名；首项为混合模型标识，其余为语音模型。
func MiniMaxModels() []string {
	return []string{
		"MiniMax-H3",
		"speech-2.8-hd", "speech-2.8-turbo",
		"speech-2.6-hd", "speech-2.6-turbo",
		"speech-02-hd", "speech-02-turbo",
		"speech-01-hd", "speech-01-turbo",
	}
}

func IsMiniMaxTTSModelName(modelName string) bool {
	value := strings.ToLower(strings.TrimSpace(modelName))
	for _, item := range MiniMaxModels()[1:] {
		if value == item {
			return true
		}
	}
	return false
}
