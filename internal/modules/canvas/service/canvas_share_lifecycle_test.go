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

// TestPublicCanvasProjectStaticParamsAndVideoDraftBadge 验证 P1-1 公开分享白名单补全与只读样片徽标投影：
//  1. 保留无敏感性的静态创作参数（imageResolution/imageParameters/imageOutputFormat/mode/negativePrompt/multiShot/shotType/cameraControl/videoReferenceMode/videoEditOperation）；
//  2. 仅对已就绪样片投影只读 videoDraft: true + videoDraftStage: "draft_ready"，
//     绝不投影 final_generating / draft_generating / final_ready / videoDraftError / videoDraftSourceTaskId / taskBackend。
func TestPublicCanvasProjectStaticParamsAndVideoDraftBadge(t *testing.T) {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	project := canvasmodel.CanvasProject{
		OwnerKey:  "owner-share-params",
		ID:        "proj-share-params",
		Revision:  1,
		CreatedAt: now,
		UpdatedAt: now,
		ProjectData: `{
			"id":"proj-share-params",
			"title":"静态参数与样片徽标",
			"nodes":[
				{
					"id":"img-1",
					"type":"image",
					"title":"生图节点",
					"metadata":{
						"storageKey":"resource:res-img-1",
						"imageResolution":"2k",
						"imageParameters":"{\"style\":\"vivid\"}",
						"imageOutputFormat":"webp",
						"negativePrompt":"blurry",
						"generationType":"edit",
						"references":["ref-node-1"]
					}
				},
				{
					"id":"vid-draft-ready",
					"type":"video",
					"title":"已就绪样片",
					"metadata":{
						"storageKey":"resource:res-vid-1",
						"mode":"std",
						"negativePrompt":"flicker",
						"multiShot":"true",
						"shotType":"close-up",
						"cameraControl":{"enabled":true,"camera":"ARRI","lens":"35mm","focalLength":35,"aperture":2.8},
						"videoReferenceMode":"omni",
						"videoEditOperation":"extend",
						"videoDraft":true,
						"videoDraftStage":"draft_ready",
						"videoDraftSourceTaskId":"task-draft-secret",
						"videoDraftError":"should-not-leak-err",
						"videoDraftResolution":"1080p",
						"videoDraftReferenceOnly":true,
						"taskBackend":"account"
					}
				},
				{
					"id":"vid-legacy-ready",
					"type":"video",
					"title":"无stage已就绪样片",
					"metadata":{
						"storageKey":"resource:res-vid-2",
						"videoDraft":true
					}
				},
				{
					"id":"vid-final-gen",
					"type":"video",
					"title":"升成片中视频",
					"metadata":{
						"storageKey":"resource:res-vid-3",
						"videoDraft":true,
						"videoDraftStage":"final_generating",
						"videoDraftSourceTaskId":"task-final-secret",
						"videoDraftError":"prev-timeout"
					}
				},
				{
					"id":"vid-draft-gen",
					"type":"video",
					"title":"样片生成中",
					"metadata":{
						"videoDraft":true,
						"videoDraftStage":"draft_generating"
					}
				}
			],
			"connections":[]
		}`,
	}

	view, _, err := PublicCanvasProject(project, "tok-share-params")
	if err != nil {
		t.Fatalf("PublicCanvasProject failed: %v", err)
	}
	byID := map[string]map[string]any{}
	for _, n := range view.Nodes {
		byID[canvasStringValue(n.ID)] = n.Metadata
	}

	imgMeta := byID["img-1"]
	if imgMeta["imageResolution"] != "2k" || imgMeta["imageParameters"] != `{"style":"vivid"}` ||
		imgMeta["imageOutputFormat"] != "webp" || imgMeta["negativePrompt"] != "blurry" {
		t.Fatalf("image static params missing: %#v", imgMeta)
	}
	if _, leaked := imgMeta["references"]; leaked {
		t.Fatalf("references must remain stripped in public share: %#v", imgMeta)
	}

	readyMeta := byID["vid-draft-ready"]
	for k, want := range map[string]any{
		"mode":               "std",
		"negativePrompt":     "flicker",
		"multiShot":          "true",
		"shotType":           "close-up",
		"videoReferenceMode": "omni",
		"videoEditOperation": "extend",
		"videoDraft":         true,
		"videoDraftStage":    "draft_ready",
	} {
		if readyMeta[k] != want {
			t.Fatalf("vid-draft-ready[%s] = %#v, want %#v", k, readyMeta[k], want)
		}
	}
	if cam, ok := readyMeta["cameraControl"].(map[string]any); !ok || cam["camera"] != "ARRI" {
		t.Fatalf("cameraControl missing: %#v", readyMeta["cameraControl"])
	}
	for _, forbidden := range []string{"videoDraftSourceTaskId", "videoDraftError", "videoDraftResolution", "videoDraftReferenceOnly", "taskBackend"} {
		if _, leaked := readyMeta[forbidden]; leaked {
			t.Fatalf("vid-draft-ready leaked %q: %#v", forbidden, readyMeta)
		}
	}

	legacyMeta := byID["vid-legacy-ready"]
	if legacyMeta["videoDraft"] != true || legacyMeta["videoDraftStage"] != "draft_ready" {
		t.Fatalf("legacy ready draft should project readonly badge: %#v", legacyMeta)
	}

	for _, id := range []string{"vid-final-gen", "vid-draft-gen"} {
		m := byID[id]
		for _, forbidden := range []string{"videoDraft", "videoDraftStage", "videoDraftSourceTaskId", "videoDraftError"} {
			if _, exists := m[forbidden]; exists {
				t.Fatalf("%s must not project %q in public share: %#v", id, forbidden, m)
			}
		}
	}
}

