package repository

import (
	"encoding/json"
	"errors"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsmodel "mfncanvas/internal/modules/channels/model"
	"mfncanvas/internal/platform/secret"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func encryptChannelSecrets(channel channelsmodel.ModelChannel) (channelsmodel.ModelChannel, error) {
	var err error
	if channel.UploadAPIKey != "" {
		channel.UploadAPIKey, err = secret.EncryptFor(secret.DomainChannelUploadAPIKey, channel.UploadAPIKey)
		if err != nil {
			return channelsmodel.ModelChannel{}, err
		}
	}
	return channel, nil
}

func decryptChannelSecrets(channel channelsmodel.ModelChannel) (channelsmodel.ModelChannel, error) {
	var err error
	if channel.UploadAPIKey != "" {
		channel.UploadAPIKey, err = secret.DecryptFor(secret.DomainChannelUploadAPIKey, channel.UploadAPIKey)
		if err != nil {
			return channelsmodel.ModelChannel{}, errors.New("渠道 Upload API Key 密文无效，请重新填写并保存")
		}
	}
	return channel, nil
}

// ListModelChannels 返回全部系统渠道（含停用，不含软删），并批量预加载未解密的 channel_api_keys 元数据（零全池解密）。
func (store *Store) ListModelChannels() ([]channelsdto.ModelChannel, error) {
	db := store.DB()
	var rows []channelsmodel.ModelChannel
	// 系统渠道为运营配置的界内集合。
	if err := db.Order("sort_order ASC, created_at ASC").Limit(500).Find(&rows).Error; err != nil {
		return nil, err
	}
	ids := make([]string, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID
	}
	keysByChannel, err := store.ListChannelAPIKeysByChannelIDs(ids, false)
	if err != nil {
		return nil, err
	}
	items := make([]channelsdto.ModelChannel, len(rows))
	for i := range rows {
		decrypted, decErr := decryptChannelSecrets(rows[i])
		if decErr != nil {
			return nil, decErr
		}
		dto := toModelChannelDTO(decrypted)
		AttachChannelKeyMetaToDTO(&dto, keysByChannel[dto.ID])
		items[i] = dto
	}
	return items, nil
}

// GetModelChannelMeta 按 ID 取渠道（不含软删）并仅加载未解密的 channel_api_keys 元数据，
// 供选路（AcquireChannelRuntime）、管理视图与常规元数据读取使用，避免解密池内全部 N 把密钥。
func (store *Store) GetModelChannelMeta(id string) (channelsdto.ModelChannel, bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return channelsdto.ModelChannel{}, false, nil
	}
	db := store.DB()
	var row channelsmodel.ModelChannel
	if err := db.Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return channelsdto.ModelChannel{}, false, nil
		}
		return channelsdto.ModelChannel{}, false, err
	}
	decrypted, err := decryptChannelSecrets(row)
	if err != nil {
		return channelsdto.ModelChannel{}, false, err
	}
	keys, err := store.ListChannelAPIKeys(row.ID, false)
	if err != nil {
		return channelsdto.ModelChannel{}, false, err
	}
	dto := toModelChannelDTO(decrypted)
	AttachChannelKeyMetaToDTO(&dto, keys)
	return dto, true, nil
}

// GetModelChannel 按 ID 取渠道（不含软删），并附带 channel_api_keys 密钥池（仅保留必要管理/测试读取，严禁回填已禁用 Key）。
func (store *Store) GetModelChannel(id string) (channelsdto.ModelChannel, bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return channelsdto.ModelChannel{}, false, nil
	}
	db := store.DB()
	var row channelsmodel.ModelChannel
	if err := db.Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return channelsdto.ModelChannel{}, false, nil
		}
		return channelsdto.ModelChannel{}, false, err
	}
	decrypted, err := decryptChannelSecrets(row)
	if err != nil {
		return channelsdto.ModelChannel{}, false, err
	}
	keys, err := store.ListChannelAPIKeys(row.ID, true)
	if err != nil {
		return channelsdto.ModelChannel{}, false, err
	}
	dto := toModelChannelDTO(decrypted)
	attachChannelKeysToDTO(&dto, keys)
	return dto, true, nil
}

