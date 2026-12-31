package service

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	bridgedto "mfncanvas/internal/modules/bridge/dto"
	"mfncanvas/internal/modules/canvas/document"
	"mfncanvas/internal/shared/canvascap"
)

func TestCryptoAuthThreeDomainProofsAndArtifactHMAC(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.RawStdEncoding.EncodeToString(pub)
	thumb, err := KeyThumbprint(pubB64)
	if err != nil || !strings.HasPrefix(thumb, "sha256:") {
		t.Fatalf("KeyThumbprint = (%q, %v)", thumb, err)
	}

	now := time.Now().UTC()
	ts := now.Unix()
	if !ValidateProofTimestamp(ts, now) || !ValidateProofTimestamp(ts-120, now) || ValidateProofTimestamp(ts-121, now) {
		t.Fatal("ValidateProofTimestamp boundary check failed")
	}

	// 1. 配对签名域
	pairMsg := PairingExchangeMessage("mfdc_abc", "https://canvas.example.com", ts)
	pairSig := base64.RawStdEncoding.EncodeToString(ed25519.Sign(priv, pairMsg))
	if err := VerifySignature(pubB64, pairMsg, pairSig); err != nil {
		t.Fatalf("VerifySignature pair failed: %v", err)
	}
	// 2. 刷新签名域（跨域名消息不可互换重放）
	refreshMsg := TokenRefreshMessage("brd_1", HashToken("mfbr_tok"), ts)
	if err := VerifySignature(pubB64, refreshMsg, pairSig); err == nil {
		t.Fatal("cross-domain signature replay must fail")
	}
	refreshSig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, refreshMsg))
	if err := VerifySignature(pubB64, refreshMsg, refreshSig); err != nil {
		t.Fatalf("VerifySignature refresh failed: %v", err)
	}
	// 3. WSS 连接签名域
	connMsg := ConnectProofMessage("brd_1", HashToken("mfba_tok"), ts)
	connSig := base64.RawURLEncoding.EncodeToString(ed25519.Sign(priv, connMsg))
	if err := VerifySignature(pubB64, connMsg, connSig); err != nil {
		t.Fatalf("VerifySignature connect failed: %v", err)
	}

	// 4. 无状态 Artifact HMAC-SHA256 下载签名与过期拦截
	hmacKey, err := DeriveArtifactHMACKey("enc-secret-key", "jwt-fallback")
	if err != nil {
		t.Fatal(err)
	}
	exp := now.Add(5 * time.Minute).Unix()
	dlSig, err := SignArtifactDownload(hmacKey, "braf_123", "brd_target", exp)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyArtifactDownload(hmacKey, "braf_123", "brd_target", dlSig, exp, now); err != nil {
		t.Fatalf("VerifyArtifactDownload valid failed: %v", err)
	}
	if err := VerifyArtifactDownload(hmacKey, "braf_123", "brd_other", dlSig, exp, now); err == nil {
		t.Fatal("VerifyArtifactDownload wrong target device must fail")
	}
	if err := VerifyArtifactDownload(hmacKey, "braf_123", "brd_target", dlSig, now.Unix()-1, now); err == nil {
		t.Fatal("VerifyArtifactDownload expired link must fail")
	}

	// 5. OAuth 授权令牌与纯 IP Loopback 回调地址安全校验
	tok, err := GenerateOpaqueToken(bridgedto.TokenPrefixAuthorize, 32)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateAuthorizeToken(tok); err != nil {
		t.Fatalf("ValidateAuthorizeToken valid token failed: %v", err)
	}
	if _, err := ValidateAuthorizeToken("bad_token"); err == nil {
		t.Fatal("ValidateAuthorizeToken invalid token must fail")
	}
	cbURL, cbState, err := ValidateLoopbackCallback("http://127.0.0.1:43210/callback", "state_0123456789abcdef")
	if err != nil || cbURL != "http://127.0.0.1:43210/callback" || cbState != "state_0123456789abcdef" {
		t.Fatalf("ValidateLoopbackCallback valid IPv4 failed: (%q, %q, %v)", cbURL, cbState, err)
	}
	if _, _, err := ValidateLoopbackCallback("http://[::1]:43210/callback", "state_0123456789abcdef"); err != nil {
		t.Fatalf("ValidateLoopbackCallback valid IPv6 failed: %v", err)
	}
	for _, badURL := range []string{
		"http://localhost:43210/callback",
		"https://127.0.0.1:43210/callback",
		"http://evil.example.com:43210/callback",
		"http://127.0.0.1:80/callback",
		"http://127.0.0.1:43210/other",
		"http://127.0.0.1:43210/callback?x=1",
	} {
		if _, _, err := ValidateLoopbackCallback(badURL, "state_0123456789abcdef"); err == nil {
			t.Fatalf("ValidateLoopbackCallback(%q) must be rejected", badURL)
		}
	}
	redir := BuildLoopbackRedirectURL(cbURL, cbState, "mfac_code_123", "")
	if !strings.HasPrefix(redir, "http://127.0.0.1:43210/callback?") || !strings.Contains(redir, "code=mfac_code_123") || !strings.Contains(redir, "state=state_0123456789abcdef") {
		t.Fatalf("BuildLoopbackRedirectURL unexpected: %q", redir)
	}
}

