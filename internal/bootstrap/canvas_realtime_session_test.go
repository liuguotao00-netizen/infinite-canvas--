package bootstrap

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	authmodel "mfncanvas/internal/modules/auth/model"
	authrepository "mfncanvas/internal/modules/auth/repository"
	authsvc "mfncanvas/internal/modules/auth/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	usersmodel "mfncanvas/internal/modules/users/model"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/config"
	platformredis "mfncanvas/internal/platform/redis"
)

func httptestRequestWithBearer(token string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "http://example.com/realtime", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	return req
}

func TestCanvasRealtimeSessionRevalidationRejectsRevokedAndBanned(t *testing.T) {
	store := openTestStore(t)
	redisManager := platformredis.NewManager()
	t.Cleanup(func() { _ = redisManager.Close() })
	previousSecret := config.Cfg.JWTSecret
	if previousSecret == "" {
		config.Cfg.JWTSecret = "test-jwt-secret-for-realtime-revalidation"
		t.Cleanup(func() { config.Cfg.JWTSecret = previousSecret })
	}
	account, err := userssvc.CreateAuthAccount(store, userssvc.AuthAccount{
		ID: "u-rt", Username: "rt-user", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive,
	})
	if err != nil {
		t.Fatal(err)
	}
	sessionID := "sess-rt"
	if err := authrepository.NewStore(store).SaveSession(authmodel.UserSession{
		ID: sessionID, UserID: account.ID, JTI: "jti-rt", RefreshTokenHash: "hash-rt",
		CreatedAt: time.Now().UTC().Format(time.RFC3339), LastSeenAt: time.Now().UTC().Format(time.RFC3339),
		ExpiresAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
	}); err != nil {
		t.Fatal(err)
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, authsvc.TokenClaims{
		UserID: account.ID, Username: account.Username, Role: account.Role, SessionID: sessionID,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	}).SignedString([]byte(config.Cfg.JWTSecret))
	if err != nil {
		t.Fatal(err)
	}
	req := httptestRequestWithBearer(token)
	if err := authsvc.RevalidateRealtimeSession(context.Background(), store, redisManager, req, account.ID); err != nil {
		t.Fatalf("active session should validate: %v", err)
	}
	// 吊销会话后必须拒绝。
	if err := authrepository.NewStore(store).RevokeSession(sessionID, time.Now().UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	if err := authsvc.RevalidateRealtimeSession(context.Background(), store, redisManager, req, account.ID); err == nil {
		t.Fatal("revoked session must be rejected")
	}
	// 重新激活会话但禁用账号也必须拒绝。
	if err := store.Model(&authmodel.UserSession{}).Where("id = ?", sessionID).Update("revoked_at", "").Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Model(&usersmodel.User{}).Where("id = ?", account.ID).Update("status", usersdto.UserStatusBan).Error; err != nil {
		t.Fatal(err)
	}
	if err := authsvc.RevalidateRealtimeSession(context.Background(), store, redisManager, req, account.ID); err == nil {
		t.Fatal("banned user must be rejected")
	}
}
