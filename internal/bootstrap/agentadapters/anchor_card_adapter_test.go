package agentadapters

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"gorm.io/gorm"

	agentdto "mfncanvas/internal/modules/agent/dto"
	usersapp "mfncanvas/internal/modules/users/application"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/testutil/testdb"
)

func TestAnchorCardAdapterIdempotentCreateFactsGuardAndIsolation(t *testing.T) {
	db := testdb.OpenTestDB(t)
	ctx := context.Background()
	if err := userssvc.EnsureDefaultUserGroup(db); err != nil {
		t.Fatalf("seed default user group: %v", err)
	}
	for _, uid := range []string{"user-alice", "user-bob"} {
		if err := db.Exec(`INSERT INTO users (id, username, role, user_group, status, created_at, updated_at) VALUES (?, ?, 'user', 'default', 'active', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z') ON CONFLICT (id) DO NOTHING`, uid, uid).Error; err != nil {
			t.Fatalf("seed user %s: %v", uid, err)
		}
	}
	for _, rid := range []string{"img-char-1", "img-prod-1"} {
		if err := db.Exec(`INSERT INTO resources (id, user_id, kind, status, mime_type, size, provider, object_key, created_at, updated_at) VALUES (?, 'user-alice', 'image', 'ready', 'image/png', 1024, 'local', ?, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z') ON CONFLICT (id) DO NOTHING`, rid, "test/"+rid+".png").Error; err != nil {
			t.Fatalf("seed resource %s: %v", rid, err)
		}
	}
	adapter := AnchorCardAdapter{
		Users: usersapp.New(db, usersapp.Deps{
			ActiveMembership: func(_ *gorm.DB, _ string, _ time.Time) (string, string, bool, error) {
				return "", "", false, nil
			},
		}),
	}

	// 1) 确定性 PresetID 创建角色卡 + 崩溃重放幂等返回同记录
	charDef, _ := json.Marshal(map[string]any{
		"name":             "林晚",
		"role":             "女主角",
		"selectedOutfitId": "outfit-1",
		"outfits": []any{
			map[string]any{"id": "outfit-1", "label": "日常", "storageKey": "resource:img-char-1"},
		},
	})
	charReq := agentdto.SaveAnchorCharacterCardRequest{
		UserID:     "user-alice",
		CardID:     "ccard_0123456789abcdef01234567",
		Create:     true,
		Name:       "林晚",
		Role:       "女主角",
		Definition: charDef,
	}
	created, err := adapter.SaveCharacterCard(ctx, charReq)
	if err != nil {
		t.Fatalf("SaveCharacterCard create failed: %v", err)
	}
	if created.ID != charReq.CardID || created.Revision != 1 {
		t.Fatalf("unexpected created character card: %+v", created)
	}
	replayed, err := adapter.SaveCharacterCard(ctx, charReq)
	if err != nil {
		t.Fatalf("SaveCharacterCard replay should be idempotent, got err: %v", err)
	}
	if replayed.ID != created.ID || replayed.Revision != 1 {
		t.Fatalf("unexpected replayed character card: %+v", replayed)
	}

	// 2) 跨账号隔离：user-bob 无法读取 user-alice 的卡片
	if _, err := adapter.GetCard(ctx, "user-bob", "character", created.ID); err == nil {
		t.Fatal("expected cross-user GetCard to fail")
	}

	// 3) 保存商品卡并校验返回记录
	prodDef, _ := json.Marshal(map[string]any{
		"name":           "极光保温杯",
		"activeImageIds": []any{"img-1"},
		"images": []any{
			map[string]any{"id": "img-1", "angle": "front", "storageKey": "resource:img-prod-1"},
		},
	})
	prodSaved, err := adapter.SaveProductCard(ctx, agentdto.SaveAnchorProductCardRequest{
		UserID:     "user-alice",
		CardID:     "pcard_0123456789abcdef01234567",
		Create:     true,
		Name:       "极光保温杯",
		Definition: prodDef,
	})
	if err != nil {
		t.Fatalf("SaveProductCard failed: %v", err)
	}
	if prodSaved.ID != "pcard_0123456789abcdef01234567" || prodSaved.Revision != 1 {
		t.Fatalf("unexpected saved product card: %+v", prodSaved)
	}

	// 4) 检索支持 kind=all 同时命中角色卡与商品卡
	searchRes, err := adapter.SearchCards(ctx, agentdto.AnchorCardSearchRequest{
		UserID: "user-alice", Kind: "all", Limit: 10,
	})
	if err != nil || searchRes.Total != 2 || len(searchRes.Items) != 2 {
		t.Fatalf("expected 2 cards in search all, err=%v res=%+v", err, searchRes)
	}

	// 5) 未配置 Storage 时校验媒体资源必须显式拒绝，绝不静默放行
	if err := adapter.VerifyMediaResources(ctx, "user-alice", []agentdto.AnchorMediaResourceCheck{
		{StorageKey: "resource:img-char-1", ExpectedKind: "image"},
	}); err == nil {
		t.Fatal("VerifyMediaResources without Storage must fail closed")
	}
}
