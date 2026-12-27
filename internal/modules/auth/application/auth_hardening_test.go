package application

import (
	"context"
	"errors"
	"gorm.io/gorm"
	"mfncanvas/internal/testutil/testdb"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	authrepository "mfncanvas/internal/modules/auth/repository"
	authsvc "mfncanvas/internal/modules/auth/service"
	userssvc "mfncanvas/internal/modules/users/service"
	"mfncanvas/internal/platform/config"
	kernel "mfncanvas/internal/platform/kernel"
	platformredis "mfncanvas/internal/platform/redis"
	verifications "mfncanvas/internal/shared/verifications"
)

type authEnv struct {
	svc     Service
	manager *platformredis.Manager
	user    userssvc.AuthAccount
}

func newAuthEnv(t *testing.T, phone string) authEnv {
	t.Helper()
	server := miniredis.RunT(t)
	prevAddr, prevPrefix, prevSecret := config.Cfg.RedisAddr, config.Cfg.RedisPrefix, config.Cfg.JWTSecret
	config.Cfg.RedisAddr, config.Cfg.RedisPrefix, config.Cfg.JWTSecret = server.Addr(), "test-auth", "test-secret-test-secret-test-secret"
	prevDays, prevMinutes := config.Cfg.RefreshTokenDays, config.Cfg.AccessTokenMinutes
	config.Cfg.RefreshTokenDays, config.Cfg.AccessTokenMinutes = 30, 15
	t.Cleanup(func() {
		config.Cfg.RefreshTokenDays, config.Cfg.AccessTokenMinutes = prevDays, prevMinutes
		config.Cfg.RedisAddr, config.Cfg.RedisPrefix, config.Cfg.JWTSecret = prevAddr, prevPrefix, prevSecret
	})
	manager := platformredis.NewManager()
	t.Cleanup(func() { _ = manager.Close() })
	store := testdb.OpenTestDB(t)
	svc := New(store, Deps{Credits: func(*gorm.DB, string) (float64, error) { return 0, nil }})
	user, err := svc.SaveUser(context.Background(), manager, "", userssvc.AuthAccount{
		Username: "hardening-user", Phone: phone, Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	return authEnv{svc: svc, manager: manager, user: user}
}

func (env authEnv) login(t *testing.T) (AuthSession, string) {
	t.Helper()
	session, err := env.svc.newSession(context.Background(), env.svc.store, env.manager, env.user, authsvc.SessionMeta{IP: "1.1.1.1", UserAgent: "ua", DeviceID: "dev"})
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	stored, ok, err := authrepository.NewStore(env.svc.store).GetSessionByRefreshHash(authsvc.HashToken(session.RefreshToken))
	if err != nil || !ok {
		t.Fatalf("load session: ok=%v err=%v", ok, err)
	}
	return session, stored.ID
}

func isRefreshInProgress(err error) bool {
	var appErr *kernel.AppError
	return errors.As(err, &appErr) && appErr.Reason == kernel.ReasonRefreshInProgress && appErr.Retryable
}

// 并发刷新：同一旧 token 只有一个赢家，其余返回可重试 refresh_in_progress（不是凭证无效），会话不被吊销。
func TestRefreshSessionConcurrentGraceDoesNotRevoke(t *testing.T) {
	env := newAuthEnv(t, "")
	session, sessionID := env.login(t)
	meta := authsvc.SessionMeta{IP: "2.2.2.2", UserAgent: "ua2", DeviceID: "dev2"}
	var wins, conflicts atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := env.svc.RefreshSession(context.Background(), env.manager, session.RefreshToken, meta)
			switch {
			case err == nil:
				wins.Add(1)
			case isRefreshInProgress(err) && !authsvc.IsCredentialError(err):
				conflicts.Add(1)
			default:
				t.Errorf("unexpected refresh error: %v", err)
			}
		}()
	}
	wg.Wait()
	if wins.Load() != 1 || conflicts.Load() != 7 {
		t.Fatalf("wins=%d conflicts=%d, want 1/7", wins.Load(), conflicts.Load())
	}
	stored, _, _ := authrepository.NewStore(env.svc.store).GetSessionByID(sessionID)
	if stored.RevokedAt != "" {
		t.Fatal("grace-window replay must not revoke session")
	}
	if stored.IP != "2.2.2.2" || stored.DeviceID != "dev2" || stored.UserAgent != "ua2" || stored.PreviousRefreshHash == "" {
		t.Fatalf("rotation must persist device meta and previous hash: %+v", stored)
	}
}

