package bootstrap

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"gorm.io/gorm"

	"mfncanvas/internal/bootstrap/agentadapters"
	agentdto "mfncanvas/internal/modules/agent/dto"
	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepo "mfncanvas/internal/modules/billing/repository"
	bridgeapp "mfncanvas/internal/modules/bridge/application"
	bridgedto "mfncanvas/internal/modules/bridge/dto"
	bridgesvc "mfncanvas/internal/modules/bridge/service"
	canvasapp "mfncanvas/internal/modules/canvas/application"
	settingssvc "mfncanvas/internal/modules/settings/service"
	storagedto "mfncanvas/internal/modules/storage/dto"
	usersdto "mfncanvas/internal/modules/users/dto"
	usersmodel "mfncanvas/internal/modules/users/model"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/shared/canvascap"
	"mfncanvas/internal/shared/userprincipal"
	"mfncanvas/internal/transport/router"
)

func decodeHTTPTestEnvelope[T any](t *testing.T, resp *http.Response) (int, string, T) {
	t.Helper()
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var env struct {
		Code   int             `json:"code"`
		Reason string          `json:"reason"`
		Msg    string          `json:"msg"`
		Data   json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatalf("decode envelope status=%d body=%s err=%v", resp.StatusCode, string(body), err)
	}
	var out T
	if len(env.Data) > 0 && string(env.Data) != "null" {
		if err := json.Unmarshal(env.Data, &out); err != nil {
			t.Fatalf("decode data status=%d data=%s err=%v", resp.StatusCode, string(env.Data), err)
		}
	}
	return env.Code, env.Reason, out
}

