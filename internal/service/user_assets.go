package service

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

type UserAssetRequest struct {
	ID       string          `json:"id"`
	Kind     string          `json:"kind"`
	Title    string          `json:"title"`
	CoverURL string          `json:"coverUrl"`
	Category string          `json:"category"`
	Tags     []string        `json:"tags"`
	Payload  json.RawMessage `json:"payload"`
}

func ListCurrentUserAssets(actor model.AuthUser, query model.Query) (model.UserAssetList, error) {
	if actor.ID == "" {
		return model.UserAssetList{}, errors.New(MsgLoginRequired)
	}
	items, total, err := repository.ListUserAssets(actor.ID, query)
	if err != nil {
		return model.UserAssetList{}, err
	}
	return model.UserAssetList{Items: items, Total: int(total)}, nil
}

func SaveCurrentUserAsset(actor model.AuthUser, req UserAssetRequest) (*model.UserAsset, error) {
	if actor.ID == "" {
		return nil, errors.New(MsgLoginRequired)
	}
	if err := RequireStorageWritable(actor.ID); err != nil {
		return nil, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	payload := strings.TrimSpace(string(req.Payload))
	if payload == "" {
		payload = "{}"
	}
	// 若客户端误传 JSON 字符串，解开一层
	if len(payload) >= 2 && payload[0] == '"' {
		var unquoted string
		if json.Unmarshal(req.Payload, &unquoted) == nil && strings.TrimSpace(unquoted) != "" {
			payload = unquoted
		}
	}
	item := &model.UserAsset{
		ID: strings.TrimSpace(req.ID), UserID: actor.ID,
		Kind: defaultString(strings.TrimSpace(req.Kind), "file"),
		Title: truncateRunes(strings.TrimSpace(req.Title), 191),
		CoverURL: req.CoverURL, Category: truncateRunes(req.Category, 191),
		Tags: req.Tags, Payload: payload, UpdatedAt: now,
	}
	creating := item.ID == ""
	if creating {
		item.ID = newID("ua")
		item.CreatedAt = now
		if err := admitStructuredAndCounts(actor.ID, int64(len(payload)), 1); err != nil {
			return nil, err
		}
	} else {
		existing, err := repository.GetUserAsset(actor.ID, item.ID)
		if err != nil {
			return nil, err
		}
		item.CreatedAt = existing.CreatedAt
		delta := int64(len(payload)) - int64(len(existing.Payload))
		if delta > 0 {
			if err := admitStructuredAndCounts(actor.ID, delta, 0); err != nil {
				return nil, err
			}
		}
	}
	if err := repository.SaveUserAsset(item); err != nil {
		return nil, err
	}
	InvalidateStorageStatus(actor.ID)
	return item, nil
}

func DeleteCurrentUserAssets(actor model.AuthUser, ids []string) error {
	if actor.ID == "" {
		return errors.New(MsgLoginRequired)
	}
	if err := repository.DeleteUserAssets(actor.ID, ids); err != nil {
		return err
	}
	InvalidateStorageStatus(actor.ID)
	return nil
}

func admitStructuredAndCounts(userID string, extraPayloadBytes, extraAssetCount int64) error {
	return withStorageQuota(func() error {
		policy := requireRuntimePolicy()
		if policy.Resource.AssetCount > 0 && extraAssetCount > 0 {
			count, err := repository.CountUserAssets(userID)
			if err != nil {
				return err
			}
			if count+extraAssetCount > policy.Resource.AssetCount {
				return storageCapacityError{message: "素材数量已达上限", code: "asset_count_exceeded"}
			}
		}
		canvasBytes, err := repository.SumCanvasProjectDataBytes(userID)
		if err != nil {
			return err
		}
		assetBytes, err := repository.SumUserAssetPayloadBytes(userID)
		if err != nil {
			return err
		}
		if canvasBytes+assetBytes+extraPayloadBytes > megabytes(policy.Resource.StructuredDataMB) {
			return storageCapacityError{message: "结构化数据容量不足", code: "structured_data_exceeded"}
		}
		return nil
	})
}

func AdmitCanvasProjectSave(userID string, projectID string, nextDataBytes int64, isNew bool) error {
	return withStorageQuota(func() error {
		if err := RequireStorageWritable(userID); err != nil {
			return err
		}
		policy := requireRuntimePolicy()
		if policy.Resource.CanvasCount > 0 && isNew {
			count, err := repository.CountCanvasProjects(userID)
			if err != nil {
				return err
			}
			if count+1 > policy.Resource.CanvasCount {
				return storageCapacityError{message: "画布项目数量已达上限", code: "canvas_count_exceeded"}
			}
		}
		canvasBytes, err := repository.SumCanvasProjectDataBytes(userID)
		if err != nil {
			return err
		}
		assetBytes, err := repository.SumUserAssetPayloadBytes(userID)
		if err != nil {
			return err
		}
		var oldBytes int64
		if projectID != "" {
			db, err := repository.DB()
			if err != nil {
				return err
			}
			var project model.CanvasProject
			if err := db.Select("project_data").Where("id = ? AND user_id = ?", projectID, userID).First(&project).Error; err == nil {
				oldBytes = int64(len(project.ProjectData))
			}
		}
		delta := nextDataBytes - oldBytes
		if delta < 0 {
			delta = 0
		}
		if canvasBytes+assetBytes+delta > megabytes(policy.Resource.StructuredDataMB) {
			return storageCapacityError{message: "结构化数据容量不足", code: "structured_data_exceeded"}
		}
		return nil
	})
}

func defaultString(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}
