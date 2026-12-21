package service

import (
	"errors"

	usersdto "mfncanvas/internal/modules/users/dto"

	"strings"
	"unicode/utf8"
)

const userAssetPageSizeCap = 120

type CreateUserAssetFolderRequest struct {
	Name string `json:"name"`
}

type UpdateUserAssetFolderRequest struct {
	Name string `json:"name"`
}

type MoveUserAssetsRequest struct {
	AssetIDs []string `json:"assetIds"`
	FolderID string   `json:"folderId"`
}

func NormalizeAssetPage(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 40
	}
	if pageSize > userAssetPageSizeCap {
		pageSize = userAssetPageSizeCap
	}
	return page, pageSize
}

func AssetFacetMap(rows []usersdto.AssetFacetRow) map[string]int64 {
	result := make(map[string]int64, len(rows))
	for _, row := range rows {
		result[row.Key] = row.Count
	}
	return result
}

func NormalizeAssetFolderName(value string) (string, string, error) {
	name := strings.TrimSpace(value)
	if name == "" {
		return "", "", errors.New("请输入素材分类名称")
	}
	if utf8.RuneCountInString(name) > 40 {
		return "", "", errors.New("素材分类名称不能超过 40 个字符")
	}
	return name, strings.ToLower(name), nil
}

func UniqueNonemptyStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}
