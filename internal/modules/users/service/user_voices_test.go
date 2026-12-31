package service

import (
	"context"
	"testing"

	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/shared/userprincipal"
	"mfncanvas/internal/testutil/testdb"
)

func TestUserVoicesCRUDAndIsolation(t *testing.T) {
	db := testdb.OpenTestDB(t)
	ctx := context.Background()
	alice := userprincipal.AuthUser{ID: "u-alice"}
	bob := userprincipal.AuthUser{ID: "u-bob"}
	seedAnchorCardTestUser(t, db, alice.ID)
	seedAnchorCardTestUser(t, db, bob.ID)

	// 1. 参数校验：收藏音色必须提供 voiceId
	if _, err := CreateCurrentUserVoice(ctx, db, alice, usersdto.CreateUserVoiceRequest{
		Name:       "缺少 ID 的收藏音色",
		SourceType: usersdto.UserVoiceSourceFavorite,
	}); err == nil {
		t.Fatalf("expected validation error when favorite voice lacks voiceId")
	}

	// 2. 创建文字设计音色与收藏音色
	designed, err := CreateCurrentUserVoice(ctx, db, alice, usersdto.CreateUserVoiceRequest{
		Name:        "温柔电影旁白",
		Provider:    "minimax",
		SourceType:  usersdto.UserVoiceSourceDesigned,
		Description: "低沉温暖的女声旁白，语速略慢，适合纪录片",
		PreviewText: "欢迎来到光影世界。",
	})
	if err != nil {
		t.Fatalf("create designed voice: %v", err)
	}
	if designed.ID == "" || designed.IsFavorite {
		t.Fatalf("unexpected designed voice: %+v", designed)
	}

	favorite, err := CreateCurrentUserVoice(ctx, db, alice, usersdto.CreateUserVoiceRequest{
		Name:       "清晨播音男声",
		Provider:   "minimax",
		VoiceID:    "male-qn-qingse",
		SourceType: usersdto.UserVoiceSourceFavorite,
	})
	if err != nil {
		t.Fatalf("create favorite voice: %v", err)
	}
	if !favorite.IsFavorite {
		t.Fatalf("expected favorite source to default isFavorite=true")
	}

	// 3. 列表排序：收藏优先；单条精准解析
	list, err := ListCurrentUserVoices(ctx, db, alice)
	if err != nil {
		t.Fatalf("list voices: %v", err)
	}
	if len(list) != 2 || list[0].ID != favorite.ID {
		t.Fatalf("expected favorite voice first, got %+v", list)
	}
	resolved, err := ResolveCurrentUserVoice(ctx, db, alice.ID, favorite.VoiceID)
	if err != nil || resolved.ID != favorite.ID {
		t.Fatalf("ResolveCurrentUserVoice by voiceId failed: got=%+v err=%v", resolved, err)
	}

	// 4. 跨用户隔离：Bob 不能修改或删除 Alice 的音色
	newName := "越权修改"
	if _, _, err := UpdateCurrentUserVoice(ctx, db, bob, designed.ID, usersdto.UpdateUserVoiceRequest{
		Name: &newName,
	}); err == nil {
		t.Fatalf("expected not found when bob updates alice voice")
	}
	if _, err := DeleteCurrentUserVoice(ctx, db, bob, designed.ID); err == nil {
		t.Fatalf("expected not found when bob deletes alice voice")
	}

	// 5. Alice 更新并删除
	favTrue := true
	updatedName := "电影感女声旁白"
	updated, _, err := UpdateCurrentUserVoice(ctx, db, alice, designed.ID, usersdto.UpdateUserVoiceRequest{
		Name:       &updatedName,
		IsFavorite: &favTrue,
	})
	if err != nil {
		t.Fatalf("update voice: %v", err)
	}
	if updated.Name != updatedName || !updated.IsFavorite {
		t.Fatalf("unexpected updated voice: %+v", updated)
	}

	if _, err := DeleteCurrentUserVoice(ctx, db, alice, designed.ID); err != nil {
		t.Fatalf("delete voice: %v", err)
	}
	remaining, err := ListCurrentUserVoices(ctx, db, alice)
	if err != nil {
		t.Fatalf("list remaining: %v", err)
	}
	if len(remaining) != 1 || remaining[0].ID != favorite.ID {
		t.Fatalf("unexpected remaining voices: %+v", remaining)
	}

	// 6. 安全边界：拦截非法 SampleURL 协议与越权 SampleResourceKey
	if _, err := CreateCurrentUserVoice(ctx, db, alice, usersdto.CreateUserVoiceRequest{
		Name:       "非法协议样本",
		SourceType: usersdto.UserVoiceSourceCloned,
		SampleURL:  "javascript:alert(1)",
	}); err == nil {
		t.Fatalf("expected error for javascript: sampleUrl")
	}
	if _, err := CreateCurrentUserVoice(ctx, db, alice, usersdto.CreateUserVoiceRequest{
		Name:              "越权资源样本",
		SourceType:        usersdto.UserVoiceSourceCloned,
		SampleResourceKey: "resource:not-owned-by-alice",
	}); err == nil {
		t.Fatalf("expected forbidden error for unowned sampleResourceKey")
	}
	if _, err := CreateCurrentUserVoice(ctx, db, alice, usersdto.CreateUserVoiceRequest{
		Name:       "外链音频样本",
		SourceType: usersdto.UserVoiceSourceCloned,
		SampleURL:  "https://cdn.example.com/voice-demo.mp3",
	}); err != nil {
		t.Fatalf("expected https sampleUrl to be allowed, got %v", err)
	}
}
