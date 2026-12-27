package repository

import (
	"encoding/json"
	"errors"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// GetModelGroupOrderRaw 读取 settings 表中指定 key 的原始 JSON（供渠道分组排序持久化，不跨模块依赖 settings/service）。
func (store *Store) GetModelGroupOrderRaw(key string) (json.RawMessage, bool, error) {
	return store.getModelGroupOrderRaw(key, false)
}

// GetModelGroupOrderRawLocked 在事务内加 FOR UPDATE 行锁读取 settings 表中指定 key 的原始 JSON，防止并发覆盖丢失。
func (store *Store) GetModelGroupOrderRawLocked(key string) (json.RawMessage, bool, error) {
	return store.getModelGroupOrderRaw(key, true)
}

func (store *Store) getModelGroupOrderRaw(key string, forUpdate bool) (json.RawMessage, bool, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, false, nil
	}
	var row struct {
		Value []byte `gorm:"column:value"`
	}
	tx := store.DB().Table("settings").Select("value").Where("key = ?", key)
	if forUpdate {
		tx = tx.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	err := tx.First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return append(json.RawMessage(nil), row.Value...), true, nil
}

// SaveModelGroupOrderRaw 以 UPSERT 写入 settings 表中指定 key 的原始 JSON（事务内透传 tx）。
func (store *Store) SaveModelGroupOrderRaw(key string, value json.RawMessage, updatedAt string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("设置键不能为空")
	}
	const sql = `
INSERT INTO settings (key, value, created_at, updated_at)
VALUES (?, ?, ?, ?)
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = EXCLUDED.updated_at
`
	return store.DB().Exec(sql, key, []byte(value), updatedAt, updatedAt).Error
}
