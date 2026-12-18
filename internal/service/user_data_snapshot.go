package service

import (
	"context"
	"encoding/json"
	"errors"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// UserDataSnapshot 账号工作区快照：画布全文 + 素材版本戳（列表走分页，不整包下发 payload）。
type UserDataSnapshot struct {
	Projects       []json.RawMessage     `json:"projects"`
	AssetRevisions []model.AssetRevision `json:"assetRevisions"`
}

func CurrentUserDataSnapshot(ctx context.Context) (UserDataSnapshot, error) {
	user, ok := UserFromContext(ctx)
	if !ok || user.ID == "" {
		return UserDataSnapshot{}, errors.New(MsgLoginRequired)
	}
	ownerKey, err := CanvasOwnerKey(ctx)
	if err != nil {
		return UserDataSnapshot{}, err
	}
	projects, err := CurrentUserCanvasProjects(ctx)
	if err != nil {
		return UserDataSnapshot{}, err
	}
	revisions := []model.AssetRevision{}
	if _, team := model.TeamIDFromContentKey(ownerKey); !team {
		revisions, err = repository.ListAssetRevisions(user.ID)
		if err != nil {
			return UserDataSnapshot{}, err
		}
		if revisions == nil {
			revisions = []model.AssetRevision{}
		}
	}
	return UserDataSnapshot{Projects: projects, AssetRevisions: revisions}, nil
}
