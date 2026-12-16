package handler

import (
	"encoding/json"
	"net/http"
	"strconv"

	"mfncanvas/internal/model"
	"mfncanvas/internal/service"
)

func UserAssets(w http.ResponseWriter, r *http.Request) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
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
	result, err := service.CurrentAssetsPage(actor, page, pageSize, model.AssetPageFilter{
		Kind: query.Get("kind"), Category: query.Get("category"), FolderID: folderID,
		Uncategorized: query.Get("uncategorized") == "1", Status: query.Get("status"), Query: query.Get("q"),
	})
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, result)
}

func UpsertUserAsset(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req struct {
		Asset json.RawMessage `json:"asset"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 5<<20)).Decode(&req); err != nil || len(req.Asset) == 0 {
		Fail(w, "请求参数无效")
		return
	}
	item, err := service.UpsertCurrentAssetJSON(actor, id, req.Asset)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"asset": model.AssetSummary{
		ID: item.ID, FolderID: item.FolderID, Kind: item.Kind, Category: item.Category,
		Status: item.Status, Title: item.Title, CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt,
	}})
}

func DeleteUserAsset(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	if err := service.DeleteCurrentAssets(actor, []string{id}); err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]string{"id": id})
}

func BatchGetUserAssets(w http.ResponseWriter, r *http.Request) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	assets, err := service.CurrentAssetsByIDs(actor, req.IDs)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"assets": assets})
}

func BatchDeleteUserAssets(w http.ResponseWriter, r *http.Request) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.IDs) == 0 {
		Fail(w, "请选择要删除的素材")
		return
	}
	if err := service.DeleteCurrentAssets(actor, req.IDs); err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"ids": req.IDs})
}

func UserAssetFolders(w http.ResponseWriter, r *http.Request) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	folders, err := service.CurrentAssetFolders(actor)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"folders": folders})
}

func CreateUserAssetFolder(w http.ResponseWriter, r *http.Request) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req service.CreateUserAssetFolderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	folder, err := service.CreateCurrentAssetFolder(actor, req)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"folder": folder})
}

func UpdateUserAssetFolder(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req service.UpdateUserAssetFolderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	folder, err := service.UpdateCurrentAssetFolder(actor, id, req)
	if err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"folder": folder})
}

func DeleteUserAssetFolder(w http.ResponseWriter, r *http.Request, id string) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	if err := service.DeleteCurrentAssetFolder(actor, id); err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]string{"id": id})
}

func MoveUserAssetsFolder(w http.ResponseWriter, r *http.Request) {
	actor, ok := service.UserFromContext(r.Context())
	if !ok {
		FailWithStatus(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req service.MoveUserAssetsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Fail(w, "请求参数无效")
		return
	}
	if err := service.MoveCurrentAssetsToFolder(actor, req); err != nil {
		FailError(w, err)
		return
	}
	OK(w, map[string]any{"assetIds": req.AssetIDs, "folderId": req.FolderID})
}

