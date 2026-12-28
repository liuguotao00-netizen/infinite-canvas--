package service

import (
	"context"
	"encoding/json"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvasrepo "mfncanvas/internal/modules/canvas/repository"
	"mfncanvas/internal/platform/database"

	"gorm.io/gorm"
)

func canvasLeaseTestProjectJSON(t *testing.T, nodeType, title, content, prompt string) string {
	t.Helper()
	metadata := map[string]any{"content": content, "prompt": prompt}
	if nodeType == "image" {
		metadata["storageKey"] = "resource:res-" + content
	}
	raw, err := json.Marshal(map[string]any{
		"id":    "c1",
		"title": title,
		"nodes": []any{map[string]any{
			"id": "n1", "type": nodeType, "title": title, "position": map[string]any{"x": 0, "y": 0},
			"metadata": metadata,
		}},
		"connections": []any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func extractLeaseNodesForTest(t *testing.T, raw string) []map[string]any {
	t.Helper()
	var doc struct {
		Nodes []map[string]any `json:"nodes"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Nodes
}

func checkLeaseProjectsForTest(t *testing.T, tx *gorm.DB, ownerKey string, before canvasmodel.CanvasProject, after *canvasmodel.CanvasProject, proofs []canvasmodel.CanvasEditProof) error {
	t.Helper()
	var afterNodes []map[string]any
	if after != nil {
		afterNodes = extractLeaseNodesForTest(t, after.ProjectData)
	}
	return CheckCanvasEditLeasesWithNodes(tx, ownerKey, before.ID, afterNodes, func() ([]map[string]any, error) {
		return extractLeaseNodesForTest(t, before.ProjectData), nil
	}, proofs)
}

func TestCanvasEditLeaseNodeDimensionSharesAuthorText(t *testing.T) {
	db := testdb.OpenTestDB(t)
	now := time.Now().UTC()
	repo := canvasrepo.NewStore(db)
	if _, err := repo.ChangeCanvasEditLease("u1", "c1", canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "session-a"}, "acquire", "tok-a", now); err != nil {
		t.Fatalf("acquire node lease: %v", err)
	}
	// 同一节点的标题、正文、提示词共享一份租约：其他会话申请同节点必须冲突，其他节点不受影响。
	if _, err := repo.ChangeCanvasEditLease("u1", "c1", canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "session-b"}, "acquire", "tok-b", now); !errors.Is(err, canvasrepo.ErrCanvasEditLease) {
		t.Fatalf("second session acquire on same node must conflict, got %v", err)
	}
	if _, err := repo.ChangeCanvasEditLease("u1", "c1", canvasmodel.CanvasEditProof{NodeID: "n2", SessionID: "session-b"}, "acquire", "tok-b2", now); err != nil {
		t.Fatalf("other node must not be blocked: %v", err)
	}
	var count int64
	if err := db.Model(&canvasmodel.CanvasEditLease{}).Where("owner_key = ? AND canvas_id = ? AND node_id = ?", "u1", "c1", "n1").Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("expected exactly one node lease row, got %d", count)
	}
	before := canvasmodel.CanvasProject{OwnerKey: "u1", ID: "c1", ProjectData: canvasLeaseTestProjectJSON(t, "text", "Old", "old-content", "old-prompt")}
	after := canvasmodel.CanvasProject{OwnerKey: "u1", ID: "c1", ProjectData: canvasLeaseTestProjectJSON(t, "text", "New", "new-content", "new-prompt")}
	// 缺少持有者凭证：标题/正文/提示词任意作者文本变化都应拒绝。
	if err := db.Transaction(func(tx *gorm.DB) error {
		return checkLeaseProjectsForTest(t, tx, "u1", before, &after, []canvasmodel.CanvasEditProof{{NodeID: "n1", SessionID: "session-b", Token: "tok-b2"}})
	}); err == nil {
		t.Fatal("other session proof must be rejected on node lease")
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		return checkLeaseProjectsForTest(t, tx, "u1", before, &after, []canvasmodel.CanvasEditProof{{NodeID: "n1", SessionID: "session-a", Token: "tok-a"}})
	}); err != nil {
		t.Fatalf("lease holder proof should allow text change: %v", err)
	}
	// 同时修改标题与正文时，单个节点凭证即可覆盖整节点作者文本。
	titleOnly := canvasmodel.CanvasProject{OwnerKey: "u1", ID: "c1", ProjectData: canvasLeaseTestProjectJSON(t, "text", "New", "old-content", "old-prompt")}
	if err := db.Transaction(func(tx *gorm.DB) error {
		return checkLeaseProjectsForTest(t, tx, "u1", before, &titleOnly, []canvasmodel.CanvasEditProof{{NodeID: "n1", SessionID: "session-b", Token: "tok-b2"}})
	}); err == nil {
		t.Fatal("missing holder proof for title change must be rejected")
	}
}

func TestCanvasEditLeaseRenewExpireAndTokenRotation(t *testing.T) {
	db := testdb.OpenTestDB(t)
	now := time.Now().UTC()
	repo := canvasrepo.NewStore(db)
	if _, err := repo.ChangeCanvasEditLease("u1", "c1", canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "s1"}, "acquire", "t1", now); err != nil {
		t.Fatal(err)
	}
	wrong := canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "s1", Token: "bad"}
	if _, err := repo.ChangeCanvasEditLease("u1", "c1", wrong, "renew", "", now); !errors.Is(err, canvasrepo.ErrCanvasEditLease) {
		t.Fatalf("renew with wrong token must fail: %v", err)
	}
	renewProof := canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "s1", Token: "t1"}
	renewed, err := repo.ChangeCanvasEditLease("u1", "c1", renewProof, "renew", "", now.Add(10*time.Second))
	if err != nil || renewed.Token != "t1" || !renewed.ExpiresAt.After(now.Add(35*time.Second)) {
		t.Fatalf("renewed=%+v err=%v", renewed, err)
	}
	// 活跃租约只认可同一 sessionId + token；同会话旧 token 或不带 token 的 acquire 均拒绝。
	if _, err := repo.ChangeCanvasEditLease("u1", "c1", canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "s1"}, "acquire", "t-other", now.Add(11*time.Second)); !errors.Is(err, canvasrepo.ErrCanvasEditLease) {
		t.Fatalf("acquire without matching credentials must conflict: %v", err)
	}
	// 过期后其他会话可接管，新授予使用新 token 且只保留一条节点租约。
	later := now.Add(2 * time.Minute)
	acquired, err := repo.ChangeCanvasEditLease("u1", "c1", canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "s2"}, "acquire", "t2", later)
	if err != nil {
		t.Fatalf("expired lease should be acquirable: %v", err)
	}
	if acquired.Token != "t2" || acquired.SessionID != "s2" || !acquired.ExpiresAt.After(later.Add(25*time.Second)) {
		t.Fatalf("unexpected reacquired lease: %+v", acquired)
	}
	var count int64
	if err := db.Model(&canvasmodel.CanvasEditLease{}).Where("owner_key = ? AND canvas_id = ? AND node_id = ?", "u1", "c1", "n1").Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("expected one lease row after expiry rotation, got %d", count)
	}
	if _, err := repo.ChangeCanvasEditLease("u1", "c1", renewProof, "release", "", later); !errors.Is(err, canvasrepo.ErrCanvasEditLease) {
		t.Fatalf("stale holder release must be rejected: %v", err)
	}
	if _, err := repo.ChangeCanvasEditLease("u1", "c1", canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "s2", Token: "t2"}, "release", "", later); err != nil {
		t.Fatalf("holder release failed: %v", err)
	}
}

func TestCanvasEditLeaseOnlyBlocksProtectedAuthorText(t *testing.T) {
	db := testdb.OpenTestDB(t)
	now := time.Now().UTC()
	repo := canvasrepo.NewStore(db)
	if _, err := repo.ChangeCanvasEditLease("u1", "c1", canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "s1"}, "acquire", "t1", now); err != nil {
		t.Fatal(err)
	}
	before := canvasmodel.CanvasProject{OwnerKey: "u1", ID: "c1", ProjectData: canvasLeaseTestProjectJSON(t, "text", "Title", "content", "prompt")}
	// 纯移动（作者文本未变）不被文本租约阻塞。
	var moved map[string]any
	if err := json.Unmarshal([]byte(before.ProjectData), &moved); err != nil {
		t.Fatal(err)
	}
	node := moved["nodes"].([]any)[0].(map[string]any)
	node["position"] = map[string]any{"x": 240, "y": 120}
	movedRaw, _ := json.Marshal(moved)
	movedProject := canvasmodel.CanvasProject{OwnerKey: "u1", ID: "c1", ProjectData: string(movedRaw)}
	if err := db.Transaction(func(tx *gorm.DB) error {
		return checkLeaseProjectsForTest(t, tx, "u1", before, &movedProject, nil)
	}); err != nil {
		t.Fatalf("pure move must not be blocked by text lease: %v", err)
	}
	// 媒体节点内容/资源变化不被文本租约阻塞。
	imageBefore := canvasmodel.CanvasProject{OwnerKey: "u1", ID: "c1", ProjectData: canvasLeaseTestProjectJSON(t, "image", "Title", "old", "prompt")}
	imageAfter := canvasmodel.CanvasProject{OwnerKey: "u1", ID: "c1", ProjectData: canvasLeaseTestProjectJSON(t, "image", "Title", "new", "prompt")}
	if err := db.Transaction(func(tx *gorm.DB) error {
		return checkLeaseProjectsForTest(t, tx, "u1", imageBefore, &imageAfter, nil)
	}); err != nil {
		t.Fatalf("media replacement must not be blocked by text lease: %v", err)
	}
	// 删除持有活跃租约的受保护节点必须提供持有者凭证。
	if err := db.Transaction(func(tx *gorm.DB) error {
		return checkLeaseProjectsForTest(t, tx, "u1", before, nil, nil)
	}); err == nil {
		t.Fatal("deleting node with active lease must require holder proof")
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		return checkLeaseProjectsForTest(t, tx, "u1", before, nil, []canvasmodel.CanvasEditProof{{NodeID: "n1", SessionID: "s1", Token: "t1"}})
	}); err != nil {
		t.Fatalf("deleting node with holder proof should pass: %v", err)
	}
}

func TestCanvasEditLeaseConcurrentAcquireSingleRow(t *testing.T) {
	db := testdb.OpenTestDB(t)
	repo := canvasrepo.NewStore(db)
	now := time.Now().UTC()
	const workers = 8
	successes := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			proof := canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "session-" + string(rune('a'+index))}
			if _, err := repo.ChangeCanvasEditLease("u1", "c1", proof, "acquire", "tok-"+string(rune('a'+index)), now); err == nil {
				successes <- struct{}{}
			} else if !errors.Is(err, canvasrepo.ErrCanvasEditLease) {
				t.Errorf("unexpected concurrent acquire error: %v", err)
			}
		}(i)
	}
	wg.Wait()
	close(successes)
	got := 0
	for range successes {
		got++
	}
	if got != 1 {
		t.Fatalf("concurrent acquire winners = %d, want 1", got)
	}
	var count int64
	if err := db.Model(&canvasmodel.CanvasEditLease{}).Where("owner_key = ? AND canvas_id = ? AND node_id = ? AND expires_at > ?", "u1", "c1", "n1", now).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("active node lease rows = %d, want 1", count)
	}
}

// TestCanvasEditLeaseNodeUniquePostgres 在 TEST_DATABASE_DSN 指定的 PostgreSQL 隔离 schema 上验证节点级唯一租约。
func TestCanvasEditLeaseNodeUniquePostgres(t *testing.T) {
	baseDSN := strings.TrimSpace(os.Getenv("TEST_DATABASE_DSN"))
	if baseDSN == "" {
		if os.Getenv("CI") == "true" {
			t.Fatalf("CI 环境下 TEST_DATABASE_DSN 未设置，禁止跳过 PostgreSQL 节点租约隔离验证")
		}
		t.Skip("TEST_DATABASE_DSN 未设置，跳过 PostgreSQL 节点租约隔离验证")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	adminConn, err := pgx.Connect(ctx, baseDSN)
	if err != nil {
		t.Fatalf("connect postgres admin: %v", err)
	}
	schema := "canvas_lease_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := adminConn.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		_ = adminConn.Close(ctx)
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanupCancel()
		_, _ = adminConn.Exec(cleanupCtx, `DROP SCHEMA IF EXISTS "`+schema+`" CASCADE`)
		_ = adminConn.Close(cleanupCtx)
	})
	tenantDSN := baseDSN
	if strings.HasPrefix(baseDSN, "postgres://") || strings.HasPrefix(baseDSN, "postgresql://") {
		parsed, parseErr := url.Parse(baseDSN)
		if parseErr != nil {
			t.Fatal(parseErr)
		}
		query := parsed.Query()
		query.Set("search_path", schema)
		parsed.RawQuery = query.Encode()
		tenantDSN = parsed.String()
	} else {
		tenantDSN = baseDSN + " search_path=" + schema
	}
	db, err := database.Open("postgres", tenantDSN)
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	t.Cleanup(func() { _ = database.Close(db) })
	if err := database.Up(ctx, db); err != nil {
		t.Fatalf("migrate postgres: %v", err)
	}
	repo := canvasrepo.NewStore(db)
	now := time.Now().UTC()
	if _, err := repo.ChangeCanvasEditLease("u1", "c1", canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "s1"}, "acquire", "t1", now); err != nil {
		t.Fatalf("acquire postgres lease: %v", err)
	}
	if _, err := repo.ChangeCanvasEditLease("u1", "c1", canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "s2"}, "acquire", "t2", now); !errors.Is(err, canvasrepo.ErrCanvasEditLease) {
		t.Fatalf("conflicting postgres acquire err = %v", err)
	}
	var active int64
	if err := db.Model(&canvasmodel.CanvasEditLease{}).Where("owner_key = ? AND canvas_id = ? AND node_id = ? AND expires_at > ?", "u1", "c1", "n1", now).Count(&active).Error; err != nil {
		t.Fatal(err)
	}
	if active != 1 {
		t.Fatalf("postgres active node leases = %d, want 1", active)
	}
	later := now.Add(2 * time.Minute)
	if _, err := repo.ChangeCanvasEditLease("u1", "c1", canvasmodel.CanvasEditProof{NodeID: "n1", SessionID: "s2"}, "acquire", "t2", later); err != nil {
		t.Fatalf("postgres reacquire after expiry: %v", err)
	}
	var total int64
	if err := db.Model(&canvasmodel.CanvasEditLease{}).Where("owner_key = ? AND canvas_id = ? AND node_id = ?", "u1", "c1", "n1").Count(&total).Error; err != nil {
		t.Fatal(err)
	}
	if total != 1 {
		t.Fatalf("postgres node lease rows = %d, want 1", total)
	}
}