func TestValidateCapabilitySnapshotSanitization(t *testing.T) {
	valid := &bridgedto.CapabilitySnapshot{
		Protocol:      bridgedto.CapabilityProtocolVersion,
		GrantRevision: 2,
		Probe: bridgedto.ProbeSummary{
			OS:            "darwin",
			Arch:          "arm64",
			DetectedTools: map[string]string{"ffmpeg": "7.1 (available)"},
		},
		TrustProfile: bridgedto.TrustProfileSummary{
			GrantRevision: 2,
			MCPServers: []bridgedto.MCPServerGrantSummary{{
				ServerID:     "s1",
				Alias:        "local-rag",
				Revision:     1,
				AllowedTools: []string{"search_docs"},
			}},
		},
		MCPServers: []bridgedto.MCPServerSnapshot{{
			ServerID: "s1",
			Alias:    "local-rag",
			Revision: 1,
			Status:   "ready",
			Tools: []bridgedto.MCPToolSummary{{
				Name:        "search_docs",
				Description: "检索本地资料",
				InputSchema: map[string]any{"type": "object", "properties": map[string]any{"q": map[string]any{"type": "string"}}},
				Whitelisted: true,
			}},
		}},
	}
	if err := ValidateCapabilitySnapshot(valid); err != nil {
		t.Fatalf("valid snapshot rejected: %v", err)
	}
	if !valid.UntrustedData || !strings.HasPrefix(valid.ManifestDigest, "sha256:") {
		t.Fatalf("expected UntrustedData=true and digest populated, got %+v", valid)
	}

	// 泄露用户主目录路径（macOS / Linux / Windows 大小写不敏感）必须全部被拒
	for _, leaked := range []string{
		"/Users/alice/bin/ffmpeg",
		"/home/ubuntu/.local/bin/ffmpeg",
		`C:\Users\Alice\ffmpeg.exe`,
		`c:\users\alice\ffmpeg.exe`,
	} {
		leakedPath := *valid
		leakedPath.Probe.DetectedTools = map[string]string{"ffmpeg": leaked}
		if err := ValidateCapabilitySnapshot(&leakedPath); err == nil {
			t.Fatalf("expected home path leak %q to be rejected", leaked)
		}
	}

	// 信任配置中的 MCP 服务别名非法必须被拒
	badAlias := *valid
	badAlias.Probe = bridgedto.ProbeSummary{OS: "darwin", Arch: "arm64"}
	badAlias.TrustProfile.MCPServers = []bridgedto.MCPServerGrantSummary{{Alias: "../secret"}}
	if err := ValidateCapabilitySnapshot(&badAlias); err == nil {
		t.Fatal("expected path separator in trust profile MCP alias to be rejected")
	}

	// MCP InputSchema 默认值含密钥必须被拒
	secretSchema := *valid
	secretSchema.TrustProfile.MCPServers = nil
	secretSchema.MCPServers = []bridgedto.MCPServerSnapshot{{
		ServerID: "s1", Alias: "bad-mcp", Revision: 1, Status: "ready",
		Tools: []bridgedto.MCPToolSummary{{
			Name: "call_api",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"apiKey": map[string]any{"type": "string", "default": "sk-live-secret"},
				},
			},
		}},
	}}
	if err := ValidateCapabilitySnapshot(&secretSchema); err == nil {
		t.Fatal("expected secret-like default in MCP schema to be rejected")
	}
}

