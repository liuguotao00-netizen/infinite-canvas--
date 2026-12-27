package repository

import (
	"mfncanvas/internal/testutil/testdb"
	"testing"

	usersmodel "mfncanvas/internal/modules/users/model"
)

func TestSumAssetPayloadBytesUsesOctetLengthForMultibyteUTF8(t *testing.T) {
	db := testdb.OpenTestDB(t)
	store := NewStore(db)
	payload := `{"title":"中文素材体积统计测试"}`
	if err := db.Create(&usersmodel.Asset{
		ID: "a-utf8", UserID: "u-utf8-asset", Title: "中文", Payload: payload,
		CreatedAt: "2026-04-10T00:00:00Z", UpdatedAt: "2026-04-10T00:00:00Z",
	}).Error; err != nil {
		t.Fatalf("seed asset: %v", err)
	}
	got, err := store.SumAssetPayloadBytes("u-utf8-asset")
	if err != nil {
		t.Fatalf("SumAssetPayloadBytes failed: %v", err)
	}
	if got != int64(len(payload)) {
		t.Fatalf("SumAssetPayloadBytes = %d, want UTF-8 byte len %d (rune len %d)", got, len(payload), len([]rune(payload)))
	}
}