// 超出宽限窗的旧 token 重放视为盗用：吊销会话并返回凭证错误。
func TestRefreshSessionReplayAfterGraceRevokesSession(t *testing.T) {
	env := newAuthEnv(t, "")
	session, sessionID := env.login(t)
	if _, err := env.svc.RefreshSession(context.Background(), env.manager, session.RefreshToken, authsvc.SessionMeta{}); err != nil {
		t.Fatalf("first refresh: %v", err)
	}
	old := time.Now().Add(-2 * authsvc.RefreshRotationGrace).UTC().Format(time.RFC3339)
	if err := env.svc.store.Exec("UPDATE user_sessions SET rotated_at = ? WHERE id = ?", old, sessionID).Error; err != nil {
		t.Fatal(err)
	}
	_, err := env.svc.RefreshSession(context.Background(), env.manager, session.RefreshToken, authsvc.SessionMeta{})
	if !authsvc.IsCredentialError(err) {
		t.Fatalf("replay after grace must be credential error, got %v", err)
	}
	stored, _, _ := authrepository.NewStore(env.svc.store).GetSessionByID(sessionID)
	if stored.RevokedAt == "" {
		t.Fatal("replay after grace must revoke session")
	}
}

func seedSmsCode(t *testing.T, env authEnv, scene verifications.VerificationScene, phone string) {
	t.Helper()
	if err := storeSmsCode(context.Background(), env.manager, scene, phone, "123456", time.Minute); err != nil {
		t.Fatal(err)
	}
}

// 换绑成功：手机号更新，其他会话被吊销，当前会话保留。
func TestBindPhoneRevokesOtherSessions(t *testing.T) {
	env := newAuthEnv(t, "13800000001")
	_, keepID := env.login(t)
	_, otherID := env.login(t)
	seedSmsCode(t, env, verifications.SceneRebindOld, "13800000001")
	seedSmsCode(t, env, verifications.SceneBind, "13800000002")
	if err := env.svc.BindPhone(context.Background(), env.manager, env.user.ID, "13800000002", "123456", "123456", keepID); err != nil {
		t.Fatalf("bind phone: %v", err)
	}
	repo := authrepository.NewStore(env.svc.store)
	keep, _, _ := repo.GetSessionByID(keepID)
	other, _, _ := repo.GetSessionByID(otherID)
	if keep.RevokedAt != "" || other.RevokedAt == "" {
		t.Fatalf("keep revoked=%q other revoked=%q", keep.RevokedAt, other.RevokedAt)
	}
	account, _, _ := userssvc.FindAuthAccountByID(env.svc.store, env.user.ID)
	if account.Phone != "13800000002" {
		t.Fatalf("phone = %q", account.Phone)
	}
}

// 场景隔离：reset 场景验证码不能用于换绑原手机校验或注销；专用场景也不能走公开发送入口。
func TestVerificationSceneIsolation(t *testing.T) {
	env := newAuthEnv(t, "13800000003")
	_, keepID := env.login(t)
	seedSmsCode(t, env, verifications.SceneReset, "13800000003")
	seedSmsCode(t, env, verifications.SceneBind, "13800000004")
	if err := env.svc.BindPhone(context.Background(), env.manager, env.user.ID, "13800000004", "123456", "123456", keepID); err == nil {
		t.Fatal("reset-scene code must not satisfy rebind_old")
	}
	if err := env.svc.DeleteAccount(context.Background(), env.manager, env.user.ID, "123456", ""); err == nil {
		t.Fatal("reset-scene code must not satisfy delete_account")
	}
	for _, scene := range []verifications.VerificationScene{verifications.SceneRebindOld, verifications.SceneDeleteAccount} {
		if _, _, err := env.svc.SendSmsCode(context.Background(), env.manager, scene, "13800000003", "", "", authsvc.SessionMeta{}); err == nil {
			t.Fatalf("public send must reject scene %s", scene)
		}
		if _, _, err := env.svc.SendSmsCodeToBoundUser(context.Background(), env.manager, env.user.ID, verifications.SceneReset, "", "", authsvc.SessionMeta{}); err == nil {
			t.Fatal("bound-user send must reject reset scene")
		}
	}
}

