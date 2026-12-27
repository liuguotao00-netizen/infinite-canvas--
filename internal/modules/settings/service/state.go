package service

import (
	"encoding/json"
	"errors"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	settingsmodel "mfncanvas/internal/modules/settings/model"
	settingsrepository "mfncanvas/internal/modules/settings/repository"

	"gorm.io/gorm"
)

const (
	AgentSkillsInitialized               = string(settingsdto.SettingKeyAgentSkillsInitialized)
	CreativeWorkflowsOfficialInitialized = string(settingsdto.SettingKeyCreativeWorkflowsOfficialInitialized)
	CreditPolicy                         = string(settingsdto.SettingKeyCreditPolicy)
	AutoRefund                           = string(settingsdto.SettingKeyBillingAutoRefund)
)

func Initialized(db *gorm.DB, key string) (bool, error) {
	_, ok, err := settingsrepository.NewStore(db).GetSettingByKey(key)
	return ok, err
}
func MarkInitialized(tx *gorm.DB, key, current string) error {
	return settingsrepository.NewStore(tx).SaveSettingByKey(key, []byte("true"), current)
}

type Policy struct {
	Value     json.RawMessage
	UpdatedAt string
}

func ReadPolicy(db *gorm.DB, key string) (Policy, bool, error) {
	var item settingsmodel.Setting
	err := db.Select("value", "updated_at").Where("key = ?", key).Take(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Policy{}, false, nil
	}
	if err != nil {
		return Policy{}, false, err
	}
	return Policy{Value: append(json.RawMessage(nil), item.Value...), UpdatedAt: item.UpdatedAt}, true, nil
}
func WritePolicy(db *gorm.DB, key string, value json.RawMessage, now string) error {
	return settingsrepository.NewStore(db).SaveSettingByKey(key, value, now)
}
