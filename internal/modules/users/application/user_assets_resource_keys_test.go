package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mfncanvas/internal/testutil/testdb"
	"testing"

	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/kernel"
)

func TestCurrentAssetsByResourceKeysBatchLookup(t *testing.T) {
	store := testdb.OpenTestDB(t)
	svc := newAssetIdentityTestService(t, store)
	owner := usersdto.AuthUser{ID: "rk-owner", Username: "owner"}
	other := usersdto.AuthUser{ID: "rk-other", Username: "other"}

	// 1. 普通 resource:<id> 素材
	if _, err := svc.UpsertCurrentAssetJSON(owner, "", imageAssetPayload("asset-r1", "resource:res-alpha", "", nil)); err != nil {
		t.Fatalf("seed asset-r1: %v", err)
	}
	// 2. 带旧签名参数的外部 URL 素材
	signedRaw, _ := json.Marshal(map[string]any{
		"id": "asset-signed", "kind": "image", "title": "signed", "status": "confirmed",
		"data": map[string]any{
			"storageKey": "",
			"dataUrl":    "https://cdn.example.com/media/clip.png?X-Amz-Signature=oldsig&X-Amz-Expires=30&keep=1",
			"width":      100, "height": 100, "bytes": 10, "mimeType": "image/png",
		},
		"metadata": map[string]any{"resourceKey": "https://cdn.example.com/media/clip.png?keep=1"},
	})
	if _, err := svc.UpsertCurrentAssetJSON(owner, "", signedRaw); err != nil {
		t.Fatalf("seed asset-signed: %v", err)
	}
	// 3. 文本素材不应误命中
	textRaw, _ := json.Marshal(map[string]any{
		"id": "asset-text", "kind": "text", "title": "note", "status": "confirmed",
		"data": map[string]any{"content": "resource:res-alpha"},
	})
	if _, err := svc.UpsertCurrentAssetJSON(owner, "", textRaw); err != nil {
		t.Fatalf("seed asset-text: %v", err)
	}
	// 4. 其他用户的同资源键素材必须严格隔离
	if _, err := svc.UpsertCurrentAssetJSON(other, "", imageAssetPayload("other-asset-r1", "resource:res-alpha", "", nil)); err != nil {
		t.Fatalf("seed other-asset-r1: %v", err)
	}

	ctx := context.Background()
	matched, err := svc.CurrentAssetsByResourceKeys(ctx, owner, []string{
		"resource:res-alpha",
		"https://cdn.example.com/media/clip.png?X-Amz-Signature=newsig&X-Amz-Expires=120&keep=1",
		"resource:non-existent",
	})
	if err != nil {
		t.Fatalf("CurrentAssetsByResourceKeys failed: %v", err)
	}
	gotIDs := map[string]bool{}
	for _, raw := range matched {
		var row struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			t.Fatalf("unmarshal matched asset: %v", err)
		}
		gotIDs[row.ID] = true
	}
	if len(gotIDs) != 2 || !gotIDs["asset-r1"] || !gotIDs["asset-signed"] {
		t.Fatalf("expected only asset-r1 and asset-signed, got %+v", gotIDs)
	}

	// 空列表返回空切片且无错误
	empty, err := svc.CurrentAssetsByResourceKeys(ctx, owner, []string{"  ", ""})
	if err != nil || len(empty) != 0 {
		t.Fatalf("expected empty slice for blank input, got len=%d err=%v", len(empty), err)
	}

	// 超过 200 个资源键必须返回 400 invalid_argument
	tooMany := make([]string, 201)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("resource:res-%03d", i)
	}
	_, err = svc.CurrentAssetsByResourceKeys(ctx, owner, tooMany)
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Reason != kernel.ReasonInvalidArgument {
		t.Fatalf("expected invalid_argument for >200 resource keys, got %v", err)
	}
}