// TestBindPhoneRechecksStatusAndPhoneInTransaction 验证 BindPhone 在写事务内锁定用户行并复核：
// 1) 账号在验证码校验后并发被禁用时拒绝绑定且不修改原手机号；
// 2) 原手机号在事务前被并发修改时拒绝绑定；
// 3) 新手机号在事务前被其他账号并发抢占时拒绝绑定。
func TestBindPhoneRechecksStatusAndPhoneInTransaction(t *testing.T) {
	t.Run("banned before tx commit", func(t *testing.T) {
		env := newAuthEnv(t, "13800001001")
		_, keepID := env.login(t)
		seedSmsCode(t, env, verifications.SceneRebindOld, "13800001001")
		seedSmsCode(t, env, verifications.SceneBind, "13800001002")

		// 在事务内锁用户行后把账号状态模拟为已禁用（通过拦截 users 行锁后的查询/前置写入）。
		var injected atomic.Bool
		cbName := "test:ban_before_bind_phone"
		if err := env.svc.store.Callback().Query().Before("gorm:query").Register(cbName, func(tx *gorm.DB) {
			if tx.Statement != nil && tx.Statement.Table == "users" && tx.Statement.ConnPool != nil {
				if _, inTx := tx.Statement.ConnPool.(gorm.TxCommitter); inTx && injected.CompareAndSwap(false, true) {
					_ = tx.Exec("UPDATE users SET status = ? WHERE id = ?", userssvc.AuthStatusBan, env.user.ID).Error
				}
			}
		}); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = env.svc.store.Callback().Query().Remove(cbName) }()

		err := env.svc.BindPhone(context.Background(), env.manager, env.user.ID, "13800001002", "123456", "123456", keepID)
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != 403 {
			t.Fatalf("expected 403 forbidden for banned account in tx recheck, got %v", err)
		}
		account, _, _ := userssvc.FindAuthAccountByID(env.svc.store, env.user.ID)
		if account.Phone != "13800001001" {
			t.Fatalf("phone should remain unchanged after rollback, got %q", account.Phone)
		}
	})

	t.Run("old phone changed concurrently before tx", func(t *testing.T) {
		env := newAuthEnv(t, "13800001011")
		_, keepID := env.login(t)
		seedSmsCode(t, env, verifications.SceneRebindOld, "13800001011")
		seedSmsCode(t, env, verifications.SceneBind, "13800001012")

		var injected atomic.Bool
		cbName := "test:change_old_phone_before_bind"
		if err := env.svc.store.Callback().Query().Before("gorm:query").Register(cbName, func(tx *gorm.DB) {
			if tx.Statement != nil && tx.Statement.Table == "users" && tx.Statement.ConnPool != nil {
				if _, inTx := tx.Statement.ConnPool.(gorm.TxCommitter); inTx && injected.CompareAndSwap(false, true) {
					_ = tx.Exec("UPDATE users SET phone = ? WHERE id = ?", "13800001099", env.user.ID).Error
				}
			}
		}); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = env.svc.store.Callback().Query().Remove(cbName) }()

		err := env.svc.BindPhone(context.Background(), env.manager, env.user.ID, "13800001012", "123456", "123456", keepID)
		if err == nil {
			t.Fatal("expected error when old phone changed concurrently")
		}
		account, _, _ := userssvc.FindAuthAccountByID(env.svc.store, env.user.ID)
		if account.Phone != "13800001011" {
			t.Fatalf("rolled-back tx must preserve original phone, got %q", account.Phone)
		}
	})

	t.Run("new phone taken concurrently before tx", func(t *testing.T) {
		env := newAuthEnv(t, "13800001021")
		other, err := env.svc.SaveUser(context.Background(), env.manager, "", userssvc.AuthAccount{
			Username: "other-bind-user", Phone: "13800001028", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
		}, "Secret12345!")
		if err != nil {
			t.Fatal(err)
		}
		_, keepID := env.login(t)
		seedSmsCode(t, env, verifications.SceneRebindOld, "13800001021")
		seedSmsCode(t, env, verifications.SceneBind, "13800001022")

		var injected atomic.Bool
		cbName := "test:take_new_phone_before_bind"
		if err := env.svc.store.Callback().Query().Before("gorm:query").Register(cbName, func(tx *gorm.DB) {
			if tx.Statement != nil && tx.Statement.Table == "users" && tx.Statement.ConnPool != nil {
				if _, inTx := tx.Statement.ConnPool.(gorm.TxCommitter); inTx && injected.CompareAndSwap(false, true) {
					_ = tx.Exec("UPDATE users SET phone = ? WHERE id = ?", "13800001022", other.ID).Error
				}
			}
		}); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = env.svc.store.Callback().Query().Remove(cbName) }()

		err = env.svc.BindPhone(context.Background(), env.manager, env.user.ID, "13800001022", "123456", "123456", keepID)
		if err == nil {
			t.Fatal("expected error when new phone was taken concurrently")
		}
		account, _, _ := userssvc.FindAuthAccountByID(env.svc.store, env.user.ID)
		if account.Phone != "13800001021" {
			t.Fatalf("original phone should remain unchanged, got %q", account.Phone)
		}
	})
}

