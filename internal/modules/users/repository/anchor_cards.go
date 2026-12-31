package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	storagedto "mfncanvas/internal/modules/storage/dto"
	usersdto "mfncanvas/internal/modules/users/dto"
	usersmodel "mfncanvas/internal/modules/users/model"
	"mfncanvas/internal/platform/database"

	"gorm.io/gorm"
)

const (
	defaultAnchorCardPageLimit = 50
	maxAnchorCardPageLimit     = 200
)

func normalizeAnchorCardPagination(limit, offset int) (int, int) {
	if limit <= 0 {
		limit = defaultAnchorCardPageLimit
	}
	if limit > maxAnchorCardPageLimit {
		limit = maxAnchorCardPageLimit
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

func escapeAnchorCardLike(raw string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.ToLower(strings.TrimSpace(raw)))
}

// ListCharacterCards 按更新时间倒序分页查询指定用户的角色卡，支持关键词模糊检索。
func (store *Store) ListCharacterCards(ctx context.Context, userID string, filter usersdto.CharacterCardListFilter) ([]usersmodel.CharacterCard, int64, error) {
	limit, offset := normalizeAnchorCardPagination(filter.Limit, filter.Offset)
	query := store.DB().WithContext(ctx).Model(&usersmodel.CharacterCard{}).Where("user_id = ?", userID)
	if q := escapeAnchorCardLike(filter.Query); q != "" {
		pattern := "%" + q + "%"
		query = query.Where(
			`(LOWER(name) LIKE ? ESCAPE '\' OR LOWER(role) LIKE ? ESCAPE '\' OR LOWER(definition_json) LIKE ? ESCAPE '\')`,
			pattern, pattern, pattern,
		)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var records []usersmodel.CharacterCard
	if err := query.Order("updated_at DESC, id DESC").Offset(offset).Limit(limit).Find(&records).Error; err != nil {
		return nil, 0, err
	}
	return records, total, nil
}

// CountCharacterCardsTx 在调用方事务内统计指定用户的角色卡总数，用于校验单账号上限。
func (store *Store) CountCharacterCardsTx(ctx context.Context, tx *gorm.DB, userID string) (int64, error) {
	if tx == nil {
		return 0, errors.New("统计角色卡缺少事务连接")
	}
	var count int64
	err := tx.WithContext(ctx).Model(&usersmodel.CharacterCard{}).Where("user_id = ?", userID).Count(&count).Error
	return count, err
}

// GetCharacterCard 按用户与 ID 查询单条角色卡。
func (store *Store) GetCharacterCard(ctx context.Context, userID, id string) (usersmodel.CharacterCard, bool, error) {
	var record usersmodel.CharacterCard
	err := store.DB().WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return usersmodel.CharacterCard{}, false, nil
	}
	if err != nil {
		return usersmodel.CharacterCard{}, false, err
	}
	return record, true, nil
}

// GetCharacterCardForUpdateTx 在事务内以 FOR UPDATE 锁定单条角色卡行，用于乐观锁校验与并发更新串行。
func (store *Store) GetCharacterCardForUpdateTx(ctx context.Context, tx *gorm.DB, userID, id string) (usersmodel.CharacterCard, bool, error) {
	if tx == nil {
		return usersmodel.CharacterCard{}, false, errors.New("锁定角色卡缺少事务连接")
	}
	var record usersmodel.CharacterCard
	err := lockRowsForUpdate(tx.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID)).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return usersmodel.CharacterCard{}, false, nil
	}
	if err != nil {
		return usersmodel.CharacterCard{}, false, err
	}
	return record, true, nil
}

// CreateCharacterCardTx 在同一事务内插入角色卡并按已验权的结构化资源 ID 列表同步 resource_references，
// 严禁对 definition_json 全文正则扫描，防止文本字段注入他人 resource:<uuid> 阻断他人 GC。
func (store *Store) CreateCharacterCardTx(ctx context.Context, tx *gorm.DB, record usersmodel.CharacterCard, verifiedResourceIDs []string) (usersmodel.CharacterCard, error) {
	if tx == nil {
		return usersmodel.CharacterCard{}, errors.New("创建角色卡缺少事务连接")
	}
	scopedTx := tx.WithContext(ctx)
	if err := scopedTx.Create(&record).Error; err != nil {
		return usersmodel.CharacterCard{}, err
	}
	if err := database.SyncResourceReferencesTx(scopedTx, storagedto.ResourceReferenceOwnerCharacterCard, record.ID, record.UserID, verifiedResourceIDs, time.Now().UTC()); err != nil {
		return usersmodel.CharacterCard{}, err
	}
	return record, nil
}

