package service

import (
	usersdto "mfncanvas/internal/modules/users/dto"
)

func OfficialAssetCoverURL(item usersdto.OfficialAsset) string {
	if item.CoverURL != "" {
		return item.CoverURL
	}
	if item.Type == usersdto.OfficialAssetTypeImage {
		return item.URL
	}
	return ""
}
