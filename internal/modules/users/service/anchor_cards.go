package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagesvc "mfncanvas/internal/modules/storage/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	usersmodel "mfncanvas/internal/modules/users/model"
	usersrepository "mfncanvas/internal/modules/users/repository"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/anchorcard"
	sharedassets "mfncanvas/internal/shared/assets"
	"mfncanvas/internal/shared/userprincipal"

	"gorm.io/gorm"
)

const maxAnchorCardJSONBytes = 128 << 10

// AnchorCardQuotaResolverTx 在已持有 users FOR UPDATE 行锁的事务内解析单账号卡片上限（0 表示不限）。
type AnchorCardQuotaResolverTx func(tx *gorm.DB) (int, error)

func newAnchorCardID(prefix string) (string, error) {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(raw[:]), nil
}

// anchorCardTimestamp 返回当前 UTC 时间，匹配 PostgreSQL timestamptz 持久化列类型。
func anchorCardTimestamp() time.Time { return time.Now().UTC() }

// formatAnchorCardTimestamp 将持久化 timestamptz 字段统一投影为 RFC3339 字符串供 DTO 返回。
func formatAnchorCardTimestamp(ts time.Time) string {
	if ts.IsZero() {
		return ""
	}
	return ts.UTC().Format(time.RFC3339)
}

func firstNonEmptyTrimmed(a, b string) string {
	if s := strings.TrimSpace(a); s != "" {
		return s
	}
	return strings.TrimSpace(b)
}

func requireCardID(id, emptyMsg string) (string, error) {
	if cardID := strings.TrimSpace(id); cardID != "" {
		return cardID, nil
	}
	return "", kernel.BadRequest(emptyMsg)
}

