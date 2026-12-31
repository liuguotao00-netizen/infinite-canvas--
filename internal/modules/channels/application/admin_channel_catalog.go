package application

import (
	"encoding/json"
	"gorm.io/gorm"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsmodel "mfncanvas/internal/modules/channels/model"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/kernel"
)

// AdminChannelCatalogStatus 读取渠道上游目录快照状态。
func (svc Service) AdminChannelCatalogStatus(actor Actor, channelID string) (*channelssvc.ChannelCatalogStatus, error) {
	store := svc.store
	if err := requireAdminChannelActor(actor); err != nil {
		return nil, err
	}
	channel, err := svc.loadAdminSystemChannel(channelID)
	if err != nil {
		return nil, err
	}
	result := &channelssvc.ChannelCatalogStatus{Models: []string{}}
	snapshot, err := channelsrepository.NewStore(store).GetChannelCatalogSnapshot(channel.ID)
	if err != nil {
		return nil, err
	}
	if snapshot == nil {
		return result, nil
	}
	models, err := channelssvc.ParseSnapshotModelIDs(snapshot.ModelsJSON)
	if err != nil {
		return nil, err
	}
	result.Models = models
	readAt := snapshot.ReadAt
	result.ReadAt = &readAt
	result.Stale = snapshot.SourceDigest != channelssvc.ChannelCatalogDigest(channel)
	return result, nil
}

