package service

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"

	"gorm.io/gorm"
)

const userAssetPageSizeCap = 120

type CreateUserAssetFolderRequest struct {
	Name string `json:"name"`
}

type UpdateUserAssetFolderRequest struct {
	Name string `json:"name"`
}

type MoveUserAssetsRequest struct {
	AssetIDs []string `json:"assetIds"`
	FolderID string   `json:"folderId"`
}

func CurrentAssetsPage(actor model.AuthUser, page, pageSize int, filter model.AssetPageFilter) (model.AssetPage, error) {
	if actor.ID == "" {
		return model.AssetPage{}, errors.New(MsgLoginRequired)
	}
	page, pageSize = normalizeAssetPage(page, pageSize)
	items, total, err := repository.AssetsPage(actor.ID, page, pageSize, filter)
	if err != nil {
		return model.AssetPage{}, err
	}
	rawAssets := make([]json.RawMessage, 0, len(items))
	for _, asset := range items {
		payload := clientAssetListPayload(asset)
		if len(payload) == 0 {
			continue
		}
		rawAssets = append(rawAssets, payload)
	}
	kindRows, categoryRows, folderRows, err := repository.AssetFacets(actor.ID, filter.Status)
	if err != nil {
		return model.AssetPage{}, err
	}
	return model.AssetPage{
		Assets: rawAssets, KindCounts: assetFacetMap(kindRows), CategoryCounts: assetFacetMap(categoryRows), FolderCounts: assetFacetMap(folderRows),
		Page: page, PageSize: pageSize, Total: total, HasMore: int64(page*pageSize) < total,
	}, nil
}

func CurrentAssetsByIDs(actor model.AuthUser, ids []string) ([]json.RawMessage, error) {
	if actor.ID == "" {
		return nil, errors.New(MsgLoginRequired)
	}
	ids = uniqueNonemptyStrings(ids)
	if len(ids) == 0 {
		return nil, errors.New("请选择素材")
	}
	if len(ids) > 100 {
		return nil, errors.New("一次最多查询 100 个素材")
	}
	out := make([]json.RawMessage, 0, len(ids))
	for _, id := range ids {
		item, err := repository.GetAsset(actor.ID, id)
		if err != nil {
			continue
		}
		if payload := clientAssetPayload(*item); len(payload) > 0 {
			out = append(out, payload)
		}
	}
	return out, nil
}

func UpsertCurrentAssetJSON(actor model.AuthUser, id string, raw json.RawMessage) (*model.Asset, error) {
	if actor.ID == "" {
		return nil, errors.New(MsgLoginRequired)
	}
	if err := RequireStorageWritable(actor.ID); err != nil {
		return nil, err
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
	item, err := userAssetFromJSON(actor.ID, raw)
	if err != nil {
		return nil, err
	}
	if item.FolderID != "" {
		if _, err := repository.AssetFolderForUser(actor.ID, item.FolderID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, errors.New("素材分类不存在")
			}
			return nil, err
		}
	}
	existing, existingErr := repository.GetAsset(actor.ID, item.ID)
	creating := errors.Is(existingErr, repository.ErrAssetNotFound)
	if existingErr != nil && !creating {
		return nil, existingErr
	}
	if creating {
		item.CreatedAt = defaultString(item.CreatedAt, time.Now().UTC().Format(time.RFC3339Nano))
		if err := admitStructuredAndCounts(actor.ID, int64(len(item.Payload)), 1); err != nil {
			return nil, err
		}
	} else {
		item.CreatedAt = existing.CreatedAt
		delta := int64(len(item.Payload)) - int64(len(existing.Payload))
		if delta > 0 {
			if err := admitStructuredAndCounts(actor.ID, delta, 0); err != nil {
				return nil, err
			}
		}
	}
	if err := repository.SaveAssetRow(&item); err != nil {
		return nil, err
	}
	InvalidateStorageStatus(actor.ID)
	return &item, nil
}

func DeleteCurrentAssets(actor model.AuthUser, ids []string) error {
	if actor.ID == "" {
		return errors.New(MsgLoginRequired)
	}
	ids = uniqueNonemptyStrings(ids)
	if len(ids) == 0 || len(ids) > 1000 {
		return errors.New("每次删除须提供 1–1000 个素材 ID")
	}
	if err := repository.DeleteAssets(actor.ID, ids); err != nil {
		return err
	}
	InvalidateStorageStatus(actor.ID)
	return nil
}

func CurrentAssetFolders(actor model.AuthUser) ([]model.AssetFolder, error) {
	if actor.ID == "" {
		return nil, errors.New(MsgLoginRequired)
	}
	return repository.AssetFolders(actor.ID)
}

