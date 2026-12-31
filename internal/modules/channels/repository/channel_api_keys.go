package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsmodel "mfncanvas/internal/modules/channels/model"
	"mfncanvas/internal/platform/secret"
)

// MaskAPIKey 生成不可逆脱敏展示串（如 sk-proj...8f9a），避免任何列表接口解密或泄露明文。
func MaskAPIKey(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	runes := []rune(trimmed)
	n := len(runes)
	if n <= 8 {
		if n <= 2 {
			return "****"
		}
		return string(runes[:1]) + "****" + string(runes[n-1:])
	}
	prefixLen := 6
	if n < 14 {
		prefixLen = 3
	}
	return string(runes[:prefixLen]) + "..." + string(runes[n-4:])
}

// ParseRawAPIKeys 将单行或多行输入拆分为去重后的规范明文 Key 切片（保留输入顺序）。
func ParseRawAPIKeys(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	lines := strings.FieldsFunc(raw, func(r rune) bool {
		return r == '\n' || r == '\r'
	})
	seen := make(map[string]bool, len(lines))
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	return out
}

func toChannelAPIKeyDTO(row channelsmodel.ChannelAPIKey, plainKey string) channelsdto.ChannelAPIKey {
	status := strings.TrimSpace(row.Status)
	if status == "" {
		status = channelsdto.ChannelKeyStatusActive
	}
	return channelsdto.ChannelAPIKey{
		ID:                 row.ID,
		ChannelID:          row.ChannelID,
		Name:               row.Name,
		MaskedKey:          row.MaskedKey,
		APIKey:             plainKey,
		Status:             status,
		DisabledCode:       row.DisabledCode,
		DisabledReason:     row.DisabledReason,
		DisabledAt:         row.DisabledAt,
		LastCheckedAt:      row.LastCheckedAt,
		LastProbeOK:        row.LastProbeOK,
		LastProbeLatencyMs: row.LastProbeLatencyMs,
		LastError:          row.LastError,
		SortOrder:          row.SortOrder,
		CreatedAt:          row.CreatedAt,
		UpdatedAt:          row.UpdatedAt,
	}
}

func decryptChannelAPIKeyRow(row channelsmodel.ChannelAPIKey) (channelsdto.ChannelAPIKey, error) {
	plain := ""
	if strings.TrimSpace(row.APIKeyCipher) != "" {
		decrypted, err := secret.DecryptFor(secret.DomainChannelAPIKey, row.APIKeyCipher)
		if err != nil {
			return channelsdto.ChannelAPIKey{}, errors.New("渠道 API Key 密文无效，请重新填写并保存")
		}
		plain = decrypted
	}
	return toChannelAPIKeyDTO(row, plain), nil
}

// ListChannelAPIKeysByChannelIDs 按渠道 ID 集合批量读取密钥池（含解密明文，固定单次 SQL，零 N+1）。
func (store *Store) ListChannelAPIKeysByChannelIDs(channelIDs []string, decrypt bool) (map[string][]channelsdto.ChannelAPIKey, error) {
	result := make(map[string][]channelsdto.ChannelAPIKey)
	if store == nil || store.db == nil || len(channelIDs) == 0 {
		return result, nil
	}
	unique := make([]string, 0, len(channelIDs))
	seen := make(map[string]bool, len(channelIDs))
	for _, id := range channelIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return result, nil
	}
	var rows []channelsmodel.ChannelAPIKey
	if err := store.DB().
		Where("channel_id IN ?", unique).
		Order("sort_order ASC, created_at ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		var dto channelsdto.ChannelAPIKey
		if decrypt {
			var err error
			dto, err = decryptChannelAPIKeyRow(row)
			if err != nil {
				return nil, err
			}
		} else {
			dto = toChannelAPIKeyDTO(row, "")
		}
		result[row.ChannelID] = append(result[row.ChannelID], dto)
	}
	return result, nil
}

// ListChannelAPIKeys 读取单个渠道的全部密钥池条目（按 sort_order/created_at 排序）。
func (store *Store) ListChannelAPIKeys(channelID string, decrypt bool) ([]channelsdto.ChannelAPIKey, error) {
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return []channelsdto.ChannelAPIKey{}, nil
	}
	grouped, err := store.ListChannelAPIKeysByChannelIDs([]string{channelID}, decrypt)
	if err != nil {
		return nil, err
	}
	keys := grouped[channelID]
	if keys == nil {
		return []channelsdto.ChannelAPIKey{}, nil
	}
	return keys, nil
}