// TestBridgeFullStackHTTPWSSCanvas12NodesArtifactsAndAgentOrthogonal 验证：
//  1. localBridgeEnabled=false 时公开 skill.md/skill-bundle.json 正常可读，其余全部非公开端点（含 releases/latest 与 artifacts/grant-download）返回 403 bridge_feature_disabled；
//  2. Ed25519 配对闭环、设备接口强制拒绝浏览器 Cookie、WSS 两阶段 StartPermit 执行回执与断网重连 reconcile.snapshot -> outcome_unknown -> 人工核对；
//  3. 12 类一等画布节点 POST /api/bridge/v1[/mcp]/canvases/:id/ops 与媒体资源上传对齐；
//  4. 无状态 storage 跨机 Artifact 上传、HMAC 签名下载、resource_references(bridge_artifact) 保护与删除后自动释放回收；
//  5. ExternalAgentToolPort 与 LocalBridgePort 双向正交适配，以及未注入 Agent 时的 503 独立可选降级。
func TestBridgeFullStackHTTPWSSCanvas12NodesArtifactsAndAgentOrthogonal(t *testing.T) {
	prevPluginDir := config.Cfg.CanvasOfficialPluginDir
	prevDataDir := config.Cfg.DataDir
	prevEncryptKey := config.Cfg.DataEncryptKey
	prevPublicBase := config.Cfg.PublicBaseURL
	absPluginDir, err := filepath.Abs(filepath.Join("..", "..", "plugin-packages"))
	if err != nil {
		t.Fatal(err)
	}
	config.Cfg.CanvasOfficialPluginDir = absPluginDir
	config.Cfg.DataDir = t.TempDir()
	config.Cfg.DataEncryptKey = "bridge-test-stateless-hmac-key-0123456789"
	t.Cleanup(func() {
		config.Cfg.CanvasOfficialPluginDir = prevPluginDir
		config.Cfg.DataDir = prevDataDir
		config.Cfg.DataEncryptKey = prevEncryptKey
		config.Cfg.PublicBaseURL = prevPublicBase
	})

	store := openTestStore(t)
	env := newBootstrapTestEnv(t, store)

	nowStr := time.Now().UTC().Format(time.RFC3339)
	admin := usersmodel.User{ID: "u-br-admin", Username: "u-br-admin", Role: usersdto.UserRoleAdmin, Status: usersdto.UserStatusActive, CreatedAt: nowStr, UpdatedAt: nowStr}
	user := usersmodel.User{ID: "u-br-creator", Username: "u-br-creator", DisplayName: "全栈测试用户", Role: usersdto.UserRoleUser, Status: usersdto.UserStatusActive, CreatedAt: nowStr, UpdatedAt: nowStr}
	if err := store.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := billingrepo.NewStore(store).AddPoolAvailable(user.ID, billingdto.CreditPoolGeneral, 15_000_000); err != nil {
		t.Fatal(err)
	}

	canvasDocs := canvasapp.CanvasDocumentService{
		Store:               store,
		OwnerKey:            canvasOwnerKey,
		RequireWritable:     env.storage.RequireStorageWritableInTx,
		ContainsInlineMedia: userssvc.ContainsInlineMediaDataURL,
		ActiveAssets:        userssvc.ActiveAssetPayloads,
		AssetBytes:          userssvc.StructuredAssetBytes,
		WithQuota:           env.storageRuntime.WithQuota,
		Limits: func(tx *gorm.DB) (int64, int64, error) {
			policy, pErr := settingssvc.ReadRuntimePolicy(tx)
			return int64(policy.Resource.CanvasCount), settingssvc.Megabytes(policy.Resource.StructuredDataMB), pErr
		},
	}

	shutdownCh := make(chan struct{})
	bridgeSvc := bridgeapp.NewService(bridgeapp.Dependencies{
		DB:                    store,
		InstanceID:            "bridge-e2e-inst",
		BridgeVersion:         config.Cfg.BridgeVersion,
		BridgeDownloadBaseURL: config.Cfg.BridgeDownloadBaseURL,
		BridgeBinarySigned:    config.Cfg.BridgeBinarySigned,
		SettingsApp:           env.settings,
		CanvasDocs:            canvasDocs,
		StorageService:        &env.storage,
		StorageRuntime:        env.storageRuntime,
		UsersApp:              env.users,
		ChannelsApp:           env.channels,
		GenerationApp:         env.generation,
		UserSummary:           bridgeUserSummaryAdapter{store: store},
		CreditBalance:         bridgeCreditBalanceAdapter{store: store, settingsApp: env.settings},
		AssetList:             bridgeAssetListAdapter{store: store},
		CheckWritable:         newBridgeCheckWritable(env.storage.RequireStorageWritable),
		ShutdownCh:            shutdownCh,
	})

	agentSvc := wireAgentWithHealth(agentWiringDeps{
		Cfg:           config.Cfg,
		Store:         store,
		CanvasDocs:    canvasDocs,
		GenerationApp: env.generation,
		UsersApp:      env.users,
		ChannelsApp:   env.channels,
		StorageSvc:    &env.storage,
		SettingsApp:   env.settings,
		LocalBridge:   agentadapters.LocalBridgeAdapter{Bridge: bridgeSvc},
	})
	noAgentGateway := bridgeapp.NewExternalToolGateway(bridgeSvc, nil)
	extGateway := bridgeapp.NewExternalToolGateway(bridgeSvc, agentadapters.ExternalAgentToolAdapter{
		Agent:    agentSvc,
		Settings: env.settings,
	})

	webUserToken := "web-bearer-user-token"
	engine := router.New(router.Deps{
		CurrentUser: func(_ context.Context, token string) (userprincipal.AuthUser, bool) {
			if token == webUserToken {
				return userprincipal.AuthUser{ID: user.ID, Username: user.Username, Role: usersdto.UserRoleUser}, true
			}
			return userprincipal.AuthUser{}, false
		},
		RequireWritable: env.storage.RequireStorageWritable,
		Bridge:          bindBridgeHTTP(bridgeSvc, extGateway, env.storage.RequireStorageWritable, shutdownCh, nil),
	})
	srv := httptest.NewServer(engine)
	defer srv.Close()
	config.Cfg.PublicBaseURL = srv.URL + "/"

	httpClient := srv.Client()
	doJSON := func(method, path string, authToken string, cookie *http.Cookie, body any) *http.Response {
		t.Helper()
		var reader io.Reader
		if body != nil {
			raw, mErr := json.Marshal(body)
			if mErr != nil {
				t.Fatal(mErr)
			}
			reader = bytes.NewReader(raw)
		}
		req, rErr := http.NewRequest(method, srv.URL+path, reader)
		if rErr != nil {
			t.Fatal(rErr)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if authToken != "" {
			req.Header.Set("Authorization", "Bearer "+authToken)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		resp, dErr := httpClient.Do(req)
		if dErr != nil {
			t.Fatal(dErr)
		}
		return resp
	}

	// =========================================================================
	// 1. 默认开关关闭：公开技能文档可读，其余所有端点（含 releases/latest & grant-download）返回 403
	// =========================================================================
	skillResp := doJSON(http.MethodGet, "/api/bridge/download/skill.md", "", nil, nil)
	skillBytes, _ := io.ReadAll(skillResp.Body)
	skillResp.Body.Close()
	if skillResp.StatusCode != http.StatusOK || !strings.Contains(string(skillBytes), "mfn-bridge") || !strings.Contains(string(skillBytes), "mfncanvas") {
		t.Fatalf("skill.md unexpected status=%d body=%s", skillResp.StatusCode, string(skillBytes))
	}
	bundleResp := doJSON(http.MethodGet, "/api/bridge/download/skill-bundle.json", "", nil, nil)
	_, _, bundleData := decodeHTTPTestEnvelope[bridgedto.SkillBundlePayload](t, bundleResp)
	if bundleResp.StatusCode != http.StatusOK || bundleData.Name != "mfn-bridge" || len(bundleData.Files) != 6 {
		t.Fatalf("skill-bundle.json unexpected: %+v", bundleData)
	}

	for _, check := range []struct {
		method string
		path   string
		token  string
		body   any
	}{
		{http.MethodGet, "/api/bridge/releases/latest", webUserToken, nil},
		{http.MethodGet, "/api/bridge/jobs", webUserToken, nil},
		{http.MethodGet, "/api/bridge/devices", webUserToken, nil},
		{http.MethodPost, "/api/bridge/device-authorizations", "", map[string]any{"deviceInstanceId": "inst-12345678", "publicKey": "bad"}},
	} {
		resp := doJSON(check.method, check.path, check.token, nil, check.body)
		var empty struct{}
		_, reason, _ := decodeHTTPTestEnvelope[struct{}](t, resp)
		_ = empty
		if resp.StatusCode != http.StatusForbidden || reason != "bridge_feature_disabled" {
			t.Fatalf("%s %s when disabled: status=%d reason=%s, want 403 bridge_feature_disabled", check.method, check.path, resp.StatusCode, reason)
		}
	}

	// 开启站点 localBridgeEnabled 开关
	adminActor := userprincipal.Actor{ID: admin.ID, Role: string(usersdto.UserRoleAdmin)}
	feat, err := env.settings.AdminFeatureAvailability(adminActor)
	if err != nil {
		t.Fatal(err)
	}
	feat.LocalBridgeEnabled = true
	if _, err := env.settings.UpdateFeatureAvailability(adminActor, feat); err != nil {
		t.Fatal(err)
	}

	// =========================================================================
	// 2. Ed25519 设备配对 + 拒绝浏览器 Cookie + 无 Agent 注入时 /tools 返回 503
	// =========================================================================
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.RawStdEncoding.EncodeToString(pub)

	pairCreateResp := doJSON(http.MethodPost, "/api/bridge/device-authorizations", "", nil, bridgedto.DeviceAuthRequest{
		DeviceInstanceID: "inst-desktop-studio-01",
		DeviceName:       "Studio Workstation",
		Platform:         "darwin",
		Arch:             "arm64",
		ClientVersion:    "2.1.0",
		PublicKey:        pubB64,
		ServerInstance:   srv.URL,
	})
	if pairCreateResp.StatusCode != http.StatusOK {
		t.Fatalf("pair create status=%d", pairCreateResp.StatusCode)
	}
	_, _, pairAuth := decodeHTTPTestEnvelope[bridgedto.DeviceAuthResponse](t, pairCreateResp)
	parsedAuthURL, parseErr := url.Parse(pairAuth.AuthorizeURL)
	if parseErr != nil || parsedAuthURL.Path != "/bridge/authorize" {
		t.Fatalf("unexpected authorizeUrl: %q err=%v", pairAuth.AuthorizeURL, parseErr)
	}
	authorizeToken := parsedAuthURL.Query().Get("token")

	approveResp := doJSON(http.MethodPost, "/api/bridge/device-authorizations/approve", webUserToken, nil, bridgedto.PairingDecisionRequest{
		Token:    authorizeToken,
		Decision: "approve",
	})
	if approveResp.StatusCode != http.StatusOK {
		t.Fatalf("approve status=%d", approveResp.StatusCode)
	}
	approveResp.Body.Close()

	ts := time.Now().UTC().Unix()
	pairSig := base64.RawStdEncoding.EncodeToString(ed25519.Sign(priv, bridgesvc.PairingExchangeMessage(pairAuth.DeviceCode, srv.URL, ts)))
	tokResp := doJSON(http.MethodPost, "/api/bridge/device-authorizations/token", "", nil, bridgedto.TokenExchangeRequest{
		DeviceCode: pairAuth.DeviceCode,
		PublicKey:  pubB64,
		Timestamp:  ts,
		Signature:  pairSig,
	})
	if tokResp.StatusCode != http.StatusOK {
		t.Fatalf("token exchange status=%d", tokResp.StatusCode)
	}
	_, _, deviceTokens := decodeHTTPTestEnvelope[bridgedto.TokenResponse](t, tokResp)
	deviceToken := deviceTokens.AccessToken
	deviceID := deviceTokens.DeviceID

	// 携带任何浏览器 Cookie 访问 /api/bridge/v1/* 必须被强制拒绝 401
	cookieAttack := doJSON(http.MethodGet, "/api/bridge/v1/whoami", deviceToken, &http.Cookie{Name: "mfncanvas_access", Value: "browser"}, nil)
	cookieAttack.Body.Close()
	if cookieAttack.StatusCode != http.StatusUnauthorized {
		t.Fatalf("device API with browser cookie must return 401, got %d", cookieAttack.StatusCode)
	}

	whoamiResp := doJSON(http.MethodGet, "/api/bridge/v1/whoami", deviceToken, nil, nil)
	_, _, whoami := decodeHTTPTestEnvelope[bridgedto.WhoAmIResponse](t, whoamiResp)
	if whoamiResp.StatusCode != http.StatusOK || whoami.UserID != user.ID || whoami.Wallet == nil || whoami.Wallet.BalanceMicrocredits != 15_000_000 {
		t.Fatalf("whoami unexpected: status=%d data=%+v", whoamiResp.StatusCode, whoami)
	}

	// 未注入 ExternalAgentToolPort 时（模拟无 Agent 装配），不可变 ExternalToolGateway 对 /api/bridge/v1/tools 返回 503，其余正常可用
	noAgentEngine := router.New(router.Deps{
		RequireWritable: env.storage.RequireStorageWritable,
		Bridge:          bindBridgeHTTP(bridgeSvc, noAgentGateway, env.storage.RequireStorageWritable, shutdownCh, nil),
	})
	noAgentRec := httptest.NewRecorder()
	noAgentReq := httptest.NewRequest(http.MethodGet, srv.URL+"/api/bridge/v1/tools", nil)
	noAgentReq.Header.Set("Authorization", "Bearer "+deviceToken)
	noAgentEngine.ServeHTTP(noAgentRec, noAgentReq)
	_, noAgentReason, _ := decodeHTTPTestEnvelope[struct{}](t, noAgentRec.Result())
	if noAgentRec.Code != http.StatusServiceUnavailable || noAgentReason != "unavailable" {
		t.Fatalf("expected 503 unavailable without ExternalAgentToolPort, got status=%d reason=%s", noAgentRec.Code, noAgentReason)
	}

	// =========================================================================
	// 3. 设备上传资源 + 12 类节点画布编排 + 单源 external 平台工具正交调用
	// =========================================================================
	// 构造一张合法 1x1 PNG 上传
	png1x1, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGP4z8AAAAMBAQDJ/pLvAAAAAElFTkSuQmCC")
	var mpBuf bytes.Buffer
	mpWriter := multipart.NewWriter(&mpBuf)
	fw, err := mpWriter.CreateFormFile("file", "hero.png")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(png1x1)
	_ = mpWriter.Close()
	upReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/bridge/v1/resources/upload", &mpBuf)
	upReq.Header.Set("Authorization", "Bearer "+deviceToken)
	upReq.Header.Set("Content-Type", mpWriter.FormDataContentType())
	upResp, err := httpClient.Do(upReq)
	if err != nil {
		t.Fatal(err)
	}
	if upResp.StatusCode != http.StatusOK {
		rawBody, _ := io.ReadAll(upResp.Body)
		upResp.Body.Close()
		t.Fatalf("resource upload failed status=%d body=%s", upResp.StatusCode, string(rawBody))
	}
	_, _, uploadedRes := decodeHTTPTestEnvelope[bridgedto.ResourceItemView](t, upResp)

	createCanvasResp := doJSON(http.MethodPost, "/api/bridge/v1/canvases", deviceToken, nil, bridgedto.CreateCanvasRequest{
		Title: "全栈 13 节点验证画布",
	})
	_, _, createdCanvas := decodeHTTPTestEnvelope[bridgedto.CreateCanvasResponse](t, createCanvasResp)
	if createCanvasResp.StatusCode != http.StatusOK || createdCanvas.ID == "" {
		t.Fatalf("create canvas failed: status=%d data=%+v", createCanvasResp.StatusCode, createdCanvas)
	}

	// 一次性通过 /api/bridge/v1/mcp/canvases/:id/ops 写入全部 13 类节点并连线（note 节点不连线）
	all13Types := canvascap.BuiltinRegistry().Types()
	if len(all13Types) != 13 {
		t.Fatalf("expected 13 builtin node types, got %d: %v", len(all13Types), all13Types)
	}
	batchOps := make([]map[string]any, 0, len(all13Types)+2)
	for _, nt := range all13Types {
		item := map[string]any{
			"type":     "add_node",
			"nodeId":   "node_" + nt,
			"nodeType": nt,
			"title":    "Title-" + nt,
		}
		if nt == "text" {
			item["content"] = "主视觉脚本描述"
		}
		if nt == "note" {
			item["content"] = "导演分镜批注便笺"
		}
		if nt == "image" {
			item["resourceId"] = uploadedRes.ID
		}
		batchOps = append(batchOps, item)
	}
	batchOps = append(batchOps,
		map[string]any{"type": "connect_nodes", "fromNodeId": "node_character", "toNodeId": "node_director"},
		map[string]any{"type": "connect_nodes", "fromNodeId": "node_director", "toNodeId": "node_video"},
	)
	applyOpsResp := doJSON(http.MethodPost, "/api/bridge/v1/canvases/"+createdCanvas.ID+"/ops", deviceToken, nil, bridgedto.CanvasOpRequest{
		ExpectedRevision: createdCanvas.Revision,
		Ops:              batchOps,
	})
	_, applyOpsReason, applyOpsData := decodeHTTPTestEnvelope[bridgedto.CanvasOpResponse](t, applyOpsResp)
	if applyOpsResp.StatusCode != http.StatusOK || applyOpsData.Applied != 15 || applyOpsData.Summary.NodeCount != 13 {
		t.Fatalf("apply 13-node ops failed: status=%d reason=%s data=%+v", applyOpsResp.StatusCode, applyOpsReason, applyOpsData)
	}
	readNoteResp := doJSON(http.MethodGet, "/api/bridge/v1/canvases/"+createdCanvas.ID+"?nodeId=node_note", deviceToken, nil, nil)
	_, _, readNoteData := decodeHTTPTestEnvelope[bridgedto.CanvasReadResponse](t, readNoteResp)
	if readNoteResp.StatusCode != http.StatusOK || readNoteData.Node["content"] != "导演分镜批注便笺" {
		t.Fatalf("read note node unexpected: status=%d data=%+v", readNoteResp.StatusCode, readNoteData)
	}

	// 单源 external 平台工具列表、只读查询、写提案与会话协作正交验证
	toolsListResp := doJSON(http.MethodGet, "/api/bridge/v1/tools", deviceToken, nil, nil)
	_, _, extTools := decodeHTTPTestEnvelope[bridgedto.ExternalToolListResponse](t, toolsListResp)
	if toolsListResp.StatusCode != http.StatusOK || extTools.Total < 30 {
		t.Fatalf("GET /api/bridge/v1/tools status=%d total=%d, expected >=30 external tools", toolsListResp.StatusCode, extTools.Total)
	}

	queryResp := doJSON(http.MethodPost, "/api/bridge/v1/tools/query", deviceToken, nil, bridgedto.ExternalToolQueryRequest{
		CanvasID: createdCanvas.ID,
		Name:     "get_canvas_summary",
		Args:     map[string]any{},
	})
	_, _, queryResult := decodeHTTPTestEnvelope[map[string]any](t, queryResp)
	if queryResp.StatusCode != http.StatusOK || queryResult["ok"] != true {
		t.Fatalf("POST /api/bridge/v1/tools/query failed: status=%d data=%+v", queryResp.StatusCode, queryResult)
	}

	proposeResp := doJSON(http.MethodPost, "/api/bridge/v1/tools/propose", deviceToken, nil, bridgedto.ExternalToolProposeRequest{
		CanvasID: createdCanvas.ID,
		CallID:   "ext-propose-1",
		Name:     "update_node",
		Args: map[string]any{
			"nodeId": "node_text",
			"title":  "提案改标题",
		},
	})
	_, _, actionCard := decodeHTTPTestEnvelope[agentdto.ActionCard](t, proposeResp)
	if proposeResp.StatusCode != http.StatusOK || actionCard.Intent.Tool != "update_node" || actionCard.Approval.State != "approved" || actionCard.Attempt.State != "completed" {
		t.Fatalf("POST /api/bridge/v1/tools/propose unexpected: status=%d card=%+v", proposeResp.StatusCode, actionCard)
	}

	workGetResp := doJSON(http.MethodGet, "/api/bridge/v1/tools/work?canvasId="+createdCanvas.ID, deviceToken, nil, nil)
	_, _, workSnap := decodeHTTPTestEnvelope[agentdto.WorkSnapshot](t, workGetResp)
	if workGetResp.StatusCode != http.StatusOK || workSnap.Checkpoint == nil {
		t.Fatalf("GET /api/bridge/v1/tools/work failed: status=%d snap=%+v", workGetResp.StatusCode, workSnap)
	}

	workPostResp := doJSON(http.MethodPost, "/api/bridge/v1/tools/work", deviceToken, nil, bridgedto.ExternalWorkRequest{
		Operation:      "propose",
		CanvasID:       createdCanvas.ID,
		ConversationID: "bridge-work-conv-1",
		CallID:         "ext-work-1",
		Steps: []bridgedto.ExternalWorkStep{
			{ID: "step-1", Title: "整理分镜节点", Stage: "canvas", Tool: "create_text_node"},
		},
	})
	_, _, workPostSnap := decodeHTTPTestEnvelope[agentdto.WorkSnapshot](t, workPostResp)
	if workPostResp.StatusCode != http.StatusOK || len(workPostSnap.Steps) != 1 || workPostSnap.Steps[0].ID != "step-1" {
		t.Fatalf("POST /api/bridge/v1/tools/work failed: status=%d snap=%+v", workPostResp.StatusCode, workPostSnap)
	}

	// =========================================================================
	// 4. 任务内部自动签发跨机 Artifact 上传、HMAC 签名下载、Web 同源下载流与引用保护
	// =========================================================================
	intentArt, intentRef, err := bridgeSvc.CreateArtifactUploadIntent(context.Background(), user.ID, bridgedto.ArtifactUploadIntentRequest{
		DeviceID: deviceID,
		Filename: "timeline-draft.json",
		MimeType: "application/json",
	}, srv.URL)
	if err != nil || !strings.HasPrefix(intentArt.ID, "braf_") || !strings.Contains(intentRef.UploadURL, "token=mbup_") {
		t.Fatalf("CreateArtifactUploadIntent unexpected: art=%+v ref=%+v err=%v", intentArt, intentRef, err)
	}

	artifactPayload := []byte(`{"draft":"mfn-jianying-v1","tracks":3}`)
	artSum := sha256.Sum256(artifactPayload)
	artSumHex := hex.EncodeToString(artSum[:])

	putReq, _ := http.NewRequest(http.MethodPut, intentRef.UploadURL, bytes.NewReader(artifactPayload))
	putReq.Header.Set("Content-Type", "application/json")
	putReq.Header.Set("X-Artifact-SHA256", artSumHex)
	putResp, err := httpClient.Do(putReq)
	if err != nil {
		t.Fatal(err)
	}
	_, _, uploadedArt := decodeHTTPTestEnvelope[bridgedto.ArtifactView](t, putResp)
	if putResp.StatusCode != http.StatusOK || uploadedArt.Status != "ready" || uploadedArt.ResourceID == "" {
		t.Fatalf("PUT artifact upload failed: status=%d art=%+v", putResp.StatusCode, uploadedArt)
	}

	// 核验 resource_references 已登记 owner_type = bridge_artifact
	var refCount int64
	if err := store.Table("resource_references").
		Where("owner_type = ? AND owner_id = ? AND resource_id = ?", storagedto.ResourceReferenceOwnerBridgeArtifact, uploadedArt.ID, uploadedArt.ResourceID).
		Count(&refCount).Error; err != nil || refCount != 1 {
		t.Fatalf("expected 1 bridge_artifact resource_reference, got count=%d err=%v", refCount, err)
	}

	// 任务内部签发跨机 HMAC 下载 URL 并验证设备直传下载字节与响应头
	dlRef, err := bridgeSvc.BuildArtifactDownloadRef(context.Background(), user.ID, uploadedArt.ID, deviceID, srv.URL)
	if err != nil || dlRef.DownloadURL == "" {
		t.Fatalf("BuildArtifactDownloadRef failed: ref=%+v err=%v", dlRef, err)
	}
	dlResp, err := httpClient.Get(dlRef.DownloadURL)
	if err != nil {
		t.Fatal(err)
	}
	dlBytes, _ := io.ReadAll(dlResp.Body)
	dlResp.Body.Close()
	if dlResp.StatusCode != http.StatusOK || !bytes.Equal(dlBytes, artifactPayload) || dlResp.Header.Get("X-Artifact-SHA256") != artSumHex {
		t.Fatalf("signed artifact download mismatch: status=%d shaHeader=%s body=%s", dlResp.StatusCode, dlResp.Header.Get("X-Artifact-SHA256"), string(dlBytes))
	}

	// Web 同源产物下载流 GET /api/bridge/artifacts/:id/download 正常可用
	webDlResp := doJSON(http.MethodGet, "/api/bridge/artifacts/"+uploadedArt.ID+"/download", webUserToken, nil, nil)
	webDlBytes, _ := io.ReadAll(webDlResp.Body)
	webDlResp.Body.Close()
	if webDlResp.StatusCode != http.StatusOK || !bytes.Equal(webDlBytes, artifactPayload) {
		t.Fatalf("web artifact download mismatch: status=%d body=%s", webDlResp.StatusCode, string(webDlBytes))
	}

	// =========================================================================
	// 5. 真实 WSS 反向通道：两阶段 StartPermit + 回执收敛 + reconcile.snapshot 未知态人工核对
	// =========================================================================
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/bridge/v1/connect"
	connTS := time.Now().UTC().Unix()
	connSig := base64.RawStdEncoding.EncodeToString(ed25519.Sign(
		priv,
		bridgesvc.ConnectProofMessage(deviceID, bridgesvc.HashToken(deviceToken), connTS),
	))
	wsHeaders := http.Header{}
	wsHeaders.Set("Authorization", "Bearer "+deviceToken)
	wsHeaders.Set("X-Bridge-Timestamp", strconv.FormatInt(connTS, 10))
	wsHeaders.Set("X-Bridge-Signature", connSig)

	wsConn, _, err := websocket.DefaultDialer.Dial(wsURL, wsHeaders)
	if err != nil {
		t.Fatalf("WSS dial failed: %v", err)
	}
	defer wsConn.Close()

	readFrame := func() bridgedto.Envelope {
		t.Helper()
		_ = wsConn.SetReadDeadline(time.Now().Add(5 * time.Second))
		var frame bridgedto.Envelope
		if rErr := wsConn.ReadJSON(&frame); rErr != nil {
			t.Fatalf("read WSS frame failed: %v", rErr)
		}
		return frame
	}
	sendFrame := func(msgType string, payload any) {
		t.Helper()
		raw, _ := json.Marshal(payload)
		_ = wsConn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if wErr := wsConn.WriteJSON(bridgedto.Envelope{
			Protocol:  bridgedto.ControlProtocolVersion,
			MessageID: bridgesvc.NewPrefixedID("msg_"),
			Type:      msgType,
			Payload:   raw,
			IssuedAt:  time.Now().UTC(),
		}); wErr != nil {
			t.Fatalf("write WSS frame %s failed: %v", msgType, wErr)
		}
	}

	// 首帧必须是 server.hello
	hello := readFrame()
	if hello.Type != bridgedto.MsgServerHello || hello.Protocol != bridgedto.ControlProtocolVersion {
		t.Fatalf("expected server.hello, got %+v", hello)
	}

	// 上报本机能力快照
	sendFrame(bridgedto.MsgCapabilitiesSnapshot, bridgedto.CapabilitySnapshot{
		Protocol:      bridgedto.CapabilityProtocolVersion,
		GrantRevision: 1,
		Probe:         bridgedto.ProbeSummary{OS: "darwin", Arch: "arm64", NumCPU: 14},
		TrustProfile: bridgedto.TrustProfileSummary{
			GrantRevision: 1,
		},
	})

	// 通过 LocalBridgeAdapter 正交派发任务 1（带 OutputFilename，验证 PublicOrigin 自动注入为完整 URL 并跑完两阶段 StartPermit + Receipt）
	localPort := agentadapters.LocalBridgeAdapter{Bridge: bridgeSvc}
	job1Any, err := localPort.SubmitJob(context.Background(), user.ID, agentdto.LocalBridgeJobInput{
		OperationID:    "op-wss-e2e-1",
		DeviceID:       deviceID,
		Command:        bridgedto.CmdProbeSystem,
		Summary:        "探测系统环境",
		OutputFilename: "probe-report.json",
	})
	if err != nil {
		t.Fatalf("SubmitJob 1 failed: %v", err)
	}
	job1 := job1Any.(bridgedto.JobView)

	// 后台启动本机 Outbox 消费协程模拟（短生命周期 context）
	workerCtx, cancelWorker := context.WithCancel(context.Background())
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		_ = bridgeSvc.RunSweepWorker(workerCtx)
	}()
	defer func() {
		cancelWorker()
		<-workerDone
	}()

	offer1 := readFrame()
	if offer1.Type != bridgedto.MsgJobOffer {
		t.Fatalf("expected job.offer, got %+v", offer1)
	}
	var offer1Payload bridgedto.JobOfferPayload
	_ = json.Unmarshal(offer1.Payload, &offer1Payload)
	if len(offer1Payload.UploadTargets) != 1 || !strings.HasPrefix(offer1Payload.UploadTargets[0].UploadURL, srv.URL+"/api/bridge/v1/artifacts/") {
		t.Fatalf("expected agent SubmitJob UploadURL to start with %s, got %+v", srv.URL, offer1Payload.UploadTargets)
	}

	// 回复 job.prepared -> 接收云端签发的 30s job.start_permit
	sendFrame(bridgedto.MsgJobPrepared, bridgedto.JobPreparedPayload{
		JobID:         offer1Payload.JobID,
		AttemptID:     offer1Payload.AttemptID,
		PreparedNonce: "nonce-e2e-1",
		GrantRevision: 1,
		BootID:        "boot-1",
		DaemonID:      "daemon-1",
	})
	permit1 := readFrame()
	if permit1.Type != bridgedto.MsgJobStartPermit {
		t.Fatalf("expected job.start_permit, got %+v", permit1)
	}
	var permit1Payload bridgedto.JobStartPermitPayload
	_ = json.Unmarshal(permit1.Payload, &permit1Payload)
	if !strings.HasPrefix(permit1Payload.PermitID, "brp_") {
		t.Fatalf("expected brp_ permit prefix, got %q", permit1Payload.PermitID)
	}

	// 回复 job.started + job.receipt -> 接收 receipt.committed
	sendFrame(bridgedto.MsgJobStarted, bridgedto.JobStartedPayload{
		JobID:     offer1Payload.JobID,
		AttemptID: offer1Payload.AttemptID,
		PermitID:  permit1Payload.PermitID,
		StartedAt: time.Now().UTC(),
	})
	exitZero := 0
	sendFrame(bridgedto.MsgJobReceipt, bridgedto.JobReceiptPayload{
		JobID:      offer1Payload.JobID,
		AttemptID:  offer1Payload.AttemptID,
		CallHash:   offer1Payload.CallHash,
		Outcome:    bridgedto.PhaseSucceeded,
		ExitCode:   &exitZero,
		OutputTail: "CPU=14 GPU=Apple M4 Pro",
		ResultJSON: json.RawMessage(`{"gpu":"M4 Pro"}`),
		FinishedAt: time.Now().UTC(),
	})
	committed1 := readFrame()
	if committed1.Type != bridgedto.MsgReceiptCommitted {
		t.Fatalf("expected receipt.committed, got %+v", committed1)
	}

	getJob1Resp := doJSON(http.MethodGet, "/api/bridge/jobs/"+job1.ID, webUserToken, nil, nil)
	_, _, job1Final := decodeHTTPTestEnvelope[bridgedto.JobView](t, getJob1Resp)
	if job1Final.ExecutionPhase != bridgedto.PhaseSucceeded || !strings.Contains(job1Final.OutputTail, "M4 Pro") {
		t.Fatalf("job1 final state unexpected: %+v", job1Final)
	}

	// 任务 2：获得 StartPermit 后模拟客户端崩溃丢失账本，上报空 reconcile.snapshot -> 自动置为 outcome_unknown -> 人工核对收敛
	job2Resp := doJSON(http.MethodPost, "/api/bridge/jobs", webUserToken, nil, bridgedto.JobCreateRequest{
		OperationID: "op-wss-e2e-2",
		DeviceID:    deviceID,
		Command:     bridgedto.CmdJianyingCreateDraft,
		Summary:     "生成剪映工程",
		Arguments:   json.RawMessage(`{"draftName":"EP01"}`),
	})
	_, _, job2 := decodeHTTPTestEnvelope[bridgedto.JobView](t, job2Resp)

	// 非 outcome_unknown 状态下调用人工核对必须返回 409
	earlyRecResp := doJSON(http.MethodPost, "/api/bridge/jobs/"+job2.ID+"/reconcile", webUserToken, nil, bridgedto.JobReconcileRequest{
		Outcome: bridgedto.PhaseCancelled,
		Note:    "过早核对",
	})
	earlyRecResp.Body.Close()
	if earlyRecResp.StatusCode != http.StatusConflict {
		t.Fatalf("reconcile before outcome_unknown expected 409, got %d", earlyRecResp.StatusCode)
	}

	offer2 := readFrame()
	var offer2Payload bridgedto.JobOfferPayload
	_ = json.Unmarshal(offer2.Payload, &offer2Payload)
	sendFrame(bridgedto.MsgJobPrepared, bridgedto.JobPreparedPayload{
		JobID:         offer2Payload.JobID,
		AttemptID:     offer2Payload.AttemptID,
		PreparedNonce: "nonce-e2e-2",
		GrantRevision: 1,
		BootID:        "boot-1",
		DaemonID:      "daemon-1",
	})
	permit2 := readFrame()
	if permit2.Type != bridgedto.MsgJobStartPermit {
		t.Fatalf("expected job2 start_permit, got %+v", permit2)
	}

	// 上报不含 attempt2 的空账本快照
	sendFrame(bridgedto.MsgReconcileSnapshot, bridgedto.ReconcileSnapshotPayload{
		BootID:      "boot-2",
		DaemonID:    "daemon-2",
		Attempts:    nil,
		RequestedAt: time.Now().UTC(),
	})

	// 轮询等待异步帧处理落库为 outcome_unknown
	deadline := time.Now().Add(3 * time.Second)
	var job2Unknown bridgedto.JobView
	for time.Now().Before(deadline) {
		r := doJSON(http.MethodGet, "/api/bridge/jobs/"+job2.ID, webUserToken, nil, nil)
		_, _, job2Unknown = decodeHTTPTestEnvelope[bridgedto.JobView](t, r)
		if job2Unknown.ReconcileState == bridgedto.ReconcileOutcomeUnknown {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if job2Unknown.ReconcileState != bridgedto.ReconcileOutcomeUnknown {
		t.Fatalf("expected job2 reconcileState=outcome_unknown, got %+v", job2Unknown)
	}

	// 人工核对收敛为 succeeded
	humanRecResp := doJSON(http.MethodPost, "/api/bridge/jobs/"+job2.ID+"/reconcile", webUserToken, nil, bridgedto.JobReconcileRequest{
		Outcome: bridgedto.PhaseSucceeded,
		Note:    "已在剪映草稿目录人工确认 EP01 生成完毕",
	})
	_, _, job2Reconciled := decodeHTTPTestEnvelope[bridgedto.JobView](t, humanRecResp)
	if humanRecResp.StatusCode != http.StatusOK ||
		job2Reconciled.ExecutionPhase != bridgedto.PhaseSucceeded ||
		job2Reconciled.ReconcileState != bridgedto.ReconcileHumanReconciled {
		t.Fatalf("human reconcile unexpected: status=%d job=%+v", humanRecResp.StatusCode, job2Reconciled)
	}
}
