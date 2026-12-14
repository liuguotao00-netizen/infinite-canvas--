package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

type ChannelCatalogStatus struct {
	Items  []ChannelModelCatalogItem `json:"items"`
	ReadAt *time.Time                `json:"readAt,omitempty"`
	Stale  bool                      `json:"stale"`
}

type ChannelCatalogDiff struct {
	Items          []ChannelModelCatalogItem `json:"items"`
	Added          []string                  `json:"added"`
	Retained       []string   `json:"retained"`
	Missing        []string   `json:"missing"`
	Disabled       []string   `json:"disabled"`
	Unavailable    []string   `json:"unavailable"`
	FirstRead      bool       `json:"firstRead"`
	BaselineReset  bool       `json:"baselineReset"`
	ReadAt         time.Time  `json:"readAt"`
	PreviousReadAt *time.Time `json:"previousReadAt,omitempty"`
}

type AdminChannelModelImportResult struct {
	Models []string `json:"models"`
	Added  int64    `json:"added"`
}

func channelCatalogDigest(channel model.ModelChannel) string {
	data, _ := json.Marshal([]string{
		strings.TrimSpace(channel.BaseURL),
		normalizeChannelAPIFormat(channel.APIFormat),
		strings.TrimSpace(channel.APIKey),
	})
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func channelModelCatalogKey(value string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(value), "models/"))
}

func retiredChannelModelKeys(raw string) map[string]bool {
	result := map[string]bool{}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return result
	}
	var values []string
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return result
	}
	for _, value := range values {
		if key := channelModelCatalogKey(value); key != "" {
			result[key] = true
		}
	}
	return result
}

func uniqueNonEmptySorted(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func loadAdminSystemChannel(channelID string) (model.ModelChannel, error) {
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return model.ModelChannel{}, BadAuthRequest("渠道不存在")
	}
	channel, found, err := repository.GetModelChannel(channelID)
	if err != nil {
		return model.ModelChannel{}, err
	}
	if !found {
		return model.ModelChannel{}, BadAuthRequest("渠道不存在")
	}
	return normalizeModelChannel(channel), nil
}

func AdminChannelCatalogStatus(actor model.AuthUser, channelID string) (*ChannelCatalogStatus, error) {
	if actor.Role != model.UserRoleAdmin {
		return nil, ForbiddenError("需要管理员权限")
	}
	channel, err := loadAdminSystemChannel(channelID)
	if err != nil {
		return nil, err
	}
	result := &ChannelCatalogStatus{Items: []ChannelModelCatalogItem{}}
	snapshot, err := repository.GetChannelCatalogSnapshot(channel.ID)
	if err != nil {
		return nil, err
	}
	if snapshot == nil {
		return result, nil
	}
	if err := json.Unmarshal([]byte(snapshot.ModelsJSON), &result.Items); err != nil {
		return nil, err
	}
	if result.Items == nil {
		result.Items = []ChannelModelCatalogItem{}
	}
	readAt := snapshot.ReadAt
	result.ReadAt = &readAt
	result.Stale = snapshot.SourceDigest != channelCatalogDigest(channel)
	return result, nil
}

func ReadAdminChannelCatalog(actor model.AuthUser, channelID string) (*ChannelCatalogDiff, error) {
	if actor.Role != model.UserRoleAdmin {
		return nil, ForbiddenError("需要管理员权限")
	}
	channel, err := loadAdminSystemChannel(channelID)
	if err != nil {
		return nil, err
	}
	started := time.Now().UTC()
	catalogItems, err := fetchAdminChannelModelCatalog(channel)
	if err != nil {
		return nil, err
	}
	catalogItems = uniqueSortedCatalogItems(catalogItems)
	result := &ChannelCatalogDiff{
		Items: catalogItems, Added: []string{}, Retained: []string{}, Missing: []string{},
		Disabled: []string{}, Unavailable: []string{}, ReadAt: time.Now().UTC(),
	}
	digest := channelCatalogDigest(channel)

	previous, err := repository.GetChannelCatalogSnapshot(channel.ID)
	if err != nil {
		return nil, err
	}
	result.FirstRead = previous == nil
	old := map[string]bool{}
	if previous != nil {
		if previous.ReadAt.After(started) {
			return nil, BadAuthRequest("同一渠道的模型目录已刷新，请重新读取")
		}
		prevReadAt := previous.ReadAt
		result.PreviousReadAt = &prevReadAt
		result.BaselineReset = previous.SourceDigest != digest
		if !result.BaselineReset {
			var prevItems []ChannelModelCatalogItem
			if err := json.Unmarshal([]byte(previous.ModelsJSON), &prevItems); err != nil {
				return nil, err
			}
			for _, item := range prevItems {
				if id := strings.TrimSpace(item.ID); id != "" {
					old[id] = true
				}
			}
		}
	}
	available := make(map[string]bool, len(catalogItems))
	for _, item := range catalogItems {
		id := item.ID
		available[id] = true
		if old[id] {
			result.Retained = append(result.Retained, id)
			delete(old, id)
		} else {
			result.Added = append(result.Added, id)
		}
	}
	for name := range old {
		result.Missing = append(result.Missing, name)
	}
	sort.Strings(result.Missing)

	channelModels, err := repository.ListChannelModelsByChannelID(channel.ID)
	if err != nil {
		return nil, err
	}
	for _, item := range channelModels {
		upstream := adminFirstNonEmpty(item.ProviderModelKey, item.ModelKey)
		if available[upstream] {
			continue
		}
		result.Unavailable = append(result.Unavailable, item.ModelKey)
		if !item.Enabled {
			continue
		}
		if _, ok, err := repository.SetChannelModelEnabled(item.ID, false); err != nil {
			return nil, err
		} else if !ok {
			return nil, BadAuthRequest("停用上游已消失模型失败：" + item.ModelKey)
		}
		result.Disabled = append(result.Disabled, item.ModelKey)
	}

	encoded, err := json.Marshal(catalogItems)
	if err != nil {
		return nil, err
	}
	if err := repository.SaveChannelCatalogSnapshot(&model.ChannelCatalogSnapshot{
		ChannelID: channel.ID, SourceDigest: digest, ModelsJSON: string(encoded), ReadAt: result.ReadAt,
	}); err != nil {
		return nil, err
	}
	if len(result.Disabled) > 0 {
		_ = refreshChannelModelsCache(channel.ID)
	}
	return result, nil
}