// UpdateCharacterCardTx 在同一事务内更新角色卡并按已验权的结构化资源 ID 列表同步 resource_references。
func (store *Store) UpdateCharacterCardTx(ctx context.Context, tx *gorm.DB, record usersmodel.CharacterCard, verifiedResourceIDs []string) (usersmodel.CharacterCard, error) {
	if tx == nil {
		return usersmodel.CharacterCard{}, errors.New("更新角色卡缺少事务连接")
	}
	scopedTx := tx.WithContext(ctx)
	if err := scopedTx.Save(&record).Error; err != nil {
		return usersmodel.CharacterCard{}, err
	}
	if err := database.SyncResourceReferencesTx(scopedTx, storagedto.ResourceReferenceOwnerCharacterCard, record.ID, record.UserID, verifiedResourceIDs, time.Now().UTC()); err != nil {
		return usersmodel.CharacterCard{}, err
	}
	return record, nil
}

// DeleteCharacterCardTx 在同一事务内删除角色卡并清空其全部 resource_references。
func (store *Store) DeleteCharacterCardTx(ctx context.Context, tx *gorm.DB, userID, id string) (bool, error) {
	if tx == nil {
		return false, errors.New("删除角色卡缺少事务连接")
	}
	scopedTx := tx.WithContext(ctx)
	result := scopedTx.Where("id = ? AND user_id = ?", id, userID).Delete(&usersmodel.CharacterCard{})
	if result.Error != nil {
		return false, result.Error
	}
	if result.RowsAffected == 0 {
		return false, nil
	}
	if err := database.SyncResourceReferencesTx(scopedTx, storagedto.ResourceReferenceOwnerCharacterCard, id, userID, nil, time.Now().UTC()); err != nil {
		return false, err
	}
	return true, nil
}

// ListProductCards 按更新时间倒序分页查询指定用户的商品卡，支持关键词模糊检索。
func (store *Store) ListProductCards(ctx context.Context, userID string, filter usersdto.ProductCardListFilter) ([]usersmodel.ProductCard, int64, error) {
	limit, offset := normalizeAnchorCardPagination(filter.Limit, filter.Offset)
	query := store.DB().WithContext(ctx).Model(&usersmodel.ProductCard{}).Where("user_id = ?", userID)
	if q := escapeAnchorCardLike(filter.Query); q != "" {
		pattern := "%" + q + "%"
		query = query.Where(
			`(LOWER(name) LIKE ? ESCAPE '\' OR LOWER(definition_json) LIKE ? ESCAPE '\')`,
			pattern, pattern,
		)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var records []usersmodel.ProductCard
	if err := query.Order("updated_at DESC, id DESC").Offset(offset).Limit(limit).Find(&records).Error; err != nil {
		return nil, 0, err
	}
	return records, total, nil
}

// CountProductCardsTx 在调用方事务内统计指定用户的商品卡总数，用于校验单账号上限。
func (store *Store) CountProductCardsTx(ctx context.Context, tx *gorm.DB, userID string) (int64, error) {
	if tx == nil {
		return 0, errors.New("统计商品卡缺少事务连接")
	}
	var count int64
	err := tx.WithContext(ctx).Model(&usersmodel.ProductCard{}).Where("user_id = ?", userID).Count(&count).Error
	return count, err
}

// GetProductCard 按用户与 ID 查询单条商品卡。
func (store *Store) GetProductCard(ctx context.Context, userID, id string) (usersmodel.ProductCard, bool, error) {
	var record usersmodel.ProductCard
	err := store.DB().WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return usersmodel.ProductCard{}, false, nil
	}
	if err != nil {
		return usersmodel.ProductCard{}, false, err
	}
	return record, true, nil
}

// GetProductCardForUpdateTx 在事务内以 FOR UPDATE 锁定单条商品卡行，用于乐观锁校验与并发更新串行。
func (store *Store) GetProductCardForUpdateTx(ctx context.Context, tx *gorm.DB, userID, id string) (usersmodel.ProductCard, bool, error) {
	if tx == nil {
		return usersmodel.ProductCard{}, false, errors.New("锁定商品卡缺少事务连接")
	}
	var record usersmodel.ProductCard
	err := lockRowsForUpdate(tx.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID)).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return usersmodel.ProductCard{}, false, nil
	}
	if err != nil {
		return usersmodel.ProductCard{}, false, err
	}
	return record, true, nil
}

// CreateProductCardTx 在同一事务内插入商品卡并按已验权的结构化资源 ID 列表同步 resource_references。
func (store *Store) CreateProductCardTx(ctx context.Context, tx *gorm.DB, record usersmodel.ProductCard, verifiedResourceIDs []string) (usersmodel.ProductCard, error) {
	if tx == nil {
		return usersmodel.ProductCard{}, errors.New("创建商品卡缺少事务连接")
	}
	scopedTx := tx.WithContext(ctx)
	if err := scopedTx.Create(&record).Error; err != nil {
		return usersmodel.ProductCard{}, err
	}
	if err := database.SyncResourceReferencesTx(scopedTx, storagedto.ResourceReferenceOwnerProductCard, record.ID, record.UserID, verifiedResourceIDs, time.Now().UTC()); err != nil {
		return usersmodel.ProductCard{}, err
	}
	return record, nil
}

