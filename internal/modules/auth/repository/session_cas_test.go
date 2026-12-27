package repository

import (
	"mfncanvas/internal/testutil/testdb"
	"sync"
	"sync/atomic"
	"testing"

	authmodel "mfncanvas/internal/modules/auth/model"
)

func seedRefreshSession(t *testing.T) *Store {
	t.Helper()
	store := NewStore(testdb.OpenTestDB(t))
	session := authmodel.UserSession{
		ID: "sess-1", UserID: "u1", JTI: "jti-1", RefreshTokenHash: "old-hash",
		DeviceID: "d1", CreatedAt: "2026-01-01T00:00:00Z", LastSeenAt: "2026-01-01T00:00:00Z",
		ExpiresAt: "2099-01-01T00:00:00Z",
	}
	if err := store.SaveSession(session); err != nil {
		t.Fatalf("save session: %v", err)
	}
	return store
}

func TestRotateSessionRefreshCASRejectsReplay(t *testing.T) {
	store := seedRefreshSession(t)
	rotated, err := store.RotateSessionRefresh(authmodel.UserSession{ID: "sess-1", RefreshTokenHash: "new-hash", ExpiresAt: "2099-02-01T00:00:00Z", LastSeenAt: "2026-01-02T00:00:00Z", DeviceID: "d2", IP: "1.2.3.4", UserAgent: "ua"}, "old-hash", "2026-01-02T00:00:00Z")
	if err != nil || !rotated {
		t.Fatalf("first rotation = %v err=%v", rotated, err)
	}
	// 旧 refresh token 重放：CAS 必须失败。
	rotated, err = store.RotateSessionRefresh(authmodel.UserSession{ID: "sess-1", RefreshTokenHash: "attacker-hash", ExpiresAt: "2099-03-01T00:00:00Z", LastSeenAt: "2026-01-03T00:00:00Z"}, "old-hash", "2026-01-03T00:00:00Z")
	if err != nil {
		t.Fatalf("replay rotation error: %v", err)
	}
	if rotated {
		t.Fatal("old refresh token replay must not rotate")
	}
	updated, ok, err := store.GetSessionByID("sess-1")
	if err != nil || !ok {
		t.Fatalf("reload session: ok=%v err=%v", ok, err)
	}
	if updated.RefreshTokenHash != "new-hash" {
		t.Fatalf("refresh hash changed by replay: %q", updated.RefreshTokenHash)
	}
	if updated.PreviousRefreshHash != "old-hash" || updated.RotatedAt == "" || updated.DeviceID != "d2" || updated.IP != "1.2.3.4" || updated.UserAgent != "ua" {
		t.Fatalf("rotation must persist previous hash and device meta: %+v", updated)
	}
}

func TestRotateSessionRefreshConcurrentOnlyOneWins(t *testing.T) {
	store := seedRefreshSession(t)
	var winners atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			rotated, err := store.RotateSessionRefresh(authmodel.UserSession{ID: "sess-1", RefreshTokenHash: "hash-" + string(rune('a'+index)), ExpiresAt: "2099-02-01T00:00:00Z", LastSeenAt: "2026-01-02T00:00:00Z"}, "old-hash", "2026-01-02T00:00:00Z")
			if err == nil && rotated {
				winners.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if winners.Load() != 1 {
		t.Fatalf("concurrent CAS winners = %d, want exactly 1", winners.Load())
	}
}
