package service

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"mfncanvas/internal/kernel"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

type canvasTeamIDKey struct{}

// WithCanvasTeamID 把团队 ID 写入请求上下文。团队 workspace 路由必须设置。
func WithCanvasTeamID(ctx context.Context, teamID string) context.Context {
	return context.WithValue(ctx, canvasTeamIDKey{}, strings.TrimSpace(teamID))
}

func CanvasTeamIDFromContext(ctx context.Context) string {
	teamID, _ := ctx.Value(canvasTeamIDKey{}).(string)
	return strings.TrimSpace(teamID)
}

// WorkspaceContentKey 解析画布归属：个人空间返回用户 ID，团队空间返回 t:{teamId}。
func WorkspaceContentKey(actorID, teamID string) (string, error) {
	actorID = strings.TrimSpace(actorID)
	teamID = strings.TrimSpace(teamID)
	if actorID == "" {
		return "", errors.New(MsgLoginRequired)
	}
	if teamID == "" {
		return actorID, nil
	}
	if _, err := repository.TeamMembershipForUser(teamID, actorID); err != nil {
		return "", kernel.NewAppError(http.StatusForbidden, "你没有访问该团队的权限")
	}
	return model.TeamContentKey(teamID), nil
}

// CanvasOwnerKey 当前请求的画布归属键。无 teamId 时等于当前用户 ID。
func CanvasOwnerKey(ctx context.Context) (string, error) {
	user, ok := UserFromContext(ctx)
	if !ok || user.ID == "" {
		return "", errors.New(MsgLoginRequired)
	}
	return WorkspaceContentKey(user.ID, CanvasTeamIDFromContext(ctx))
}
