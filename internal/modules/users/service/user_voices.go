package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	usersdto "mfncanvas/internal/modules/users/dto"
	usersmodel "mfncanvas/internal/modules/users/model"
	usersrepository "mfncanvas/internal/modules/users/repository"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/userprincipal"

	"gorm.io/gorm"
)

const (
	maxUserVoicesPerAccount = 200
	maxUserVoiceNameRunes   = 120
	maxUserVoiceDescRunes   = 1000
	maxUserVoicePreviewLen  = 500
)

func normalizeUserVoiceSourceType(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", usersdto.UserVoiceSourceReference:
		return usersdto.UserVoiceSourceReference, true
	case usersdto.UserVoiceSourceFavorite:
		return usersdto.UserVoiceSourceFavorite, true
	case usersdto.UserVoiceSourceDesigned:
		return usersdto.UserVoiceSourceDesigned, true
	case usersdto.UserVoiceSourceCloned:
		return usersdto.UserVoiceSourceCloned, true
	default:
		return "", false
	}
}

func newUserVoiceID() (string, error) {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return "voice_" + hex.EncodeToString(raw[:]), nil
}

func userVoiceTimestamp() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

func toUserVoiceDTO(record usersmodel.UserVoice) usersdto.UserVoice {
	return usersdto.UserVoice{
		ID:                record.ID,
		UserID:            record.UserID,
		Name:              record.Name,
		Provider:          record.Provider,
		VoiceID:           record.VoiceID,
		SourceType:        record.SourceType,
		Description:       record.Description,
		PreviewText:       record.PreviewText,
		SampleResourceKey: record.SampleResourceKey,
		SampleURL:         record.SampleURL,
		IsFavorite:        record.IsFavorite,
		CreatedAt:         record.CreatedAt,
		UpdatedAt:         record.UpdatedAt,
	}
}

func extractUserVoiceStructuredResourceIDs(record usersmodel.UserVoice) []string {
	return extractResourceIDsFromKeys([]string{record.SampleResourceKey, record.SampleURL})
}

func validateUserVoiceRecord(record *usersmodel.UserVoice) error {
	record.Name = strings.TrimSpace(record.Name)
	if record.Name == "" {
		return kernel.BadRequest("请填写音色名称")
	}
	if utf8.RuneCountInString(record.Name) > maxUserVoiceNameRunes {
		return kernel.BadRequest("音色名称长度不能超过 120 个字符")
	}
	sourceType, ok := normalizeUserVoiceSourceType(record.SourceType)
	if !ok {
		return kernel.BadRequest("音色来源类型无效")
	}
	record.SourceType = sourceType
	record.Provider = strings.TrimSpace(record.Provider)
	if utf8.RuneCountInString(record.Provider) > 64 {
		return kernel.BadRequest("音色所属厂商标识过长")
	}
	record.VoiceID = strings.TrimSpace(record.VoiceID)
	if utf8.RuneCountInString(record.VoiceID) > 191 {
		return kernel.BadRequest("音色 voiceId 过长")
	}
	record.Description = strings.TrimSpace(record.Description)
	if utf8.RuneCountInString(record.Description) > maxUserVoiceDescRunes {
		return kernel.BadRequest("音色描述不能超过 1000 个字符")
	}
	record.PreviewText = strings.TrimSpace(record.PreviewText)
	if utf8.RuneCountInString(record.PreviewText) > maxUserVoicePreviewLen {
		return kernel.BadRequest("试听文本不能超过 500 个字符")
	}
	var err error
	if record.SampleResourceKey, err = validateResourceKeyField(record.SampleResourceKey, "参考音频"); err != nil {
		return err
	}
	record.SampleURL = strings.TrimSpace(record.SampleURL)
	if err := validateUserVoiceSampleURL(record.SampleURL); err != nil {
		return err
	}
	if record.SourceType == usersdto.UserVoiceSourceFavorite && record.VoiceID == "" {
		return kernel.BadRequest("收藏音色必须提供 voiceId")
	}
	if record.SourceType == usersdto.UserVoiceSourceDesigned && record.Description == "" {
		return kernel.BadRequest("文字设计音色必须填写声音特征描述")
	}
	if record.SourceType == usersdto.UserVoiceSourceCloned && record.SampleResourceKey == "" && record.SampleURL == "" {
		return kernel.BadRequest("克隆音色必须提供参考音频样本")
	}
	return nil
}

