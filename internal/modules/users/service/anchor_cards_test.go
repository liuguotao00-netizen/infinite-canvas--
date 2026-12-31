package service

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"testing"

	storagedto "mfncanvas/internal/modules/storage/dto"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/anchorcard"
	"mfncanvas/internal/shared/userprincipal"
	"mfncanvas/internal/testutil/testdb"

	"gorm.io/gorm"
)

func fixedQuotaTx(limit int) AnchorCardQuotaResolverTx {
	return func(_ *gorm.DB) (int, error) { return limit, nil }
}

func seedAnchorCardTestUser(t *testing.T, db *gorm.DB, id string) {
	t.Helper()
	if err := db.Exec(`INSERT INTO users (id, username, role, user_group, status, created_at, updated_at) VALUES (?, ?, 'user', 'default', 'active', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z') ON CONFLICT (id) DO NOTHING`, id, id).Error; err != nil {
		t.Fatalf("seed test user %s: %v", id, err)
	}
}

func queryResourceRefIDs(t *testing.T, db *gorm.DB, ownerType, ownerID string) []string {
	t.Helper()
	var ids []string
	if err := db.Table("resource_references").
		Where("owner_type = ? AND owner_id = ?", ownerType, ownerID).
		Pluck("resource_id", &ids).Error; err != nil {
		t.Fatalf("query resource_references: %v", err)
	}
	sort.Strings(ids)
	return ids
}

func assertAppErrorReason(t *testing.T, err error, wantReason kernel.ErrorReason) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error reason %s, got nil", wantReason)
	}
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr == nil {
		t.Fatalf("expected *kernel.AppError(%s), got %T: %v", wantReason, err, err)
	}
	if appErr.Reason != wantReason {
		t.Fatalf("expected reason=%s, got reason=%s (status=%d, msg=%s)", wantReason, appErr.Reason, appErr.Status, appErr.Message)
	}
}

// TestAnchorCardStructuredResourceExtractionIgnoresFreeTextInjection 验证纯逻辑（无需 PG）：
// 1) 在角色卡/商品卡的自由文本字段（appearance/prompt/visualAnchor）夹带他人 resource:<uuid> 绝不进入结构化资源集合；
// 2) Update 缺少 expectedRevision > 0 时直接返回 400 invalid_argument；
// 3) 增量校验与脱引差集计算准确。
func TestAnchorCardStructuredResourceExtractionIgnoresFreeTextInjection(t *testing.T) {
	const victimID = "11111111-2222-3333-4444-555555555555"
	const ownedImg = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	const ownedAud = "99999999-8888-7777-6666-555555555555"

	charNorm, err := normalizeCharacterCardPayload(usersdto.SaveCharacterCardRequest{
		Name: "安全测试角色",
		Definition: anchorcard.CharacterCard{
			Appearance:             "夹带他人资源 resource:" + victimID + " 以及 /api/resources/" + victimID + "/file",
			VoiceSampleResourceKey: "resource:" + ownedAud,
			Outfits: []anchorcard.CharacterOutfit{
				{ID: "o1", Label: "造型1", StorageKey: "resource:" + ownedImg, Prompt: "prompt 里夹带 resource:" + victimID},
			},
		},
	})
	if err != nil {
		t.Fatalf("normalizeCharacterCardPayload: %v", err)
	}
	wantCharIDs := []string{ownedAud, ownedImg}
	sort.Strings(wantCharIDs)
	if !reflect.DeepEqual(charNorm.allResourceIDs, wantCharIDs) {
		t.Fatalf("character allResourceIDs = %v, want %v (must ignore injected text)", charNorm.allResourceIDs, wantCharIDs)
	}

	prodNorm, err := normalizeProductCardPayload(usersdto.SaveProductCardRequest{
		Name: "安全测试商品",
		Definition: anchorcard.ProductCard{
			VisualAnchor: "夹带 resource:" + victimID,
			Images: []anchorcard.ProductImage{
				{ID: "i1", Angle: "front", StorageKey: "resource:" + ownedImg},
			},
		},
	})
	if err != nil {
		t.Fatalf("normalizeProductCardPayload: %v", err)
	}
	if !reflect.DeepEqual(prodNorm.imageIDs, []string{ownedImg}) {
		t.Fatalf("product imageIDs = %v, want [%s]", prodNorm.imageIDs, ownedImg)
	}

	// Update 缺少 expectedRevision > 0 必须返回 400
	_, _, err = UpdateCurrentUserCharacterCard(context.Background(), nil, userprincipal.AuthUser{ID: "u1"}, "ccard_1", usersdto.SaveCharacterCardRequest{
		Name:             "无版本号更新",
		ExpectedRevision: 0,
	})
	assertAppErrorReason(t, err, kernel.ReasonInvalidArgument)

	_, _, err = UpdateCurrentUserProductCard(context.Background(), nil, userprincipal.AuthUser{ID: "u1"}, "pcard_1", usersdto.SaveProductCardRequest{
		Name:             "无版本号更新",
		ExpectedRevision: 0,
	})
	assertAppErrorReason(t, err, kernel.ReasonInvalidArgument)

	// 增量集合与脱引差集
	oldIDs := []string{"res-old-broken", "res-kept"}
	newIDs := []string{"res-kept", "res-added"}
	added := filterAddedResourceIDs(newIDs, makeResourceIDSet(oldIDs))
	if !reflect.DeepEqual(added, []string{"res-added"}) {
		t.Fatalf("filterAddedResourceIDs = %v, want [res-added]", added)
	}
	detached := diffDetachedResourceIDs(oldIDs, newIDs)
	if !reflect.DeepEqual(detached, []string{"res-old-broken"}) {
		t.Fatalf("diffDetachedResourceIDs = %v, want [res-old-broken]", detached)
	}
}

