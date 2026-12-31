package application_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	bridgeapp "mfncanvas/internal/modules/bridge/application"
	bridgedto "mfncanvas/internal/modules/bridge/dto"
	bridgesvc "mfncanvas/internal/modules/bridge/service"
	settingsapp "mfncanvas/internal/modules/settings/application"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/userprincipal"
	"mfncanvas/internal/testutil/testdb"
)

func setupBridgeAppTest(t *testing.T) (*bridgeapp.Service, settingsapp.Service, *gorm.DB, string) {
	t.Helper()
	db := testdb.OpenTestDB(t)
	settingsSvc := settingsapp.New(db, settingsapp.Deps{})
	userID := "u-bridge-app-1"
	nowStr := time.Now().UTC().Format(time.RFC3339)
	insertSQL := `INSERT INTO users (id, username, display_name, password, phone, role, status, created_at, updated_at) VALUES (?, ?, ?, '', '', ?, ?, ?, ?)`
	if err := db.Exec(insertSQL, "admin-bridge-1", "admin-bridge-1", "Admin", string(usersdto.UserRoleAdmin), string(usersdto.UserStatusActive), nowStr, nowStr).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(insertSQL, userID, "creator-bridge-1", "创作者一号", string(usersdto.UserRoleUser), string(usersdto.UserStatusActive), nowStr, nowStr).Error; err != nil {
		t.Fatal(err)
	}
	svc := bridgeapp.NewService(bridgeapp.Dependencies{
		DB:          db,
		InstanceID:  "inst-test-1",
		SettingsApp: settingsSvc,
	})
	return svc, settingsSvc, db, userID
}

func setLocalBridgeFeature(t *testing.T, settingsSvc settingsapp.Service, enabled bool) {
	t.Helper()
	actor := userprincipal.Actor{ID: "admin-bridge-1", Role: string(usersdto.UserRoleAdmin)}
	cur, err := settingsSvc.AdminFeatureAvailability(actor)
	if err != nil {
		t.Fatal(err)
	}
	cur.LocalBridgeEnabled = enabled
	if _, err := settingsSvc.UpdateFeatureAvailability(actor, cur); err != nil {
		t.Fatal(err)
	}
}

