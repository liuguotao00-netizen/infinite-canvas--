package service

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvasrepo "mfncanvas/internal/modules/canvas/repository"
	"mfncanvas/internal/platform/database"

	"gorm.io/gorm"
)

func canvasLeaseTestProjectJSON(t *testing.T, title, content string) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"id":    "c1",
		"title": title,
		"nodes": []any{map[string]any{
			"id": "n1", "type": "text", "title": title,
			"metadata": map[string]any{"content": content},
		}},
		"connections": []any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestCanvasEditLeaseFieldDimension(t *testing.T) {
	db := database.OpenTestDB(t)
	now := time.Now().UTC()
	repo := canvasrepo.NewStore(db)
	// 同一节点分别由 session-a 持有 title 租约、session-b 持有 content 租约。
	titleProof := canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "session-a", Token: "tok-a", Field: "title"}
	contentProof := canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "session-b", Token: "tok-b", Field: "metadata.content"}
	if _, err := repo.ChangeCanvasEditLease("u1", "c1", canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "session-a", Field: "title"}, "acquire", "tok-a", now); err != nil {
		t.Fatalf("acquire title lease: %v", err)
	}
	if _, err := repo.ChangeCanvasEditLease("u1", "c1", canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "session-b", Field: "metadata.content"}, "acquire", "tok-b", now); err != nil {
		t.Fatalf("acquire content lease on same node should not conflict: %v", err)
	}
	before := canvasmodel.CanvasProject{OwnerKey: "u1", ID: "c1", ProjectData: canvasLeaseTestProjectJSON(t, "Old", "old-content")}
	after := canvasmodel.CanvasProject{OwnerKey: "u1", ID: "c1", ProjectData: canvasLeaseTestProjectJSON(t, "New", "new-content")}

	// 缺少任一字段凭据都应拒绝。
	if err := db.Transaction(func(tx *gorm.DB) error {
		return CheckCanvasEditLeases(tx, "u1", before, &after, []canvasmodel.CanvasEditProof{titleProof})
	}); err == nil {
		t.Fatal("missing content lease proof must be rejected")
	}
	// 仅修改 content（title 未变化）时，title 租约不应阻塞。
	contentOnly := canvasmodel.CanvasProject{OwnerKey: "u1", ID: "c1", ProjectData: canvasLeaseTestProjectJSON(t, "Old", "new-content")}
	if err := db.Transaction(func(tx *gorm.DB) error {
		return CheckCanvasEditLeases(tx, "u1", before, &contentOnly, []canvasmodel.CanvasEditProof{contentProof})
	}); err != nil {
		t.Fatalf("unchanged title lease must not block content write: %v", err)
	}
	// 同时提供两个字段凭据时允许整体写入。
	if err := db.Transaction(func(tx *gorm.DB) error {
		return CheckCanvasEditLeases(tx, "u1", before, &after, []canvasmodel.CanvasEditProof{titleProof, contentProof})
	}); err != nil {
		t.Fatalf("both field proofs should pass: %v", err)
	}
	// 释放 title 租约后，即使缺少 title 凭据也只受 content 租约约束。
	if _, err := repo.ChangeCanvasEditLease("u1", "c1", canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "session-a", Token: "tok-a", Field: "title"}, "release", "", now); err != nil {
		t.Fatalf("release title lease: %v", err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		return CheckCanvasEditLeases(tx, "u1", before, &after, []canvasmodel.CanvasEditProof{contentProof})
	}); err != nil {
		t.Fatalf("released title lease must not block: %v", err)
	}
}

func TestCanvasEditLeaseWholeNodeAndFieldConflict(t *testing.T) {
	db := database.OpenTestDB(t)
	now := time.Now().UTC()
	repo := canvasrepo.NewStore(db)
	whole := canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "s1", Token: "t1"}
	if _, err := repo.ChangeCanvasEditLease("u1", "c1", whole, "acquire", "t1", now); err != nil {
		t.Fatalf("acquire whole-node lease: %v", err)
	}
	field := canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "s2", Token: "t2", Field: "metadata.content"}
	if _, err := repo.ChangeCanvasEditLease("u1", "c1", field, "acquire", "t2", now); !errors.Is(err, canvasrepo.ErrCanvasEditLease) {
		t.Fatalf("field lease must conflict with whole-node lease, got %v", err)
	}
	// 整节点租约也不能在字段租约存在时申请成功。
	if _, err := repo.ChangeCanvasEditLease("u1", "c1", whole, "release", "", now); err != nil {
		t.Fatalf("release whole-node lease: %v", err)
	}
	if _, err := repo.ChangeCanvasEditLease("u1", "c1", field, "acquire", "t2", now); err != nil {
		t.Fatalf("acquire content lease: %v", err)
	}
	if _, err := repo.ChangeCanvasEditLease("u1", "c1", whole, "acquire", "t1", now); !errors.Is(err, canvasrepo.ErrCanvasEditLease) {
		t.Fatalf("whole-node acquire must conflict with existing field lease, got %v", err)
	}
}