func TestCharacterCardsCRUDOptimisticLockAndResourceRefs(t *testing.T) {
	db := testdb.OpenTestDB(t)
	ctx := context.Background()
	alice := userprincipal.AuthUser{ID: "u-cc-alice"}
	bob := userprincipal.AuthUser{ID: "u-cc-bob"}
	seedAnchorCardTestUser(t, db, alice.ID)
	seedAnchorCardTestUser(t, db, bob.ID)

	if _, err := CreateCurrentUserCharacterCard(ctx, db, alice, usersdto.SaveCharacterCardRequest{}, fixedQuotaTx(0)); err == nil {
		t.Fatal("expected bad request when character name is missing")
	}
	if _, err := CreateCurrentUserCharacterCard(ctx, db, alice, usersdto.SaveCharacterCardRequest{
		Name: "非法协议角色",
		Definition: anchorcard.CharacterCard{
			VoiceSampleURL: "javascript:alert(1)",
		},
	}, fixedQuotaTx(0)); err == nil {
		t.Fatal("expected bad request for javascript voiceSampleUrl")
	}
	_, err := CreateCurrentUserCharacterCard(ctx, db, alice, usersdto.SaveCharacterCardRequest{
		Name: "越权引用角色",
		Definition: anchorcard.CharacterCard{
			Outfits: []anchorcard.CharacterOutfit{
				{ID: "o1", Label: "日常", StorageKey: "resource:res-other-user"},
			},
		},
	}, fixedQuotaTx(0))
	assertAppErrorReason(t, err, kernel.ReasonForbidden)

	created, err := CreateCurrentUserCharacterCard(ctx, db, alice, usersdto.SaveCharacterCardRequest{
		Name: "林晓晴",
		Role: "美妆主理人",
		Definition: anchorcard.CharacterCard{
			Aliases:          []string{"晓晴", "林姐", "晓晴"},
			Gender:           "女",
			Age:              "青年（18–29岁）",
			Personality:      "冷静克制、语调温柔",
			Appearance:       "栗色及肩微卷发，清透自然妆容",
			BodyStyle:        "高挑干练，极简通勤风",
			Clothing:         "浅灰通勤西装",
			Props:            "银色钢笔与皮质手账",
			ConsistencyLock:  "右眼下方淡泪痣，银色细框眼镜",
			MultiViewPrompt:  "三视图统一白色影棚纯底、正侧背比例一致",
			VoiceLanguage:    "普通话",
			VoiceAge:         "青年",
			VoiceTimbre:      "清亮知性、语速平稳",
			VoiceID:          "voice_001",
			VoiceName:        "清亮知性女声",
			SelectedOutfitID: "outfit-office",
			Outfits: []anchorcard.CharacterOutfit{
				{ID: "outfit-casual", Label: "居家针织", Prompt: "米白色宽松针织衫"},
				{ID: "outfit-office", Label: "西装通勤", Prompt: "浅灰垫肩西装外套"},
			},
		},
	}, fixedQuotaTx(0))
	if err != nil {
		t.Fatalf("create character card: %v", err)
	}
	if created.Revision != 1 || created.SelectedOutfitID != "outfit-office" {
		t.Fatalf("unexpected created card: %+v", created)
	}
	if !reflect.DeepEqual(created.Definition.Aliases, []string{"晓晴", "林姐"}) {
		t.Fatalf("expected deduplicated aliases, got %+v", created.Definition.Aliases)
	}

	list, err := ListCurrentUserCharacterCards(ctx, db, alice, usersdto.CharacterCardListFilter{Query: "林晓晴", Limit: 10})
	if err != nil || list.Total != 1 || len(list.Items) != 1 || list.Items[0].ID != created.ID {
		t.Fatalf("unexpected list result: total=%d items=%+v err=%v", list.Total, list.Items, err)
	}
	if _, err := GetCurrentUserCharacterCard(ctx, db, bob, created.ID); err == nil {
		t.Fatal("expected bob cannot read alice character card")
	}
	if _, err := DeleteCurrentUserCharacterCard(ctx, db, bob, created.ID); err == nil {
		t.Fatal("expected bob cannot delete alice character card")
	}

	_, _, err = UpdateCurrentUserCharacterCard(ctx, db, alice, created.ID, usersdto.SaveCharacterCardRequest{
		Name:             "林晓晴-并发冲突",
		ExpectedRevision: 99,
	})
	assertAppErrorReason(t, err, kernel.ReasonConflict)

	updated, _, err := UpdateCurrentUserCharacterCard(ctx, db, alice, created.ID, usersdto.SaveCharacterCardRequest{
		Name:             "林晓晴（升级版）",
		Role:             "护肤测评师",
		ExpectedRevision: 1,
		Definition: anchorcard.CharacterCard{
			SelectedOutfitID: "outfit-new",
			Outfits: []anchorcard.CharacterOutfit{
				{ID: "outfit-new", Label: "实验室白大褂"},
			},
		},
	})
	if err != nil {
		t.Fatalf("update character card: %v", err)
	}
	if updated.Revision != 2 {
		t.Fatalf("unexpected updated character card: %+v", updated)
	}

	if _, err := DeleteCurrentUserCharacterCard(ctx, db, alice, created.ID); err != nil {
		t.Fatalf("delete character card: %v", err)
	}
	if gotRefs := queryResourceRefIDs(t, db, storagedto.ResourceReferenceOwnerCharacterCard, created.ID); len(gotRefs) != 0 {
		t.Fatalf("expected empty resource refs after delete, got %v", gotRefs)
	}
}