// NextChannelSortOrder 返回新渠道追加使用的下一个排序号（最大 sort_order + 1）。
func (store *Store) NextChannelSortOrder() (int, error) {
	var maxOrder *int
	if err := store.DB().Model(&channelsmodel.ModelChannel{}).Select("MAX(sort_order)").Scan(&maxOrder).Error; err != nil {
		return 0, err
	}
	if maxOrder == nil {
		return 0, nil
	}
	return *maxOrder + 1, nil
}

// CreateModelChannel 单条新建系统渠道，按微秒截断时间戳以兼容 PostgreSQL timestamptz 乐观锁精度。
func (store *Store) CreateModelChannel(channel channelsdto.ModelChannel) (channelsdto.ModelChannel, error) {
	now := time.Now().UTC().Truncate(time.Microsecond)
	row := toModelChannelModel(channel)
	if strings.TrimSpace(row.ID) == "" {
		row.ID = uuid.NewString()
	}
	if row.Models == nil {
		row.Models = []string{}
	}
	row.CreatedAt = now
	row.UpdatedAt = now
	row.DeletedAt = gorm.DeletedAt{}
	encrypted, err := encryptChannelSecrets(row)
	if err != nil {
		return channelsdto.ModelChannel{}, err
	}
	plainKeys := collectInitialChannelPlainKeys(channel)
	var createdKeys []channelsdto.ChannelAPIKey
	err = store.DB().Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&encrypted).Error; err != nil {
			return err
		}
		if len(plainKeys) > 0 {
			var keyErr error
			createdKeys, keyErr = AddChannelAPIKeysTx(tx, encrypted.ID, "", plainKeys)
			if keyErr != nil {
				return keyErr
			}
		}
		return nil
	})
	if err != nil {
		return channelsdto.ModelChannel{}, err
	}
	out := toModelChannelDTO(row)
	attachChannelKeysToDTO(&out, createdKeys)
	return out, nil
}

func collectInitialChannelPlainKeys(channel channelsdto.ModelChannel) []string {
	var out []string
	seen := map[string]bool{}
	for _, k := range channel.Keys {
		if plain := strings.TrimSpace(k.APIKey); plain != "" && !seen[plain] {
			seen[plain] = true
			out = append(out, plain)
		}
	}
	for _, plain := range ParseRawAPIKeys(channel.APIKey) {
		if !seen[plain] {
			seen[plain] = true
			out = append(out, plain)
		}
	}
	return out
}

// UpdateModelChannelCAS 基于 updated_at 乐观锁单条更新系统渠道；版本不匹配时返回 (zero, false, nil)。
// 当 replaceKeys=true 时同事务以 newPlainKeys 覆写密钥池；当 replaceKeys=false 且 newPlainKeys 非空时追加新密钥。
func (store *Store) UpdateModelChannelCAS(channel channelsdto.ModelChannel, expectedUpdatedAt time.Time, replaceKeys bool, newPlainKeys []string) (channelsdto.ModelChannel, bool, error) {
	id := strings.TrimSpace(channel.ID)
	if id == "" {
		return channelsdto.ModelChannel{}, false, errors.New("渠道 ID 无效")
	}
	expected := expectedUpdatedAt.UTC().Truncate(time.Microsecond)
	now := time.Now().UTC().Truncate(time.Microsecond)
	if !now.After(expected) {
		now = expected.Add(time.Microsecond)
	}
	row := toModelChannelModel(channel)
	encrypted, err := encryptChannelSecrets(row)
	if err != nil {
		return channelsdto.ModelChannel{}, false, err
	}
	updates := map[string]any{
		"api_format":           encrypted.APIFormat,
		"name":                 encrypted.Name,
		"base_url":             encrypted.BaseURL,
		"key_selection_mode":   encrypted.KeySelectionMode,
		"upload_api_key":       encrypted.UploadAPIKey,
		"timeout":              encrypted.Timeout,
		"enabled":              encrypted.Enabled,
		"remark":               encrypted.Remark,
		"bridge_id":            encrypted.BridgeID,
		"media_transport_json": encrypted.MediaTransportJSON,
		"sort_order":           encrypted.SortOrder,
		"updated_at":           now,
	}
	matched := false
	err = store.DB().Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&channelsmodel.ModelChannel{}).
			Where("id = ? AND updated_at = ?", id, expected).
			Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return nil
		}
		matched = true
		if replaceKeys {
			if _, keyErr := ReplaceChannelAPIKeysTx(tx, id, newPlainKeys); keyErr != nil {
				return keyErr
			}
		} else if len(newPlainKeys) > 0 {
			if _, keyErr := AddChannelAPIKeysTx(tx, id, "", newPlainKeys); keyErr != nil {
				return keyErr
			}
		}
		return nil
	})
	if err != nil || !matched {
		return channelsdto.ModelChannel{}, false, err
	}
	updated, found, err := store.GetModelChannelMeta(id)
	if err != nil {
		return channelsdto.ModelChannel{}, false, err
	}
	return updated, found, nil
}

