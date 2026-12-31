package agentadapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
	storagesvc "mfncanvas/internal/modules/storage/service"
	usersapp "mfncanvas/internal/modules/users/application"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/shared/anchorcard"
	"mfncanvas/internal/shared/userprincipal"
)

// AnchorCardAdapter 是唯一组合根中的锚点卡库适配器：
// 单向桥接 users/application 与 storage/service 至 agent/dto.AnchorCardPort，保持 agent 零业务模块依赖且不持有裸 *gorm.DB。
type AnchorCardAdapter struct {
	Users   usersapp.Service
	Storage *storagesvc.Service
}

var _ agentdto.AnchorCardPort = AnchorCardAdapter{}

type rankedAnchorCard struct {
	record    agentdto.AnchorCardRecord
	updatedAt string
}

// resolveActor 读取当前用户包含真实 Role 的 AuthUser 投影，确保管理员经 Agent 建卡享有配额豁免。
func (a AnchorCardAdapter) resolveActor(ctx context.Context, userID string) (userprincipal.AuthUser, error) {
	return a.Users.ResolveAuthUser(ctx, strings.TrimSpace(userID))
}

// SearchCards 按 kind 检索当前用户的跨画布角色卡库与商品卡库；
// 当 kind == "all" 时按 UpdatedAt DESC, ID DESC 归并排序后再截取 limit，避免商品卡被角色卡饿死。
func (a AnchorCardAdapter) SearchCards(ctx context.Context, req agentdto.AnchorCardSearchRequest) (agentdto.AnchorCardSearchResult, error) {
	actor := userprincipal.AuthUser{ID: strings.TrimSpace(req.UserID)}
	limit := req.Limit
	if limit <= 0 {
		limit = 8
	}
	if limit > 20 {
		limit = 20
	}
	ranked := make([]rankedAnchorCard, 0, limit*2)
	var total int

	if req.Kind == "character" || req.Kind == "all" {
		res, err := a.Users.ListCharacterCards(ctx, actor, usersdto.CharacterCardListFilter{
			Query: req.Query,
			Limit: limit,
		})
		if err != nil {
			return agentdto.AnchorCardSearchResult{}, err
		}
		total += int(res.Total)
		for _, item := range res.Items {
			ranked = append(ranked, rankedAnchorCard{
				record:    characterCardToAgentRecord(item),
				updatedAt: item.UpdatedAt,
			})
		}
	}

	if req.Kind == "product" || req.Kind == "all" {
		res, err := a.Users.ListProductCards(ctx, actor, usersdto.ProductCardListFilter{
			Query: req.Query,
			Limit: limit,
		})
		if err != nil {
			return agentdto.AnchorCardSearchResult{}, err
		}
		total += int(res.Total)
		for _, item := range res.Items {
			ranked = append(ranked, rankedAnchorCard{
				record:    productCardToAgentRecord(item),
				updatedAt: item.UpdatedAt,
			})
		}
	}

	if req.Kind == "all" && len(ranked) > 1 {
		sort.SliceStable(ranked, func(i, j int) bool {
			if ranked[i].updatedAt != ranked[j].updatedAt {
				return ranked[i].updatedAt > ranked[j].updatedAt
			}
			return ranked[i].record.ID > ranked[j].record.ID
		})
	}
	if len(ranked) > limit {
		ranked = ranked[:limit]
	}
	items := make([]agentdto.AnchorCardRecord, len(ranked))
	for i, entry := range ranked {
		items[i] = entry.record
	}
	return agentdto.AnchorCardSearchResult{Items: items, Total: total}, nil
}