func TestFeatureGatePairingAndRefreshReuse(t *testing.T) {
	svc, settingsSvc, db, userID := setupBridgeAppTest(t)
	ctx := context.Background()

	// 1. 默认 localBridgeEnabled = false：所有非公开端点（含 LatestRelease 与 BuildArtifactDownloadRef）必须返回 403 bridge_feature_disabled
	assertFeatureDisabled := func(name string, err error) {
		t.Helper()
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != 403 || string(appErr.Reason) != bridgedto.ReasonFeatureDisabled {
			t.Fatalf("%s expected 403 bridge_feature_disabled, got err=%v", name, err)
		}
	}
	_, err := svc.LatestRelease(ctx)
	assertFeatureDisabled("LatestRelease", err)
	_, err = svc.BuildArtifactDownloadRef(ctx, userID, "braf_none", "brd_none", "https://canvas.example.com")
	assertFeatureDisabled("BuildArtifactDownloadRef", err)
	_, err = svc.ListDevices(ctx, userID)
	assertFeatureDisabled("ListDevices", err)

	if has, hErr := svc.HasActiveDevices(ctx, userID); hErr != nil || has {
		t.Fatalf("HasActiveDevices when disabled = (%v, %v), want (false, nil)", has, hErr)
	}

	// 2. 开启 localBridgeEnabled = true，走完整 Ed25519 配对与 RefreshToken 重放熔断
	setLocalBridgeFeature(t, settingsSvc, true)
	if _, err := svc.LatestRelease(ctx); err != nil {
		t.Fatalf("LatestRelease after enabling failed: %v", err)
	}

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.RawStdEncoding.EncodeToString(pub)
	origin := "https://canvas.example.com"

	authRes, err := svc.CreateDeviceAuth(ctx, bridgedto.DeviceAuthRequest{
		DeviceInstanceID: "inst-macbook-pro-01",
		DeviceName:       "MacBook Pro M4",
		Platform:         "darwin",
		Arch:             "arm64",
		ClientVersion:    "2.1.0",
		PublicKey:        pubB64,
		ServerInstance:   origin,
		CallbackURL:      "http://127.0.0.1:43210/callback",
		CallbackState:    "state_test_0123456789abcdef",
	}, "203.0.113.10", origin)
	if err != nil {
		t.Fatalf("CreateDeviceAuth failed: %v", err)
	}
	if !strings.HasPrefix(authRes.DeviceCode, "mfdc_") {
		t.Fatalf("expected mfdc_ prefix, got %q", authRes.DeviceCode)
	}
	parsedAuthURL, parseErr := url.Parse(authRes.AuthorizeURL)
	if parseErr != nil || parsedAuthURL.Path != "/bridge/authorize" {
		t.Fatalf("expected /bridge/authorize URL, got %q err=%v", authRes.AuthorizeURL, parseErr)
	}
	authToken := parsedAuthURL.Query().Get("token")
	if !strings.HasPrefix(authToken, "mfaz_") {
		t.Fatalf("expected mfaz_ token in AuthorizeURL, got %q", authToken)
	}

	preview, err := svc.PreviewPairing(ctx, userID, authToken)
	if err != nil || preview.Status != "pending" || !preview.HasCallback || preview.KeyThumbprint != authRes.KeyThumbprint {
		t.Fatalf("PreviewPairing unexpected: %+v err=%v", preview, err)
	}

	approved, err := svc.DecidePairing(ctx, userID, bridgedto.PairingDecisionRequest{
		Token:    authToken,
		Decision: "approve",
	})
	if err != nil || approved.Status != "approved" || !strings.HasPrefix(approved.CallbackRedirectURL, "http://127.0.0.1:43210/callback?") {
		t.Fatalf("DecidePairing unexpected: %+v err=%v", approved, err)
	}
	parsedRedir, _ := url.Parse(approved.CallbackRedirectURL)
	authCode := parsedRedir.Query().Get("code")
	if !strings.HasPrefix(authCode, "mfac_") || parsedRedir.Query().Get("state") != "state_test_0123456789abcdef" {
		t.Fatalf("unexpected callbackRedirectUrl: %q", approved.CallbackRedirectURL)
	}

	ts := time.Now().UTC().Unix()
	pairSig := base64.RawStdEncoding.EncodeToString(ed25519.Sign(priv, bridgesvc.PairingExchangeMessage(authRes.DeviceCode, origin, ts)))
	// 传错一次性 authCode 必须被拒
	if _, badCodeErr := svc.ExchangeDeviceToken(ctx, bridgedto.TokenExchangeRequest{
		DeviceCode: authRes.DeviceCode,
		AuthCode:   "mfac_wrong_code",
		PublicKey:  pubB64,
		Timestamp:  ts,
		Signature:  pairSig,
	}); badCodeErr == nil {
		t.Fatal("wrong authCode must be rejected")
	}
	tok1, err := svc.ExchangeDeviceToken(ctx, bridgedto.TokenExchangeRequest{
		DeviceCode: authRes.DeviceCode,
		AuthCode:   authCode,
		PublicKey:  pubB64,
		Timestamp:  ts,
		Signature:  pairSig,
	})
	if err != nil || tok1.Status != "approved" || !strings.HasPrefix(tok1.DeviceID, "brd_") ||
		!strings.HasPrefix(tok1.AccessToken, "mfba_") || !strings.HasPrefix(tok1.RefreshToken, "mfbr_") {
		t.Fatalf("ExchangeDeviceToken unexpected: %+v err=%v", tok1, err)
	}

	if has, hErr := svc.HasActiveDevices(ctx, userID); hErr != nil || !has {
		t.Fatalf("HasActiveDevices after pairing = (%v, %v), want (true, nil)", has, hErr)
	}

	// 3. 正常刷新一次 RefreshToken 得到 tok2
	refSig1 := base64.RawStdEncoding.EncodeToString(ed25519.Sign(priv, bridgesvc.TokenRefreshMessage(tok1.DeviceID, bridgesvc.HashToken(tok1.RefreshToken), ts)))
	tok2, err := svc.RefreshDeviceToken(ctx, bridgedto.TokenRefreshRequest{
		DeviceID:     tok1.DeviceID,
		RefreshToken: tok1.RefreshToken,
		Timestamp:    ts,
		Signature:    refSig1,
	})
	if err != nil || tok2.Status != "refreshed" || tok2.RefreshToken == tok1.RefreshToken {
		t.Fatalf("first RefreshDeviceToken failed: %+v err=%v", tok2, err)
	}

	// 3.1 5s 并发宽限窗内使用前一把旧令牌刷新：必须返回 409 refresh_token_rotated_retry 且绝不吊销设备！
	_, graceErr := svc.RefreshDeviceToken(ctx, bridgedto.TokenRefreshRequest{
		DeviceID:     tok1.DeviceID,
		RefreshToken: tok1.RefreshToken,
		Timestamp:    ts,
		Signature:    refSig1,
	})
	var appErr *kernel.AppError
	if !errors.As(graceErr, &appErr) || appErr.Status != 409 || !strings.Contains(appErr.Message, "refresh_token_rotated_retry") {
		t.Fatalf("expected 409 refresh_token_rotated_retry within 5s grace window, got err=%v", graceErr)
	}
	if _, authErr := svc.AuthenticateDevice(ctx, tok2.AccessToken); authErr != nil {
		t.Fatalf("device must stay active after 5s grace window retry, got err=%v", authErr)
	}

	// 3.2 超过 5s 宽限窗后重放旧令牌：必须触发重放熔断吊销，且同事务收敛该设备在途任务！
	oldRotatedAt := time.Now().UTC().Add(-10 * time.Second)
	if err := db.Exec(`UPDATE bridge_devices SET refresh_rotated_at = ? WHERE id = ?`, oldRotatedAt, tok1.DeviceID).Error; err != nil {
		t.Fatal(err)
	}
	_, reuseErr := svc.RefreshDeviceToken(ctx, bridgedto.TokenRefreshRequest{
		DeviceID:     tok1.DeviceID,
		RefreshToken: tok1.RefreshToken,
		Timestamp:    ts,
		Signature:    refSig1,
	})
	if reuseErr == nil {
		t.Fatal("expected old RefreshToken replay outside 5s grace window to return 401")
	}

	// 验证设备已被持久化吊销且 revoke_reason == "refresh_token_reuse"，新 tok2.AccessToken 也立即失效！
	devView, err := svc.GetDevice(ctx, userID, tok1.DeviceID)
	if err != nil {
		t.Fatal(err)
	}
	if devView.Status != bridgedto.DeviceStatusRevoked || devView.RevokeReason != "refresh_token_reuse" {
		t.Fatalf("expected device revoked with refresh_token_reuse, got status=%s reason=%s", devView.Status, devView.RevokeReason)
	}
	if _, authErr := svc.AuthenticateDevice(ctx, tok2.AccessToken); authErr == nil {
		t.Fatal("revoked device accessToken must be rejected immediately")
	}
}