func TestCanvasOpsMapperSupportsAll12NodesAndConnectionMatrix(t *testing.T) {
	allTypes := canvascap.BuiltinRegistry().Types()
	if len(allTypes) != 13 {
		t.Fatalf("expected 13 builtin node types, got %d: %v", len(allTypes), allTypes)
	}

	rawDoc := map[string]any{
		"id":          "canvas_test_13",
		"title":       "13节点画布测试",
		"nodes":       []any{},
		"connections": []any{},
	}
	bindings := map[string]ResourceBinding{
		"res_img_1": {
			ResourceID: "res_img_1",
			AssetID:    "asset_img_1",
			Kind:       "image",
			MimeType:   "image/png",
			SizeBytes:  2048,
			Width:      1024,
			Height:     576,
		},
	}

	// 1. 一次性创建全部 13 类节点并执行合法连线（note 节点按 canvascap 规则不参与连线）
	ops := make([]map[string]any, 0, 16)
	for _, nt := range allTypes {
		op := map[string]any{
			"type":     "add_node",
			"nodeId":   "n_" + nt,
			"nodeType": nt,
			"title":    "节点-" + nt,
		}
		if nt == "text" {
			op["content"] = "分镜第一幕正文"
		}
		if nt == "note" {
			op["content"] = "导演审稿便笺：暖色逆光"
		}
		if nt == "image" {
			op["resourceId"] = "res_img_1"
		}
		ops = append(ops, op)
	}
	// 合法连线：character -> director -> video，text -> image
	ops = append(ops,
		map[string]any{"type": "connect_nodes", "fromNodeId": "n_character", "toNodeId": "n_director"},
		map[string]any{"type": "connect_nodes", "fromNodeId": "n_director", "toNodeId": "n_video"},
		map[string]any{"type": "connect_nodes", "fromNodeId": "n_text", "toNodeId": "n_image"},
	)

	docOps, applied, nodeCount, err := BuildCanvasDocumentOperations(rawDoc, ops, bindings)
	if err != nil {
		t.Fatalf("BuildCanvasDocumentOperations 13 nodes failed: %v", err)
	}
	if applied != 16 || nodeCount != 13 {
		t.Fatalf("applied=%d nodeCount=%d, want 16 and 13", applied, nodeCount)
	}

	// 验证生成的 document.Operation 能 100% 通过权威 document.ApplyOperations 校验！
	payload := map[string]json.RawMessage{
		"id":          json.RawMessage(`"canvas_test_13"`),
		"title":       json.RawMessage(`"13节点画布测试"`),
		"nodes":       json.RawMessage(`[]`),
		"connections": json.RawMessage(`[]`),
	}
	if err := document.ApplyOperations(payload, docOps); err != nil {
		t.Fatalf("authoritative document.ApplyOperations rejected generated 13-node ops: %v", err)
	}

	// 反序列化应用后的文档，继续测试 update_node (自动补齐 Before)、三级读取投影与 delete_node
	var currentDoc map[string]any
	rawMerged, _ := json.Marshal(payload)
	_ = json.Unmarshal(rawMerged, &currentDoc)

	sumRead, err := ProjectCanvasRead("canvas_test_13", "13节点画布测试", "", "2026-01-01T00:00:00Z", 2, currentDoc, bridgedto.GetCanvasOptions{Mode: "summary"})
	if err != nil || sumRead.NodeCount != 13 || sumRead.ConnectionCount != 3 {
		t.Fatalf("ProjectCanvasRead summary unexpected: %+v err=%v", sumRead, err)
	}
	singleRead, err := ProjectCanvasRead("canvas_test_13", "13节点画布测试", "", "2026-01-01T00:00:00Z", 2, currentDoc, bridgedto.GetCanvasOptions{NodeID: "n_image"})
	if err != nil || singleRead.Node["resourceId"] != "res_img_1" {
		t.Fatalf("ProjectCanvasRead single node unexpected: %+v err=%v", singleRead, err)
	}
	noteRead, err := ProjectCanvasRead("canvas_test_13", "13节点画布测试", "", "2026-01-01T00:00:00Z", 2, currentDoc, bridgedto.GetCanvasOptions{NodeID: "n_note"})
	if err != nil || noteRead.Node["content"] != "导演审稿便笺：暖色逆光" {
		t.Fatalf("ProjectCanvasRead note node content unexpected: %+v err=%v", noteRead, err)
	}
	if noteMeta, _ := noteRead.Node["metadata"].(map[string]any); noteMeta["accentColor"] != "amber" {
		t.Fatalf("expected default note accentColor=amber, got %+v", noteMeta)
	}
	// note 节点正文超出 10000 字符必须返回 400
	if _, _, _, overErr := BuildCanvasDocumentOperations(currentDoc, []map[string]any{{
		"type": "update_node", "nodeId": "n_note", "patch": map[string]any{"content": strings.Repeat("便", 10001)},
	}}, nil); overErr == nil {
		t.Fatal("expected note content > 10000 runes to be rejected")
	}

	// 2. 非法连线矩阵必须被拦截（group / note 禁连、product -> audio 禁连、character 禁作终点）
	for _, badConn := range [][2]string{
		{"n_group", "n_image"},
		{"n_note", "n_image"},
		{"n_text", "n_note"},
		{"n_product", "n_audio"},
		{"n_text", "n_character"},
	} {
		_, _, _, badErr := BuildCanvasDocumentOperations(currentDoc, []map[string]any{{
			"type": "connect_nodes", "fromNodeId": badConn[0], "toNodeId": badConn[1],
		}}, nil)
		if badErr == nil {
			t.Fatalf("illegal connection %s -> %s must be rejected", badConn[0], badConn[1])
		}
	}

	// 3. 嵌套 patch: {"metadata": {...}} 校验：非法子字段必须返回 400，合法子字段通过权威 document.ApplyOperations
	if _, _, _, badMetaErr := BuildCanvasDocumentOperations(currentDoc, []map[string]any{{
		"type":   "update_node",
		"nodeId": "n_note",
		"patch":  map[string]any{"metadata": map[string]any{"forbiddenKey": true}},
	}}, nil); badMetaErr == nil {
		t.Fatal("expected unsupported nested metadata subKey to be rejected")
	}
	updAndDelOps, _, afterCount, err := BuildCanvasDocumentOperations(currentDoc, []map[string]any{
		{"type": "disconnect_nodes", "fromNodeId": "n_text", "toNodeId": "n_image"},
		{"type": "update_node", "nodeId": "n_text", "patch": map[string]any{"title": "更新后的分镜", "content": "第二版正文"}},
		{"type": "update_node", "nodeId": "n_group", "patch": map[string]any{"metadata": map[string]any{"collapsed": true, "accentColor": "teal"}}},
		{"type": "update_node", "nodeId": "n_note", "patch": map[string]any{"metadata": map[string]any{"accentColor": "rose", "fontSize": 18.0, "content": "修订后便笺"}}},
		{"type": "delete_node", "nodeId": "n_director"},
	}, nil)
	if err != nil || afterCount != 12 {
		t.Fatalf("update + disconnect + delete failed: count=%d err=%v", afterCount, err)
	}
	if err := document.ApplyOperations(payload, updAndDelOps); err != nil {
		t.Fatalf("authoritative document.ApplyOperations rejected update/disconnect/delete ops: %v", err)
	}
	// 确认远程 Shell 命令已从允许白名单彻底移除
	if IsAllowedCommand("shell.exec") || IsAllowedCommand("shell.preset") {
		t.Fatal("shell.exec and shell.preset must be permanently disallowed")
	}
	if !IsAllowedCommand(bridgedto.CmdComfyUIRun) || !IsAllowedCommand(bridgedto.CmdJianyingCreateDraft) ||
		!IsAllowedCommand(bridgedto.CmdMediaInspect) || !IsAllowedCommand(bridgedto.CmdRAGSearch) ||
		!IsAllowedCommand(bridgedto.CmdMCPCallTool) {
		t.Fatal("5 core local creative capabilities must remain allowed")
	}
}