// GetCard 读取当前用户的单条角色卡或商品卡记录。
func (a AnchorCardAdapter) GetCard(ctx context.Context, userID, kind, cardID string) (agentdto.AnchorCardRecord, error) {
	actor := userprincipal.AuthUser{ID: strings.TrimSpace(userID)}
	switch strings.TrimSpace(kind) {
	case "character":
		rec, err := a.Users.GetCharacterCard(ctx, actor, cardID)
		if err != nil {
			return agentdto.AnchorCardRecord{}, err
		}
		return characterCardToAgentRecord(rec), nil
	case "product":
		rec, err := a.Users.GetProductCard(ctx, actor, cardID)
		if err != nil {
			return agentdto.AnchorCardRecord{}, err
		}
		return productCardToAgentRecord(rec), nil
	default:
		return agentdto.AnchorCardRecord{}, fmt.Errorf("不支持的锚点卡类型：%s", kind)
	}
}

// VerifyMediaResources 单次批量查询校验所有引用的托管资源键归属当前用户、已就绪且 MIME 类型匹配（零 N+1）。
func (a AnchorCardAdapter) VerifyMediaResources(ctx context.Context, userID string, checks []agentdto.AnchorMediaResourceCheck) error {
	if len(checks) == 0 {
		return nil
	}
	if a.Storage == nil {
		return errors.New("存储服务未配置，无法校验媒体资源归属")
	}
	type normalizedCheck struct {
		resourceID   string
		expectedKind string
	}
	uniqueIDs := make([]string, 0, len(checks))
	seenID := make(map[string]struct{}, len(checks))
	normalized := make([]normalizedCheck, 0, len(checks))
	for _, check := range checks {
		sk := strings.TrimSpace(check.StorageKey)
		if !strings.HasPrefix(sk, "resource:") {
			return fmt.Errorf("仅支持已托管资源键（resource:<id>）：%s", sk)
		}
		resID := strings.TrimSpace(strings.TrimPrefix(sk, "resource:"))
		if resID == "" {
			return errors.New("托管资源标识为空")
		}
		normalized = append(normalized, normalizedCheck{resourceID: resID, expectedKind: check.ExpectedKind})
		if _, ok := seenID[resID]; !ok {
			seenID[resID] = struct{}{}
			uniqueIDs = append(uniqueIDs, resID)
		}
	}

	ready, err := a.Storage.BatchGetReadyResourcesContext(ctx, strings.TrimSpace(userID), uniqueIDs)
	if err != nil {
		return err
	}
	for _, item := range normalized {
		meta, ok := ready[item.resourceID]
		if !ok {
			return fmt.Errorf("资源 %s 不存在、未就绪或不属于当前账号", item.resourceID)
		}
		mime := strings.ToLower(strings.TrimSpace(meta.MimeType))
		switch item.expectedKind {
		case "image":
			if !strings.HasPrefix(mime, "image/") && !strings.EqualFold(strings.TrimSpace(meta.Kind), "image") {
				return fmt.Errorf("资源 %s 不是图片类型（%s）", item.resourceID, meta.MimeType)
			}
		case "audio":
			if !strings.HasPrefix(mime, "audio/") && !strings.EqualFold(strings.TrimSpace(meta.Kind), "audio") {
				return fmt.Errorf("资源 %s 不是音频类型（%s）", item.resourceID, meta.MimeType)
			}
		}
	}
	return nil
}

// ResolveUserVoice 通过 users/application 公开用例查询当前用户个人音色库中的音色元信息。
func (a AnchorCardAdapter) ResolveUserVoice(ctx context.Context, userID, voiceID string) (agentdto.AnchorVoiceInfo, error) {
	v, err := a.Users.ResolveCurrentUserVoice(ctx, userID, voiceID)
	if err != nil {
		return agentdto.AnchorVoiceInfo{}, err
	}
	resolvedID := v.VoiceID
	if resolvedID == "" {
		resolvedID = v.ID
	}
	return agentdto.AnchorVoiceInfo{
		VoiceID:           resolvedID,
		VoiceName:         v.Name,
		SampleResourceKey: v.SampleResourceKey,
		SampleURL:         v.SampleURL,
	}, nil
}