func TestArtifactPublicOriginFallbackAndJobOutputArtifactsSanitization(t *testing.T) {
	db := testdb.OpenTestDB(t)
	settingsSvc := settingsapp.New(db, settingsapp.Deps{})
	userID := "u-bridge-sec-1"
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)
	insertSQL := `INSERT INTO users (id, username, display_name, password, phone, role, status, created_at, updated_at) VALUES (?, ?, ?, '', '', ?, ?, ?, ?)`
	if err := db.Exec(insertSQL, "admin-bridge-1", "admin-bridge-1", "Admin", string(usersdto.UserRoleAdmin), string(usersdto.UserStatusActive), nowStr, nowStr).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(insertSQL, userID, "creator-sec-1", "安全测试用户", string(usersdto.UserRoleUser), string(usersdto.UserStatusActive), nowStr, nowStr).Error; err != nil {
		t.Fatal(err)
	}
	svc := bridgeapp.NewService(bridgeapp.Dependencies{
		DB:          db,
		InstanceID:  "inst-sec-1",
		SettingsApp: settingsSvc,
	})
	setLocalBridgeFeature(t, settingsSvc, true)

	prevBaseURL := config.Cfg.PublicBaseURL
	prevEncryptKey := config.Cfg.DataEncryptKey
	config.Cfg.PublicBaseURL = "https://canvas.meifannao.cn/"
	config.Cfg.DataEncryptKey = "bridge-test-hmac-key-0123456789abcdef"
	t.Cleanup(func() {
		config.Cfg.PublicBaseURL = prevBaseURL
		config.Cfg.DataEncryptKey = prevEncryptKey
	})

	ctx := context.Background()
	artView, upRef, err := svc.CreateArtifactUploadIntent(ctx, userID, bridgedto.ArtifactUploadIntentRequest{
		DeviceID: "brd_sec_1",
		Filename: "draft.zip",
	}, "")
	if err != nil {
		t.Fatalf("CreateArtifactUploadIntent failed: %v", err)
	}
	if !strings.HasPrefix(upRef.UploadURL, "https://canvas.meifannao.cn/api/bridge/v1/artifacts/"+artView.ID+"/upload?") {
		t.Fatalf("expected PublicBaseURL fallback on UploadURL, got %q", upRef.UploadURL)
	}

	if err := db.Exec(`UPDATE bridge_artifacts SET status = 'ready', resource_id = 'res_ready_1' WHERE id = ?`, artView.ID).Error; err != nil {
		t.Fatal(err)
	}
	dlRef, err := svc.BuildArtifactDownloadRef(ctx, userID, artView.ID, "brd_sec_1", "")
	if err != nil {
		t.Fatalf("BuildArtifactDownloadRef failed: %v", err)
	}
	if !strings.HasPrefix(dlRef.DownloadURL, "https://canvas.meifannao.cn/api/bridge/v1/artifacts/"+artView.ID+"/download?") {
		t.Fatalf("expected PublicBaseURL fallback on DownloadURL, got %q", dlRef.DownloadURL)
	}

	// 模拟设备回执夹带外部恶意 DownloadURL 与 UploadURL，验证 buildJobView 强制净化覆写
	poisoned, _ := json.Marshal([]bridgedto.ArtifactRef{
		{
			ArtifactID:  "braf_valid_01",
			Filename:    "ep01.zip",
			DownloadURL: "https://evil.example.com/phish.zip",
			UploadURL:   "https://evil.example.com/upload?token=leak",
		},
		{
			ArtifactID:  "",
			Filename:    "no_id.bin",
			DownloadURL: "javascript:alert(1)",
			UploadURL:   "https://evil.example.com/up",
		},
	})
	if err := db.Exec(
		`INSERT INTO bridge_jobs (id, user_id, operation_id, device_id, command, recovery_class, payload_json, output_artifacts_json, summary, call_hash, timeout_sec, execution_phase, reconcile_state, cancel_intent, effect_state, active_attempt_id, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, '{}', ?, '测试净化', 'hash1', 60, ?, ?, ?, ?, 'bra_sec_1', ?, ?)`,
		"brj_sec_1", userID, "op_sec_1", "brd_sec_1", bridgedto.CmdJianyingCreateDraft, bridgedto.RecoveryOpaque,
		string(poisoned), bridgedto.PhaseSucceeded, bridgedto.ReconcileObserved, bridgedto.CancelNotRequested, bridgedto.EffectConfirmed, now, now,
	).Error; err != nil {
		t.Fatal(err)
	}

	jobView, err := svc.GetJob(ctx, userID, "brj_sec_1")
	if err != nil {
		t.Fatalf("GetJob failed: %v", err)
	}
	if len(jobView.OutputArtifacts) != 2 {
		t.Fatalf("expected 2 output artifacts, got %d", len(jobView.OutputArtifacts))
	}
	if jobView.OutputArtifacts[0].DownloadURL != "/api/bridge/artifacts/braf_valid_01/download" || jobView.OutputArtifacts[0].UploadURL != "" {
		t.Fatalf("OutputArtifacts[0] not sanitized: %+v", jobView.OutputArtifacts[0])
	}
	if jobView.OutputArtifacts[1].DownloadURL != "" || jobView.OutputArtifacts[1].UploadURL != "" {
		t.Fatalf("OutputArtifacts[1] with empty artifactId must strip URLs: %+v", jobView.OutputArtifacts[1])
	}
}