func TestCanvasEditLeaseNormalizesMetadataFieldAndRenewExpire(t *testing.T) {
	db := database.OpenTestDB(t)
	now := time.Now().UTC()
	repo := canvasrepo.NewStore(db)
	acquire := canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "s1", Token: "t1", Field: "metadata.content"}
	if _, err := repo.ChangeCanvasEditLease("u1", "c1", acquire, "acquire", "t1", now); err != nil {
		t.Fatal(err)
	}
	// content 与 metadata.content 归一化后是同一字段，重复租约互斥。
	conflict := canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "s2", Token: "t2", Field: "content"}
	if _, err := repo.ChangeCanvasEditLease("u1", "c1", conflict, "acquire", "t2", now); !errors.Is(err, canvasrepo.ErrCanvasEditLease) {
		t.Fatalf("bare field should conflict with metadata.* lease: %v", err)
	}
	// 不同字段不冲突。
	title := canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "s2", Token: "t2", Field: "title"}
	if _, err := repo.ChangeCanvasEditLease("u1", "c1", title, "acquire", "t2", now); err != nil {
		t.Fatalf("different fields should not conflict: %v", err)
	}
	// renew 必须匹配 session/token 并延长过期时间。
	wrong := canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "s1", Token: "bad", Field: "content"}
	if _, err := repo.ChangeCanvasEditLease("u1", "c1", wrong, "renew", "", now); !errors.Is(err, canvasrepo.ErrCanvasEditLease) {
		t.Fatalf("renew with wrong token must fail: %v", err)
	}
	renewProof := canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "s1", Token: "t1", Field: "content"}
	renewed, err := repo.ChangeCanvasEditLease("u1", "c1", renewProof, "renew", "", now.Add(10*time.Second))
	if err != nil || !renewed.ExpiresAt.After(now.Add(35*time.Second)) {
		t.Fatalf("renewed=%+v err=%v", renewed, err)
	}
	// 过期后其他会话可重新申请。
	later := now.Add(2 * time.Minute)
	if _, err := repo.ChangeCanvasEditLease("u1", "c1", conflict, "acquire", "t3", later); err != nil {
		t.Fatalf("expired lease should be acquirable: %v", err)
	}
}

func TestCanvasEditLeaseReacquireAfterExpiryReplacesRow(t *testing.T) {
	db := database.OpenTestDB(t)
	now := time.Now().UTC()
	repo := canvasrepo.NewStore(db)
	// 空 field 表示整节点租约；它作为复合主键的一部分为零值，不能依赖 GORM Save 隐式 upsert。
	if _, err := repo.ChangeCanvasEditLease("u1", "c1", canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "s1"}, "acquire", "tok-1", now); err != nil {
		t.Fatalf("acquire whole-node lease: %v", err)
	}
	later := now.Add(31 * time.Second)
	acquired, err := repo.ChangeCanvasEditLease("u1", "c1", canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "s1"}, "acquire", "tok-2", later)
	if err != nil {
		t.Fatalf("re-acquire after expiry must replace expired row: %v", err)
	}
	if acquired.Token != "tok-2" || !acquired.ExpiresAt.After(later.Add(25*time.Second)) {
		t.Fatalf("unexpected reacquired lease: %+v", acquired)
	}
	var count int64
	if err := db.Model(&canvasmodel.CanvasEditLease{}).Where("owner_key = ? AND canvas_id = ? AND node_id = ?", "u1", "c1", "n1").Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("expected one lease row for node, got %d", count)
	}
}

func TestCanvasEditLeaseWriteConflictUsesUnifiedRules(t *testing.T) {
	db := database.OpenTestDB(t)
	now := time.Now().UTC()
	repo := canvasrepo.NewStore(db)
	// s1 持有整节点租约：s2 即使声明具体字段凭据也不能写入。
	if _, err := repo.ChangeCanvasEditLease("u1", "c1", canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "s1", Token: "t1"}, "acquire", "t1", now); err != nil {
		t.Fatal(err)
	}
	before := canvasmodel.CanvasProject{OwnerKey: "u1", ID: "c1", ProjectData: canvasLeaseTestProjectJSON(t, "Old", "old-content")}
	after := canvasmodel.CanvasProject{OwnerKey: "u1", ID: "c1", ProjectData: canvasLeaseTestProjectJSON(t, "New", "new-content")}
	if err := db.Transaction(func(tx *gorm.DB) error {
		return CheckCanvasEditLeases(tx, "u1", before, &after, []canvasmodel.CanvasEditProof{{NodeID: "n1", SessionID: "s2", Token: "t2", Field: "content"}})
	}); err == nil {
		t.Fatal("whole-node lease must block write from another session")
	}
	// 持租约会话的整节点 proof 可写；持 metadata.content 租约字段 proof 同样可写。
	if err := db.Transaction(func(tx *gorm.DB) error {
		return CheckCanvasEditLeases(tx, "u1", before, &after, []canvasmodel.CanvasEditProof{{NodeID: "n1", SessionID: "s1", Token: "t1"}})
	}); err != nil {
		t.Fatalf("matching whole-node lease proof should pass: %v", err)
	}
}