// ReadAdminChannelCatalog 拉取上游目录并与基线对比，自动停用消失的模型。
func (svc Service) ReadAdminChannelCatalog(actor Actor, channelID string) (*channelssvc.ChannelCatalogDiff, error) {
	store := svc.store
	if err := requireAdminChannelActor(actor); err != nil {
		return nil, err
	}
	channel, err := svc.loadAdminSystemChannel(channelID)
	if err != nil {
		return nil, err
	}
	started := time.Now().UTC()
	fetchChannel := channel
	// 优先通过 AcquireChannelRuntime 选取健康单 Key 发起上游目录拉取，避免使用已停用/熔断密钥或全池解密。
	rt, found, rtErr := svc.AcquireChannelRuntime(svc.requestContext(), store, channel.ID, channelssvc.KeySelectOptions{})
	if rtErr != nil {
		return nil, rtErr
	}
	if found && strings.TrimSpace(rt.APIKey) != "" {
		fetchChannel.APIKey = rt.APIKey
	}
	catalog, err := svc.fetchAdminChannelModelCatalog(svc.requestContext(), fetchChannel, nil)
	if err != nil {
		return nil, err
	}
	models := channelssvc.ChannelModelIDs(catalog)
	result := &channelssvc.ChannelCatalogDiff{
		Models: models, Added: []string{}, Retained: []string{}, Missing: []string{},
		Disabled: []string{}, Unavailable: []string{}, ReadAt: time.Now().UTC(),
	}
	digest := channelssvc.ChannelCatalogDigest(channel)

	previous, err := channelsrepository.NewStore(store).GetChannelCatalogSnapshot(channel.ID)
	if err != nil {
		return nil, err
	}
	result.FirstRead = previous == nil
	old := map[string]bool{}
	if previous != nil {
		if previous.ReadAt.After(started) {
			return nil, kernel.BadRequest("同一渠道的模型目录已刷新，请重新读取")
		}
		prevReadAt := previous.ReadAt
		result.PreviousReadAt = &prevReadAt
		result.BaselineReset = previous.SourceDigest != digest
		if !result.BaselineReset {
			prevNames, parseErr := channelssvc.ParseSnapshotModelIDs(previous.ModelsJSON)
			if parseErr != nil {
				return nil, parseErr
			}
			for _, name := range prevNames {
				old[name] = true
			}
		}
	}
	available := make(map[string]bool, len(models))
	for _, name := range models {
		available[name] = true
		if old[name] {
			result.Retained = append(result.Retained, name)
			delete(old, name)
		} else {
			result.Added = append(result.Added, name)
		}
	}
	for name := range old {
		result.Missing = append(result.Missing, name)
	}
	sort.Strings(result.Missing)

	// 停用上游已消失模型与目录快照写入同事务，并留审计、失效路由缓存。
	err = svc.mutateCatalog(actor, "channel.catalog.read", "model_channel", channel.ID, "读取上游模型目录并停用已消失模型", nil, func(store *gorm.DB) error {
		channelModels, err := channelsrepository.NewStore(store).ListChannelModelsByChannelID(channel.ID)
		if err != nil {
			return err
		}
		for i := range channelModels {
			if err := channelsrepository.NewStore(store).AttachChannelModelPriceTiers(&channelModels[i]); err != nil {
				return err
			}
			item := channelModels[i]
			upstream := channelssvc.AdminFirstNonEmpty(item.ProviderModelKey, item.ModelKey)
			removed := !available[upstream]
			for _, tier := range item.PriceTiers {
				if !tier.Enabled {
					continue
				}
				tierUpstream := channelssvc.AdminFirstNonEmpty(tier.ProviderModelKey, upstream)
				if !available[tierUpstream] {
					removed = true
					break
				}
			}
			if !removed {
				continue
			}
			result.Unavailable = append(result.Unavailable, item.ModelKey)
			if !item.Enabled {
				continue
			}
			if _, ok, err := channelsrepository.NewStore(store).SetChannelModelEnabled(item.ID, false); err != nil {
				return err
			} else if !ok {
				return kernel.BadRequest("停用上游已消失模型失败：" + item.ModelKey)
			}
			result.Disabled = append(result.Disabled, item.ModelKey)
		}

		encoded, err := json.Marshal(models)
		if err != nil {
			return err
		}
		if err := channelsrepository.NewStore(store).SaveChannelCatalogSnapshot(&channelsmodel.ChannelCatalogSnapshot{
			ChannelID: channel.ID, SourceDigest: digest, ModelsJSON: string(encoded), ReadAt: result.ReadAt,
		}); err != nil {
			return err
		}
		if len(result.Disabled) > 0 {
			return channelssvc.RefreshChannelModelsCache(store, channel.ID)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ImportAdminChannelModels 把选中的上游目录条目导入 channel_models（新增行默认停用）。
func (svc Service) ImportAdminChannelModels(actor Actor, channelID string, selected []string) (*channelssvc.AdminChannelModelImportResult, error) {
	store := svc.store
	if err := requireAdminChannelActor(actor); err != nil {
		return nil, err
	}
	channel, err := svc.loadAdminSystemChannel(channelID)
	if err != nil {
		return nil, err
	}
	diff, err := svc.ReadAdminChannelCatalog(actor, channelID)
	if err != nil {
		return nil, err
	}
	catalogIDs := diff.Models
	if len(selected) == 0 {
		return nil, kernel.BadRequest("请至少选择一个要导入的模型")
	}
	if len(selected) > 500 {
		return nil, kernel.BadRequest("单次最多导入 500 个模型")
	}
	available := make(map[string]string, len(catalogIDs))
	for _, name := range catalogIDs {
		key := channelssvc.ChannelModelCatalogKey(name)
		available[key] = name
	}
	chosen := make([]string, 0, len(selected))
	seen := map[string]struct{}{}
	for _, rawName := range selected {
		name := strings.TrimPrefix(strings.TrimSpace(rawName), "models/")
		key := channelssvc.ChannelModelCatalogKey(name)
		if key == "" {
			continue
		}
		canonical, ok := available[key]
		if !ok {
			return nil, kernel.BadRequest("所选模型不在上游模型目录中：" + name)
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		chosen = append(chosen, canonical)
	}
	if len(chosen) == 0 {
		return nil, kernel.BadRequest("请至少选择一个有效的模型")
	}

	existing, err := channelsrepository.NewStore(store).ListChannelModelsByChannelID(channel.ID)
	if err != nil {
		return nil, err
	}
	known := map[string]struct{}{}
	for _, item := range existing {
		providerKey := channelssvc.AdminFirstNonEmpty(item.ProviderModelKey, item.ModelKey)
		known[channelssvc.ChannelModelCatalogKey(providerKey)] = struct{}{}
	}
	missing := make([]channelsdto.ChannelModel, 0, len(chosen))
	now := time.Now()
	for _, name := range chosen {
		key := channelssvc.ChannelModelCatalogKey(name)
		if _, ok := known[key]; ok {
			continue
		}
		missing = append(missing, channelsdto.ChannelModel{
			ID: uuid.NewString(), ChannelID: channel.ID, ModelKey: name, ProviderModelKey: name,
			DisplayName: "未分类", CatalogModelKey: name, BillingMode: "fixed_request",
			Enabled: false, PriceConfigured: false, PriceVersion: 1, Capability: "", Protocol: "",
			CreatedAt: now, UpdatedAt: now,
		})
		known[key] = struct{}{}
	}
	var added int64
	err = svc.mutateCatalog(actor, "channel_model.import", "model_channel", channel.ID, "导入上游渠道模型", map[string]any{"models": chosen}, func(tx *gorm.DB) (err error) {
		if added, err = channelsrepository.NewStore(tx).CreateMissingChannelModels(missing); err != nil {
			return err
		}
		if added > 0 {
			return channelssvc.RefreshChannelModelsCache(tx, channel.ID)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &channelssvc.AdminChannelModelImportResult{Models: chosen, Added: added}, nil
}