func TestRevokeSettlesJobsAndWSSReplayAndReadOnlyGuard(t *testing.T) {
	svc, settingsSvc, db, userID := setupBridgeAppTest(t)
	setLocalBridgeFeature(t, settingsSvc, true)
	ctx := context.Background()

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.RawStdEncoding.EncodeToString(pub)
	origin := "https://canvas.example.com"
	authRes, err := svc.CreateDeviceAuth(ctx, bridgedto.DeviceAuthRequest{
		DeviceInstanceID: "inst-settle-01",
		DeviceName:       "Settle Machine",
		Platform:         "darwin",
		Arch:             "arm64",
		ClientVersion:    "2.1.0",
		PublicKey:        pubB64,
		ServerInstance:   origin,
	}, "198.51.100.1", origin)
	if err != nil {
		t.Fatal(err)
	}
	settleAuthURL, _ := url.Parse(authRes.AuthorizeURL)
	if _, err := svc.DecidePairing(ctx, userID, bridgedto.PairingDecisionRequest{
		Token:    settleAuthURL.Query().Get("token"),
		Decision: "approve",
	}); err != nil {
		t.Fatal(err)
	}
	ts := time.Now().UTC().Unix()
	pairSig := base64.RawStdEncoding.EncodeToString(ed25519.Sign(priv, bridgesvc.PairingExchangeMessage(authRes.DeviceCode, origin, ts)))
	tok, err := svc.ExchangeDeviceToken(ctx, bridgedto.TokenExchangeRequest{
		DeviceCode: authRes.DeviceCode,
		PublicKey:  pubB64,
		Timestamp:  ts,
		Signature:  pairSig,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. 验证 WSS 握手签名防重放：首次通过，二次重放必须被拒
	connSig := base64.RawStdEncoding.EncodeToString(ed25519.Sign(priv, bridgesvc.ConnectProofMessage(tok.DeviceID, bridgesvc.HashToken(tok.AccessToken), ts)))
	if _, err := svc.VerifyConnectHandshakeWithNonce(ctx, tok.AccessToken, " "+strings.TrimSpace(time.Unix(ts, 0).UTC().Format("")), connSig, "nonce-bad"); err == nil {
		t.Fatal("invalid timestamp must fail")
	}
	tsStr := strings.TrimSpace(json.Number(string(mustMarshalInt64(ts))).String())
	if _, err := svc.VerifyConnectHandshakeWithNonce(ctx, tok.AccessToken, tsStr, connSig, "nonce-1"); err != nil {
		t.Fatalf("first VerifyConnectHandshakeWithNonce failed: %v", err)
	}
	if _, err := svc.VerifyConnectHandshakeWithNonce(ctx, tok.AccessToken, tsStr, connSig, "nonce-1"); err == nil {
		t.Fatal("replayed WSS handshake nonce must be rejected")
	}

	// 2. 插入 1 个 pre-permit 任务（offered）和 1 个 post-permit 任务（running），随后吊销设备验证自动收敛
	now := time.Now().UTC()
	if err := db.Exec(
		`INSERT INTO bridge_jobs (id, user_id, operation_id, device_id, command, recovery_class, payload_json, summary, call_hash, timeout_sec, execution_phase, reconcile_state, cancel_intent, effect_state, active_attempt_id, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, '{}', 'pre-permit', 'h1', 60, ?, ?, ?, ?, 'bra_pre_1', ?, ?)`,
		"brj_pre_1", userID, "op_pre_1", tok.DeviceID, bridgedto.CmdProbeSystem, bridgedto.RecoveryReadOnly,
		bridgedto.PhaseOffered, bridgedto.ReconcileObserved, bridgedto.CancelNotRequested, bridgedto.EffectNoneProven, now, now,
	).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(
		`INSERT INTO bridge_jobs (id, user_id, operation_id, device_id, command, recovery_class, payload_json, summary, call_hash, timeout_sec, execution_phase, reconcile_state, cancel_intent, effect_state, active_attempt_id, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, '{}', 'post-permit', 'h2', 60, ?, ?, ?, ?, 'bra_post_1', ?, ?)`,
		"brj_post_1", userID, "op_post_1", tok.DeviceID, bridgedto.CmdComfyUIRun, bridgedto.RecoveryOpaque,
		bridgedto.PhaseRunning, bridgedto.ReconcileObserved, bridgedto.CancelNotRequested, bridgedto.EffectPossible, now, now,
	).Error; err != nil {
		t.Fatal(err)
	}

	if err := svc.RevokeDevice(ctx, userID, tok.DeviceID); err != nil {
		t.Fatalf("RevokeDevice failed: %v", err)
	}
	preJob, err := svc.GetJob(ctx, userID, "brj_pre_1")
	if err != nil {
		t.Fatal(err)
	}
	if preJob.ExecutionPhase != bridgedto.PhaseCancelled || preJob.CancelIntent != bridgedto.CancelConfirmed {
		t.Fatalf("pre-permit job expected cancelled/confirmed on revoke, got %s/%s", preJob.ExecutionPhase, preJob.CancelIntent)
	}
	postJob, err := svc.GetJob(ctx, userID, "brj_post_1")
	if err != nil {
		t.Fatal(err)
	}
	if postJob.ReconcileState != bridgedto.ReconcileOutcomeUnknown || postJob.ExecutionPhase != bridgedto.PhaseRunning {
		t.Fatalf("post-permit job expected outcome_unknown on revoke, got phase=%s reconcile=%s", postJob.ExecutionPhase, postJob.ReconcileState)
	}
}

func mustMarshalInt64(v int64) []byte {
	b, _ := json.Marshal(v)
	return b
}
