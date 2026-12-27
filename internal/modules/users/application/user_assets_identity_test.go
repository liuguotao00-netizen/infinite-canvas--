package application

import (
	"encoding/json"
	"mfncanvas/internal/testutil/testdb"
	"sync"
	"testing"

	"gorm.io/gorm"

	settingssvc "mfncanvas/internal/modules/settings/service"
	storageMod "mfncanvas/internal/modules/storage"
	usersdto "mfncanvas/internal/modules/users/dto"
	usersrepository "mfncanvas/internal/modules/users/repository"
)

func newAssetIdentityTestService(t *testing.T, store *gorm.DB) Service {
	t.Helper()
	return New(store, Deps{
		Storage:                storageMod.NewRuntime(),
		RequireStorageWritable: func(string) error { return nil },
		RuntimePolicy: func(*gorm.DB) (settingssvc.RuntimeResourcePolicy, error) {
			return settingssvc.RuntimeResourcePolicy{AssetCount: 1000, StructuredDataMB: 100}, nil
		},
		CanvasBytes: func(tx *gorm.DB, userID string) (int64, error) { return 0, nil },
		AssetMutationLock: func(tx *gorm.DB, userID string) error {
			return usersrepository.LockActiveAdminGuardTx(tx)
		},
	})
}

func imageAssetPayload(id, storageKey, taskID string, outputIndex *int) json.RawMessage {
	metadata := map[string]any{"resourceKey": storageKey}
	if taskID != "" {
		metadata["taskId"] = taskID
	}
	if outputIndex != nil {
		metadata["outputIndex"] = *outputIndex
	}
	payload := map[string]any{
		"id": id, "kind": "image", "title": id, "status": "confirmed",
		"data": map[string]any{
			"storageKey": storageKey, "dataUrl": "/api/resources/" + storageKey + "/file",
			"width": 100, "height": 100, "bytes": 10, "mimeType": "image/png",
		},
		"metadata": metadata,
	}
	raw, _ := json.Marshal(payload)
	return raw
}

func TestUpsertAssetIdentityConcurrentTwoTabsCreatesOneAsset(t *testing.T) {
	store := testdb.OpenTestDB(t)
	svc := newAssetIdentityTestService(t, store)
	actor := usersdto.AuthUser{ID: "identity-tab-user", Username: "owner"}
	rawA := imageAssetPayload("tab-a-asset", "resource:res-shared", "", nil)
	rawB := imageAssetPayload("tab-b-asset", "resource:res-shared", "", nil)
	gate := make(chan struct{})
	var wg sync.WaitGroup
	results := make([]*usersdto.Asset, 2)
	errs := make([]error, 2)
	for index, raw := range []json.RawMessage{rawA, rawB} {
		wg.Add(1)
		go func(idx int, payload json.RawMessage) {
			defer wg.Done()
			<-gate
			results[idx], errs[idx] = svc.UpsertCurrentAssetJSON(actor, "", payload)
		}(index, raw)
	}
	close(gate)
	wg.Wait()
	for index, err := range errs {
		if err != nil {
			t.Fatalf("tab %d upsert failed: %v", index, err)
		}
	}
	if results[0] == nil || results[1] == nil || results[0].ID != results[1].ID {
		t.Fatalf("concurrent same-identity tabs must converge to one asset: %+v vs %+v", results[0], results[1])
	}
	count, err := usersrepository.NewStore(store).CountAssets(actor.ID)
	if err != nil || count != 1 {
		t.Fatalf("asset count=%d err=%v want 1", count, err)
	}
}

func imageAssetPayloadWithNodeID(id, storageKey, taskID string, outputIndex *int, nodeID string) json.RawMessage {
	raw, _ := json.Marshal(map[string]any{
		"id": id, "kind": "image", "title": id, "status": "confirmed",
		"data": map[string]any{
			"storageKey": storageKey, "dataUrl": "/api/resources/" + storageKey + "/file",
			"width": 100, "height": 100, "bytes": 10, "mimeType": "image/png",
		},
		"metadata": func() map[string]any {
			metadata := map[string]any{"resourceKey": storageKey, "nodeId": nodeID}
			if taskID != "" {
				metadata["taskId"] = taskID
			}
			if outputIndex != nil {
				metadata["outputIndex"] = *outputIndex
			}
			return metadata
		}(),
	})
	return raw
}

