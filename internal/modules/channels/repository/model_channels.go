package repository

import (
	"errors"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	"mfncanvas/internal/platform/secret"
	"strings"
	"time"

	"gorm.io/gorm"
)

func encryptChannelSecrets(channel channelsdto.ModelChannel) (channelsdto.ModelChannel, error) {
	var err error
	if channel.APIKey != "" {
		channel.APIKey, err = secret.EncryptFor(secret.DomainChannelAPIKey, channel.APIKey)
		if err != nil {
			return channelsdto.ModelChannel{}, err
		}
	}
	if channel.UploadAPIKey != "" {
		channel.UploadAPIKey, err = secret.EncryptFor(secret.DomainChannelUploadAPIKey, channel.UploadAPIKey)
		if err != nil {
			return channelsdto.ModelChannel{}, err
		}
	}
	return channel, nil
}

func decryptChannelSecrets(channel channelsdto.ModelChannel) (channelsdto.ModelChannel, error) {
	var err error
	if channel.APIKey != "" {
		channel.APIKey, err = secret.DecryptFor(secret.DomainChannelAPIKey, channel.APIKey)
		if err != nil {
			return channelsdto.ModelChannel{}, errors.New("渠道 API Key 密文无效，请重新填写并保存")
		}
	}
	if channel.UploadAPIKey != "" {
		channel.UploadAPIKey, err = secret.DecryptFor(secret.DomainChannelUploadAPIKey, channel.UploadAPIKey)
		if err != nil {
			return channelsdto.ModelChannel{}, errors.New("渠道 Upload API Key 密文无效，请重新填写并保存")
		}
	}
	return channel, nil
}

// ListModelChannels 返回全部系统渠道（含停用，不含软删）。
func (store *Store) ListModelChannels() ([]channelsdto.ModelChannel, error) {
	db := store.DB()
	var items []channelsdto.ModelChannel
	// 系统渠道为运营配置的界内集合。
	if err := db.Order("sort_order ASC, created_at ASC").Limit(500).Find(&items).Error; err != nil {
		return nil, err
	}
	for i := range items {
		decrypted, err := decryptChannelSecrets(items[i])
		if err != nil {
			return nil, err
		}
		items[i] = decrypted
	}
	return items, nil
}

// GetModelChannel 按 ID 取渠道（不含软删）。
func (store *Store) GetModelChannel(id string) (channelsdto.ModelChannel, bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return channelsdto.ModelChannel{}, false, nil
	}
	db := store.DB()
	var item channelsdto.ModelChannel
	if err := db.Where("id = ?", id).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return channelsdto.ModelChannel{}, false, nil
		}
		return channelsdto.ModelChannel{}, false, err
	}
	decrypted, err := decryptChannelSecrets(item)
	if err != nil {
		return channelsdto.ModelChannel{}, false, err
	}
	return decrypted, true, nil
}

// ReplaceModelChannels 全量替换系统渠道（硬切管理端保存语义）。
func (store *Store) ReplaceModelChannels(channels []channelsdto.ModelChannel) error {
	db := store.DB()
	now := time.Now()
	return db.Transaction(func(tx *gorm.DB) error {
		var previousIDs []string
		if err := tx.Model(&channelsdto.ModelChannel{}).Pluck("id", &previousIDs).Error; err != nil {
			return err
		}
		keepIDs := make(map[string]struct{}, len(channels))
		for i := range channels {
			if id := strings.TrimSpace(channels[i].ID); id != "" {
				keepIDs[id] = struct{}{}
			}
		}
		if err := tx.Unscoped().Where("1 = 1").Delete(&channelsdto.ModelChannel{}).Error; err != nil {
			return err
		}
		for _, id := range previousIDs {
			id = strings.TrimSpace(id)
			if id == "" {
				continue
			}
			if _, kept := keepIDs[id]; kept {
				continue
			}
			if err := softDeleteChannelModelsNotInTx(tx, id, nil); err != nil {
				return err
			}
			if err := tx.Where("channel_id = ?", id).Delete(&channelsdto.ChannelCatalogSnapshot{}).Error; err != nil {
				return err
			}
		}
		for i := range channels {
			ch := channels[i]
			if strings.TrimSpace(ch.ID) == "" {
				continue
			}
			encrypted, err := encryptChannelSecrets(ch)
			if err != nil {
				return err
			}
			ch = encrypted
			if ch.Models == nil {
				ch.Models = []string{}
			}
			ch.SortOrder = i
			ch.UpdatedAt = now
			if ch.CreatedAt.IsZero() {
				ch.CreatedAt = now
			}
			ch.DeletedAt = gorm.DeletedAt{}
			if err := tx.Create(&ch).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// UpsertModelChannel 单条写入。
func (store *Store) UpsertModelChannel(channel channelsdto.ModelChannel) error {
	db := store.DB()
	now := time.Now()
	channel.UpdatedAt = now
	if channel.CreatedAt.IsZero() {
		channel.CreatedAt = now
	}
	if channel.Models == nil {
		channel.Models = []string{}
	}
	encrypted, err := encryptChannelSecrets(channel)
	if err != nil {
		return err
	}
	return db.Save(&encrypted).Error
}

// GetModelChannelMediaTransportJSON 读取渠道媒体传输配置落库 JSON。
func (store *Store) GetModelChannelMediaTransportJSON(id string) (string, bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", false, nil
	}
	var item channelsdto.ModelChannel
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
	result := store.DB().Model(&channelsdto.ModelChannel{}).Where("id = ?", id).Update("media_transport_json", strings.TrimSpace(raw))
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return errors.New("渠道不存在")
	}
	return nil
}
