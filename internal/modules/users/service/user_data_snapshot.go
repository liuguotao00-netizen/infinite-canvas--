package service

import (
	"encoding/json"
	usersdto "mfncanvas/internal/modules/users/dto"
)

// UserDataSnapshot 账号工作区快照：画布全文 + 素材版本戳（列表走分页，不整包下发 payload）。
type UserDataSnapshot struct {
	Projects       []json.RawMessage        `json:"projects"`
	AssetRevisions []usersdto.AssetRevision `json:"assetRevisions"`
}
