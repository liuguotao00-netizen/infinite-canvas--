package users

import (
	"encoding/json"
	usersdto "mfncanvas/internal/modules/users/dto"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/httpx"
	"net/http"
	"strconv"
	"strings"
)

// UserAssets 分页查询当前用户素材库，支持类型/分类/文件夹/状态过滤。
func (endpoints Endpoints) UserAssets(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	query := r.URL.Query()
	page, _ := strconv.Atoi(query.Get("page"))
	pageSize, _ := strconv.Atoi(query.Get("pageSize"))
	var folderID *string
	if _, present := query["folderId"]; present {
		value := query.Get("folderId")
		folderID = &value
	}
	result, err := endpoints.UserAssetsUseCases.CurrentAssetsPage(actor, page, pageSize, usersdto.AssetPageFilter{
		Kind: query.Get("kind"), Category: query.Get("category"), FolderID: folderID,
		Uncategorized: query.Get("uncategorized") == "1", Status: query.Get("status"), Query: query.Get("q"),
	})
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, result)
}

// UpsertUserAsset 新建或覆盖当前用户的单个素材（5 MiB 上限）。
func (endpoints Endpoints) UpsertUserAsset(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req struct {
		Asset json.RawMessage `json:"asset"`
	}
	if err := httpx.DecodeJSONWithLimit(w, r, &req, 5<<20); err != nil {
		return
	}
	if len(req.Asset) == 0 {
		httpx.Fail(w, "请求参数无效")
		return
	}
	item, err := endpoints.UserAssetsUseCases.UpsertCurrentAssetJSON(actor, id, req.Asset)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, assetResponse{Asset: usersdto.AssetSummary{
		ID: item.ID, FolderID: item.FolderID, Kind: item.Kind, Category: item.Category,
		Status: item.Status, Title: item.Title, CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt,
	}})
}

// DeleteUserAsset 删除当前用户的单个素材；支持 ?purge=true 二次确认跳过画布/历史引用强制彻底删除。
func (endpoints Endpoints) DeleteUserAsset(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	purgeRaw := strings.TrimSpace(r.URL.Query().Get("purge"))
	purge := strings.EqualFold(purgeRaw, "true") || purgeRaw == "1"
	if err := endpoints.UserAssetsUseCases.DeleteCurrentAssets(actor, []string{id}, purge); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, idResponse{ID: id})
}

// BatchGetUserAssets 按 ID 批量读取当前用户素材。
func (endpoints Endpoints) BatchGetUserAssets(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	if len(req.IDs) == 0 {
		httpx.Fail(w, "请求参数无效")
		return
	}
	assets, err := endpoints.UserAssetsUseCases.CurrentAssetsByIDs(actor, req.IDs)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, assetsResponse{Assets: assets})
}

// BatchGetUserAssetsByResourceKeys 按稳定资源键批量查询当前用户既有素材（上限 200）。
func (endpoints Endpoints) BatchGetUserAssetsByResourceKeys(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req struct {
		ResourceKeys []string `json:"resourceKeys"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	assets, err := endpoints.UserAssetsUseCases.CurrentAssetsByResourceKeys(r.Context(), actor, req.ResourceKeys)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if assets == nil {
		assets = []json.RawMessage{}
	}
	httpx.OK(w, assetsResponse{Assets: assets})
}

// BatchDeleteUserAssets 按 ID 批量删除当前用户素材；支持 purge=true 二次确认强制彻底删除。
func (endpoints Endpoints) BatchDeleteUserAssets(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req struct {
		IDs   []string `json:"ids"`
		Purge bool     `json:"purge"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	if len(req.IDs) == 0 {
		httpx.OK(w, assetIDsResponse{IDs: []string{}})
		return
	}
	if err := endpoints.UserAssetsUseCases.DeleteCurrentAssets(actor, req.IDs, req.Purge); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, assetIDsResponse{IDs: req.IDs})
}

// MoveUserAssetsFolder 批量移动素材到指定文件夹（空 folderId 表示移出文件夹）。
func (endpoints Endpoints) MoveUserAssetsFolder(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req userssvc.MoveUserAssetsRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	if err := endpoints.UserAssetsUseCases.MoveCurrentAssetsToFolder(actor, req); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, moveAssetsToFolderResponse{AssetIDs: req.AssetIDs, FolderID: req.FolderID})
}

// UserAssetFolders 列出当前用户的素材文件夹。
func (endpoints Endpoints) UserAssetFolders(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	folders, err := endpoints.UserAssetsUseCases.CurrentAssetFolders(actor)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	if folders == nil {
		folders = []usersdto.AssetFolder{}
	}
	httpx.OK(w, assetFoldersResponse{Folders: folders})
}

// CreateUserAssetFolder 新建当前用户的素材文件夹。
func (endpoints Endpoints) CreateUserAssetFolder(w http.ResponseWriter, r *http.Request) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req userssvc.CreateUserAssetFolderRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	folder, err := endpoints.UserAssetsUseCases.CreateCurrentAssetFolder(actor, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, assetFolderResponse{Folder: folder})
}

// UpdateUserAssetFolder 重命名当前用户的素材文件夹。
func (endpoints Endpoints) UpdateUserAssetFolder(w http.ResponseWriter, r *http.Request, folderID string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req userssvc.UpdateUserAssetFolderRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		return
	}
	folder, err := endpoints.UserAssetsUseCases.UpdateCurrentAssetFolder(actor, folderID, req)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, assetFolderResponse{Folder: folder})
}

// DeleteUserAssetFolder 删除当前用户的素材文件夹（素材回到未分类）。
func (endpoints Endpoints) DeleteUserAssetFolder(w http.ResponseWriter, r *http.Request, folderID string) {
	actor, ok := endpoints.UserFromContext(r.Context())
	if !ok {
		httpx.FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	if err := endpoints.UserAssetsUseCases.DeleteCurrentAssetFolder(actor, folderID); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, idResponse{ID: folderID})
}
