package application

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	settingssvc "mfncanvas/internal/modules/settings/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	usersrepository "mfncanvas/internal/modules/users/repository"
	userssvc "mfncanvas/internal/modules/users/service"
	kernel "mfncanvas/internal/platform/kernel"
)

// UpsertCurrentAssetJSON 创建或更新当前用户素材，并在同一仓储事务前校验配额。
func (svc Service) UpsertCurrentAssetJSON(actor usersdto.AuthUser, id string, raw json.RawMessage) (*usersdto.Asset, error) {
	store := svc.store
	if actor.ID == "" {
		return nil, errors.New(kernel.MsgLoginRequired)
	}
	if svc.deps.RequireStorageWritable != nil {
		if err := svc.deps.RequireStorageWritable(actor.ID); err != nil {
			return nil, err
		}
	}
	if id != "" {
		var identity struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(raw, &identity) != nil || (strings.TrimSpace(identity.ID) != "" && strings.TrimSpace(identity.ID) != id) {
			return nil, errors.New("素材 ID 与请求路径不一致")
		}
		if strings.TrimSpace(identity.ID) == "" {
			var payload map[string]any
			if json.Unmarshal(raw, &payload) == nil && payload != nil {
				payload["id"] = id
				if encoded, err := json.Marshal(payload); err == nil {
					raw = encoded
				}
			}
		}
	}
	item, err := UserAssetFromJSON(actor.ID, raw)
	if err != nil {
		return nil, err
	}
	if item.FolderID != "" {
		if _, err := usersrepository.NewStore(store).AssetFolderForUser(actor.ID, item.FolderID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, errors.New("素材分类不存在")
			}
			return nil, err
		}
	}
	existing, existingErr := usersrepository.NewStore(store).GetAsset(actor.ID, item.ID)
	creating := errors.Is(existingErr, usersrepository.ErrAssetNotFound)
	if existingErr != nil && !creating {
		return nil, existingErr
	}
	if creating {
		item.CreatedAt = kernel.DefaultString(item.CreatedAt, time.Now().UTC().Format(time.RFC3339Nano))
		if err := svc.admitStructuredAndCounts(store, actor.ID, int64(len(item.Payload)), 1); err != nil {
			return nil, err
		}
	} else {
		item.CreatedAt = existing.CreatedAt
		delta := int64(len(item.Payload)) - int64(len(existing.Payload))
		if delta > 0 {
			if err := svc.admitStructuredAndCounts(store, actor.ID, delta, 0); err != nil {
				return nil, err
			}
		}
	}
	if err := usersrepository.NewStore(store).SaveAssetRow(&item); err != nil {
		return nil, err
	}
	if svc.deps.Storage != nil {
		svc.deps.Storage.Invalidate(actor.ID)
	}
	return &item, nil
}

// DeleteCurrentAssets 删除当前用户指定素材并失效容量缓存。
func (svc Service) DeleteCurrentAssets(actor usersdto.AuthUser, ids []string) error {
	store := svc.store
	if actor.ID == "" {
		return errors.New(kernel.MsgLoginRequired)
	}
	ids = userssvc.UniqueNonemptyStrings(ids)
	if len(ids) == 0 || len(ids) > 1000 {
		return errors.New("每次删除须提供 1–1000 个素材 ID")
	}
	if err := usersrepository.NewStore(store).DeleteAssets(actor.ID, ids); err != nil {
		return err
	}
	if svc.deps.Storage != nil {
		svc.deps.Storage.Invalidate(actor.ID)
	}
	return nil
}

// CleanupExpiredArchivedAssets 清理超过回收站保留期的归档素材；策略读取失败显式返回错误。
func (svc Service) CleanupExpiredArchivedAssets(store *gorm.DB) error {
	if svc.deps.RuntimePolicy == nil {
		return errors.New("运行时策略读取能力未配置")
	}
	policy, err := svc.deps.RuntimePolicy(store)
	if err != nil {
		return err
	}
	days := policy.RecycleBinRetentionDays
	if days <= 0 {
		return nil
	}
	cutoff := time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour).Format(time.RFC3339Nano)
	expired, err := usersrepository.NewStore(store).FindExpiredArchivedAssets(cutoff, 100)
	if err != nil {
		return err
	}
	for _, asset := range expired {
		if err := usersrepository.NewStore(store).DeleteAssets(asset.UserID, []string{asset.ID}); err != nil {
			return err
		}
		if svc.deps.Storage != nil {
			svc.deps.Storage.Invalidate(asset.UserID)
		}
	}
	return nil
}

// SaveGenerationAsset 幂等写入生成结果素材并复用结构化容量准入。
func (svc Service) SaveGenerationAsset(tx *gorm.DB, userID, assetID, kind, title, url string, payload map[string]any) error {
	if existing, err := usersrepository.NewStore(tx).GetAsset(userID, assetID); err == nil && existing != nil {
		return nil
	} else if err != nil && !errors.Is(err, usersrepository.ErrAssetNotFound) {
		return err
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if err := svc.AdmitStructuredAndCounts(tx, userID, int64(len(raw)), 1); err != nil {
		return err
	}
	createdAt, _ := payload["createdAt"].(string)
	updatedAt, _ := payload["updatedAt"].(string)
	row := usersdto.Asset{
		ID: assetID, UserID: userID, Kind: kind, Category: "material", Status: usersdto.AssetStatusConfirmed,
		Title: title, CoverURL: url, Tags: []string{"生成"}, Payload: string(raw),
		CreatedAt: createdAt, UpdatedAt: updatedAt,
	}
	if err := usersrepository.NewStore(tx).SaveAssetRow(&row); err != nil {
		return err
	}
	if svc.deps.Storage != nil {
		svc.deps.Storage.Invalidate(userID)
	}
	return nil
}

// AdmitStructuredAndCounts 校验结构化数据容量与素材数量配额。
func (svc Service) AdmitStructuredAndCounts(store *gorm.DB, userID string, extraPayloadBytes, extraAssetCount int64) error {
	return svc.admitStructuredAndCounts(store, userID, extraPayloadBytes, extraAssetCount)
}

func (svc Service) admitStructuredAndCounts(store *gorm.DB, userID string, extraPayloadBytes, extraAssetCount int64) error {
	if svc.deps.Storage == nil {
		return errors.New("存储运行时尚未初始化")
	}
	return svc.deps.Storage.WithQuota(userID, func() error {
		if svc.deps.RuntimePolicy == nil {
			return errors.New("运行时策略读取能力未配置")
		}
		policy, err := svc.deps.RuntimePolicy(store)
		if err != nil {
			return err
		}
		if policy.AssetCount > 0 && extraAssetCount > 0 {
			count, err := usersrepository.NewStore(store).CountAssets(userID)
			if err != nil {
				return err
			}
			if count+extraAssetCount > policy.AssetCount {
				return kernel.NewBusinessError(kernel.ReasonAssetCountExceeded, "素材数量已达上限")
			}
		}
		var canvasBytes int64
		if svc.deps.CanvasBytes != nil {
			var err error
			canvasBytes, err = svc.deps.CanvasBytes(store, nil, userID)
			if err != nil {
				return err
			}
		}
		assetBytes, err := usersrepository.NewStore(store).SumAssetPayloadBytes(userID)
		if err != nil {
			return err
		}
		if canvasBytes+assetBytes+extraPayloadBytes > settingssvc.Megabytes(policy.StructuredDataMB) {
			return kernel.NewBusinessError(kernel.ReasonStructuredDataExceeded, "结构化数据容量不足")
		}
		return nil
	})
}