func CreateCurrentAssetFolder(actor model.AuthUser, req CreateUserAssetFolderRequest) (model.AssetFolder, error) {
	if actor.ID == "" {
		return model.AssetFolder{}, errors.New(MsgLoginRequired)
	}
	name, nameKey, err := normalizeAssetFolderName(req.Name)
	if err != nil {
		return model.AssetFolder{}, err
	}
	exists, err := repository.AssetFolderNameExists(actor.ID, nameKey, "")
	if err != nil {
		return model.AssetFolder{}, err
	}
	if exists {
		return model.AssetFolder{}, errors.New("已存在同名素材分类")
	}
	position, err := repository.NextAssetFolderPosition(actor.ID)
	if err != nil {
		return model.AssetFolder{}, err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	folder := model.AssetFolder{ID: newID("af"), UserID: actor.ID, Name: name, NameKey: nameKey, Position: position, CreatedAt: now, UpdatedAt: now}
	if err := repository.CreateAssetFolder(&folder); err != nil {
		return model.AssetFolder{}, err
	}
	return folder, nil
}

func UpdateCurrentAssetFolder(actor model.AuthUser, folderID string, req UpdateUserAssetFolderRequest) (model.AssetFolder, error) {
	if actor.ID == "" {
		return model.AssetFolder{}, errors.New(MsgLoginRequired)
	}
	folder, err := repository.AssetFolderForUser(actor.ID, strings.TrimSpace(folderID))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return model.AssetFolder{}, errors.New("素材分类不存在")
		}
		return model.AssetFolder{}, err
	}
	name, nameKey, err := normalizeAssetFolderName(req.Name)
	if err != nil {
		return model.AssetFolder{}, err
	}
	exists, err := repository.AssetFolderNameExists(actor.ID, nameKey, folder.ID)
	if err != nil {
		return model.AssetFolder{}, err
	}
	if exists {
		return model.AssetFolder{}, errors.New("已存在同名素材分类")
	}
	folder.Name = name
	folder.NameKey = nameKey
	folder.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if err := repository.UpdateAssetFolder(folder); err != nil {
		return model.AssetFolder{}, err
	}
	return *folder, nil
}

func DeleteCurrentAssetFolder(actor model.AuthUser, folderID string) error {
	if actor.ID == "" {
		return errors.New(MsgLoginRequired)
	}
	err := repository.DeleteAssetFolder(actor.ID, strings.TrimSpace(folderID))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return errors.New("素材分类不存在")
	}
	return err
}

func MoveCurrentAssetsToFolder(actor model.AuthUser, req MoveUserAssetsRequest) error {
	if actor.ID == "" {
		return errors.New(MsgLoginRequired)
	}
	ids := uniqueNonemptyStrings(req.AssetIDs)
	if len(ids) == 0 {
		return errors.New("请选择要移动的素材")
	}
	if len(ids) > 200 {
		return errors.New("一次最多移动 200 个素材")
	}
	folderID := strings.TrimSpace(req.FolderID)
	if folderID != "" {
		if _, err := repository.AssetFolderForUser(actor.ID, folderID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errors.New("目标素材分类不存在")
			}
			return err
		}
	}
	if err := repository.MoveAssetsToFolder(actor.ID, ids, folderID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errors.New("部分素材不存在或不属于当前用户")
		}
		return err
	}
	return nil
}

func CleanupExpiredArchivedAssets() {
	policy, err := RuntimePolicy()
	if err != nil {
		return
	}
	days := policy.Resource.RecycleBinRetentionDays
	if days <= 0 {
		return
	}
	cutoff := time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour).Format(time.RFC3339Nano)
	expired, err := repository.FindExpiredArchivedAssets(cutoff, 100)
	if err != nil {
		return
	}
	for _, asset := range expired {
		_ = repository.DeleteAssets(asset.UserID, []string{asset.ID})
		InvalidateStorageStatus(asset.UserID)
	}
}

func admitStructuredAndCounts(userID string, extraPayloadBytes, extraAssetCount int64) error {
	return withStorageQuota(userID, func() error {
		policy := requireRuntimePolicy()
		if policy.Resource.AssetCount > 0 && extraAssetCount > 0 {
			count, err := repository.CountAssets(userID)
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
		assetBytes, err := repository.SumAssetPayloadBytes(userID)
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
	return AdmitCanvasProjectSaveTx(nil, userID, projectID, nextDataBytes, isNew)
}

func AdmitCanvasProjectSaveTx(tx *gorm.DB, userID string, projectID string, nextDataBytes int64, isNew bool) error {
	return withStorageQuota(userID, func() error {
		if tx == nil {
			if err := RequireStorageWritable(userID); err != nil {
				return err
			}
		}
		policy, policyErr := RuntimePolicyTx(tx)
		if policyErr != nil {
			policy = DefaultRuntimePolicy()
		}
		if policy.Resource.CanvasCount > 0 && isNew {
			count, err := repository.CountCanvasProjectsTx(tx, userID)
			if err != nil {
				return err
			}
			if count+1 > policy.Resource.CanvasCount {
				return storageCapacityError{message: "画布项目数量已达上限", code: "canvas_count_exceeded"}
			}
		}
		canvasBytes, err := repository.SumCanvasProjectDataBytesTx(tx, userID)
		if err != nil {
			return err
		}
		assetBytes, err := repository.SumAssetPayloadBytesTx(tx, userID)
		if err != nil {
			return err
		}
		var oldBytes int64
		if projectID != "" {
			oldBytes, err = repository.CanvasProjectDataBytesTx(tx, projectID, userID)
			if err != nil {
				return err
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

func normalizeAssetPage(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 40
	}
	if pageSize > userAssetPageSizeCap {
		pageSize = userAssetPageSizeCap
	}
	return page, pageSize
}

func assetFacetMap(rows []model.AssetFacetRow) map[string]int64 {
	result := make(map[string]int64, len(rows))
	for _, row := range rows {
		result[row.Key] = row.Count
	}
	return result
}

func normalizeAssetFolderName(value string) (string, string, error) {
	name := strings.TrimSpace(value)
	if name == "" {
		return "", "", errors.New("请输入素材分类名称")
	}
	if utf8.RuneCountInString(name) > 40 {
		return "", "", errors.New("素材分类名称不能超过 40 个字符")
	}
	return name, strings.ToLower(name), nil
}

func uniqueNonemptyStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}