// validateUserVoiceSampleURL 仅放行空串、http(s) 外链或受控站内 /api/v1/、/api/resources/ 相对路径，阻止 javascript:/data: 等协议注入。
func validateUserVoiceSampleURL(raw string) error {
	if raw == "" {
		return nil
	}
	if strings.ContainsAny(raw, "\r\n") {
		return kernel.BadRequest("参考音频链接格式无效")
	}
	if (strings.HasPrefix(raw, "/api/v1/") || strings.HasPrefix(raw, "/api/resources/")) && !strings.HasPrefix(raw, "//") {
		return nil
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return kernel.BadRequest("参考音频链接格式无效")
	}
	scheme := strings.ToLower(strings.TrimSpace(parsed.Scheme))
	if (scheme != "https" && scheme != "http") || strings.TrimSpace(parsed.Host) == "" {
		return kernel.BadRequest("参考音频链接仅支持 http(s) 或站内资源地址")
	}
	return nil
}

// ListCurrentUserVoices 返回当前用户的个人音色库列表（收藏优先，按更新时间倒序）。
func ListCurrentUserVoices(ctx context.Context, db *gorm.DB, actor userprincipal.AuthUser) ([]usersdto.UserVoice, error) {
	records, err := usersrepository.NewStore(db).ListUserVoices(ctx, actor.ID)
	if err != nil {
		return nil, err
	}
	result := make([]usersdto.UserVoice, 0, len(records))
	for _, record := range records {
		result = append(result, toUserVoiceDTO(record))
	}
	return result, nil
}

// ResolveCurrentUserVoice 通过单条 SQL（LIMIT 1）按记录 ID 或 provider voiceId 精确查找当前用户的单条音色。
func ResolveCurrentUserVoice(ctx context.Context, db *gorm.DB, userID, voiceID string) (usersdto.UserVoice, error) {
	target := strings.TrimSpace(voiceID)
	if target == "" {
		return usersdto.UserVoice{}, kernel.BadRequest("音色 ID 不能为空")
	}
	record, found, err := usersrepository.NewStore(db).FindUserVoiceByIDOrVoiceID(ctx, strings.TrimSpace(userID), target)
	if err != nil {
		return usersdto.UserVoice{}, err
	}
	if !found {
		return usersdto.UserVoice{}, kernel.NotFound(fmt.Sprintf("未在当前账号的个人音色库中找到音色：%s", target))
	}
	return toUserVoiceDTO(record), nil
}

// CreateCurrentUserVoice 事务外批量校验音频资源归属/ready/audio MIME，事务内先锁 users 行防并发超限并显式同步 verifiedResourceIDs。
func CreateCurrentUserVoice(ctx context.Context, db *gorm.DB, actor userprincipal.AuthUser, req usersdto.CreateUserVoiceRequest) (usersdto.UserVoice, error) {
	id, err := newUserVoiceID()
	if err != nil {
		return usersdto.UserVoice{}, err
	}
	now := userVoiceTimestamp()
	isFavorite := false
	if req.IsFavorite != nil {
		isFavorite = *req.IsFavorite
	} else if strings.EqualFold(strings.TrimSpace(req.SourceType), usersdto.UserVoiceSourceFavorite) {
		isFavorite = true
	}
	record := usersmodel.UserVoice{
		ID:                id,
		UserID:            actor.ID,
		Name:              req.Name,
		Provider:          req.Provider,
		VoiceID:           req.VoiceID,
		SourceType:        req.SourceType,
		Description:       req.Description,
		PreviewText:       req.PreviewText,
		SampleResourceKey: req.SampleResourceKey,
		SampleURL:         req.SampleURL,
		IsFavorite:        isFavorite,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if err := validateUserVoiceRecord(&record); err != nil {
		return usersdto.UserVoice{}, err
	}
	verifiedAudioIDs := extractUserVoiceStructuredResourceIDs(record)
	if err := verifyOwnedAnchorMediaResourcesByIDs(ctx, db, actor.ID, nil, verifiedAudioIDs); err != nil {
		return usersdto.UserVoice{}, err
	}
	var created usersmodel.UserVoice
	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		repo := usersrepository.NewStore(tx)
		// 锁序第 1 级：锁定 users 行串行化个人音色 200 条配额校验。
		if err := repo.LockUserRowForUpdateTx(ctx, tx, actor.ID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return kernel.Unauthorized("用户不存在或已失效")
			}
			return err
		}
		count, err := repo.CountUserVoicesTx(ctx, tx, actor.ID)
		if err != nil {
			return err
		}
		if count >= maxUserVoicesPerAccount {
			return kernel.Conflict("个人音色库已达上限（200 条），请先清理后再新建")
		}
		created, err = repo.CreateUserVoiceTx(ctx, tx, record, verifiedAudioIDs)
		return err
	}); err != nil {
		return usersdto.UserVoice{}, err
	}
	return toUserVoiceDTO(created), nil
}

