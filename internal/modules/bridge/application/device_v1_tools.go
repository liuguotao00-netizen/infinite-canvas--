package application

import (
	"context"
	"encoding/json"
	"strings"

	bridgedto "mfncanvas/internal/modules/bridge/dto"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/userprincipal"
)

// DeviceListModels 查询绑定账号可用的逻辑模型与媒体候选模型目录。
func (s *Service) DeviceListModels(ctx context.Context, dev bridgedto.AuthenticatedDevice, capability, search string) (bridgedto.ModelListResponse, error) {
	if err := s.requireActiveDevice(ctx, dev); err != nil {
		return bridgedto.ModelListResponse{}, err
	}
	return s.listModelsForUser(ctx, dev.UserID, capability, search)
}

func (s *Service) listModelsForUser(ctx context.Context, userID, capability, search string) (bridgedto.ModelListResponse, error) {
	capFilter := strings.ToLower(strings.TrimSpace(capability))
	kw := strings.ToLower(strings.TrimSpace(search))
	channels := s.deps.ChannelsApp.WithContext(ctx)
	logical, err := channels.PublicLogicalModelsForUser(userprincipal.Actor{ID: userID, Role: "user"}, nil)
	if err != nil {
		return bridgedto.ModelListResponse{}, err
	}
	items := make([]bridgedto.ModelItemView, 0, len(logical))
	seen := make(map[string]struct{}, len(logical))
	for _, m := range logical {
		if !m.Available {
			continue
		}
		capName := strings.ToLower(strings.TrimSpace(m.Capability))
		if capFilter != "" && capName != capFilter {
			continue
		}
		if kw != "" {
			hay := strings.ToLower(m.Name + " " + m.Code + " " + m.ID + " " + m.Description + " " + capName)
			if !strings.Contains(hay, kw) {
				continue
			}
		}
		var bounds map[string]any
		if raw, mErr := json.Marshal(m.CapabilitySpec); mErr == nil {
			_ = json.Unmarshal(raw, &bounds)
		}
		key := m.Code
		if key == "" {
			key = m.ID
		}
		items = append(items, bridgedto.ModelItemView{
			ID:               m.ID,
			LogicalModelID:   m.ID,
			ModelKey:         key,
			DisplayName:      m.Name,
			Capability:       m.Capability,
			Description:      m.Description,
			BillingMode:      m.BillingMode,
			CapabilityBounds: bounds,
			Parameters:       m.DefaultOptions,
		})
		seen[m.ID] = struct{}{}
	}
	modes := []string{"image", "video", "audio"}
	if capFilter == "image" || capFilter == "video" || capFilter == "audio" {
		modes = []string{capFilter}
	} else if capFilter != "" {
		modes = nil
	}
	for _, mode := range modes {
		cands, cErr := channels.ListAgentMediaCandidates(userID, mode, search, "", nil)
		if cErr != nil {
			continue
		}
		for _, c := range cands {
			cm := c.ToMap()
			lid, _ := cm["logicalModelId"].(string)
			if lid != "" {
				if _, exists := seen[lid]; exists {
					continue
				}
			}
			mk, _ := cm["modelKey"].(string)
			cid, _ := cm["channelId"].(string)
			id := lid
			if id == "" {
				id = cid + ":" + mk
			}
			if _, exists := seen[id]; exists {
				continue
			}
			seen[id] = struct{}{}
			dn, _ := cm["displayName"].(string)
			prov, _ := cm["provider"].(string)
			items = append(items, bridgedto.ModelItemView{
				ID:               id,
				LogicalModelID:   lid,
				ModelKey:         mk,
				DisplayName:      dn,
				Capability:       mode,
				Provider:         prov,
				ChannelID:        cid,
				CapabilityBounds: cm,
			})
		}
	}
	return bridgedto.ModelListResponse{Models: items, Total: len(items)}, nil
}

// DeviceGetModelSchema 按模型 ID、Code 或名称读取实时能力边界与参数 Schema。
func (s *Service) DeviceGetModelSchema(ctx context.Context, dev bridgedto.AuthenticatedDevice, modelRef string) (bridgedto.ModelSchemaResponse, error) {
	if err := s.requireActiveDevice(ctx, dev); err != nil {
		return bridgedto.ModelSchemaResponse{}, err
	}
	return s.getModelSchemaForUser(ctx, dev.UserID, modelRef)
}

func (s *Service) getModelSchemaForUser(ctx context.Context, userID, modelRef string) (bridgedto.ModelSchemaResponse, error) {
	list, err := s.listModelsForUser(ctx, userID, "", "")
	if err != nil {
		return bridgedto.ModelSchemaResponse{}, err
	}
	target := strings.TrimSpace(modelRef)
	for _, item := range list.Models {
		if item.ID == target || item.LogicalModelID == target || item.ModelKey == target || strings.EqualFold(item.DisplayName, target) {
			return bridgedto.ModelSchemaResponse{Model: item}, nil
		}
	}
	return bridgedto.ModelSchemaResponse{}, kernel.NotFound("未找到可用模型: " + target)
}
