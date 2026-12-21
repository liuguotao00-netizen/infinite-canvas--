// Package workspace 定义跨模块统一的资源归属键。
// 本期仅支持个人空间（OwnerKey.String()==userID）；团队前缀 t:<teamID> 保留为未来解析扩展缝。
package workspace

import (
	"context"
	"mfncanvas/internal/platform/kernel"
	"strings"
)

type Kind string

const (
	KindPersonal Kind = "personal"
	KindTeam     Kind = "team"
)

// OwnerKey 是画布等资源的归属键；个人空间使用 UserID，团队空间使用 t:<teamID>。
type OwnerKey struct {
	Kind   Kind   `json:"kind"`
	UserID string `json:"userId,omitempty"`
	TeamID string `json:"teamId,omitempty"`
}

func Personal(userID string) OwnerKey {
	return OwnerKey{Kind: KindPersonal, UserID: strings.TrimSpace(userID)}
}

func Team(teamID string) OwnerKey {
	return OwnerKey{Kind: KindTeam, TeamID: strings.TrimSpace(teamID)}
}

func (k OwnerKey) String() string {
	if k.Kind == KindTeam && k.TeamID != "" {
		return "t:" + k.TeamID
	}
	return strings.TrimSpace(k.UserID)
}

func (k OwnerKey) IsZero() bool {
	return k.String() == ""
}

// Parse 从持久化归属键还原；"t:" 前缀为保留的团队约定，其余一律视为个人用户 ID。
func Parse(raw string) OwnerKey {
	raw = strings.TrimSpace(raw)
	if teamID, ok := strings.CutPrefix(raw, "t:"); ok && teamID != "" {
		return Team(teamID)
	}
	return Personal(raw)
}

type userIDContextKey struct{}

// WithUserID 把已认证用户写入 context，供 Resolve 在无数据库依赖的情况下解析归属。
func WithUserID(ctx context.Context, userID string) context.Context {
	return context.WithValue(kernel.EnsureContext(ctx), userIDContextKey{}, strings.TrimSpace(userID))
}

func UserIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	userID, _ := ctx.Value(userIDContextKey{}).(string)
	return strings.TrimSpace(userID)
}

// Resolve 目前只返回个人归属；团队解析器在未来启用团队功能时通过显式扩展注入。
func Resolve(ctx context.Context) OwnerKey {
	return Personal(UserIDFromContext(ctx))
}
