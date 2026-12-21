package service

import (
	generationdto "mfncanvas/internal/modules/generation/dto"

	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

func GenerationMediaAssetID(taskID string, index int) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("materialize:%s:%d", taskID, index)))
	return "generation_" + hex.EncodeToString(sum[:])
}

func GenerationMediaEffectKey(taskID string, index int) string {
	return fmt.Sprintf("materialize:%s:%d", taskID, index)
}

func GenerationMediaAssetTitle(task *generationdto.Task, kind string, index, count int) string {
	title := ""
	if task != nil {
		title = strings.Join(strings.Fields(task.Prompt), " ")
		if runes := []rune(title); len(runes) > 48 {
			title = string(runes[:48]) + "…"
		}
	}
	if title == "" {
		label := map[string]string{"image": "生成图片", "video": "生成视频", "audio": "生成音频"}[kind]
		if label == "" {
			label = "生成素材"
		}
		if task != nil && task.ID != "" {
			title = label + " · " + task.ID[:min(len(task.ID), 8)]
		} else {
			title = label
		}
	}
	if count > 1 {
		title += fmt.Sprintf(" · %d", index+1)
	}
	return title
}
