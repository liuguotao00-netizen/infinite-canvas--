package application

import (
	"context"
	"errors"
	"testing"

	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/userprincipal"
)

// TestAnchorCardsAndVoicesRequireStorageWritable 验证创建/更新角色卡、商品卡与个人音色均强制受存储只读拦截。
func TestAnchorCardsAndVoicesRequireStorageWritable(t *testing.T) {
	readOnlyErr := kernel.NewBusinessError(kernel.ReasonStorageReadOnly, "存储空间已超限，账号已进入只读模式")
	svc := New(nil, Deps{
		RequireStorageWritable: func(userID string) error {
			if userID == "u-readonly" {
				return readOnlyErr
			}
			return nil
		},
	})
	actor := userprincipal.AuthUser{ID: "u-readonly"}
	ctx := context.Background()

	if _, err := svc.CreateCharacterCard(ctx, actor, usersdto.SaveCharacterCardRequest{Name: "角色"}); !errors.Is(err, readOnlyErr) {
		t.Fatalf("CreateCharacterCard err = %v, want readOnlyErr", err)
	}
	if _, err := svc.UpdateCharacterCard(ctx, actor, "ccard_1", usersdto.SaveCharacterCardRequest{Name: "角色", ExpectedRevision: 1}); !errors.Is(err, readOnlyErr) {
		t.Fatalf("UpdateCharacterCard err = %v, want readOnlyErr", err)
	}
	if _, err := svc.CreateProductCard(ctx, actor, usersdto.SaveProductCardRequest{Name: "商品"}); !errors.Is(err, readOnlyErr) {
		t.Fatalf("CreateProductCard err = %v, want readOnlyErr", err)
	}
	if _, err := svc.UpdateProductCard(ctx, actor, "pcard_1", usersdto.SaveProductCardRequest{Name: "商品", ExpectedRevision: 1}); !errors.Is(err, readOnlyErr) {
		t.Fatalf("UpdateProductCard err = %v, want readOnlyErr", err)
	}
	if _, err := svc.CreateUserVoice(ctx, actor, usersdto.CreateUserVoiceRequest{Name: "音色"}); !errors.Is(err, readOnlyErr) {
		t.Fatalf("CreateUserVoice err = %v, want readOnlyErr", err)
	}
	name := "新音色"
	if _, err := svc.UpdateUserVoice(ctx, actor, "voice_1", usersdto.UpdateUserVoiceRequest{Name: &name}); !errors.Is(err, readOnlyErr) {
		t.Fatalf("UpdateUserVoice err = %v, want readOnlyErr", err)
	}
	if err := svc.PurgeUserCardsAndVoicesTx(ctx, nil, "u-readonly"); err == nil {
		t.Fatal("PurgeUserCardsAndVoicesTx must reject nil tx")
	}
}