// TestRefreshSessionReturns401WhenRevokedDuringCAS 验证 RefreshSession 在读取会话后、CAS 轮换前
// 发生会话吊销导致 CAS 失败时，精确返回 401 凭证失效而不是误报 409 refresh_in_progress。
func TestRefreshSessionReturns401WhenRevokedDuringCAS(t *testing.T) {
	env := newAuthEnv(t, "")
	session, sessionID := env.login(t)

	// 在 RotateSessionRefresh 的 UPDATE 执行前把该会话吊销，确定性触发 !rotated 且会话已吊销分支。
	var injected atomic.Bool
	cbName := "test:revoke_before_refresh_cas"
	if err := env.svc.store.Callback().Update().Before("gorm:update").Register(cbName, func(tx *gorm.DB) {
		if tx.Statement != nil && tx.Statement.Table == "user_sessions" && injected.CompareAndSwap(false, true) {
			// 使用独立连接提交吊销，使 CAS UPDATE WHERE revoked_at = '' 立即返回 RowsAffected=0。
			_ = env.svc.store.Session(&gorm.Session{NewDB: true}).
				Exec("UPDATE user_sessions SET revoked_at = ? WHERE id = ?", kernel.Now(), sessionID).Error
		}
	}); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = env.svc.store.Callback().Update().Remove(cbName) }()

	_, err := env.svc.RefreshSession(context.Background(), env.manager, session.RefreshToken, authsvc.SessionMeta{IP: "3.3.3.3"})
	if !authsvc.IsCredentialError(err) {
		t.Fatalf("revoked session failing CAS must return 401 credential error, got %v", err)
	}
	if isRefreshInProgress(err) {
		t.Fatalf("revoked session must NOT be misclassified as 409 refresh_in_progress: %v", err)
	}
}

