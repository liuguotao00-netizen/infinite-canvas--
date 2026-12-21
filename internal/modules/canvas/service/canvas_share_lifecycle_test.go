package service

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvasrepository "mfncanvas/internal/modules/canvas/repository"
	"mfncanvas/internal/platform/database"
)

func createShareTestProject(t *testing.T, store *gorm.DB, owner, id string) canvasmodel.CanvasProject {
	t.Helper()
	projectData := `{
		"id":"` + id + `",
		"title":"分享测试",
		"viewport":{"x":0,"y":0,"k":1},
		"nodes":[
			{"id":"n1","type":"image","title":"图","metadata":{
				"content":"/api/resources/res-1/file",
				"apiKey":"super-secret-key",
				"taskId":"task-private",
				"storageKey":"resource:res-1",
				"nested":{"apiKey":"nested-secret","ok":"keep"}
			}},
			{"id":"n2","type":"video","metadata":{"storageKey":"resource:res-2"}}
		],
		"connections":[],
		"chatSessions":[{"secret":"should-not-leak"}],
		"remoteContentHash":"private-hash"
	}`
	now := time.Now().UTC().Format(time.RFC3339Nano)
	project := canvasmodel.CanvasProject{
		OwnerKey: owner, ID: id, ProjectData: projectData, Revision: 1,
		CreatedAt: now, UpdatedAt: now, DeletedAt: "",
	}
	if err := store.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	return project
}

func TestCanvasShareLifecycleRotateExpireDeleteAndPublicProjection(t *testing.T) {
	store := database.OpenTestDB(t)
	const owner, projectID = "owner-share", "project-share"
	project := createShareTestProject(t, store, owner, projectID)
	// 公开投影白名单：剥离私有字段，只保留引用资源白名单。
	publicView, allowed, err := PublicCanvasProject(project, "share-token")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(publicView)
	if err != nil {
		t.Fatal(err)
	}
	serialized := string(raw)
	for _, forbidden := range []string{"super-secret-key", "task-private", "nested-secret", "private-hash", "should-not-leak", "apiKey", "taskId", "storageKey"} {
		if strings.Contains(serialized, forbidden) {
			t.Fatalf("public projection leaked %q: %s", forbidden, serialized)
		}
	}
	if !allowed["res-1"] || !allowed["res-2"] {
		t.Fatalf("allowed resources=%v", allowed)
	}
	// 分享令牌创建/轮换：旧令牌失效。
	status, err := CreateCanvasShare(store, owner, projectID, CanvasShareRequest{ExpiresDays: 7})
	if err != nil || !status.Enabled || status.Token == "" {
		t.Fatalf("create share status=%+v err=%v", status, err)
	}
	firstToken := status.Token
	if _, _, err := SharedCanvasProject(store, firstToken); err != nil {
		t.Fatalf("new share token should resolve: %v", err)
	}
	publicShare, err := PublicCanvasShareByToken(store, firstToken)
	if err != nil || publicShare.Project.Title != "分享测试" {
		t.Fatalf("public share=%+v err=%v", publicShare, err)
	}
	rotated, err := CreateCanvasShare(store, owner, projectID, CanvasShareRequest{Rotate: true, ExpiresDays: 7})
	if err != nil || rotated.Token == "" || rotated.Token == firstToken {
		t.Fatalf("rotate share=%+v err=%v", rotated, err)
	}
	if _, _, err := SharedCanvasProject(store, firstToken); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("rotated old token must be invalid, got %v", err)
	}
	if _, _, err := SharedCanvasProject(store, rotated.Token); err != nil {
		t.Fatalf("rotated new token should work: %v", err)
	}
	// 过期令牌失效。
	share, err := canvasrepository.NewStore(store).CanvasShareForProject(owner, projectID)
	if err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Minute)
	share.ExpiresAt = &past
	if err := canvasrepository.NewStore(store).SaveCanvasShare(share); err != nil {
		t.Fatal(err)
	}
	if _, _, err := SharedCanvasProject(store, rotated.Token); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("expired share must be invalid, got %v", err)
	}
	// 重新创建后删除分享，令牌立即失效。
	recreated, err := CreateCanvasShare(store, owner, projectID, CanvasShareRequest{Rotate: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := DeleteCanvasShare(store, owner, projectID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := SharedCanvasProject(store, recreated.Token); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("deleted share token must be invalid, got %v", err)
	}
	// 禁用分享同样失效。
	disabled, err := CreateCanvasShare(store, owner, projectID, CanvasShareRequest{Rotate: true})
	if err != nil {
		t.Fatal(err)
	}
	share, err = canvasrepository.NewStore(store).CanvasShareForProject(owner, projectID)
	if err != nil {
		t.Fatal(err)
	}
	share.Enabled = false
	if err := canvasrepository.NewStore(store).SaveCanvasShare(share); err != nil {
		t.Fatal(err)
	}
	if _, _, err := SharedCanvasProject(store, disabled.Token); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("disabled share token must be invalid, got %v", err)
	}
}