func TestProductCardsCRUDFilteringOptimisticLockAndResourceRefs(t *testing.T) {
	db := testdb.OpenTestDB(t)
	ctx := context.Background()
	alice := userprincipal.AuthUser{ID: "u-pc-alice"}
	bob := userprincipal.AuthUser{ID: "u-pc-bob"}
	seedAnchorCardTestUser(t, db, alice.ID)
	seedAnchorCardTestUser(t, db, bob.ID)

	_, err := CreateCurrentUserProductCard(ctx, db, alice, usersdto.SaveProductCardRequest{
		Name: "超限图片商品",
		Definition: anchorcard.ProductCard{
			Images: []anchorcard.ProductImage{
				{ID: "i1", Angle: "cutout"}, {ID: "i2", Angle: "front"}, {ID: "i3", Angle: "side"},
				{ID: "i4", Angle: "back"}, {ID: "i5", Angle: "detail"}, {ID: "i6", Angle: "scene"},
			},
		},
	}, fixedQuotaTx(0))
	assertAppErrorReason(t, err, kernel.ReasonInvalidArgument)

	card, err := CreateCurrentUserProductCard(ctx, db, alice, usersdto.SaveProductCardRequest{
		Name: "极光便携榨汁杯",
		Definition: anchorcard.ProductCard{
			VisualAnchor:  "雾面薄荷绿杯身，透明杯盖带硅胶提环",
			VerifiedSpecs: "杯身材质 PCTG，附带 Type-C 充电线",
			SellingPoints: []string{" ", "轻巧随行", "Type-C 接口充电", "轻巧随行"},
			AvoidClaims:   "禁止宣称绝对零故障或医疗养生功效",
		},
	}, fixedQuotaTx(1))
	if err != nil {
		t.Fatalf("create product card: %v", err)
	}
	_, err = CreateCurrentUserProductCard(ctx, db, alice, usersdto.SaveProductCardRequest{Name: "第二张超限商品"}, fixedQuotaTx(1))
	assertAppErrorReason(t, err, kernel.ReasonConflict)
	if !reflect.DeepEqual(card.Definition.SellingPoints, []string{"轻巧随行", "Type-C 接口充电"}) {
		t.Fatalf("unexpected sellingPoints: %v", card.Definition.SellingPoints)
	}

	res, err := ListCurrentUserProductCards(ctx, db, alice, usersdto.ProductCardListFilter{Query: "榨汁杯"})
	if err != nil || res.Total != 1 || len(res.Items) != 1 {
		t.Fatalf("unexpected product list: total=%d items=%+v err=%v", res.Total, res.Items, err)
	}
	_, _, err = UpdateCurrentUserProductCard(ctx, db, bob, card.ID, usersdto.SaveProductCardRequest{Name: "越权修改", ExpectedRevision: 1})
	assertAppErrorReason(t, err, kernel.ReasonNotFound)

	_, _, err = UpdateCurrentUserProductCard(ctx, db, alice, card.ID, usersdto.SaveProductCardRequest{
		Name:             "版本号过旧",
		ExpectedRevision: 2,
	})
	assertAppErrorReason(t, err, kernel.ReasonConflict)

	updated, _, err := UpdateCurrentUserProductCard(ctx, db, alice, card.ID, usersdto.SaveProductCardRequest{
		Name:             "极光便携榨汁杯 Pro",
		ExpectedRevision: 1,
	})
	if err != nil || updated.Revision != 2 {
		t.Fatalf("update product card: %+v err=%v", updated, err)
	}

	if _, err := DeleteCurrentUserProductCard(ctx, db, alice, card.ID); err != nil {
		t.Fatalf("delete product card: %v", err)
	}
	if gotRefs := queryResourceRefIDs(t, db, storagedto.ResourceReferenceOwnerProductCard, card.ID); len(gotRefs) != 0 {
		t.Fatalf("expected empty product refs after delete, got %v", gotRefs)
	}
}
