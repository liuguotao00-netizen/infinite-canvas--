package application

import (
	"encoding/json"
	"fmt"
	"strings"

	"gorm.io/gorm"

	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	settingsdto "mfncanvas/internal/modules/settings/dto"
	"mfncanvas/internal/platform/kernel"
)

// AdminModelGroupOrder 读取后台与前台自定义分组排序配置（持久化在 settings 键 model_group_order_v1）。
func (svc Service) AdminModelGroupOrder(actor Actor) (channelssvc.ModelGroupOrderConfig, error) {
	if err := requireAdminChannelActor(actor); err != nil {
		return channelssvc.ModelGroupOrderConfig{}, err
	}
	return readModelGroupOrderConfig(svc.store, false)
}

// SaveAdminModelGroupOrder 保存后台模型管理页的分组排序，保持前台 displayGroupOrder 不变，同事务加行锁并写审计。
func (svc Service) SaveAdminModelGroupOrder(actor Actor, order []string) (channelssvc.ModelGroupOrderConfig, error) {
	if err := requireAdminChannelActor(actor); err != nil {
		return channelssvc.ModelGroupOrderConfig{}, err
	}
	normalized, err := channelssvc.NormalizeModelGroupOrder(order)
	if err != nil {
		return channelssvc.ModelGroupOrderConfig{}, err
	}
	var saved channelssvc.ModelGroupOrderConfig
	err = svc.mutateCatalog(actor, "model_group_order.update", "system_setting", string(settingsdto.SettingKeyModelGroupOrder), "调整后台模型分组顺序", map[string]any{
		"modelGroupOrder": normalized,
	}, func(tx *gorm.DB) error {
		current, readErr := readModelGroupOrderConfig(tx, true)
		if readErr != nil {
			return readErr
		}
		current.ModelGroupOrder = normalized
		if err := writeModelGroupOrderConfig(tx, current); err != nil {
			return err
		}
		saved = current
		return nil
	})
	if err != nil {
		return channelssvc.ModelGroupOrderConfig{}, err
	}
	return saved, nil
}

// SaveAdminDisplayGroupOrder 保存前台选模器一级聚合模型排序，保持后台 modelGroupOrder 不变，同事务加行锁并写审计。
func (svc Service) SaveAdminDisplayGroupOrder(actor Actor, order []string) (channelssvc.ModelGroupOrderConfig, error) {
	if err := requireAdminChannelActor(actor); err != nil {
		return channelssvc.ModelGroupOrderConfig{}, err
	}
	normalized, err := channelssvc.NormalizeModelGroupOrder(order)
	if err != nil {
		return channelssvc.ModelGroupOrderConfig{}, err
	}
	var saved channelssvc.ModelGroupOrderConfig
	err = svc.mutateCatalog(actor, "display_group_order.update", "system_setting", string(settingsdto.SettingKeyModelGroupOrder), "调整前台模型一级目录顺序", map[string]any{
		"displayGroupOrder": normalized,
	}, func(tx *gorm.DB) error {
		current, readErr := readModelGroupOrderConfig(tx, true)
		if readErr != nil {
			return readErr
		}
		current.DisplayGroupOrder = normalized
		if err := writeModelGroupOrderConfig(tx, current); err != nil {
			return err
		}
		saved = current
		return nil
	})
	if err != nil {
		return channelssvc.ModelGroupOrderConfig{}, err
	}
	return saved, nil
}

func readModelGroupOrderConfig(db *gorm.DB, forUpdate bool) (channelssvc.ModelGroupOrderConfig, error) {
	empty := channelssvc.ModelGroupOrderConfig{
		ModelGroupOrder:   []string{},
		DisplayGroupOrder: []string{},
	}
	repo := channelsrepository.NewStore(db)
	var (
		raw   json.RawMessage
		found bool
		err   error
	)
	if forUpdate {
		raw, found, err = repo.GetModelGroupOrderRawLocked(string(settingsdto.SettingKeyModelGroupOrder))
	} else {
		raw, found, err = repo.GetModelGroupOrderRaw(string(settingsdto.SettingKeyModelGroupOrder))
	}
	if err != nil || !found || len(strings.TrimSpace(string(raw))) == 0 {
		return empty, err
	}
	var parsed channelssvc.ModelGroupOrderConfig
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return empty, fmt.Errorf("解析模型分组排序配置失败: %w", err)
	}
	if parsed.ModelGroupOrder == nil {
		parsed.ModelGroupOrder = []string{}
	}
	if parsed.DisplayGroupOrder == nil {
		parsed.DisplayGroupOrder = []string{}
	}
	return parsed, nil
}

func writeModelGroupOrderConfig(tx *gorm.DB, value channelssvc.ModelGroupOrderConfig) error {
	if value.ModelGroupOrder == nil {
		value.ModelGroupOrder = []string{}
	}
	if value.DisplayGroupOrder == nil {
		value.DisplayGroupOrder = []string{}
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return channelsrepository.NewStore(tx).SaveModelGroupOrderRaw(string(settingsdto.SettingKeyModelGroupOrder), encoded, kernel.Now())
}