// TestPublicCanvasProjectCardMediaSanitizationAndAllowedResources 验证公开分享对角色卡与商品卡的脱敏与资源重写：
// 1. 剥离顶层及嵌套 sourceCardId、storageKey、voiceSampleResourceKey 及非公开 URL/危险键；
// 2. 保留 sourceCardRevision 与结构化展示字段，将合法 resource: 键重写为公开分享预览/音色 URL 并登记进 allowedResources。
func TestPublicCanvasProjectCardMediaSanitizationAndAllowedResources(t *testing.T) {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	const shareToken = "tok-card-share-1"
	project := canvasmodel.CanvasProject{
		OwnerKey:  "owner-card-share",
		ID:        "proj-card-share",
		Revision:  1,
		CreatedAt: now,
		UpdatedAt: now,
		ProjectData: `{
			"id":"proj-card-share",
			"title":"角色与商品卡公开分享",
			"nodes":[
				{
					"id":"char-1",
					"type":"character",
					"title":"女主角色卡",
					"metadata":{
						"sourceCardId":"private-char-card-001",
						"sourceCardRevision":4,
						"cardSyncPolicy":"follow",
						"characterCard":{
							"name":"林晓",
							"role":"女主",
							"sourceCardId":"nested-char-secret",
							"voiceId":"voice-01",
							"voiceName":"清亮女声",
							"voiceSampleResourceKey":"resource:res-voice-1",
							"voiceSampleUrl":"https://internal.secret/raw-voice.mp3",
							"selectedOutfitId":"outfit-1",
							"outfits":[
								{
									"id":"outfit-1",
									"label":"赛博机甲装",
									"storageKey":"resource:res-outfit-1",
									"previewUrl":"https://evil.internal/raw.png",
									"apiKey":"secret-outfit-apikey",
									"assetId":"asset-outfit-private",
									"sourceCardId":"nested-outfit-secret",
									"url":"https://leak.example/outfit.png",
									"prompt":"silver cyber suit"
								},
								{
									"id":"outfit-2",
									"label":"非法外链装",
									"storageKey":"not-a-resource-key",
									"previewUrl":"data:image/png;base64,AAAA"
								}
							]
						}
					}
				},
				{
					"id":"char-bad-voice",
					"type":"character",
					"title":"非法音色URL角色卡",
					"metadata":{
						"characterCard":{
							"name":"路人甲",
							"voiceSampleResourceKey":"invalid-voice-key",
							"voiceSampleUrl":"javascript:alert(1)",
							"outfits":[]
						}
					}
				},
				{
					"id":"prod-1",
					"type":"product",
					"title":"保温杯商品卡",
					"metadata":{
						"sourceCardId":"private-prod-card-002",
						"sourceCardRevision":2,
						"productCard":{
							"name":"星云保温杯",
							"category":"水杯",
							"visualAnchor":"磨砂钛灰杯身",
							"sellingPoints":["24小时保温"],
							"activeImageIds":["img-1"],
							"images":[
								{
									"id":"img-1",
									"angle":"cutout",
									"label":"透明主体",
									"storageKey":"resource:res-prod-1",
									"assetId":"asset-prod-private",
									"resourceKey":"res-prod-1"
								},
								{
									"id":"img-2",
									"angle":"front",
									"label":"非公开Blob图",
									"previewUrl":"blob:http://localhost:3000/private-blob"
								}
							]
						}
					}
				}
			],
			"connections":[]
		}`,
	}

	view, allowed, err := PublicCanvasProject(project, shareToken)
	if err != nil {
		t.Fatalf("PublicCanvasProject failed: %v", err)
	}
	raw, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	serialized := string(raw)
	for _, forbidden := range []string{
		"sourceCardId", "private-char-card-001", "private-prod-card-002",
		"nested-char-secret", "nested-outfit-secret",
		"storageKey", "voiceSampleResourceKey", "cardSyncPolicy",
		"secret-outfit-apikey", "asset-outfit-private", "asset-prod-private",
		"internal.secret", "evil.internal", "leak.example",
		"data:image/png", "blob:http://localhost", "javascript:",
	} {
		if strings.Contains(serialized, forbidden) {
			t.Fatalf("public card share leaked %q: %s", forbidden, serialized)
		}
	}
	for _, wantID := range []string{"res-voice-1", "res-outfit-1", "res-prod-1"} {
		if !allowed[wantID] {
			t.Fatalf("allowedResources missing %q: %v", wantID, allowed)
		}
	}
	if len(allowed) != 3 {
		t.Fatalf("expected exactly 3 allowed resources, got %v", allowed)
	}

	byID := map[string]map[string]any{}
	for _, n := range view.Nodes {
		byID[canvasStringValue(n.ID)] = n.Metadata
	}

	charMeta := byID["char-1"]
	if _, leaked := charMeta["sourceCardRevision"]; leaked {
		t.Fatalf("character sourceCardRevision must be stripped in public share: %#v", charMeta["sourceCardRevision"])
	}
	charCard := charMeta["characterCard"].(map[string]any)
	wantVoiceURL := sharedCanvasResourceURL(shareToken, "res-voice-1")
	if charCard["voiceSampleUrl"] != wantVoiceURL {
		t.Fatalf("voiceSampleUrl = %#v, want %q", charCard["voiceSampleUrl"], wantVoiceURL)
	}
	if _, leaked := charCard["voiceSampleResourceKey"]; leaked {
		t.Fatalf("voiceSampleResourceKey must be deleted: %#v", charCard)
	}
	outfits := charCard["outfits"].([]any)
	outfit0 := outfits[0].(map[string]any)
	wantOutfitURL := sharedCanvasResourceURL(shareToken, "res-outfit-1")
	if outfit0["previewUrl"] != wantOutfitURL || outfit0["label"] != "赛博机甲装" {
		t.Fatalf("outfit[0] mismatch: %#v", outfit0)
	}
	outfit1 := outfits[1].(map[string]any)
	if _, hasPreview := outfit1["previewUrl"]; hasPreview {
		t.Fatalf("non-public outfit[1] previewUrl must be stripped: %#v", outfit1)
	}

	badVoiceCard := byID["char-bad-voice"]["characterCard"].(map[string]any)
	if _, hasVoiceURL := badVoiceCard["voiceSampleUrl"]; hasVoiceURL {
		t.Fatalf("invalid voiceSampleUrl must be stripped: %#v", badVoiceCard)
	}

	prodMeta := byID["prod-1"]
	if _, leaked := prodMeta["sourceCardRevision"]; leaked {
		t.Fatalf("product sourceCardRevision must be stripped in public share: %#v", prodMeta["sourceCardRevision"])
	}
	prodCard := prodMeta["productCard"].(map[string]any)
	images := prodCard["images"].([]any)
	img0 := images[0].(map[string]any)
	wantProdURL := sharedCanvasResourceURL(shareToken, "res-prod-1")
	if img0["previewUrl"] != wantProdURL || img0["angle"] != "cutout" {
		t.Fatalf("product image[0] mismatch: %#v", img0)
	}
	img1 := images[1].(map[string]any)
	if _, hasPreview := img1["previewUrl"]; hasPreview {
		t.Fatalf("non-public product image[1] previewUrl must be stripped: %#v", img1)
	}
}
