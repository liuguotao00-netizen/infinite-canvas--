package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"

	"gorm.io/gorm"
)

func generationMediaAssetID(taskID string, index int) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("materialize:%s:%d", taskID, index)))
	return "generation_" + hex.EncodeToString(sum[:])
}

func generationMediaEffectKey(taskID string, index int) string {
	return fmt.Sprintf("materialize:%s:%d", taskID, index)
}

func generationMediaAssetTitle(task *model.Task, kind string, index, count int) string {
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

// registerGenerationAssets 仅媒体恢复时把 media[] 登记进个人库；普通成功由前端物化写入。行已存在则跳过。
func registerGenerationAssets(task *model.Task, result map[string]any) error {
	if task == nil || strings.TrimSpace(task.UserID) == "" {
		return errors.New("生成素材登记缺少用户")
	}
	if task.Type == "canvas_text" || generationResultMode(task, result) == "text" {
		return nil
	}
	rawMedia, _ := result["media"].([]any)
	if len(rawMedia) == 0 {
		return nil
	}
	mediaCount := 0
	for _, entry := range rawMedia {
		item, _ := entry.(map[string]any)
		if item == nil {
			continue
		}
		kind := strings.TrimSpace(taskResultString(item, "mediaType"))
		if kind == "image" || kind == "video" || kind == "audio" {
			mediaCount++
		}
	}
	for index, entry := range rawMedia {
		item, _ := entry.(map[string]any)
		if item == nil {
			continue
		}
		kind := strings.TrimSpace(taskResultString(item, "mediaType"))
		if kind != "image" && kind != "video" && kind != "audio" {
			continue
		}
		storageKey := taskResultString(item, "storageKey")
		dataURL := firstNonEmpty(taskResultString(item, "dataUrl"), taskResultString(item, "url"))
		resourceID := firstNonEmpty(ParseResourceID(storageKey), ParseResourceID(dataURL))
		if resourceID == "" {
			return errors.New("生成素材缺少 resource 引用")
		}
		resource, err := GetReadyResource(task.UserID, resourceID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errors.New("作品文件尚未保存完成")
			}
			return err
		}
		effectKey := generationMediaEffectKey(task.ID, index)
		assetID := generationMediaAssetID(task.ID, index)
		if existing, err := repository.GetAsset(task.UserID, assetID); err == nil && existing != nil {
			continue
		} else if err != nil && !errors.Is(err, repository.ErrAssetNotFound) {
			return err
		}
		url := ResourceFileURL(resource.ID)
		data := map[string]any{
			"storageKey": ResourceStorageKey(resource.ID),
			"mimeType":   resource.MimeType,
			"bytes":      resource.Size,
			"width":      resource.Width,
			"height":     resource.Height,
			"durationMs": resource.DurationMs,
		}
		if kind == "image" {
			data["dataUrl"] = url
		} else {
			data["url"] = url
		}
		now := time.Now().UTC().Format(time.RFC3339Nano)
		title := generationMediaAssetTitle(task, kind, index, mediaCount)
		payload := map[string]any{
			"id":        assetID,
			"kind":      kind,
			"category":  "material",
			"status":    model.AssetStatusConfirmed,
			"source":    "生成任务",
			"title":     title,
			"coverUrl":  url,
			"tags":      []string{"生成"},
			"createdAt": now,
			"updatedAt": now,
			"data":      data,
			"metadata": map[string]any{
				"source":              "generation-task",
				"generationEffectKey": effectKey,
				"taskId":              task.ID,
				"outputIndex":         index,
			},
		}
		if generation := generationAssetMetadata(task); len(generation) > 0 {
			payload["generation"] = generation
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		if utf8.RuneCountInString(assetID) > model.AssetIDMaxLength {
			return errors.New("素材 ID 不能超过 80 个字符")
		}
		if err := admitStructuredAndCounts(task.UserID, int64(len(raw)), 1); err != nil {
			return err
		}
		row := model.Asset{
			ID: assetID, UserID: task.UserID, Kind: kind, Category: "material",
			Status: model.AssetStatusConfirmed, Title: title, CoverURL: url,
			Tags: []string{"生成"}, Payload: string(raw), CreatedAt: now, UpdatedAt: now,
		}
		if err := repository.SaveAssetRow(&row); err != nil {
			return err
		}
		InvalidateStorageStatus(task.UserID)
	}
	return nil
}

func generationAssetMetadata(task *model.Task) map[string]any {
	if task == nil {
		return nil
	}
	input := parseTaskInputMap(task.InputJSON)
	config, _ := input["config"].(map[string]any)
	exec := parseTaskExecEnvelope(task.InputJSON)
	pick := func(keys ...string) string {
		for _, key := range keys {
			if config != nil {
				if value := taskResultString(config, key); value != "" {
					return value
				}
			}
			if value := taskResultString(input, key); value != "" {
				return value
			}
		}
		return ""
	}
	generation := map[string]any{}
	setString := func(key, value string) {
		if text := strings.TrimSpace(value); text != "" {
			generation[key] = text
		}
	}
	setBool := func(key, value string) {
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "true", "1":
			generation[key] = true
		case "false", "0":
			generation[key] = false
		}
	}
	setString("model", firstNonEmpty(task.Model, pick("model", "videoModel", "imageModel"), exec.ModelKey))
	setString("apiMode", pick("apiMode"))
	setString("size", firstNonEmpty(pick("size"), exec.Size))
	setString("quality", pick("quality"))
	setString("imageResolution", pick("imageResolution"))
	setString("vquality", pick("vquality"))
	setString("videoSeconds", firstNonEmpty(pick("videoSeconds"), exec.VideoSeconds))
	setBool("generateAudio", pick("videoGenerateAudio", "generateAudio"))
	setBool("watermark", pick("videoWatermark", "watermark"))
	if count := pick("count"); count != "" {
		if n, ok := taskJSONInt(count); ok && n >= 1 {
			generation["count"] = n
		}
	}
	if task.StartedAt != nil && task.CompletedAt != nil && !task.CompletedAt.Before(*task.StartedAt) {
		if duration := task.CompletedAt.Sub(*task.StartedAt).Milliseconds(); duration > 0 {
			generation["durationMs"] = duration
		}
	} else if !task.CreatedAt.IsZero() && !task.UpdatedAt.IsZero() && task.UpdatedAt.After(task.CreatedAt) {
		if duration := task.UpdatedAt.Sub(task.CreatedAt).Milliseconds(); duration > 0 {
			generation["durationMs"] = duration
		}
	}
	return generation
}
