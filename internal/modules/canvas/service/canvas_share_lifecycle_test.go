package service

import (
	"encoding/json"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	canvasmodel "mfncanvas/internal/modules/canvas/model"
	canvasrepository "mfncanvas/internal/modules/canvas/repository"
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
			{"id":"n2","type":"video","metadata":{"storageKey":"resource:res-2"}},
			{"id":"n3","type":"text","title":"文本","metadata":{
				"content":"公开正文",
				"textFormat":"markdown",
				"richText":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"公开正文"}]}]}
			}}
		],
		"connections":[],
		"chatSessions":[{"secret":"should-not-leak"}],
		"remoteContentHash":"private-hash"
	}`
	now := time.Now().UTC().Format(time.RFC3339Nano)
	project := canvasmodel.CanvasProject{
		OwnerKey: owner, ID: id, ProjectData: projectData, Revision: 1,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	return project
}

func TestCanvasShareLifecycleRotateExpireDeleteAndPublicProjection(t *testing.T) {
	store := testdb.OpenTestDB(t)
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
	if !strings.Contains(serialized, `"richText"`) || !strings.Contains(serialized, "公开正文") || !strings.Contains(serialized, `"textFormat":"markdown"`) {
		t.Fatalf("public projection should retain text richText/textFormat: %s", serialized)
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

// TestPublicCanvasProjectRetainsConnectionStyleAndGroupMetadata 验证公开分享白名单投影：
// 1) 保留顶层 connectionStyle（缺失时按 omitempty 省略）；
// 2) 保留分组相关 metadata 字段 groupId / collapsed / accentColor / expandedHeight；
// 3) 持续剥离 fileUploadProgress / apiKey / taskId / taskUpdatedAt / storageKey 等私有与瞬态键。
func TestPublicCanvasProjectRetainsConnectionStyleAndGroupMetadata(t *testing.T) {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	withStyle := canvasmodel.CanvasProject{
		OwnerKey:  "owner-group-share",
		ID:        "proj-group-share",
		Revision:  1,
		CreatedAt: now,
		UpdatedAt: now,
		ProjectData: `{
			"id":"proj-group-share",
			"title":"分组与连线样式分享",
			"backgroundMode":"dots",
			"connectionStyle":"step",
			"viewport":{"x":10,"y":20,"k":1.2},
			"nodes":[
				{
					"id":"grp-1",
					"type":"group",
					"title":"分镜分组",
					"metadata":{
						"collapsed":true,
						"accentColor":"amber",
						"expandedHeight":640,
						"apiKey":"must-strip",
						"fileUploadProgress":55,
						"taskUpdatedAt":"2026-01-01T00:00:00Z"
					}
				},
				{
					"id":"child-1",
					"type":"text",
					"title":"分镜脚本",
					"parentId":"grp-1",
					"metadata":{
						"groupId":"grp-1",
						"content":"镜头一",
						"taskId":"private-task-id"
					}
				}
			],
			"connections":[{"id":"c1","fromNodeId":"grp-1","toNodeId":"child-1","fromHandleId":"right","toHandleId":"left"}]
		}`,
	}

	view, _, err := PublicCanvasProject(withStyle, "tok-group-share")
	if err != nil {
		t.Fatalf("PublicCanvasProject failed: %v", err)
	}
	if view.ConnectionStyle != "step" {
		t.Fatalf("ConnectionStyle = %#v, want \"step\"", view.ConnectionStyle)
	}
	raw, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["connectionStyle"] != "step" {
		t.Fatalf("serialized connectionStyle = %#v, want \"step\"", decoded["connectionStyle"])
	}
	nodes := decoded["nodes"].([]any)
	if len(nodes) != 2 {
		t.Fatalf("expected 2 nodes, got %d", len(nodes))
	}
	groupMeta := nodes[0].(map[string]any)["metadata"].(map[string]any)
	if groupMeta["collapsed"] != true || groupMeta["accentColor"] != "amber" || groupMeta["expandedHeight"] != float64(640) {
		t.Fatalf("group metadata lost required fields: %#v", groupMeta)
	}
	for _, stripped := range []string{"apiKey", "fileUploadProgress", "taskUpdatedAt"} {
		if _, exists := groupMeta[stripped]; exists {
			t.Fatalf("group metadata leaked %q: %#v", stripped, groupMeta)
		}
	}
	childMeta := nodes[1].(map[string]any)["metadata"].(map[string]any)
	if childMeta["groupId"] != "grp-1" || childMeta["content"] != "镜头一" {
		t.Fatalf("child metadata lost groupId/content: %#v", childMeta)
	}
	if _, exists := childMeta["taskId"]; exists {
		t.Fatalf("child metadata leaked taskId: %#v", childMeta)
	}

	// 缺失 connectionStyle 时，序列化结果应因 omitempty 省略该键。
	withoutStyle := withStyle
	withoutStyle.ProjectData = `{"id":"proj-no-style","title":"默认样式","nodes":[],"connections":[]}`
	plainView, _, err := PublicCanvasProject(withoutStyle, "tok-plain")
	if err != nil {
		t.Fatalf("PublicCanvasProject without connectionStyle failed: %v", err)
	}
	plainRaw, err := json.Marshal(plainView)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(plainRaw), `"connectionStyle"`) {
		t.Fatalf("omitted connectionStyle should not appear in JSON: %s", plainRaw)
	}
}