// UpdateCurrentUserVoice 单事务 FOR UPDATE 更新个人音色，仅对新引入的音频资源做增量归属/MIME 校验，
// 显式同步 verifiedResourceIDs 并返回脱引的 detachedIDs 供上层回收。
func UpdateCurrentUserVoice(ctx context.Context, db *gorm.DB, actor userprincipal.AuthUser, id string, req usersdto.UpdateUserVoiceRequest) (usersdto.UserVoice, []string, error) {
	voiceID := strings.TrimSpace(id)
	if voiceID == "" {
		return usersdto.UserVoice{}, nil, kernel.BadRequest("缺少音色 ID")
	}

	var (
		updated     usersmodel.UserVoice
		detachedIDs []string
	)
	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		repo := usersrepository.NewStore(tx)
		record, found, err := repo.GetUserVoiceForUpdateTx(ctx, tx, actor.ID, voiceID)
		if err != nil {
			return err
		}
		if !found {
			return kernel.NotFound("音色记录不存在")
		}
		oldIDs := extractUserVoiceStructuredResourceIDs(record)
		oldIDSet := makeResourceIDSet(oldIDs)

		if req.Name != nil {
			record.Name = *req.Name
		}
		if req.Provider != nil {
			record.Provider = *req.Provider
		}
		if req.VoiceID != nil {
			record.VoiceID = *req.VoiceID
		}
		if req.SourceType != nil {
			record.SourceType = *req.SourceType
		}
		if req.Description != nil {
			record.Description = *req.Description
		}
		if req.PreviewText != nil {
			record.PreviewText = *req.PreviewText
		}
		if req.SampleResourceKey != nil {
			record.SampleResourceKey = *req.SampleResourceKey
		}
		if req.SampleURL != nil {
			record.SampleURL = *req.SampleURL
		}
		if req.IsFavorite != nil {
			record.IsFavorite = *req.IsFavorite
		}
		if err := validateUserVoiceRecord(&record); err != nil {
			return err
		}
		newIDs := extractUserVoiceStructuredResourceIDs(record)
		addedAudioIDs := filterAddedResourceIDs(newIDs, oldIDSet)
		if err := verifyOwnedAnchorMediaResourcesByIDs(ctx, tx, actor.ID, nil, addedAudioIDs); err != nil {
			return err
		}
		record.UpdatedAt = userVoiceTimestamp()
		updated, err = repo.UpdateUserVoiceTx(ctx, tx, record, newIDs)
		if err != nil {
			return err
		}
		detachedIDs = diffDetachedResourceIDs(oldIDs, newIDs)
		return nil
	}); err != nil {
		return usersdto.UserVoice{}, nil, err
	}
	return toUserVoiceDTO(updated), detachedIDs, nil
}

// DeleteCurrentUserVoice 单事务锁行提取脱引音频资源，解绑同用户关联该音色的角色卡（含 definition_json.voiceId），
// 删除音色并清空其全部 resource_references，返回脱引的 detachedIDs 供上层回收。
func DeleteCurrentUserVoice(ctx context.Context, db *gorm.DB, actor userprincipal.AuthUser, id string) ([]string, error) {
	voiceID := strings.TrimSpace(id)
	if voiceID == "" {
		return nil, kernel.BadRequest("缺少音色 ID")
	}
	var detachedIDs []string
	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		repo := usersrepository.NewStore(tx)
		record, found, err := repo.GetUserVoiceForUpdateTx(ctx, tx, actor.ID, voiceID)
		if err != nil {
			return err
		}
		if !found {
			return kernel.NotFound("音色记录不存在")
		}
		voiceKeys := []string{record.ID}
		if trimmedProviderVID := strings.TrimSpace(record.VoiceID); trimmedProviderVID != "" {
			voiceKeys = append(voiceKeys, trimmedProviderVID)
		}
		if err := repo.UnbindVoiceFromCharacterCardsTx(ctx, tx, actor.ID, voiceKeys); err != nil {
			return err
		}
		deleted, err := repo.DeleteUserVoiceTx(ctx, tx, actor.ID, voiceID)
		if err != nil {
			return err
		}
		if !deleted {
			return kernel.NotFound("音色记录不存在")
		}
		detachedIDs = extractUserVoiceStructuredResourceIDs(record)
		return nil
	}); err != nil {
		return nil, err
	}
	return detachedIDs, nil
}