func validateAnchorCardURL(raw, fieldLabel string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if strings.ContainsAny(raw, "\r\n") {
		return kernel.BadRequest(fieldLabel + "链接格式无效")
	}
	if (strings.HasPrefix(raw, "/api/v1/") || strings.HasPrefix(raw, "/api/resources/")) && !strings.HasPrefix(raw, "//") {
		return nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || (strings.ToLower(strings.TrimSpace(parsed.Scheme)) != "https" && strings.ToLower(strings.TrimSpace(parsed.Scheme)) != "http") || strings.TrimSpace(parsed.Host) == "" {
		return kernel.BadRequest(fieldLabel + "仅支持 http(s) 或站内托管资源地址")
	}
	return nil
}

func validateResourceKeyField(raw, fieldLabel string) (string, error) {
	key := strings.TrimSpace(raw)
	if utf8.RuneCountInString(key) > 255 {
		return "", kernel.BadRequest(fieldLabel + "资源键过长")
	}
	if strings.HasPrefix(key, "resource:") && strings.TrimSpace(strings.TrimPrefix(key, "resource:")) == "" {
		return "", kernel.BadRequest(fieldLabel + "资源键无效")
	}
	return key, nil
}

func marshalCardDefinitionJSON(def any, oversizeMsg string) (string, error) {
	defRaw, err := json.Marshal(def)
	if err != nil {
		return "", err
	}
	if len(defRaw) > maxAnchorCardJSONBytes {
		return "", kernel.BadRequest(oversizeMsg)
	}
	return string(defRaw), nil
}

// verifyOwnedAnchorMediaResourcesByIDs 一次性批量校验指定图片与音频托管资源 ID 列表：
// 归属当前用户、状态为 ready，且图片强制 image/*、音频强制 audio/*（单次 SQL IN，零 N+1）。
func verifyOwnedAnchorMediaResourcesByIDs(ctx context.Context, db *gorm.DB, userID string, imageIDs, audioIDs []string) error {
	allIDs := mergeSortedResourceIDs(imageIDs, audioIDs)
	if len(allIDs) == 0 {
		return nil
	}
	ready, err := storagesvc.BatchGetReadyResourcesContext(ctx, db, userID, allIDs)
	if err != nil {
		return err
	}
	for _, id := range imageIDs {
		res, ok := ready[id]
		if !ok {
			return kernel.Forbidden("引用的图片资源不存在、未就绪或无权访问")
		}
		mime := strings.ToLower(strings.TrimSpace(strings.Split(res.MimeType, ";")[0]))
		if !strings.HasPrefix(mime, "image/") && !strings.EqualFold(strings.TrimSpace(res.Kind), "image") {
			return kernel.BadRequest("引用的图片槽位资源不是有效的图片类型")
		}
	}
	for _, id := range audioIDs {
		res, ok := ready[id]
		if !ok {
			return kernel.Forbidden("引用的音频资源不存在、未就绪或无权访问")
		}
		mime := strings.ToLower(strings.TrimSpace(strings.Split(res.MimeType, ";")[0]))
		if !strings.HasPrefix(mime, "audio/") && !strings.EqualFold(strings.TrimSpace(res.Kind), "audio") {
			return kernel.BadRequest("引用的音色样本资源不是有效的音频类型")
		}
	}
	return nil
}

func extractResourceIDsFromKeys(keys []string) []string {
	if len(keys) == 0 {
		return nil
	}
	return sharedassets.ExtractResourceIDsFromTexts(keys...)
}

func mergeSortedResourceIDs(groups ...[]string) []string {
	seen := make(map[string]struct{})
	out := make([]string, 0)
	for _, group := range groups {
		for _, raw := range group {
			id := strings.TrimSpace(raw)
			if id == "" {
				continue
			}
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

func makeResourceIDSet(ids []string) map[string]struct{} {
	set := make(map[string]struct{}, len(ids))
	for _, raw := range ids {
		if id := strings.TrimSpace(raw); id != "" {
			set[id] = struct{}{}
		}
	}
	return set
}

func filterAddedResourceIDs(newIDs []string, oldSet map[string]struct{}) []string {
	if len(newIDs) == 0 {
		return nil
	}
	added := make([]string, 0, len(newIDs))
	seen := make(map[string]struct{}, len(newIDs))
	for _, raw := range newIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, existed := oldSet[id]; existed {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		added = append(added, id)
	}
	sort.Strings(added)
	return added
}

func diffDetachedResourceIDs(oldIDs, newIDs []string) []string {
	if len(oldIDs) == 0 {
		return nil
	}
	newSet := makeResourceIDSet(newIDs)
	detached := make([]string, 0)
	seen := make(map[string]struct{})
	for _, raw := range oldIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, kept := newSet[id]; kept {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		detached = append(detached, id)
	}
	sort.Strings(detached)
	return detached
}

func extractCharacterCardStructuredResourceIDs(record usersmodel.CharacterCard) (imageIDs, audioIDs []string) {
	var def anchorcard.CharacterCard
	if strings.TrimSpace(record.DefinitionJSON) != "" {
		_ = json.Unmarshal([]byte(record.DefinitionJSON), &def)
	}
	imgKeys, audKeys := anchorcard.CharacterReferencedResources(def)
	if coverKey := strings.TrimSpace(record.CoverResourceKey); coverKey != "" {
		imgKeys = append(imgKeys, coverKey)
	}
	return extractResourceIDsFromKeys(imgKeys), extractResourceIDsFromKeys(audKeys)
}

func extractProductCardStructuredResourceIDs(record usersmodel.ProductCard) []string {
	var def anchorcard.ProductCard
	if strings.TrimSpace(record.DefinitionJSON) != "" {
		_ = json.Unmarshal([]byte(record.DefinitionJSON), &def)
	}
	imgKeys := anchorcard.ProductReferencedResources(def)
	if coverKey := strings.TrimSpace(record.CoverResourceKey); coverKey != "" {
		imgKeys = append(imgKeys, coverKey)
	}
	return extractResourceIDsFromKeys(imgKeys)
}

type normalizedCharacterCard struct {
	name, role, coverResourceKey, selectedOutfitID, voiceID, definitionJSON string
	imageIDs, audioIDs, allResourceIDs                                      []string
}

func normalizeCharacterCardPayload(req usersdto.SaveCharacterCardRequest) (normalizedCharacterCard, error) {
	def := req.Definition
	def.Name = firstNonEmptyTrimmed(req.Name, def.Name)
	def.Role = firstNonEmptyTrimmed(req.Role, def.Role)

	validated, err := anchorcard.ValidateCharacterCardStrict(def)
	if err != nil {
		return normalizedCharacterCard{}, kernel.BadRequest(err.Error())
	}
	if validated.VoiceSampleResourceKey, err = validateResourceKeyField(validated.VoiceSampleResourceKey, "音色样本"); err != nil {
		return normalizedCharacterCard{}, err
	}
	if err = validateAnchorCardURL(validated.VoiceSampleURL, "音色试听"); err != nil {
		return normalizedCharacterCard{}, err
	}
	for i := range validated.Outfits {
		if validated.Outfits[i].StorageKey, err = validateResourceKeyField(validated.Outfits[i].StorageKey, "服装定妆照"); err != nil {
			return normalizedCharacterCard{}, err
		}
		if err = validateAnchorCardURL(validated.Outfits[i].PreviewURL, "服装预览图"); err != nil {
			return normalizedCharacterCard{}, err
		}
	}
	coverKey := anchorcard.DeriveCharacterCoverKey(validated)
	defJSON, err := marshalCardDefinitionJSON(validated, "角色卡内容体积超出限制")
	if err != nil {
		return normalizedCharacterCard{}, err
	}
	imageKeys, audioKeys := anchorcard.CharacterReferencedResources(validated)
	if coverKey != "" {
		imageKeys = append(imageKeys, coverKey)
	}
	imageIDs := extractResourceIDsFromKeys(imageKeys)
	audioIDs := extractResourceIDsFromKeys(audioKeys)
	return normalizedCharacterCard{
		name:             validated.Name,
		role:             validated.Role,
		coverResourceKey: coverKey,
		selectedOutfitID: validated.SelectedOutfitID,
		voiceID:          validated.VoiceID,
		definitionJSON:   defJSON,
		imageIDs:         imageIDs,
		audioIDs:         audioIDs,
		allResourceIDs:   mergeSortedResourceIDs(imageIDs, audioIDs),
	}, nil
}

type normalizedProductCard struct {
	name, coverResourceKey, definitionJSON string
	imageIDs                               []string
}

func normalizeProductCardPayload(req usersdto.SaveProductCardRequest) (normalizedProductCard, error) {
	def := req.Definition
	def.Name = firstNonEmptyTrimmed(req.Name, def.Name)

	explicitActive := def.ActiveImageIds != nil
	validated, err := anchorcard.ValidateProductCardStrict(def, explicitActive)
	if err != nil {
		return normalizedProductCard{}, kernel.BadRequest(err.Error())
	}
	for i := range validated.Images {
		if validated.Images[i].StorageKey, err = validateResourceKeyField(validated.Images[i].StorageKey, "商品图片"); err != nil {
			return normalizedProductCard{}, err
		}
		if err = validateAnchorCardURL(validated.Images[i].PreviewURL, "商品预览图"); err != nil {
			return normalizedProductCard{}, err
		}
	}
	coverKey := anchorcard.DeriveProductCoverKey(validated)
	defJSON, err := marshalCardDefinitionJSON(validated, "商品卡内容体积超出限制")
	if err != nil {
		return normalizedProductCard{}, err
	}
	imageKeys := anchorcard.ProductReferencedResources(validated)
	if coverKey != "" {
		imageKeys = append(imageKeys, coverKey)
	}
	imageIDs := extractResourceIDsFromKeys(imageKeys)
	return normalizedProductCard{
		name:             validated.Name,
		coverResourceKey: coverKey,
		definitionJSON:   defJSON,
		imageIDs:         imageIDs,
	}, nil
}

func toCharacterCardDTO(r usersmodel.CharacterCard) usersdto.CharacterCardDTO {
	var def anchorcard.CharacterCard
	if strings.TrimSpace(r.DefinitionJSON) != "" {
		_ = json.Unmarshal([]byte(r.DefinitionJSON), &def)
	}
	def.Name = firstNonEmptyTrimmed(def.Name, r.Name)
	def.Role = firstNonEmptyTrimmed(def.Role, r.Role)
	def.SelectedOutfitID = firstNonEmptyTrimmed(def.SelectedOutfitID, r.SelectedOutfitID)
	def.VoiceID = firstNonEmptyTrimmed(def.VoiceID, r.VoiceID)
	def = anchorcard.NormalizeCharacterCard(def)
	if def.Outfits == nil {
		def.Outfits = []anchorcard.CharacterOutfit{}
	}
	return usersdto.CharacterCardDTO{
		ID: r.ID, UserID: r.UserID, Name: r.Name, Role: r.Role, CoverResourceKey: r.CoverResourceKey,
		SelectedOutfitID: r.SelectedOutfitID, VoiceID: r.VoiceID, Definition: def,
		Revision: r.Revision, CreatedAt: formatAnchorCardTimestamp(r.CreatedAt), UpdatedAt: formatAnchorCardTimestamp(r.UpdatedAt),
	}
}

func toProductCardDTO(r usersmodel.ProductCard) usersdto.ProductCardDTO {
	var def anchorcard.ProductCard
	if strings.TrimSpace(r.DefinitionJSON) != "" {
		_ = json.Unmarshal([]byte(r.DefinitionJSON), &def)
	}
	def.Name = firstNonEmptyTrimmed(def.Name, r.Name)
	def = anchorcard.NormalizeProductCard(def, def.ActiveImageIds != nil)
	if def.SellingPoints == nil {
		def.SellingPoints = []string{}
	}
	if def.ActiveImageIds == nil {
		def.ActiveImageIds = []string{}
	}
	if def.Images == nil {
		def.Images = []anchorcard.ProductImage{}
	}
	return usersdto.ProductCardDTO{
		ID: r.ID, UserID: r.UserID, Name: r.Name,
		CoverResourceKey: r.CoverResourceKey, Definition: def,
		Revision: r.Revision, CreatedAt: formatAnchorCardTimestamp(r.CreatedAt), UpdatedAt: formatAnchorCardTimestamp(r.UpdatedAt),
	}
}

// ListCurrentUserCharacterCards 分页查询当前用户的角色卡库列表。
func ListCurrentUserCharacterCards(ctx context.Context, db *gorm.DB, actor userprincipal.AuthUser, filter usersdto.CharacterCardListFilter) (usersdto.CharacterCardListResponse, error) {
	rows, total, err := usersrepository.NewStore(db).ListCharacterCards(ctx, actor.ID, filter)
	if err != nil {
		return usersdto.CharacterCardListResponse{}, err
	}
	items := make([]usersdto.CharacterCardDTO, len(rows))
	for i, row := range rows {
		items[i] = toCharacterCardDTO(row)
	}
	return usersdto.CharacterCardListResponse{Items: items, Total: total}, nil
}

// GetCurrentUserCharacterCard 读取当前用户的单条角色卡详情。
func GetCurrentUserCharacterCard(ctx context.Context, db *gorm.DB, actor userprincipal.AuthUser, id string) (usersdto.CharacterCardDTO, error) {
	return getAnchorCard(id, "缺少角色卡 ID", "角色卡不存在", func(cardID string) (usersmodel.CharacterCard, bool, error) {
		return usersrepository.NewStore(db).GetCharacterCard(ctx, actor.ID, cardID)
	}, toCharacterCardDTO)
}

// CreateCurrentUserCharacterCard 事务外批量校验结构化提取的托管资源归属与 MIME，
// 事务内先 FOR UPDATE 锁用户行再通过 resolveQuotaTx 在锁内读取并校验配额，最后显式写入 verifiedResourceIDs。
func CreateCurrentUserCharacterCard(
	ctx context.Context,
	db *gorm.DB,
	actor userprincipal.AuthUser,
	req usersdto.SaveCharacterCardRequest,
	resolveQuotaTx AnchorCardQuotaResolverTx,
) (usersdto.CharacterCardDTO, error) {
	n, err := normalizeCharacterCardPayload(req)
	if err != nil {
		return usersdto.CharacterCardDTO{}, err
	}
	return runCreateCardTx(ctx, db, actor.ID, "ccard_", req.PresetID, n.imageIDs, n.audioIDs, resolveQuotaTx,
		func(maxCards int) string {
			return fmt.Sprintf("当前用户组角色卡已达上限（%d 张），请升级会员组或清理后再新建", maxCards)
		},
		func(tx *gorm.DB, presetID string) (usersmodel.CharacterCard, bool, error) {
			return usersrepository.NewStore(tx).GetCharacterCardForUpdateTx(ctx, tx, actor.ID, presetID)
		},
		func(tx *gorm.DB) (int64, error) {
			return usersrepository.NewStore(tx).CountCharacterCardsTx(ctx, tx, actor.ID)
		},
		func(tx *gorm.DB, id string, now time.Time) (usersmodel.CharacterCard, error) {
			return usersrepository.NewStore(tx).CreateCharacterCardTx(ctx, tx, usersmodel.CharacterCard{
				ID: id, UserID: actor.ID, Name: n.name, Role: n.role, CoverResourceKey: n.coverResourceKey,
				SelectedOutfitID: n.selectedOutfitID, VoiceID: n.voiceID, DefinitionJSON: n.definitionJSON,
				Revision: 1, CreatedAt: now, UpdatedAt: now,
			}, n.allResourceIDs)
		}, toCharacterCardDTO)
}

// UpdateCurrentUserCharacterCard 强制校验 expectedRevision > 0，单事务 FOR UPDATE 锁行后仅对新引入的
// 结构化资源做归属与 MIME 增量校验（旧槽位断链不锁死编辑），显式同步 verifiedResourceIDs 并返回脱引的 detachedIDs。
func UpdateCurrentUserCharacterCard(ctx context.Context, db *gorm.DB, actor userprincipal.AuthUser, id string, req usersdto.SaveCharacterCardRequest) (usersdto.CharacterCardDTO, []string, error) {
	n, err := normalizeCharacterCardPayload(req)
	if err != nil {
		return usersdto.CharacterCardDTO{}, nil, err
	}
	return runUpdateCardTx(ctx, db, actor.ID, id, n.imageIDs, n.audioIDs, n.allResourceIDs,
		"缺少角色卡 ID", "角色卡不存在", "角色卡已被其他操作更新，请刷新最新版本后再保存", req.ExpectedRevision,
		func(tx *gorm.DB, cardID string) (usersmodel.CharacterCard, bool, error) {
			return usersrepository.NewStore(tx).GetCharacterCardForUpdateTx(ctx, tx, actor.ID, cardID)
		},
		func(r usersmodel.CharacterCard) int { return r.Revision },
		func(r usersmodel.CharacterCard) []string {
			oldImgs, oldAuds := extractCharacterCardStructuredResourceIDs(r)
			return mergeSortedResourceIDs(oldImgs, oldAuds)
		},
		func(tx *gorm.DB, ex usersmodel.CharacterCard) (usersmodel.CharacterCard, error) {
			ex.Name, ex.Role, ex.CoverResourceKey = n.name, n.role, n.coverResourceKey
			ex.SelectedOutfitID, ex.VoiceID, ex.DefinitionJSON = n.selectedOutfitID, n.voiceID, n.definitionJSON
			ex.Revision, ex.UpdatedAt = ex.Revision+1, anchorCardTimestamp()
			return usersrepository.NewStore(tx).UpdateCharacterCardTx(ctx, tx, ex, n.allResourceIDs)
		}, toCharacterCardDTO)
}

// DeleteCurrentUserCharacterCard 单事务锁行提取脱引资源 ID，删除角色卡并清空其全部 resource_references，返回脱引 ID 供上层回收。
func DeleteCurrentUserCharacterCard(ctx context.Context, db *gorm.DB, actor userprincipal.AuthUser, id string) ([]string, error) {
	return deleteAnchorCard(ctx, db, id, "缺少角色卡 ID", "角色卡不存在",
		func(tx *gorm.DB, cardID string) ([]string, bool, error) {
			ex, found, err := usersrepository.NewStore(tx).GetCharacterCardForUpdateTx(ctx, tx, actor.ID, cardID)
			if err != nil || !found {
				return nil, found, err
			}
			oldImgs, oldAuds := extractCharacterCardStructuredResourceIDs(ex)
			return mergeSortedResourceIDs(oldImgs, oldAuds), true, nil
		},
		func(tx *gorm.DB, cardID string) (bool, error) {
			return usersrepository.NewStore(tx).DeleteCharacterCardTx(ctx, tx, actor.ID, cardID)
		})
}

// ListCurrentUserProductCards 分页查询当前用户的商品卡库列表。
func ListCurrentUserProductCards(ctx context.Context, db *gorm.DB, actor userprincipal.AuthUser, filter usersdto.ProductCardListFilter) (usersdto.ProductCardListResponse, error) {
	rows, total, err := usersrepository.NewStore(db).ListProductCards(ctx, actor.ID, filter)
	if err != nil {
		return usersdto.ProductCardListResponse{}, err
	}
	items := make([]usersdto.ProductCardDTO, len(rows))
	for i, row := range rows {
		items[i] = toProductCardDTO(row)
	}
	return usersdto.ProductCardListResponse{Items: items, Total: total}, nil
}

// GetCurrentUserProductCard 读取当前用户的单条商品卡详情。
func GetCurrentUserProductCard(ctx context.Context, db *gorm.DB, actor userprincipal.AuthUser, id string) (usersdto.ProductCardDTO, error) {
	return getAnchorCard(id, "缺少商品卡 ID", "商品卡不存在", func(cardID string) (usersmodel.ProductCard, bool, error) {
		return usersrepository.NewStore(db).GetProductCard(ctx, actor.ID, cardID)
	}, toProductCardDTO)
}

// CreateCurrentUserProductCard 事务外批量校验结构化提取的托管资源归属与 MIME，
// 事务内先 FOR UPDATE 锁用户行再通过 resolveQuotaTx 在锁内读取并校验配额，最后显式写入 verifiedResourceIDs。
func CreateCurrentUserProductCard(
	ctx context.Context,
	db *gorm.DB,
	actor userprincipal.AuthUser,
	req usersdto.SaveProductCardRequest,
	resolveQuotaTx AnchorCardQuotaResolverTx,
) (usersdto.ProductCardDTO, error) {
	n, err := normalizeProductCardPayload(req)
	if err != nil {
		return usersdto.ProductCardDTO{}, err
	}
	return runCreateCardTx(ctx, db, actor.ID, "pcard_", req.PresetID, n.imageIDs, nil, resolveQuotaTx,
		func(maxCards int) string {
			return fmt.Sprintf("当前用户组商品卡已达上限（%d 张），请升级会员组或清理后再新建", maxCards)
		},
		func(tx *gorm.DB, presetID string) (usersmodel.ProductCard, bool, error) {
			return usersrepository.NewStore(tx).GetProductCardForUpdateTx(ctx, tx, actor.ID, presetID)
		},
		func(tx *gorm.DB) (int64, error) {
			return usersrepository.NewStore(tx).CountProductCardsTx(ctx, tx, actor.ID)
		},
		func(tx *gorm.DB, id string, now time.Time) (usersmodel.ProductCard, error) {
			return usersrepository.NewStore(tx).CreateProductCardTx(ctx, tx, usersmodel.ProductCard{
				ID: id, UserID: actor.ID, Name: n.name,
				CoverResourceKey: n.coverResourceKey, DefinitionJSON: n.definitionJSON,
				Revision: 1, CreatedAt: now, UpdatedAt: now,
			}, n.imageIDs)
		}, toProductCardDTO)
}

// UpdateCurrentUserProductCard 强制校验 expectedRevision > 0，单事务 FOR UPDATE 锁行后仅对新引入的
// 结构化资源做归属与 MIME 增量校验，显式同步 verifiedResourceIDs 并返回脱引的 detachedIDs。
func UpdateCurrentUserProductCard(ctx context.Context, db *gorm.DB, actor userprincipal.AuthUser, id string, req usersdto.SaveProductCardRequest) (usersdto.ProductCardDTO, []string, error) {
	n, err := normalizeProductCardPayload(req)
	if err != nil {
		return usersdto.ProductCardDTO{}, nil, err
	}
	return runUpdateCardTx(ctx, db, actor.ID, id, n.imageIDs, nil, n.imageIDs,
		"缺少商品卡 ID", "商品卡不存在", "商品卡已被其他操作更新，请刷新最新版本后再保存", req.ExpectedRevision,
		func(tx *gorm.DB, cardID string) (usersmodel.ProductCard, bool, error) {
			return usersrepository.NewStore(tx).GetProductCardForUpdateTx(ctx, tx, actor.ID, cardID)
		},
		func(r usersmodel.ProductCard) int { return r.Revision },
		extractProductCardStructuredResourceIDs,
		func(tx *gorm.DB, ex usersmodel.ProductCard) (usersmodel.ProductCard, error) {
			ex.Name = n.name
			ex.CoverResourceKey, ex.DefinitionJSON = n.coverResourceKey, n.definitionJSON
			ex.Revision, ex.UpdatedAt = ex.Revision+1, anchorCardTimestamp()
			return usersrepository.NewStore(tx).UpdateProductCardTx(ctx, tx, ex, n.imageIDs)
		}, toProductCardDTO)
}

// DeleteCurrentUserProductCard 单事务锁行提取脱引资源 ID，删除商品卡并清空其全部 resource_references，返回脱引 ID 供上层回收。
func DeleteCurrentUserProductCard(ctx context.Context, db *gorm.DB, actor userprincipal.AuthUser, id string) ([]string, error) {
	return deleteAnchorCard(ctx, db, id, "缺少商品卡 ID", "商品卡不存在",
		func(tx *gorm.DB, cardID string) ([]string, bool, error) {
			ex, found, err := usersrepository.NewStore(tx).GetProductCardForUpdateTx(ctx, tx, actor.ID, cardID)
			if err != nil || !found {
				return nil, found, err
			}
			return extractProductCardStructuredResourceIDs(ex), true, nil
		},
		func(tx *gorm.DB, cardID string) (bool, error) {
			return usersrepository.NewStore(tx).DeleteProductCardTx(ctx, tx, actor.ID, cardID)
		})
}

// PurgeUserCardsAndVoicesTx 在删号/注销的外层事务内级联清理该用户的全部角色卡、商品卡、个人音色
// 及其对应的全部 resource_references（owner_type IN ('character_card','product_card','user_voice')）。
func PurgeUserCardsAndVoicesTx(ctx context.Context, tx *gorm.DB, userID string) error {
	if tx == nil {
		return errors.New("删号级联清理锚点卡与音色缺少事务连接")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil
	}
	repo := usersrepository.NewStore(tx)
	if err := repo.DeleteAllUserCardsTx(ctx, tx, userID); err != nil {
		return err
	}
	if err := repo.DeleteAllUserVoicesTx(ctx, tx, userID); err != nil {
		return err
	}
	return storagesvc.DeleteResourceReferencesByUserAndOwnerTypesTx(ctx, tx, userID, []string{
		storagedto.ResourceReferenceOwnerCharacterCard,
		storagedto.ResourceReferenceOwnerProductCard,
		storagedto.ResourceReferenceOwnerUserVoice,
	})
}

func getAnchorCard[R, D any](id, emptyMsg, notFoundMsg string, fetch func(string) (R, bool, error), project func(R) D) (D, error) {
	var zero D
	cardID, err := requireCardID(id, emptyMsg)
	if err != nil {
		return zero, err
	}
	row, found, err := fetch(cardID)
	if err != nil {
		return zero, err
	}
	if !found {
		return zero, kernel.NotFound(notFoundMsg)
	}
	return project(row), nil
}

func runCreateCardTx[R, D any](
	ctx context.Context,
	db *gorm.DB,
	userID, idPrefix, presetID string,
	imageIDs, audioIDs []string,
	resolveQuotaTx AnchorCardQuotaResolverTx,
	limitMsgFn func(maxCards int) string,
	findPresetFn func(*gorm.DB, string) (R, bool, error),
	countFn func(*gorm.DB) (int64, error),
	createFn func(*gorm.DB, string, time.Time) (R, error),
	project func(R) D,
) (D, error) {
	var zero D
	if err := verifyOwnedAnchorMediaResourcesByIDs(ctx, db, userID, imageIDs, audioIDs); err != nil {
		return zero, err
	}
	id := strings.TrimSpace(presetID)
	if id != "" {
		if !strings.HasPrefix(id, idPrefix) || len(id) > 64 {
			return zero, kernel.BadRequest("预分配卡片 ID 格式无效")
		}
	} else {
		var err error
		id, err = newAnchorCardID(idPrefix)
		if err != nil {
			return zero, err
		}
	}
	var saved R
	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 遵守跨模块锁序第 1 级：先锁定 users 行，彻底串行化同账号并发建卡的配额读取与校验（防 TOCTOU）。
		if err := usersrepository.NewStore(tx).LockUserRowForUpdateTx(ctx, tx, userID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return kernel.Unauthorized("用户不存在或已失效")
			}
			return err
		}
		if presetID != "" && findPresetFn != nil {
			if existing, found, fErr := findPresetFn(tx, id); fErr != nil {
				return fErr
			} else if found {
				// 确定性预分配 ID 崩溃重放幂等：同用户同 ID 已落库时直接返回已有记录。
				saved = existing
				return nil
			}
		}
		maxCards := 0
		if resolveQuotaTx != nil {
			var qErr error
			maxCards, qErr = resolveQuotaTx(tx)
			if qErr != nil {
				return qErr
			}
		}
		if maxCards > 0 {
			if count, cErr := countFn(tx); cErr != nil {
				return cErr
			} else if count >= int64(maxCards) {
				return kernel.Conflict(limitMsgFn(maxCards))
			}
		}
		var cErr error
		saved, cErr = createFn(tx, id, anchorCardTimestamp())
		return cErr
	}); err != nil {
		return zero, err
	}
	return project(saved), nil
}

func runUpdateCardTx[R, D any](
	ctx context.Context,
	db *gorm.DB,
	userID, id string,
	newImageIDs, newAudioIDs, newAllIDs []string,
	emptyMsg, notFoundMsg, conflictMsg string,
	expectedRev int,
	lockFn func(*gorm.DB, string) (R, bool, error),
	revOf func(R) int,
	oldIDsOf func(R) []string,
	saveFn func(*gorm.DB, R) (R, error),
	project func(R) D,
) (D, []string, error) {
	var zero D
	cardID, err := requireCardID(id, emptyMsg)
	if err != nil {
		return zero, nil, err
	}
	if expectedRev <= 0 {
		return zero, nil, kernel.BadRequest("缺少有效的卡片版本号 expectedRevision")
	}
	var (
		saved       R
		detachedIDs []string
	)
	if err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		ex, found, fErr := lockFn(tx, cardID)
		if fErr != nil || !found {
			if fErr != nil {
				return fErr
			}
			return kernel.NotFound(notFoundMsg)
		}
		if revOf(ex) != expectedRev {
			return kernel.Conflict(conflictMsg)
		}
		oldIDs := oldIDsOf(ex)
		oldIDSet := makeResourceIDSet(oldIDs)
		// 增量校验：仅校验本次新引入的资源（id NOT IN oldIDSet），避免旧槽位因素材被强删断链后 403 锁死编辑。
		addedImageIDs := filterAddedResourceIDs(newImageIDs, oldIDSet)
		addedAudioIDs := filterAddedResourceIDs(newAudioIDs, oldIDSet)
		if vErr := verifyOwnedAnchorMediaResourcesByIDs(ctx, tx, userID, addedImageIDs, addedAudioIDs); vErr != nil {
			return vErr
		}
		saved, err = saveFn(tx, ex)
		if err != nil {
			return err
		}
		detachedIDs = diffDetachedResourceIDs(oldIDs, newAllIDs)
		return nil
	}); err != nil {
		return zero, nil, err
	}
	return project(saved), detachedIDs, nil
}

func deleteAnchorCard(
	ctx context.Context,
	db *gorm.DB,
	id, emptyMsg, notFoundMsg string,
	lockExtractFn func(*gorm.DB, string) ([]string, bool, error),
	delFn func(*gorm.DB, string) (bool, error),
) ([]string, error) {
	cardID, err := requireCardID(id, emptyMsg)
	if err != nil {
		return nil, err
	}
	var detachedIDs []string
	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		oldIDs, found, lErr := lockExtractFn(tx, cardID)
		if lErr != nil {
			return lErr
		}
		if !found {
			return kernel.NotFound(notFoundMsg)
		}
		deleted, dErr := delFn(tx, cardID)
		if dErr != nil {
			return dErr
		}
		if !deleted {
			return kernel.NotFound(notFoundMsg)
		}
		detachedIDs = oldIDs
		return nil
	}); err != nil {
		return nil, err
	}
	return detachedIDs, nil
}
