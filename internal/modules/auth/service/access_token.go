package service

import (
	"context"
	"errors"

	"mfncanvas/internal/platform/config"
	platformredis "mfncanvas/internal/platform/redis"

	"github.com/golang-jwt/jwt/v5"
	"gorm.io/gorm"
)

type TokenClaims struct {
	UserID    string `json:"userId"`
	Username  string `json:"username"`
	Role      string `json:"role"`
	SessionID string `json:"sid"`
	jwt.RegisteredClaims
}

func ParseToken(tokenText string) (TokenClaims, error) {
	claims := TokenClaims{}
	token, err := jwt.ParseWithClaims(tokenText, &claims, func(token *jwt.Token) (any, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("登录状态无效")
		}
		return []byte(config.Cfg.JWTSecret), nil
	})
	if err != nil || !token.Valid {
		return TokenClaims{}, errors.New("登录状态无效")
	}
	return claims, nil
}

// ActiveUserIDContext 仅返回已通过签名与会话校验的用户标识，角色与封禁状态由用户模块实时读取。
func ActiveUserIDContext(ctx context.Context, db *gorm.DB, cache *platformredis.Manager, token string) (string, bool) {
	claims, err := ParseToken(token)
	if err != nil || claims.SessionID == "" || !SessionActiveContext(ctx, db, cache, claims.SessionID) {
		return "", false
	}
	return claims.UserID, true
}