func ImportAdminChannelModels(actor model.AuthUser, channelID string, selected []string) (*AdminChannelModelImportResult, error) {
	if actor.Role != model.UserRoleAdmin {
		return nil, ForbiddenError("需要管理员权限")
	}
	channel, err := loadAdminSystemChannel(channelID)
	if err != nil {
		return nil, err
	}
	diff, err := ReadAdminChannelCatalog(actor, channel.ID)
	if err != nil {
		return nil, err
	}
	if len(selected) == 0 {
		return nil, BadAuthRequest("请至少选择一个要导入的模型")
	}
	if len(selected) > 500 {
		return nil, BadAuthRequest("单次最多导入 500 个模型")
	}
	catalogByKey := make(map[string]ChannelModelCatalogItem, len(diff.Items))
	available := make(map[string]string, len(diff.Items))
	for _, item := range diff.Items {
		key := channelModelCatalogKey(item.ID)
		available[key] = item.ID
		catalogByKey[key] = item
	}
	chosen := make([]string, 0, len(selected))
	seen := map[string]struct{}{}
	for _, rawName := range selected {
		name := strings.TrimPrefix(strings.TrimSpace(rawName), "models/")
		key := channelModelCatalogKey(name)
		if key == "" {
			continue
		}
		canonical, ok := available[key]
		if !ok {
			return nil, BadAuthRequest("所选模型不在上游模型目录中：" + name)
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		chosen = append(chosen, canonical)
	}
	if len(chosen) == 0 {
		return nil, BadAuthRequest("请至少选择一个有效的模型")
	}

	existing, err := repository.ListChannelModelsByChannelID(channel.ID)
	if err != nil {
		return nil, err
	}
	known := map[string]struct{}{}
	for _, item := range existing {
		providerKey := adminFirstNonEmpty(item.ProviderModelKey, item.ModelKey)
		known[channelModelCatalogKey(providerKey)] = struct{}{}
	}
	retired := retiredChannelModelKeys(channel.RetiredModelsJSON)
	missing := make([]model.ChannelModel, 0, len(chosen))
	now := time.Now()
	for _, name := range chosen {
		key := channelModelCatalogKey(name)
		if _, ok := known[key]; ok || retired[key] {
			continue
		}
		displayName := "未分类"
		capability := ""
		catalogModelKey := name
		if cat, ok := catalogByKey[key]; ok {
			catalogModelKey = cat.ID
			if strings.TrimSpace(cat.DisplayName) != "" {
				displayName = strings.TrimSpace(cat.DisplayName)
			}
			capability = cat.ModelType
		}
		missing = append(missing, model.ChannelModel{
			ID: uuid.NewString(), ChannelID: channel.ID, ModelKey: name, ProviderModelKey: name,
			DisplayName: displayName, CatalogModelKey: catalogModelKey, BillingMode: "fixed_request",
			Enabled: false, PriceConfigured: false, PriceVersion: 1, Capability: capability, Protocol: "",
			CreatedAt: now, UpdatedAt: now,
		})
		known[key] = struct{}{}
	}
	added, err := repository.CreateMissingChannelModels(missing)
	if err != nil {
		return nil, err
	}
	if added > 0 {
		_ = refreshChannelModelsCache(channel.ID)
	}
	return &AdminChannelModelImportResult{Models: chosen, Added: added}, nil
}

func AdminSetChannelRetiredModels(actor model.AuthUser, channelID string, models []string) ([]string, error) {
	if actor.Role != model.UserRoleAdmin {
		return nil, ForbiddenError("需要管理员权限")
	}
	channel, err := loadAdminSystemChannel(channelID)
	if err != nil {
		return nil, err
	}
	cleaned := uniqueNonEmptySorted(models)
	encoded, err := json.Marshal(cleaned)
	if err != nil {
		return nil, err
	}
	if err := repository.UpdateModelChannelRetiredModels(channel.ID, string(encoded)); err != nil {
		return nil, err
	}
	return cleaned, nil
}