// UpdateProductCardTx 在同一事务内更新商品卡并按已验权的结构化资源 ID 列表同步 resource_references。
func (store *Store) UpdateProductCardTx(ctx context.Context, tx *gorm.DB, record usersmodel.ProductCard, verifiedResourceIDs []string) (usersmodel.ProductCard, error) {
	if tx == nil {
		return usersmodel.ProductCard{}, errors.New("更新商品卡缺少事务连接")
	}
	scopedTx := tx.WithContext(ctx)
	if err := scopedTx.Save(&record).Error; err != nil {
		return usersmodel.ProductCard{}, err
	}
	if err := database.SyncResourceReferencesTx(scopedTx, storagedto.ResourceReferenceOwnerProductCard, record.ID, record.UserID, verifiedResourceIDs, time.Now().UTC()); err != nil {
		return usersmodel.ProductCard{}, err
	}
	return record, nil
}

// DeleteProductCardTx 在同一事务内删除商品卡并清空其全部 resource_references。
func (store *Store) DeleteProductCardTx(ctx context.Context, tx *gorm.DB, userID, id string) (bool, error) {
	if tx == nil {
		return false, errors.New("删除商品卡缺少事务连接")
	}
	scopedTx := tx.WithContext(ctx)
	result := scopedTx.Where("id = ? AND user_id = ?", id, userID).Delete(&usersmodel.ProductCard{})
	if result.Error != nil {
		return false, result.Error
	}
	if result.RowsAffected == 0 {
		return false, nil
	}
	if err := database.SyncResourceReferencesTx(scopedTx, storagedto.ResourceReferenceOwnerProductCard, id, userID, nil, time.Now().UTC()); err != nil {
		return false, err
	}
	return true, nil
}

// UnbindVoiceFromCharacterCardsTx 在同一事务内解绑同用户关联指定音色键（音色记录 ID 或 provider voiceId）的全部角色卡：
// 锁定命中角色卡行，清空 voice_id 列及 definition_json 中的 voiceId 字段并递增 revision，避免音色删除后角色卡悬空引用。
func (store *Store) UnbindVoiceFromCharacterCardsTx(ctx context.Context, tx *gorm.DB, userID string, voiceKeys []string) error {
	if tx == nil {
		return errors.New("解绑角色卡音色缺少事务连接")
	}
	userID = strings.TrimSpace(userID)
	keySet := make(map[string]struct{}, len(voiceKeys))
	cleanedKeys := make([]string, 0, len(voiceKeys))
	for _, raw := range voiceKeys {
		k := strings.TrimSpace(raw)
		if k == "" {
			continue
		}
		if _, dup := keySet[k]; dup {
			continue
		}
		keySet[k] = struct{}{}
		cleanedKeys = append(cleanedKeys, k)
	}
	if userID == "" || len(cleanedKeys) == 0 {
		return nil
	}
	scopedTx := tx.WithContext(ctx)
	var rows []usersmodel.CharacterCard
	if err := lockRowsForUpdate(
		scopedTx.Where("user_id = ? AND (voice_id IN ? OR definition_json LIKE ?)", userID, cleanedKeys, `%"voiceId"%`),
	).Order("id ASC").Find(&rows).Error; err != nil {
		return err
	}
	now := time.Now().UTC()
	for i := range rows {
		row := rows[i]
		changed := false
		if _, hit := keySet[strings.TrimSpace(row.VoiceID)]; hit {
			row.VoiceID = ""
			changed = true
		}
		if strings.TrimSpace(row.DefinitionJSON) != "" {
			var defMap map[string]any
			if err := json.Unmarshal([]byte(row.DefinitionJSON), &defMap); err == nil && defMap != nil {
				if rawVID, ok := defMap["voiceId"].(string); ok {
					if _, hit := keySet[strings.TrimSpace(rawVID)]; hit {
						delete(defMap, "voiceId")
						if encoded, mErr := json.Marshal(defMap); mErr == nil {
							row.DefinitionJSON = string(encoded)
							changed = true
						}
					}
				}
			}
		}
		if !changed {
			continue
		}
		row.Revision++
		row.UpdatedAt = now
		if err := scopedTx.Save(&row).Error; err != nil {
			return err
		}
	}
	return nil
}

// DeleteAllUserCardsTx 在调用方事务内批量删除指定用户的全部角色卡与商品卡（供删号/注销级联清理使用）。
func (store *Store) DeleteAllUserCardsTx(ctx context.Context, tx *gorm.DB, userID string) error {
	if tx == nil {
		return errors.New("清理用户锚点卡缺少事务连接")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil
	}
	scopedTx := tx.WithContext(ctx)
	if err := scopedTx.Where("user_id = ?", userID).Delete(&usersmodel.CharacterCard{}).Error; err != nil {
		return err
	}
	return scopedTx.Where("user_id = ?", userID).Delete(&usersmodel.ProductCard{}).Error
}
