// 本文件定义该 handler 子包专用的显式响应 DTO，避免跨包暴露未导出类型并防止响应字段漂移。
package users

import (
	"encoding/json"
	usersdto "mfncanvas/internal/modules/users/dto"
)

type deletedResponse struct {
	Deleted bool `json:"deleted"`
}

type idResponse struct {
	ID string `json:"id"`
}

type assetResponse struct {
	Asset usersdto.AssetSummary `json:"asset"`
}

type assetsResponse struct {
	Assets []json.RawMessage `json:"assets"`
}

type assetIDsResponse struct {
	IDs []string `json:"ids"`
}

type assetFoldersResponse struct {
	Folders []usersdto.AssetFolder `json:"folders"`
}

type assetFolderResponse struct {
	Folder usersdto.AssetFolder `json:"folder"`
}

type moveAssetsToFolderResponse struct {
	AssetIDs []string `json:"assetIds"`
	FolderID string   `json:"folderId"`
}

type userVoicesResponse struct {
	Voices []usersdto.UserVoice `json:"voices"`
}

type userVoiceResponse struct {
	Voice usersdto.UserVoice `json:"voice"`
}

type deletedAnchorCardResponse struct {
	Deleted bool   `json:"deleted"`
	ID      string `json:"id"`
}