// UpdateModelChannelModelsCache 仅更新 model_channels.models 反规范化缓存列，
// 使用 UpdateColumn 明确不修改 updated_at 乐观锁版本，也不触碰/覆写密钥与渠道配置列。
func (store *Store) UpdateModelChannelModelsCache(id string, models []string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	if models == nil {
		models = []string{}
	}
	encoded, err := json.Marshal(models)
	if err != nil {
		return err
	}
	return store.DB().Model(&channelsmodel.ModelChannel{}).
		Where("id = ?", id).
		UpdateColumn("models", string(encoded)).Error
}

// SoftDeleteModelChannelAndModelsWithUsage 单条软删渠道：先对渠道行加 FOR UPDATE 行锁，
// 再校验旗下模型不被活跃逻辑模型或在途任务占用，随后同事务清空加密密钥、软删本渠道下 channel_models 与价档并清理快照。
func (store *Store) SoftDeleteModelChannelAndModelsWithUsage(id string, now time.Time, usage func(*gorm.DB, []string) (int64, error)) (bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return false, nil
	}
	ts := now.UTC().Truncate(time.Microsecond)
	var deleted bool
	err := store.DB().Transaction(func(tx *gorm.DB) error {
		var locked channelsmodel.ModelChannel
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id").
			Where("id = ?", id).
			First(&locked).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				deleted = false
				return nil
			}
			return err
		}
		var modelIDs []string
		if err := tx.Model(&channelsmodel.ChannelModel{}).
			Where("channel_id = ?", id).
			Pluck("id", &modelIDs).Error; err != nil {
			return err
		}
		if err := checkChannelModelsInUseTx(tx, modelIDs, usage); err != nil {
			return err
		}
		result := tx.Model(&channelsmodel.ModelChannel{}).
			Where("id = ?", id).
			Updates(map[string]any{
				"upload_api_key": "",
				"enabled":        false,
				"updated_at":     ts,
				"deleted_at":     ts,
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			deleted = false
			return nil
		}
		if err := tx.Where("channel_id = ?", id).Delete(&channelsmodel.ChannelAPIKey{}).Error; err != nil {
			return err
		}
		if err := softDeleteChannelModelsNotInTx(tx, id, nil); err != nil {
			return err
		}
		if err := tx.Where("channel_id = ?", id).Delete(&channelsmodel.ChannelCatalogSnapshot{}).Error; err != nil {
			return err
		}
		deleted = true
		return nil
	})
	return deleted, err
}