// TestLoginFailureRecordedForBannedAndNonAdminAccounts 验证禁用账号登录及非管理员尝试管理端登录均计入失败计数，
// 连续触发 5 次后立即锁定，防止无限撞库。
func TestLoginFailureRecordedForBannedAndNonAdminAccounts(t *testing.T) {
	env := newAuthEnv(t, "")
	ctx := context.Background()
	meta := authsvc.SessionMeta{IP: "198.51.100.88"}

	// 1. 普通用户反复撞管理端登录接口，5 次后触发账号锁定。
	for i := 0; i < 5; i++ {
		_, err := env.svc.AdminLoginByPassword(ctx, env.manager, env.user.Username, "Secret12345!", meta)
		if err == nil {
			t.Fatalf("attempt %d: non-admin admin login must fail", i+1)
		}
	}
	if locked, _ := authsvc.LoginLockedContext(ctx, env.manager, env.user.Username, meta.IP); !locked {
		t.Fatal("repeated non-admin attempts on /api/admin/login must lock account")
	}

	// 2. 禁用账号反复尝试登录，5 次后触发账号锁定。
	banned, err := env.svc.SaveUser(ctx, env.manager, "", userssvc.AuthAccount{
		Username: "banned-login-user", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusBan, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatalf("create banned user: %v", err)
	}
	for i := 0; i < 5; i++ {
		_, err := env.svc.LoginByPassword(ctx, env.manager, banned.Username, "Secret12345!", meta)
		if err == nil {
			t.Fatalf("attempt %d: banned account login must fail", i+1)
		}
	}
	if locked, _ := authsvc.LoginLockedContext(ctx, env.manager, banned.Username, meta.IP); !locked {
		t.Fatal("repeated banned account login attempts must lock account")
	}
}

// TestSendSmsBindDoesNotEnumerateRegisteredPhone 验证 scene=bind 命中已注册手机号时与 reset 一致：
// 不返回「手机号已被占用」泄露注册状态，返回统一成功形态且不入队真实短信。
func TestSendSmsBindDoesNotEnumerateRegisteredPhone(t *testing.T) {
	env := newAuthEnv(t, "13800009999")
	ctx := context.Background()

	// 开启短信开关以进入 scene=bind 校验分支。
	now := kernel.Now()
	for key, payload := range map[string]string{
		"public":  `{"auth":{"sms":{"enabled":true}}}`,
		"private": `{"auth":{"sms":{"sendIntervalSeconds":60}}}`,
	} {
		if err := env.svc.store.Exec(
			`INSERT INTO settings (key, value, created_at, updated_at) VALUES (?, ?, ?, ?)
			 ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = EXCLUDED.updated_at`,
			key, payload, now, now,
		).Error; err != nil {
			t.Fatalf("seed sms settings %s: %v", key, err)
		}
	}

	// 注入一个可控图文验证码。
	captchaID, _, _, err := authsvc.CreateCaptchaContext(ctx, env.manager, verifications.SceneBind)
	if err != nil {
		t.Fatalf("create captcha: %v", err)
	}
	client, err := env.manager.Client()
	if err != nil {
		t.Fatal(err)
	}
	codeKey := platformredis.Key("captcha", captchaID)
	rawCaptcha, err := client.Get(ctx, codeKey).Result()
	if err != nil || rawCaptcha == "" {
		t.Fatalf("read captcha from miniredis: val=%q err=%v", rawCaptcha, err)
	}
	parts := strings.SplitN(rawCaptcha, ":", 2)
	if len(parts) != 2 || parts[1] == "" {
		t.Fatalf("unexpected captcha payload %q", rawCaptcha)
	}
	expectedCaptcha := parts[1]

	reqID, retryAfter, err := env.svc.SendSmsCode(ctx, env.manager, verifications.SceneBind, "13800009999", captchaID, expectedCaptcha, authsvc.SessionMeta{IP: "198.51.100.7"})
	if err != nil {
		t.Fatalf("scene=bind on occupied phone must not return error disclosing registration, got %v", err)
	}
	if reqID == "" || retryAfter != 60 {
		t.Fatalf("unexpected response: reqID=%q retryAfter=%d", reqID, retryAfter)
	}
	// 不得向 Redis 短信发送队列写入真实发送任务，也不得生成真实发送记录。
	queueLen, err := client.LLen(ctx, platformredis.Key("sms", "queue")).Result()
	if err != nil || queueLen != 0 {
		t.Fatalf("occupied phone in scene=bind must not enqueue real sms: len=%d err=%v", queueLen, err)
	}
	if _, found, err := authrepository.NewStore(env.svc.store).GetSmsSendRecordByRequestID(reqID); err != nil || found {
		t.Fatalf("occupied phone in scene=bind must not persist send record: found=%v err=%v", found, err)
	}
}

// TestLoginByPasswordSupportsPhoneAndRejectsNumericUsernameFallback 验证：
//  1. 11 位大陆手机号（含空格/+86）按绑定手机号查找并成功登录，同时透传 displayName；
//  2. 11 位手机号形态用户名注册/保存被硬禁，且登录不再回落按用户名查找；
//  3. 含字母但内嵌 11 位数字的用户名不误判为手机号；
//  4. 交替使用用户名与手机号输错密码合计 5 次共同触发账号级锁定。
func TestLoginByPasswordSupportsPhoneAndRejectsNumericUsernameFallback(t *testing.T) {
	env := newAuthEnv(t, "13900139001")
	ctx := context.Background()
	meta := authsvc.SessionMeta{IP: "198.51.100.21", UserAgent: "Chrome", DeviceID: "dev-phone"}

	// 先给用户设置展示昵称，验证登录后 AuthUser 透传 displayName。
	if _, err := env.svc.UpdateProfile(ctx, env.user.ID, "我的展示昵称"); err != nil {
		t.Fatalf("UpdateProfile: %v", err)
	}

	// 1. 直接用 11 位手机号、带空格手机号、带 +86 前缀手机号登录均命中该账号。
	for _, rawInput := range []string{"13900139001", "139 0013 9001", "+86 139-0013-9001"} {
		session, err := env.svc.LoginByPassword(ctx, env.manager, rawInput, "Secret12345!", meta)
		if err != nil {
			t.Fatalf("login with phone %q failed: %v", rawInput, err)
		}
		if session.User.ID != env.user.ID || session.User.Username != env.user.Username || session.User.DisplayName != "我的展示昵称" {
			t.Fatalf("login with phone %q returned unexpected user: %+v", rawInput, session.User)
		}
	}

	// 2. 11 位手机号形态用户名在 SaveUser 与 RegisterAccount 均被硬禁。
	if _, err := env.svc.SaveUser(ctx, env.manager, "", userssvc.AuthAccount{
		Username: "13900139002", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!"); err == nil {
		t.Fatal("SaveUser must reject 11-digit mainland phone format as username")
	}
	now := kernel.Now()
	if err := env.svc.store.Exec(
		`INSERT INTO settings (key, value, created_at, updated_at) VALUES ('public', '{"auth":{"allowRegister":true}}', ?, ?)
		 ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = EXCLUDED.updated_at`, now, now,
	).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := env.svc.RegisterAccount(ctx, env.manager, "13800138000", "Secret12345!", "13900139099", "123456", "", true, meta); err == nil {
		t.Fatal("RegisterAccount must reject 11-digit mainland phone format as username")
	}

	// 即使历史库中存在纯数字用户名，登录也不再回落按用户名查找。
	hash, err := authsvc.HashPassword("Secret12345!")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := userssvc.CreateAuthAccount(env.svc.store, userssvc.AuthAccount{
		ID: kernel.PrefixedID("user"), Username: "13900139002", Password: hash,
		Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("seed legacy numeric user: %v", err)
	}
	if _, err := env.svc.LoginByPassword(ctx, env.manager, "13900139002", "Secret12345!", meta); err == nil {
		t.Fatal("11-digit phone login must not fall back to username lookup")
	}

	// 3. 含字母但内嵌 11 位手机号的用户名不得被误剥离成手机号登录到别人账号。
	prefixedUser, err := env.svc.SaveUser(ctx, env.manager, "", userssvc.AuthAccount{
		Username: "user13900139001", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "OtherPass123!")
	if err != nil {
		t.Fatalf("create prefixed user: %v", err)
	}
	prefixedSession, err := env.svc.LoginByPassword(ctx, env.manager, "user13900139001", "OtherPass123!", meta)
	if err != nil {
		t.Fatalf("prefixed username login failed: %v", err)
	}
	if prefixedSession.User.ID != prefixedUser.ID {
		t.Fatalf("prefixed username misrouted to phone owner: got %s want %s", prefixedSession.User.ID, prefixedUser.ID)
	}

	// 4. 交替使用用户名（3 次）与手机号（2 次）输错密码，合计 5 次后两种入口均锁定。
	lockMeta := authsvc.SessionMeta{IP: "198.51.100.22"}
	for i := 0; i < 3; i++ {
		if _, err := env.svc.LoginByPassword(ctx, env.manager, env.user.Username, "WrongPass123!", lockMeta); err == nil {
			t.Fatalf("attempt %d must fail", i+1)
		}
	}
	for i := 0; i < 2; i++ {
		if _, err := env.svc.LoginByPassword(ctx, env.manager, "13900139001", "WrongPass123!", lockMeta); err == nil {
			t.Fatalf("phone attempt %d must fail", i+1)
		}
	}
	if _, err := env.svc.LoginByPassword(ctx, env.manager, "13900139001", "Secret12345!", lockMeta); err == nil {
		t.Fatal("account must be locked after 5 combined username/phone failures")
	}
	if _, err := env.svc.LoginByPassword(ctx, env.manager, env.user.Username, "Secret12345!", lockMeta); err == nil {
		t.Fatal("username login must also be locked after 5 combined failures")
	}
}

// TestLoginAccountLockZeroSideChannelOnBoundPhone 验证拍板 A3 两层锁定零侧信道对抗场景：
//  1. 已知用户名触发账号级锁定（5 次失败）后，换新 IP 用其绑定手机号试登（含错误/正确密码），
//     与用未绑定手机号试登返回的错误类型与文案完全一致（均为「账号或密码错误」），彻底杜绝反查绑定手机号；
//  2. 同一 IP 对同一提交标识连续 5 次失败后，第 6 次在第一层（IP×提交标识）直接返回 HTTP 429。
func TestLoginAccountLockZeroSideChannelOnBoundPhone(t *testing.T) {
	env := newAuthEnv(t, "13800138888")
	ctx := context.Background()

	// 先用已知用户名触发账号级锁定（5 次失败）。
	attackerIP1 := authsvc.SessionMeta{IP: "203.0.113.10"}
	for i := 0; i < 5; i++ {
		_, err := env.svc.LoginByPassword(ctx, env.manager, env.user.Username, "WrongPass123!", attackerIP1)
		if err == nil {
			t.Fatalf("attempt %d must fail", i+1)
		}
	}

	// 同 IP 第 6 次再试同一提交标识，应触发第一层（IP×提交标识）锁定并返回 HTTP 429。
	_, errLayer1 := env.svc.LoginByPassword(ctx, env.manager, env.user.Username, "WrongPass123!", attackerIP1)
	var appErr *kernel.AppError
	if !errors.As(errLayer1, &appErr) || appErr.Status != 429 || appErr.Reason != kernel.ReasonRateLimited {
		t.Fatalf("layer-1 IP×identifier lock must return 429 rate_limited, got %v", errLayer1)
	}

	// 换新 IP 分别用「绑定该用户的手机号」和「未绑定手机号」试登，对比响应文案与错误形态。
	attackerIP2 := authsvc.SessionMeta{IP: "203.0.113.20"}
	_, errBoundWrong := env.svc.LoginByPassword(ctx, env.manager, "13800138888", "WrongPass123!", attackerIP2)
	_, errBoundRight := env.svc.LoginByPassword(ctx, env.manager, "13800138888", "Secret12345!", authsvc.SessionMeta{IP: "203.0.113.21"})
	_, errUnbound := env.svc.LoginByPassword(ctx, env.manager, "13800139999", "WrongPass123!", attackerIP2)

	if errBoundWrong == nil || errBoundRight == nil || errUnbound == nil {
		t.Fatalf("all locked/unbound probes must fail: boundWrong=%v boundRight=%v unbound=%v", errBoundWrong, errBoundRight, errUnbound)
	}
	if errBoundWrong.Error() != errUnbound.Error() || errBoundRight.Error() != errUnbound.Error() {
		t.Fatalf("side-channel leak! boundWrong=%q boundRight=%q unbound=%q", errBoundWrong.Error(), errBoundRight.Error(), errUnbound.Error())
	}
	if errBoundWrong.Error() != "账号或密码错误" {
		t.Fatalf("unexpected error message: %q", errBoundWrong.Error())
	}
	// 确认账号级锁定不返回 429，与未绑定手机号完全同构。
	if errors.As(errBoundWrong, &appErr) && appErr.Status == 429 {
		t.Fatalf("account-level lock must not return 429 on fresh IP×phone: %v", errBoundWrong)
	}
}

// TestDeleteAccountRejectsBannedUserInTransaction 验证注销事务内复核账号状态：已禁用或并发禁用账号返回 403。
func TestDeleteAccountRejectsBannedUserInTransaction(t *testing.T) {
	env := newAuthEnv(t, "")
	ctx := context.Background()

	var injected atomic.Bool
	cbName := "test:ban_before_delete_account"
	if err := env.svc.store.Callback().Query().Before("gorm:query").Register(cbName, func(tx *gorm.DB) {
		if tx.Statement != nil && tx.Statement.Table == "users" && tx.Statement.ConnPool != nil {
			if _, inTx := tx.Statement.ConnPool.(gorm.TxCommitter); inTx && injected.CompareAndSwap(false, true) {
				_ = tx.Exec("UPDATE users SET status = ? WHERE id = ?", userssvc.AuthStatusBan, env.user.ID).Error
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = env.svc.store.Callback().Query().Remove(cbName) }()

	err := env.svc.DeleteAccount(ctx, env.manager, env.user.ID, "", "Secret12345!")
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != 403 {
		t.Fatalf("expected 403 forbidden for concurrently banned user in DeleteAccount tx, got %v", err)
	}
}

// TestUpdateProfileDisplayNameAllowsDuplicatesAndPreservesUsernameAndSession 验证：
//  1. 用户可自助修改展示昵称（1～32 UTF-8 字符），允许不同用户重名；
//  2. 不修改唯一登录 username，不吊销现有会话；
//  3. 空串、超长（33 字符）、控制字符与已禁用账号均被拒绝。
func TestUpdateProfileDisplayNameAllowsDuplicatesAndPreservesUsernameAndSession(t *testing.T) {
	env := newAuthEnv(t, "")
	ctx := context.Background()
	_, sessionID := env.login(t)

	other, err := env.svc.SaveUser(ctx, env.manager, "", userssvc.AuthAccount{
		Username: "second-profile-user", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatalf("create second user: %v", err)
	}

	// 1. 合法昵称（含首尾空白、中文与 32 字符边界）保存成功且自动 trim。
	thirtyTwo := strings.Repeat("画", 32)
	updated, err := env.svc.UpdateProfile(ctx, env.user.ID, "  "+thirtyTwo+"  ")
	if err != nil {
		t.Fatalf("UpdateProfile 32 runes failed: %v", err)
	}
	if updated.DisplayName != thirtyTwo || updated.Username != env.user.Username {
		t.Fatalf("unexpected updated profile: %+v", updated)
	}

	// 2. 允许不同用户设置完全相同的 display_name。
	updatedOther, err := env.svc.UpdateProfile(ctx, other.ID, thirtyTwo)
	if err != nil {
		t.Fatalf("duplicate display_name for another user must succeed: %v", err)
	}
	if updatedOther.DisplayName != thirtyTwo || updatedOther.Username != other.Username {
		t.Fatalf("unexpected other profile: %+v", updatedOther)
	}

	// 3. LoadAuthUser 透传最新 displayName，且现有会话未被吊销。
	loaded, ok, err := env.svc.LoadAuthUser(env.svc.store, env.user.ID)
	if err != nil || !ok || loaded.DisplayName != thirtyTwo {
		t.Fatalf("LoadAuthUser = %+v ok=%v err=%v", loaded, ok, err)
	}
	session, found, err := authrepository.NewStore(env.svc.store).GetSessionByID(sessionID)
	if err != nil || !found || session.RevokedAt != "" {
		t.Fatalf("profile edit must keep session active: session=%+v found=%v err=%v", session, found, err)
	}

	// 4. 非法长度与控制字符拒绝。
	for _, bad := range []string{"", "   ", strings.Repeat("字", 33), "hello\nworld", "bad\tname"} {
		if _, err := env.svc.UpdateProfile(ctx, env.user.ID, bad); err == nil {
			t.Fatalf("UpdateProfile(%q) must fail", bad)
		}
	}

	// 5. 禁用账号禁止修改资料（fail-closed 403）。
	banned, err := env.svc.SaveUser(ctx, env.manager, "", userssvc.AuthAccount{
		Username: "banned-profile-user", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusBan, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatal(err)
	}
	_, err = env.svc.UpdateProfile(ctx, banned.ID, "新昵称")
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != 403 {
		t.Fatalf("banned account UpdateProfile want 403, got %v", err)
	}
}