func TestUpsertAssetIdentityConvergesSameTaskResourceAcrossNodeIDs(t *testing.T) {
	store := testdb.OpenTestDB(t)
	svc := newAssetIdentityTestService(t, store)
	actor := usersdto.AuthUser{ID: "identity-node-id-user", Username: "owner"}
	output0 := 0
	first, err := svc.UpsertCurrentAssetJSON(actor, "", imageAssetPayloadWithNodeID("node-a-asset", "resource:res-node", "task-node", &output0, "header-result-0"))
	if err != nil {
		t.Fatal(err)
	}
	// 不同 nodeId（含旧的 -result- 后缀）但缺显式 outputIndex 时按输出 0 归并，不因节点命名重复建素材。
	second, err := svc.UpsertCurrentAssetJSON(actor, "", imageAssetPayloadWithNodeID("node-b-asset", "resource:res-node", "task-node", nil, "footer-result-9"))
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != first.ID {
		t.Fatalf("same task/resource across node ids must converge to %s, got %s", first.ID, second.ID)
	}
	output1 := 1
	third, err := svc.UpsertCurrentAssetJSON(actor, "", imageAssetPayloadWithNodeID("node-c-asset", "resource:res-node", "task-node", &output1, "header-result-0"))
	if err != nil {
		t.Fatal(err)
	}
	if third.ID == first.ID {
		t.Fatalf("different explicit output index must stay distinct: %s", third.ID)
	}
	count, err := usersrepository.NewStore(store).CountAssets(actor.ID)
	if err != nil || count != 2 {
		t.Fatalf("asset count=%d err=%v want 2", count, err)
	}
}

func TestUpsertAssetIdentityIsScopedByAccountAndKeepsMultiOutput(t *testing.T) {
	store := testdb.OpenTestDB(t)
	svc := newAssetIdentityTestService(t, store)
	actorA := usersdto.AuthUser{ID: "identity-account-a", Username: "a"}
	actorB := usersdto.AuthUser{ID: "identity-account-b", Username: "b"}
	first, err := svc.UpsertCurrentAssetJSON(actorA, "", imageAssetPayload("account-a-asset", "resource:res-cross", "", nil))
	if err != nil {
		t.Fatal(err)
	}
	other, err := svc.UpsertCurrentAssetJSON(actorB, "", imageAssetPayload("account-b-asset", "resource:res-cross", "", nil))
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == other.ID {
		t.Fatalf("different accounts must not share asset identity: %s", first.ID)
	}

	output0, output1 := 0, 1
	outA, err := svc.UpsertCurrentAssetJSON(actorA, "", imageAssetPayload("multi-out-0", "resource:res-multi", "task-multi", &output0))
	if err != nil {
		t.Fatal(err)
	}
	outB, err := svc.UpsertCurrentAssetJSON(actorA, "", imageAssetPayload("multi-out-1", "resource:res-multi", "task-multi", &output1))
	if err != nil {
		t.Fatal(err)
	}
	if outA.ID == outB.ID {
		t.Fatalf("different outputs must stay distinct assets: %s", outA.ID)
	}
	replay, err := svc.UpsertCurrentAssetJSON(actorA, "", imageAssetPayload("multi-out-1-replay", "resource:res-multi", "task-multi", &output1))
	if err != nil {
		t.Fatal(err)
	}
	if replay.ID != outB.ID {
		t.Fatalf("same task output replay must converge to %s, got %s", outB.ID, replay.ID)
	}
	count, err := usersrepository.NewStore(store).CountAssets(actorA.ID)
	if err != nil || count != 3 {
		t.Fatalf("account A asset count=%d err=%v want 3 (cross + 2 outputs)", count, err)
	}
}

func TestUpsertAssetIdentityNormalizesSignedURLRefresh(t *testing.T) {
	store := testdb.OpenTestDB(t)
	svc := newAssetIdentityTestService(t, store)
	actor := usersdto.AuthUser{ID: "identity-signed-user", Username: "owner"}
	signedPayload := func(id, signature string) json.RawMessage {
		raw, _ := json.Marshal(map[string]any{
			"id": id, "kind": "video", "title": id, "status": "confirmed",
			"data": map[string]any{
				"url":      "https://cdn.example.com/media/clip.mp4?X-Amz-Signature=" + signature + "&X-Amz-Expires=60&keep=1",
				"width":    1920,
				"height":   1080,
				"bytes":    100,
				"mimeType": "video/mp4",
			},
		})
		return raw
	}
	first, err := svc.UpsertCurrentAssetJSON(actor, "", signedPayload("signed-video-old", "old"))
	if err != nil {
		t.Fatal(err)
	}
	refreshed, err := svc.UpsertCurrentAssetJSON(actor, "", signedPayload("signed-video-new", "new"))
	if err != nil {
		t.Fatal(err)
	}
	if refreshed.ID != first.ID {
		t.Fatalf("signature refresh must reuse existing asset %s, got %s", first.ID, refreshed.ID)
	}
	count, err := usersrepository.NewStore(store).CountAssets(actor.ID)
	if err != nil || count != 1 {
		t.Fatalf("signed asset count=%d err=%v want 1", count, err)
	}
}