// DuplicateModelChannelWithModels 在单事务内深拷贝渠道及其全部 channel_models 与价格档（全部生成新 UUID）。
func (store *Store) DuplicateModelChannelWithModels(channel channelsdto.ModelChannel, sourceModels []channelsdto.ChannelModel) (channelsdto.ModelChannel, error) {
	now := time.Now().UTC().Truncate(time.Microsecond)
	row := toModelChannelModel(channel)
	if strings.TrimSpace(row.ID) == "" {
		row.ID = uuid.NewString()
	}
	if row.Models == nil {
		row.Models = []string{}
	}
	row.CreatedAt = now
	row.UpdatedAt = now
	row.DeletedAt = gorm.DeletedAt{}
	encrypted, err := encryptChannelSecrets(row)
	if err != nil {
		return channelsdto.ModelChannel{}, err
	}
	err = store.DB().Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&encrypted).Error; err != nil {
			return err
		}
		for _, sourceModel := range sourceModels {
			cloned := toChannelModelModel(sourceModel)
			cloned.ID = uuid.NewString()
			cloned.ChannelID = encrypted.ID
			cloned.CreatedAt = now
			cloned.UpdatedAt = now
			cloned.DeletedAt = gorm.DeletedAt{}
			if cloned.Tags == nil {
				cloned.Tags = []channelsdto.ChannelModelTag{}
			}
			if len(cloned.CapabilityConfig) > 0 && strings.TrimSpace(cloned.CapabilityConfigJSON) == "" {
				cloned.CapabilityConfigJSON = string(cloned.CapabilityConfig)
			}
			if err := tx.Create(&cloned).Error; err != nil {
				return err
			}
			for _, sourceTier := range sourceModel.PriceTiers {
				tier := toChannelModelPriceTierModel(sourceTier)
				tier.ID = uuid.NewString()
				tier.ChannelModelID = cloned.ID
				tier.CreatedAt = now
				tier.UpdatedAt = now
				if tier.SelectorJSON == "" && len(tier.Selector) > 0 {
					if raw, marshalErr := json.Marshal(tier.Selector); marshalErr == nil {
						tier.SelectorJSON = string(raw)
					}
				}
				if err := tx.Create(&tier).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return channelsdto.ModelChannel{}, err
	}
	return toModelChannelDTO(row), nil
}

// UpsertModelChannel 单条写入（同步写入 channel_api_keys 唯一密钥表）。
func (store *Store) UpsertModelChannel(channel channelsdto.ModelChannel) error {
	db := store.DB()
	now := time.Now().UTC().Truncate(time.Microsecond)
	row := toModelChannelModel(channel)
	row.UpdatedAt = now
	if row.CreatedAt.IsZero() {
		row.CreatedAt = now
	}
	if row.Models == nil {
		row.Models = []string{}
	}
	encrypted, err := encryptChannelSecrets(row)
	if err != nil {
		return err
	}
	plainKeys := collectInitialChannelPlainKeys(channel)
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&encrypted).Error; err != nil {
			return err
		}
		if len(plainKeys) > 0 {
			if _, keyErr := ReplaceChannelAPIKeysTx(tx, encrypted.ID, plainKeys); keyErr != nil {
				return keyErr
			}
		}
		return nil
	})
}

// GetModelChannelMediaTransportJSON 读取渠道媒体传输配置落库 JSON。
func (store *Store) GetModelChannelMediaTransportJSON(id string) (string, bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", false, nil
	}
	var item channelsmodel.ModelChannel
	err := store.DB().Select("id", "media_transport_json").Where("id = ?", id).First(&item).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", false, nil
		}
		return "", false, err
	}
	return item.MediaTransportJSON, true, nil
}

// SaveModelChannelMediaTransportJSON 仅更新渠道媒体传输配置列，不触碰渠道密钥等其它字段。
func (store *Store) SaveModelChannelMediaTransportJSON(id, raw string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("渠道 ID 无效")
	}
	result := store.DB().Model(&channelsmodel.ModelChannel{}).Where("id = ?", id).Update("media_transport_json", strings.TrimSpace(raw))
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return errors.New("渠道不存在")
	}
	return nil
}
