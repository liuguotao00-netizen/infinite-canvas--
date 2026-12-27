package application

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"

	authmodel "mfncanvas/internal/modules/auth/model"
	authsvc "mfncanvas/internal/modules/auth/service"
	userssvc "mfncanvas/internal/modules/users/service"
	audit "mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/config"
	kernel "mfncanvas/internal/platform/kernel"
	verifications "mfncanvas/internal/shared/verifications"
)

// TestBindPhoneConcurrentUniqueConflictPreventsHijack 验证 B-B2：
// 两个不同账号并发绑定同一新手机号时，数据库部分唯一索引 idx_users_phone_unique 兜底拦截，
// 恰好 1 个成功、另 1 个映射为 409 Conflict("手机号已被绑定")，且空手机号用户可正常共存。
func TestBindPhoneConcurrentUniqueConflictPreventsHijack(t *testing.T) {
	env := newAuthEnv(t, "")
	ctx := context.Background()
	// 在测试 schema 创建部分唯一索引（与 users/model/user.go 及 P9 同步后的 00001_init.sql 一致）。
	if err := env.svc.store.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_users_phone_unique ON users (phone) WHERE phone <> ''`).Error; err != nil {
		t.Fatalf("create idx_users_phone_unique: %v", err)
	}
	user2, err := env.svc.SaveUser(ctx, env.manager, "", userssvc.AuthAccount{
		Username: "hardening-user-2", Phone: "", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatalf("create user2 with empty phone must succeed: %v", err)
	}

	targetPhone := "13800138999"
	// 并发直接调用底层写冲突检查路径（同时验证 BindPhone + SaveUser 对 23505 的映射）。
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, 2)
	users := []userssvc.AuthAccount{env.user, user2}
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			_, errs[idx] = env.svc.SaveUser(ctx, env.manager, "", userssvc.AuthAccount{
				ID:        users[idx].ID,
				Username:  users[idx].Username,
				Phone:     targetPhone,
				Role:      userssvc.AuthRoleUser,
				Status:    userssvc.AuthStatusActive,
				UserGroup: "default",
			}, "")
		}(i)
	}
	close(start)
	wg.Wait()

	var okCount, conflictCount int
	for _, err := range errs {
		if err == nil {
			okCount++
			continue
		}
		var appErr *kernel.AppError
		if errors.As(err, &appErr) && appErr.Status == http.StatusConflict && appErr.Reason == kernel.ReasonConflict {
			conflictCount++
			continue
		}
		t.Fatalf("expected nil or 409 conflict, got: %v", err)
	}
	if okCount != 1 || conflictCount != 1 {
		t.Fatalf("expected 1 success and 1 conflict, got ok=%d conflict=%d errs=%v", okCount, conflictCount, errs)
	}

	// 验证数据库 23505 映射函数对 BindPhone 同样生效。
	seedSmsCode(t, env, verifications.SceneBind, targetPhone)
	other := env.user
	if errs[0] == nil {
		other = user2
	}
	bindErr := env.svc.BindPhone(ctx, env.manager, other.ID, targetPhone, "123456", "", "")
	var appErr *kernel.AppError
	if !errors.As(bindErr, &appErr) || appErr.Status != http.StatusConflict {
		t.Fatalf("BindPhone occupied phone must return 409 conflict, got: %v", bindErr)
	}
}

// TestRegisterAccountFakeSmsDoesNotEnumerateExistingUserOrPhone 验证 H-B2：
// 假短信验证码调用 RegisterAccount 时必须先核销短信凭证，不得提前泄露已注册手机号或用户名。
func TestRegisterAccountFakeSmsDoesNotEnumerateExistingUserOrPhone(t *testing.T) {
	env := newAuthEnv(t, "13800138111")
	ctx := context.Background()
	meta := authsvc.SessionMeta{IP: "2.2.2.2", DeviceID: "dev-enum"}

	_, errExistingPhone := env.svc.RegisterAccount(ctx, env.manager, "brand-new-user", "Secret12345!", "13800138111", "000000", "", true, meta)
	_, errExistingUser := env.svc.RegisterAccount(ctx, env.manager, env.user.Username, "Secret12345!", "13800138222", "000000", "", true, meta)
	_, errFresh := env.svc.RegisterAccount(ctx, env.manager, "brand-new-user-2", "Secret12345!", "13800138223", "000000", "", true, meta)

	if errExistingPhone == nil || errExistingUser == nil || errFresh == nil {
		t.Fatalf("all invalid sms register attempts must fail: %v / %v / %v", errExistingPhone, errExistingUser, errFresh)
	}
	if errExistingPhone.Error() != errFresh.Error() || errExistingUser.Error() != errFresh.Error() {
		t.Fatalf("error messages diverged and leaked existence: existingPhone=%q existingUser=%q fresh=%q",
			errExistingPhone.Error(), errExistingUser.Error(), errFresh.Error())
	}
}

// TestValidateAccountNameRejectsPhoneLikeFormats 验证 H-B3：
// ValidateAccountName 与 EnsureDefaultAdmin 均拦截 +86/- 形态的 11 位大陆手机号用户名。
func TestValidateAccountNameRejectsPhoneLikeFormats(t *testing.T) {
	rejected := []string{
		"13800138000",
		"+8613800138000",
		"138-0013-8000",
		"+86-138-0013-8000",
		"+86138-0013-8000",
	}
	for _, name := range rejected {
		if _, err := authsvc.ValidateAccountName(name); err == nil {
			t.Fatalf("ValidateAccountName(%q) must be rejected", name)
		}
	}
	for _, okName := range []string{"user13800138000", "alice-01", "admin_root"} {
		if _, err := authsvc.ValidateAccountName(okName); err != nil {
			t.Fatalf("ValidateAccountName(%q) unexpected err: %v", okName, err)
		}
	}

	env := newAuthEnv(t, "")
	prevUser, prevPass := config.Cfg.AdminUsername, config.Cfg.AdminPassword
	config.Cfg.AdminUsername, config.Cfg.AdminPassword = "+86-138-0013-8000", "Secret12345!"
	t.Cleanup(func() {
		config.Cfg.AdminUsername, config.Cfg.AdminPassword = prevUser, prevPass
	})
	if err := env.svc.EnsureDefaultAdmin(); err == nil {
		t.Fatal("EnsureDefaultAdmin must reject phone-like admin username")
	}
}

// TestH_B4LoginClearsPhoneLockAndMasksSmsFailureLogAndAuditIsolation 验证 H-B4：
// 1) 用户名登录成功后同步清理 account.Phone 维度锁；
// 2) 短信登录失败写 login_logs.username 必须脱敏；
// 3) 自助改昵称与注销不污染 admin_audit_events，注销清空个人资料，无手机密码注销连续输错锁定；
// 4) SaveUser 允许编辑与清空 DisplayName。
func TestH_B4LoginClearsPhoneLockAndMasksSmsFailureLogAndAuditIsolation(t *testing.T) {
	phone := "13800138333"
	env := newAuthEnv(t, phone)
	ctx := context.Background()
	meta := authsvc.SessionMeta{IP: "3.3.3.3", UserAgent: "ua", DeviceID: "dev-hb4"}

	// 开启短信登录以验证短信失败日志脱敏（通过 settings 表写入，避免跨模块导入 settings/model）。
	if err := env.svc.store.Exec(`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`,
		"public", `{"auth":{"sms":{"enabled":true}}}`).Error; err != nil {
		t.Fatalf("seed public sms setting: %v", err)
	}

	// 1) 对手机号连续 3 次输错密码（未达 5 次锁定阈值），随后用用户名正确登录应同步清理手机号维度失败计数，
	// 之后再对手机号输错 3 次也不会提前触发 5 次锁定，且用正确密码仍可登录。
	for i := 0; i < 3; i++ {
		_, err := env.svc.LoginByPassword(ctx, env.manager, phone, "WrongPass123!", meta)
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != http.StatusUnauthorized {
			t.Fatalf("wrong password attempt %d must return 401, got: %v", i, err)
		}
	}
	if _, err := env.svc.LoginByPassword(ctx, env.manager, env.user.Username, "Secret12345!", authsvc.SessionMeta{IP: "4.4.4.4", DeviceID: "dev-hb4"}); err != nil {
		t.Fatalf("username login after phone failures should succeed: %v", err)
	}
	for i := 0; i < 3; i++ {
		_, err := env.svc.LoginByPassword(ctx, env.manager, phone, "WrongPass123!", authsvc.SessionMeta{IP: "5.5.5.5", DeviceID: "dev-hb4"})
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != http.StatusUnauthorized {
			t.Fatalf("post-clear wrong password attempt %d must return 401, got: %v", i, err)
		}
	}
	if _, err := env.svc.LoginByPassword(ctx, env.manager, phone, "Secret12345!", authsvc.SessionMeta{IP: "5.5.5.5", DeviceID: "dev-hb4"}); err != nil {
		t.Fatalf("phone login should succeed because username login cleared phone failure counter: %v", err)
	}

	// 2) 短信登录失败写 login_logs.username 必须脱敏。
	if _, err := env.svc.LoginBySms(ctx, env.manager, phone, "000000", meta); err == nil {
		t.Fatal("LoginBySms with wrong code must fail")
	}
	var smsLogs []authmodel.LoginLog
	if err := env.svc.store.Where("method = ? AND result = ?", "sms", "fail").Find(&smsLogs).Error; err != nil {
		t.Fatalf("query login logs: %v", err)
	}
	if len(smsLogs) == 0 {
		t.Fatal("expected failed sms login log")
	}
	for _, entry := range smsLogs {
		if entry.Username == phone {
			t.Fatalf("sms login failure log leaked raw phone: %+v", entry)
		}
		if entry.Username != userssvc.MaskPhone(phone) {
			t.Fatalf("expected masked phone %q, got %q", userssvc.MaskPhone(phone), entry.Username)
		}
	}

	// 3) 自助改昵称不写 admin_audit_events，SaveUser 可编辑并清空 DisplayName。
	if _, err := env.svc.UpdateProfile(ctx, env.user.ID, "测试昵称"); err != nil {
		t.Fatalf("UpdateProfile: %v", err)
	}
	var auditCount int64
	if err := env.svc.store.Model(&audit.AdminAuditEvent{}).Where("actor_user_id = ?", env.user.ID).Count(&auditCount).Error; err != nil {
		t.Fatal(err)
	}
	if auditCount != 0 {
		t.Fatalf("self UpdateProfile must not write admin_audit_events, got %d", auditCount)
	}
	cleared, err := env.svc.SaveUser(ctx, env.manager, "", userssvc.AuthAccount{
		ID: env.user.ID, Username: env.user.Username, DisplayName: "", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "")
	if err != nil {
		t.Fatalf("SaveUser clear display_name: %v", err)
	}
	if cleared.DisplayName != "" {
		t.Fatalf("expected cleared display_name, got %q", cleared.DisplayName)
	}

	// 4) 无手机密码注销：连续 5 次错密码触发 429 锁定；成功注销后清空个人资料且不写 admin_audit_events。
	noPhoneUser, err := env.svc.SaveUser(ctx, env.manager, "", userssvc.AuthAccount{
		Username: "nophone-del", DisplayName: "待清空昵称", Role: userssvc.AuthRoleUser, Status: userssvc.AuthStatusActive, UserGroup: "default",
	}, "Secret12345!")
	if err != nil {
		t.Fatalf("create noPhoneUser: %v", err)
	}
	if err := userssvc.UpdateAuthAccountFields(env.svc.store, noPhoneUser.ID, map[string]any{
		"avatar_url": "https://example.com/a.png",
		"wechat_id":  "wx_secret_123",
		"extra":      `{"bio":"secret"}`,
	}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		err := env.svc.DeleteAccount(ctx, env.manager, noPhoneUser.ID, "", "WrongPass123!")
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != http.StatusUnauthorized {
			t.Fatalf("attempt %d must return 401, got: %v", i, err)
		}
	}
	lockedErr := env.svc.DeleteAccount(ctx, env.manager, noPhoneUser.ID, "", "Secret12345!")
	var appErr *kernel.AppError
	if !errors.As(lockedErr, &appErr) || appErr.Status != http.StatusTooManyRequests {
		t.Fatalf("6th attempt must be rate-limited 429, got: %v", lockedErr)
	}
	authsvc.ClearLoginFailureContext(ctx, env.manager, "delete_account:"+noPhoneUser.ID)
	if err := env.svc.DeleteAccount(ctx, env.manager, noPhoneUser.ID, "", "Secret12345!"); err != nil {
		t.Fatalf("DeleteAccount after unlock: %v", err)
	}
	afterDel, ok, err := userssvc.FindAuthAccountByID(env.svc.store, noPhoneUser.ID)
	if err != nil || !ok {
		t.Fatalf("load deleted user: ok=%v err=%v", ok, err)
	}
	if afterDel.DisplayName != "" || afterDel.AvatarURL != "" || afterDel.WechatID != "" || afterDel.Extra != "" {
		t.Fatalf("deleted user profile fields must be cleared: %+v", afterDel)
	}
	if err := env.svc.store.Model(&audit.AdminAuditEvent{}).Where("actor_user_id = ?", noPhoneUser.ID).Count(&auditCount).Error; err != nil {
		t.Fatal(err)
	}
	if auditCount != 0 {
		t.Fatalf("self DeleteAccount must not write admin_audit_events, got %d", auditCount)
	}
}
