// 本文件定义该 handler 子包专用的显式响应 DTO，避免跨包暴露未导出类型并防止响应字段漂移。
package users

import (
	"encoding/json"
)

type deletedResponse struct {
	Deleted bool `json:"deleted"`
}

type idResponse struct {
	ID string `json:"id"`
}

type assetResponse struct {
	Asset AssetSummary `json:"asset"`
}

type assetsResponse struct {
	Assets []json.RawMessage `json:"assets"`
}

type assetIDsResponse struct {
	IDs []string `json:"ids"`
}

type assetFoldersResponse struct {
	Folders []AssetFolder `json:"folders"`
}

type assetFolderResponse struct {
	Folder AssetFolder `json:"folder"`
}

type moveAssetsToFolderResponse struct {
	AssetIDs []string `json:"assetIds"`
	FolderID string   `json:"folderId"`
}