func TestSkillBundleBrandingAndDynamicOrigin(t *testing.T) {
	bundle := BuildSkillBundle("https://studio.meifannao.cn/")
	if bundle.Name != "mfn-bridge" || bundle.ServerOrigin != "https://studio.meifannao.cn" || len(bundle.Files) != 6 {
		t.Fatalf("unexpected bundle metadata: name=%s origin=%s files=%d", bundle.Name, bundle.ServerOrigin, len(bundle.Files))
	}
	var joined strings.Builder
	for _, f := range bundle.Files {
		joined.WriteString(f.Content)
		joined.WriteByte('\n')
	}
	allContent := joined.String()
	for _, required := range []string{
		"mfn-bridge", "mfn ", "mfncanvas", "https://studio.meifannao.cn",
		"panorama", "note", "character", "product", "tools propose",
		"anchor_card_search", "place_anchor_card", "upsert_character_card_node", "upsert_product_card_node", "list_models",
	} {
		if !strings.Contains(allContent, required) {
			t.Fatalf("skill bundle missing required token %q", required)
		}
	}
	for _, forbidden := range []string{
		"list_character_cards", "list_product_cards", "place_character_card", "place_product_card", "list_media_models",
	} {
		if strings.Contains(allContent, forbidden) {
			t.Fatalf("skill bundle still contains fictional tool name %q", forbidden)
		}
	}
}
