package application

import (
	"encoding/json"
	"errors"
	kernel "mfncanvas/internal/platform/kernel"

	storagesvc "mfncanvas/internal/modules/storage/service"

	userssvc "mfncanvas/internal/modules/users/service"

	usersdto "mfncanvas/internal/modules/users/dto"
	"strings"
	"time"
	"unicode/utf8"
)

func UserAssetFromJSON(userID string, raw json.RawMessage) (usersdto.Asset, error) {
	if len(raw) > 4<<20 {
		return usersdto.Asset{}, errors.New("素材数据超过 4MB，请先把媒体文件保存到资源存储")
	}
	if userssvc.ContainsInlineMediaDataURL(raw) {
		return usersdto.Asset{}, errors.New("素材数据包含内嵌媒体，请先上传到资源存储")
	}
	var payload struct {
		ID        string   `json:"id"`
		FolderID  string   `json:"folderId"`
		Kind      string   `json:"kind"`
		Category  string   `json:"category"`
		Status    string   `json:"status"`
		Title     string   `json:"title"`
		CoverURL  string   `json:"coverUrl"`
		Tags      []string `json:"tags"`
		CreatedAt string   `json:"createdAt"`
		UpdatedAt string   `json:"updatedAt"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return usersdto.Asset{}, errors.New("素材数据格式错误")
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	id := strings.TrimSpace(payload.ID)
	if id == "" {
		id = kernel.PrefixedID("ua")
	}
	if utf8.RuneCountInString(id) > usersdto.AssetIDMaxLength {
		return usersdto.Asset{}, errors.New("素材 ID 不能超过 80 个字符")
	}
	kind := strings.TrimSpace(payload.Kind)
	if kind != "text" && kind != "image" && kind != "video" && kind != "audio" {
		return usersdto.Asset{}, errors.New("不支持的素材类型")
	}
	status := strings.TrimSpace(payload.Status)
	if status == "" {
		status = usersdto.AssetStatusConfirmed
	}
	if status != usersdto.AssetStatusConfirmed && status != usersdto.AssetStatusArchived && status != "draft" && status != "review" {
		return usersdto.Asset{}, errors.New("素材 status 无效")
	}
	createdAt := strings.TrimSpace(payload.CreatedAt)
	if createdAt == "" {
		createdAt = now
	}
	updatedAt := strings.TrimSpace(payload.UpdatedAt)
	if updatedAt == "" {
		updatedAt = createdAt
	}
	encoded, err := json.Marshal(userssvc.MustPayloadMap(raw, id, kind, payload.Title, payload.FolderID, payload.Category, status, createdAt, updatedAt))
	if err != nil {
		return usersdto.Asset{}, err
	}
	return usersdto.Asset{
		ID: id, UserID: userID, FolderID: strings.TrimSpace(payload.FolderID), Kind: kind,
		Title: storagesvc.TruncateRunes(strings.TrimSpace(payload.Title), 191), CoverURL: payload.CoverURL,
		Category: storagesvc.TruncateRunes(payload.Category, 191), Status: status, Tags: payload.Tags,
		Payload: string(encoded), CreatedAt: createdAt, UpdatedAt: updatedAt,
	}, nil
}