// DecryptChannelAPIKeyByID 按渠道 ID 与 Key ID 单把按需 AES-GCM 解密渠道 API Key（避免常规读取解密整池）。
func DecryptChannelAPIKeyByID(store *gorm.DB, channelID, keyID string) (string, error) {
	if store == nil {
		return "", errors.New("数据库连接未初始化")
	}
	channelID = strings.TrimSpace(channelID)
	keyID = strings.TrimSpace(keyID)
	if channelID == "" || keyID == "" {
		return "", gorm.ErrRecordNotFound
	}
	var row channelsmodel.ChannelAPIKey
	err := store.Where("channel_id = ? AND id = ?", channelID, keyID).First(&row).Error
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(row.APIKeyCipher) == "" {
		return "", nil
	}
	plain, decErr := secret.DecryptFor(secret.DomainChannelAPIKey, row.APIKeyCipher)
	if decErr != nil {
		return "", errors.New("渠道 API Key 密文无效，请重新填写并保存")
	}
	return plain, nil
}

// GetChannelAPIKey 按渠道 ID 与 Key ID 读取单条解密密钥。
func (store *Store) GetChannelAPIKey(channelID, keyID string) (channelsdto.ChannelAPIKey, bool, error) {
	channelID = strings.TrimSpace(channelID)
	keyID = strings.TrimSpace(keyID)
	if channelID == "" || keyID == "" {
		return channelsdto.ChannelAPIKey{}, false, nil
	}
	var row channelsmodel.ChannelAPIKey
	err := store.DB().Where("channel_id = ? AND id = ?", channelID, keyID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return channelsdto.ChannelAPIKey{}, false, nil
	}
	if err != nil {
		return channelsdto.ChannelAPIKey{}, false, err
	}
	dto, err := decryptChannelAPIKeyRow(row)
	if err != nil {
		return channelsdto.ChannelAPIKey{}, false, err
	}
	return dto, true, nil
}

// AddChannelAPIKeysTx 在指定事务中先对父渠道行加 FOR UPDATE 行锁，再批量追加新 API Key（与已有明文 Key 自动去重防并发重复入池）。
func AddChannelAPIKeysTx(tx *gorm.DB, channelID, namePrefix string, plainKeys []string) ([]channelsdto.ChannelAPIKey, error) {
	channelID = strings.TrimSpace(channelID)
	if channelID == "" || len(plainKeys) == 0 {
		return []channelsdto.ChannelAPIKey{}, nil
	}
	var locked channelsmodel.ModelChannel
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("id").
		Where("id = ?", channelID).
		First(&locked).Error; err != nil {
		return nil, err
	}
	existing, err := NewStore(tx).ListChannelAPIKeys(channelID, true)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(existing)+len(plainKeys))
	maxOrder := -1
	for _, item := range existing {
		if k := strings.TrimSpace(item.APIKey); k != "" {
			seen[k] = true
		}
		if item.SortOrder > maxOrder {
			maxOrder = item.SortOrder
		}
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	created := make([]channelsdto.ChannelAPIKey, 0, len(plainKeys))
	namePrefix = strings.TrimSpace(namePrefix)
	for _, raw := range plainKeys {
		plain := strings.TrimSpace(raw)
		if plain == "" || seen[plain] {
			continue
		}
		seen[plain] = true
		cipherText, encErr := secret.EncryptFor(secret.DomainChannelAPIKey, plain)
		if encErr != nil {
			return nil, encErr
		}
		maxOrder++
		row := channelsmodel.ChannelAPIKey{
			ID:           uuid.NewString(),
			ChannelID:    channelID,
			Name:         namePrefix,
			MaskedKey:    MaskAPIKey(plain),
			APIKeyCipher: cipherText,
			Status:       channelsdto.ChannelKeyStatusActive,
			SortOrder:    maxOrder,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		if err := tx.Create(&row).Error; err != nil {
			return nil, err
		}
		created = append(created, toChannelAPIKeyDTO(row, plain))
	}
	return created, nil
}

// ReplaceChannelAPIKeysTx 在指定事务中清空并重写渠道的全部密钥（用于修改 baseUrl 或显式清空/覆写场景）。
func ReplaceChannelAPIKeysTx(tx *gorm.DB, channelID string, plainKeys []string) ([]channelsdto.ChannelAPIKey, error) {
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return []channelsdto.ChannelAPIKey{}, nil
	}
	if err := tx.Where("channel_id = ?", channelID).Delete(&channelsmodel.ChannelAPIKey{}).Error; err != nil {
		return nil, err
	}
	if len(plainKeys) == 0 {
		return []channelsdto.ChannelAPIKey{}, nil
	}
	return AddChannelAPIKeysTx(tx, channelID, "", plainKeys)
}