// SaveCharacterCard 执行角色卡确定性新建（崩溃重放幂等）或乐观锁更新（带真实角色权限）。
func (a AnchorCardAdapter) SaveCharacterCard(ctx context.Context, req agentdto.SaveAnchorCharacterCardRequest) (agentdto.AnchorCardRecord, error) {
	actor, err := a.resolveActor(ctx, req.UserID)
	if err != nil {
		return agentdto.AnchorCardRecord{}, err
	}
	var def anchorcard.CharacterCard
	if len(req.Definition) > 0 {
		if err := json.Unmarshal(req.Definition, &def); err != nil {
			return agentdto.AnchorCardRecord{}, fmt.Errorf("角色卡定义解析失败：%w", err)
		}
	}
	saveReq := usersdto.SaveCharacterCardRequest{
		PresetID:         strings.TrimSpace(req.CardID),
		Name:             req.Name,
		Role:             req.Role,
		Definition:       def,
		ExpectedRevision: req.ExpectedRevision,
	}
	var saved usersdto.CharacterCardDTO
	if req.Create || strings.TrimSpace(req.CardID) == "" {
		saved, err = a.Users.CreateCharacterCard(ctx, actor, saveReq)
	} else {
		saved, err = a.Users.UpdateCharacterCard(ctx, actor, strings.TrimSpace(req.CardID), saveReq)
	}
	if err != nil {
		return agentdto.AnchorCardRecord{}, err
	}
	return characterCardToAgentRecord(saved), nil
}

// SaveProductCard 执行商品卡确定性新建（崩溃重放幂等）或乐观锁更新（带真实角色权限）。
func (a AnchorCardAdapter) SaveProductCard(ctx context.Context, req agentdto.SaveAnchorProductCardRequest) (agentdto.AnchorCardRecord, error) {
	actor, err := a.resolveActor(ctx, req.UserID)
	if err != nil {
		return agentdto.AnchorCardRecord{}, err
	}
	var def anchorcard.ProductCard
	if len(req.Definition) > 0 {
		if err := json.Unmarshal(req.Definition, &def); err != nil {
			return agentdto.AnchorCardRecord{}, fmt.Errorf("商品卡定义解析失败：%w", err)
		}
	}
	saveReq := usersdto.SaveProductCardRequest{
		PresetID:         strings.TrimSpace(req.CardID),
		Name:             req.Name,
		Definition:       def,
		ExpectedRevision: req.ExpectedRevision,
	}
	var saved usersdto.ProductCardDTO
	if req.Create || strings.TrimSpace(req.CardID) == "" {
		saved, err = a.Users.CreateProductCard(ctx, actor, saveReq)
	} else {
		saved, err = a.Users.UpdateProductCard(ctx, actor, strings.TrimSpace(req.CardID), saveReq)
	}
	if err != nil {
		return agentdto.AnchorCardRecord{}, err
	}
	return productCardToAgentRecord(saved), nil
}

func characterCardToAgentRecord(c usersdto.CharacterCardDTO) agentdto.AnchorCardRecord {
	raw, _ := json.Marshal(c.Definition)
	return agentdto.AnchorCardRecord{
		ID:              c.ID,
		Kind:            "character",
		Name:            c.Name,
		Role:            c.Role,
		SelectedOutfit:  c.SelectedOutfitID,
		VoiceID:         c.VoiceID,
		CoverStorageKey: c.CoverResourceKey,
		Revision:        c.Revision,
		Definition:      raw,
	}
}

func productCardToAgentRecord(p usersdto.ProductCardDTO) agentdto.AnchorCardRecord {
	raw, _ := json.Marshal(p.Definition)
	return agentdto.AnchorCardRecord{
		ID:              p.ID,
		Kind:            "product",
		Name:            p.Name,
		CoverStorageKey: p.CoverResourceKey,
		Revision:        p.Revision,
		Definition:      raw,
	}
}