// UpdateChannelAPIKey 更新单把 Key 的备注名称或启停状态；手动启用时清除自动禁用码与原因。
func (store *Store) UpdateChannelAPIKey(ctx context.Context, channelID, keyID string, name *string, status *string) (channelsdto.ChannelAPIKey, bool, error) {
	channelID = strings.TrimSpace(channelID)
	keyID = strings.TrimSpace(keyID)
	if channelID == "" || keyID == "" {
		return channelsdto.ChannelAPIKey{}, false, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	updates := map[string]any{"updated_at": now}
	if name != nil {
		updates["name"] = strings.TrimSpace(*name)
	}
	if status != nil {
		s := strings.TrimSpace(*status)
		updates["status"] = s
		if s == channelsdto.ChannelKeyStatusActive {
			updates["disabled_code"] = ""
			updates["disabled_reason"] = ""
			updates["disabled_at"] = nil
		} else if s == channelsdto.ChannelKeyStatusDisabled {
			updates["disabled_code"] = ""
			updates["disabled_at"] = now
		}
	}
	res := store.DB().WithContext(ctx).Model(&channelsmodel.ChannelAPIKey{}).
		Where("channel_id = ? AND id = ?", channelID, keyID).
		Updates(updates)
	if res.Error != nil {
		return channelsdto.ChannelAPIKey{}, false, res.Error
	}
	if res.RowsAffected == 0 {
		return channelsdto.ChannelAPIKey{}, false, nil
	}
	return store.WithContext(ctx).GetChannelAPIKey(channelID, keyID)
}

// DeleteChannelAPIKey 物理删除单把渠道 API Key。
func (store *Store) DeleteChannelAPIKey(ctx context.Context, channelID, keyID string) (bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	res := store.DB().WithContext(ctx).Where("channel_id = ? AND id = ?", strings.TrimSpace(channelID), strings.TrimSpace(keyID)).
		Delete(&channelsmodel.ChannelAPIKey{})
	return res.RowsAffected > 0, res.Error
}

// AutoDisableChannelAPIKey 将失效或零余额单把 Key 标记为 auto_disabled（仅对当前 active Key 生效），写入结构化 disabled_code。
func (store *Store) AutoDisableChannelAPIKey(ctx context.Context, keyID, disabledCode, reason string) (bool, error) {
	keyID = strings.TrimSpace(keyID)
	if keyID == "" || store == nil || store.db == nil {
		return false, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	res := store.db.WithContext(ctx).Model(&channelsmodel.ChannelAPIKey{}).
		Where("id = ? AND status = ?", keyID, channelsdto.ChannelKeyStatusActive).
		Updates(map[string]any{
			"status":          channelsdto.ChannelKeyStatusAutoDisabled,
			"disabled_code":   strings.TrimSpace(disabledCode),
			"disabled_reason": truncateKeyText(reason, 480),
			"disabled_at":     now,
			"updated_at":      now,
		})
	return res.RowsAffected > 0, res.Error
}

// RecoverAutoDisabledKeysByChannel 将渠道下全部 auto_disabled 的 Key 恢复为 active，返回恢复的 Key ID 列表。
func (store *Store) RecoverAutoDisabledKeysByChannel(ctx context.Context, channelID string) ([]string, error) {
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return nil, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var ids []string
	if err := store.db.WithContext(ctx).Model(&channelsmodel.ChannelAPIKey{}).
		Where("channel_id = ? AND status = ?", channelID, channelsdto.ChannelKeyStatusAutoDisabled).
		Pluck("id", &ids).Error; err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, nil
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	if err := store.db.WithContext(ctx).Model(&channelsmodel.ChannelAPIKey{}).
		Where("id IN ?", ids).
		Updates(map[string]any{
			"status":          channelsdto.ChannelKeyStatusActive,
			"disabled_code":   "",
			"disabled_reason": "",
			"disabled_at":     nil,
			"updated_at":      now,
		}).Error; err != nil {
		return nil, err
	}
	return ids, nil
}

// UpdateChannelAPIKeyProbeResult 原子回写单把 Key 的最近探测状态、延迟与报错（不触碰渠道乐观锁）：
//   - 探测观测字段（last_checked_at/last_probe_ok/last_probe_latency_ms/last_error）无条件刷新；
//   - 自动恢复严格限定为 WHERE id = ? AND status = 'auto_disabled' CAS，绝不推翻管理员并发手动 disabled。
func (store *Store) UpdateChannelAPIKeyProbeResult(ctx context.Context, keyID string, ok bool, latencyMs int64, errText string, recoverIfAutoDisabled bool) error {
	keyID = strings.TrimSpace(keyID)
	if keyID == "" || store == nil || store.db == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	probeUpdates := map[string]any{
		"last_checked_at":       now,
		"last_probe_ok":         ok,
		"last_probe_latency_ms": latencyMs,
		"last_error":            truncateKeyText(errText, 480),
		"updated_at":            now,
	}
	if err := store.db.WithContext(ctx).Model(&channelsmodel.ChannelAPIKey{}).
		Where("id = ?", keyID).
		Updates(probeUpdates).Error; err != nil {
		return err
	}
	if ok && recoverIfAutoDisabled {
		// 仅允许将 auto_disabled 恢复为 active；若管理员已手动置为 disabled，该 CAS 不生效。
		return store.db.WithContext(ctx).Model(&channelsmodel.ChannelAPIKey{}).
			Where("id = ? AND status = ?", keyID, channelsdto.ChannelKeyStatusAutoDisabled).
			Updates(map[string]any{
				"status":          channelsdto.ChannelKeyStatusActive,
				"disabled_code":   "",
				"disabled_reason": "",
				"disabled_at":     nil,
				"updated_at":      now,
			}).Error
	}
	return nil
}

// ActiveKeyIDsByChannelIDs 批量读取多个渠道当前所有 active 状态的 Key ID（供路由快照构建使用，零解密开销）。
// ActiveKeyIDsByChannelIDs 批量读取渠道当前启用 Key 列表与“是否配置过密钥池”标记：
// 用于逻辑模型路由快照区分“免密渠道”与“密钥已全部停用/自动停用的枯竭渠道”。
func (store *Store) ActiveKeyIDsByChannelIDs(channelIDs []string) (map[string][]string, map[string]bool, error) {
	active := make(map[string][]string)
	configured := make(map[string]bool)
	if store == nil || store.db == nil || len(channelIDs) == 0 {
		return active, configured, nil
	}
	var rows []struct {
		ID        string
		ChannelID string
		Status    string
	}
	if err := store.DB().Model(&channelsmodel.ChannelAPIKey{}).
		Select("id, channel_id, status").
		Where("channel_id IN ?", channelIDs).
		Order("sort_order ASC, created_at ASC").
		Find(&rows).Error; err != nil {
		return nil, nil, err
	}
	for _, r := range rows {
		configured[r.ChannelID] = true
		if r.Status == channelsdto.ChannelKeyStatusActive {
			active[r.ChannelID] = append(active[r.ChannelID], r.ID)
		}
	}
	return active, configured, nil
}

// AttachChannelKeyMetaToDTO 将未解密的密钥池元数据（ID/MaskedKey/Status/DisabledCode 等）挂到 ModelChannel DTO，
// 零明文解密开销且不回填 channel.APIKey，防止列表/元数据查询触发整池 AES-GCM 解密或误用已禁用 Key。
func AttachChannelKeyMetaToDTO(channel *channelsdto.ModelChannel, keys []channelsdto.ChannelAPIKey) {
	if channel == nil {
		return
	}
	if len(keys) == 0 {
		channel.Keys = []channelsdto.ChannelAPIKey{}
		channel.APIKey = ""
		return
	}
	sanitized := make([]channelsdto.ChannelAPIKey, len(keys))
	for i, item := range keys {
		item.APIKey = ""
		sanitized[i] = item
	}
	channel.Keys = sanitized
	channel.APIKey = ""
}

// attachChannelKeysToDTO 将预加载的密钥池挂到 ModelChannel DTO；
// 仅投影首把 status=active 的明文 Key，严禁向 disabled / auto_disabled 死 Key 回退赋值。
func attachChannelKeysToDTO(channel *channelsdto.ModelChannel, keys []channelsdto.ChannelAPIKey) {
	if channel == nil {
		return
	}
	if keys == nil {
		keys = []channelsdto.ChannelAPIKey{}
	}
	channel.Keys = keys
	channel.APIKey = ""
	for _, item := range keys {
		if item.Status == channelsdto.ChannelKeyStatusActive && strings.TrimSpace(item.APIKey) != "" {
			channel.APIKey = item.APIKey
			return
		}
	}
}

func truncateKeyText(raw string, maxRunes int) string {
	trimmed := strings.TrimSpace(raw)
	runes := []rune(trimmed)
	if len(runes) <= maxRunes {
		return trimmed
	}
	return string(runes[:maxRunes])
}
