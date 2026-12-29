package application

import (
	"archive/zip"
	"bytes"
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"os"
	"path/filepath"
	"testing"

	"gorm.io/gorm"

	adminmodel "mfncanvas/internal/modules/admin/model"
	adminrepository "mfncanvas/internal/modules/admin/repository"
	"mfncanvas/internal/modules/payment"
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/pluginruntime"
)

func zipManifest(t *testing.T, manifest string) []byte {
	t.Helper()
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	entry, _ := writer.Create("manifest.json")
	_, _ = entry.Write([]byte(manifest))
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func smsPluginPackage(t *testing.T, id string) []byte {
	t.Helper()
	return smsPluginPackageVersion(t, id, "1.0.0")
}

func smsPluginPackageVersion(t *testing.T, id, version string) []byte {
	t.Helper()
	manifest := `{"apiVersion":"yingce.plugin/v1","id":"` + id + `","version":"` + version + `","name":"测试短信","author":"t","contributes":{"smsProviders":[{"id":"` + id + `-sms","label":"测试短信"}]}}`
	return zipManifest(t, manifest)
}

func requestProtocolPluginPackage(t *testing.T, id, version, path string) []byte {
	t.Helper()
	manifest := `{"apiVersion":"yingce.plugin/v1","id":"` + id + `","version":"` + version + `","name":"测试请求协议","author":"t","contributes":{"providers":[{"id":"` + id + `-text","label":"测试文本协议","capabilities":["text"],"scopes":["admin.system-channel"],"create":{"method":"POST","path":"` + path + `"},"response":{}}]}}`
	return zipManifest(t, manifest)
}

func declarativeProtocolPluginPackage(t *testing.T, id, version, path string) []byte {
	t.Helper()
	manifest := `{"apiVersion":"yingce.plugin/v2","id":"` + id + `","version":"` + version + `","name":"声明式测试协议","author":"t","runtime":{"backend":"declarative"},"contributes":{"providers":[{"id":"` + id + `","label":"声明式测试文本","capabilities":["text"],"scopes":["admin.system-channel"],"create":{"method":"POST","path":"` + path + `"},"response":{}}]}}`
	return zipManifest(t, manifest)
}

func newTestPluginsWithDir(t *testing.T) (Plugins, *pluginruntime.Center, string) {
	t.Helper()
	db := testdb.OpenTestDB(t)
	dir := t.TempDir()
	center, err := pluginruntime.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	lifecycle := payment.NewLifecycle(func(string, string) (int64, error) { return 0, nil })
	return NewPlugins(db, center, lifecycle, nil), center, dir
}

func newTestPlugins(t *testing.T) (Plugins, *pluginruntime.Center) {
	t.Helper()
	svc, center, _ := newTestPluginsWithDir(t)
	return svc, center
}

func injectAuditCreateFailure(t *testing.T, db *gorm.DB, name string) {
	t.Helper()
	if err := db.Callback().Create().Before("gorm:create").Register(name, func(tx *gorm.DB) {
		if tx.Statement != nil && tx.Statement.Table == "admin_audit_events" {
			tx.AddError(errors.New("audit write failed"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Callback().Create().Remove(name) })
}

func TestInstallPluginForAdminRollsBackWhenDBTransactionFails(t *testing.T) {
	svc, center, runtimeDir := newTestPluginsWithDir(t)
	pkgFilesBefore, err := os.ReadDir(filepath.Join(runtimeDir, "plugin-packages"))
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.store.Migrator().DropTable(&adminmodel.PluginPlatformState{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.InstallPluginForAdmin(usersdto.Actor{ID: "a1", Role: "admin"}, smsPluginPackage(t, "p13-sms"), "p.yingce-plugin"); err == nil {
		t.Fatal("DB 失败应返回错误")
	} else if _, ok := err.(*kernel.AppError); ok {
		t.Fatalf("应是 DB 事务错误而非安装校验错误: %v", err)
	}
	for _, item := range center.List() {
		if item.Manifest.ID == "p13-sms" {
			t.Fatal("DB 事务失败后新装插件应通过 RestoreRecord 无损回滚卸载")
		}
	}
	pkgFilesAfter, err := os.ReadDir(filepath.Join(runtimeDir, "plugin-packages"))
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgFilesAfter) != len(pkgFilesBefore) {
		t.Fatalf("首次安装失败回滚后不得遗留孤儿包文件: before=%d after=%d", len(pkgFilesBefore), len(pkgFilesAfter))
	}
}

func TestInstallPluginRejectsEmptyAndCorruptedPackageBeforeDB(t *testing.T) {
	svc, _ := newTestPlugins(t)
	actor := usersdto.Actor{ID: "a1", Role: "admin"}
	if _, err := svc.InstallPluginForAdmin(actor, nil, "empty.yingce-plugin"); err == nil {
		t.Fatal("空包应返回校验错误")
	} else if appErr, ok := err.(*kernel.AppError); !ok || appErr.Status != kernel.CodeInvalidArgument {
		t.Fatalf("空包应返回 400 AppError: %v", err)
	}
	if _, err := svc.InstallPluginForAdmin(actor, []byte("not-a-zip"), "bad.yingce-plugin"); err == nil {
		t.Fatal("损坏包应返回校验错误")
	} else if appErr, ok := err.(*kernel.AppError); !ok || appErr.Status != kernel.CodeInvalidArgument {
		t.Fatalf("损坏包应返回 400 AppError: %v", err)
	}
}

func TestPluginUpgradeRollbackRestoresPreviousVersionAndHistoryLosslessly(t *testing.T) {
	actor := usersdto.Actor{ID: "a1", Role: "admin"}

	t.Run("带历史发行版的请求协议插件升级DB事务失败完整保留v2与History[v1]及启用态且无孤儿包", func(t *testing.T) {
		svc, center, runtimeDir := newTestPluginsWithDir(t)
		const pluginID = "req-rollback-proto"
		const providerID = pluginID + "-text"
		v1Pkg := requestProtocolPluginPackage(t, pluginID, "1.0.0", "/v1/chat")
		v2Pkg := requestProtocolPluginPackage(t, pluginID, "2.0.0", "/v2/chat")
		v3Pkg := requestProtocolPluginPackage(t, pluginID, "3.0.0", "/v3/chat")

		if _, err := svc.InstallPluginForAdmin(actor, v1Pkg, "proto-v1.yingce-plugin"); err != nil {
			t.Fatalf("install v1: %v", err)
		}
		if _, err := svc.AdminSetPluginPlatformAvailability(actor, pluginID, true); err != nil {
			t.Fatalf("enable v1: %v", err)
		}
		if _, err := svc.InstallPluginForAdmin(actor, v2Pkg, "proto-v2.yingce-plugin"); err != nil {
			t.Fatalf("install v2: %v", err)
		}
		var installedAtBeforeV3 int64
		for _, rec := range center.ExportSnapshot() {
			if rec.Metadata.ID == pluginID {
				installedAtBeforeV3 = rec.InstalledAt.UnixNano()
				if len(rec.History) != 1 || rec.History[0].Version != "1.0.0" {
					t.Fatalf("升级 v3 前应已有 History=[v1]: %+v", rec.History)
				}
			}
		}
		packageFilesBefore, err := os.ReadDir(filepath.Join(runtimeDir, "plugin-packages"))
		if err != nil {
			t.Fatal(err)
		}

		// 注入审计写入失败，触发 v3 升级阶段 3 回滚。
		injectAuditCreateFailure(t, svc.store, "test_fail_plugin_upgrade_audit")

		if _, err := svc.InstallPluginForAdmin(actor, v3Pkg, "proto-v3.yingce-plugin"); err == nil {
			t.Fatal("升级时 DB 事务失败应返回错误")
		}

		// 1) 运行时版本、状态、InstalledAt 与 History 必须 100% 保留 v2 + History[v1]，无 v3 残留。
		item, ok := runtimePluginByID(svc.Plugins(), pluginID)
		if !ok {
			t.Fatalf("升级失败后旧插件 %s 不得被误卸载", pluginID)
		}
		if item.Manifest.Version != "2.0.0" || item.Status != "enabled" {
			t.Fatalf("升级失败后应保留旧版本与启用状态: version=%s status=%s", item.Manifest.Version, item.Status)
		}
		for _, rec := range center.ExportSnapshot() {
			if rec.Metadata.ID != pluginID {
				continue
			}
			if len(rec.History) != 1 || rec.History[0].Version != "1.0.0" {
				t.Fatalf("单锁无损回滚必须完整保留旧版本 History=[v1]: %+v", rec.History)
			}
			if rec.InstalledAt.UnixNano() != installedAtBeforeV3 {
				t.Fatalf("单锁无损回滚必须保留原始 InstalledAt: before=%d after=%d", installedAtBeforeV3, rec.InstalledAt.UnixNano())
			}
		}
		adapter, ok := center.ProtocolRegistry().Resolve(providerID)
		if !ok || adapter.Metadata().Create != "POST /v2/chat" {
			t.Fatalf("协议注册表应仍指向 v2: ok=%v", ok)
		}
		releases := center.ProtocolRegistry().Releases(providerID)
		if len(releases) != 2 {
			t.Fatalf("发行版列表应精确保留 v2 + v1 且不得残留 v3: %+v", releases)
		}
		packageFilesAfter, err := os.ReadDir(filepath.Join(runtimeDir, "plugin-packages"))
		if err != nil {
			t.Fatal(err)
		}
		if len(packageFilesAfter) != len(packageFilesBefore) {
			t.Fatalf("升级失败不应遗留新版本包文件: before=%d after=%d", len(packageFilesBefore), len(packageFilesAfter))
		}
		// 2) 数据库平台状态保持 v2 启用状态。
		platformState, err := adminrepository.NewStore(svc.store).PluginPlatformState(pluginID)
		if err != nil || platformState == nil || !platformState.Available {
			t.Fatalf("DB 平台状态应保持旧版本启用状态: state=%+v err=%v", platformState, err)
		}
	})

	t.Run("旧包文件缺失时覆盖安装DB失败通过RestoreRecord恢复旧记录且绝不误卸载", func(t *testing.T) {
		svc, center, runtimeDir := newTestPluginsWithDir(t)
		const pluginID = "missing-old-pkg"
		v1Pkg := smsPluginPackageVersion(t, pluginID, "1.0.0")
		v2Pkg := smsPluginPackageVersion(t, pluginID, "2.0.0")

		if _, err := svc.InstallPluginForAdmin(actor, v1Pkg, "sms-v1.yingce-plugin"); err != nil {
			t.Fatalf("install v1: %v", err)
		}
		if _, err := svc.AdminSetPluginPlatformAvailability(actor, pluginID, true); err != nil {
			t.Fatalf("enable v1: %v", err)
		}
		// 删除旧包缓存文件，模拟旧包不可读场景。
		for _, rec := range center.ExportSnapshot() {
			if rec.Metadata.ID == pluginID && rec.PackagePath != "" {
				if err := os.Remove(filepath.Join(runtimeDir, "plugin-packages", filepath.Base(rec.PackagePath))); err != nil {
					t.Fatal(err)
				}
			}
		}

		injectAuditCreateFailure(t, svc.store, "test_fail_missing_old_pkg_audit")
		if _, err := svc.InstallPluginForAdmin(actor, v2Pkg, "sms-v2.yingce-plugin"); err == nil {
			t.Fatal("DB 失败应返回错误")
		}
		item, ok := runtimePluginByID(svc.Plugins(), pluginID)
		if !ok {
			t.Fatal("旧包缺失时回滚绝不能误卸载既有插件")
		}
		if item.Manifest.Version != "1.0.0" || item.Status != "enabled" {
			t.Fatalf("单锁 RestoreRecord 应直接无损恢复旧记录版本与启停态: version=%s status=%s", item.Manifest.Version, item.Status)
		}
	})
}

func TestUninstallPluginForAdminRestoresLosslesslyWhenDBTransactionFails(t *testing.T) {
	svc, center := newTestPlugins(t)
	actor := usersdto.Actor{ID: "a1", Role: "admin"}
	const pluginID = "uninstall-history-proto"

	// 安装 v1 -> 启用 -> 升级 v2（带 History=[v1]）
	if _, err := svc.InstallPluginForAdmin(actor, requestProtocolPluginPackage(t, pluginID, "1.0.0", "/v1/u"), "u1.yingce-plugin"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AdminSetPluginPlatformAvailability(actor, pluginID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.InstallPluginForAdmin(actor, requestProtocolPluginPackage(t, pluginID, "2.0.0", "/v2/u"), "u2.yingce-plugin"); err != nil {
		t.Fatal(err)
	}

	if err := svc.store.Migrator().DropTable(&adminmodel.UserPluginState{}); err != nil {
		t.Fatal(err)
	}
	if err := svc.UninstallPluginForAdmin(actor, pluginID); err == nil {
		t.Fatal("DB 失败应返回错误")
	}

	item, ok := runtimePluginByID(svc.Plugins(), pluginID)
	if !ok || item.Manifest.Version != "2.0.0" || item.Status != "enabled" {
		t.Fatalf("卸载 DB 失败后插件应无损复活为 v2 enabled: ok=%v version=%s status=%s", ok, item.Manifest.Version, item.Status)
	}
	for _, rec := range center.ExportSnapshot() {
		if rec.Metadata.ID == pluginID && (len(rec.History) != 1 || rec.History[0].Version != "1.0.0") {
			t.Fatalf("卸载回滚后应完整保留 History=[v1]: %+v", rec.History)
		}
	}
}

func TestAdminSetPluginPlatformAvailabilityRollsBackOnDBFailure(t *testing.T) {
	svc, _ := newTestPlugins(t)
	actor := usersdto.Actor{ID: "a1", Role: "admin"}
	const pluginID = "toggle-rollback-sms"

	if _, err := svc.InstallPluginForAdmin(actor, smsPluginPackage(t, pluginID), "sms.yingce-plugin"); err != nil {
		t.Fatal(err)
	}
	// 默认安装后为 disabled，注入审计失败后尝试启用，应完整回滚为 disabled。
	injectAuditCreateFailure(t, svc.store, "test_fail_toggle_audit")
	if _, err := svc.AdminSetPluginPlatformAvailability(actor, pluginID, true); err == nil {
		t.Fatal("DB 审计失败应返回错误")
	}
	item, ok := runtimePluginByID(svc.Plugins(), pluginID)
	if !ok || item.Status != "disabled" {
		t.Fatalf("切换可用性 DB 失败后运行时状态应回滚为 disabled: ok=%v status=%s", ok, item.Status)
	}
}

func TestPublishDeclarativeProtocolWritesAuditAndRollsBackOnDBFailure(t *testing.T) {
	svc, center, runtimeDir := newTestPluginsWithDir(t)
	actor := usersdto.Actor{ID: "a1", Role: "admin"}
	const id = "decl-publish-proto"

	// 发布 v1 成功并写审计与平台状态。
	v1, err := svc.PublishDeclarativeProtocolForAdmin(actor.ID, id, "", func(nextVersion string) ([]byte, error) {
		return declarativeProtocolPluginPackage(t, id, nextVersion, "/v1/decl"), nil
	})
	if err != nil {
		t.Fatalf("publish v1: %v", err)
	}
	if v1.ID != id || v1.Version != "1.0.0" {
		t.Fatalf("unexpected v1 publish result: %+v", v1)
	}
	if _, err := svc.AdminSetPluginPlatformAvailability(actor, id, true); err != nil {
		t.Fatalf("enable v1: %v", err)
	}

	// 发布 v2 成功（形成 History=[v1] 且保持 enabled）。
	v2, err := svc.PublishDeclarativeProtocolForAdmin(actor.ID, id, v1.SHA256, func(nextVersion string) ([]byte, error) {
		return declarativeProtocolPluginPackage(t, id, nextVersion, "/v2/decl"), nil
	})
	if err != nil {
		t.Fatalf("publish v2: %v", err)
	}
	if v2.Version != "2.0.0" || v2.Status != "enabled" {
		t.Fatalf("unexpected v2 publish result: %+v", v2)
	}

	// 验证 RequestProtocolRecords 投影出 v2 及历史 [v1]。
	records := svc.RequestProtocolRecords()
	foundRecord := false
	for _, rec := range records {
		if rec.SHA256 == v2.SHA256 {
			foundRecord = true
			if !rec.Editable || len(rec.History) != 1 || rec.History[0].Version != "1.0.0" {
				t.Fatalf("RequestProtocolRecords 投影异常: editable=%v history=%+v", rec.Editable, rec.History)
			}
		}
	}
	if !foundRecord {
		t.Fatal("RequestProtocolRecords 未返回已发布的声明式协议")
	}

	// 验证两次成功发布均写入 admin_audit_events。
	var auditCount int64
	if err := svc.store.Model(&audit.AdminAuditEvent{}).
		Where("action = ? AND target_id = ?", "plugin.protocol.publish", id).
		Count(&auditCount).Error; err != nil || auditCount != 2 {
		t.Fatalf("publish audit count=%d err=%v, want 2", auditCount, err)
	}

	pkgFilesBeforeV3, err := os.ReadDir(filepath.Join(runtimeDir, "plugin-packages"))
	if err != nil {
		t.Fatal(err)
	}

	// 注入 DB 审计写入失败，发布 v3 必须自动无损回滚到 v2 + History[v1] + enabled，且不留 v3 孤儿包。
	injectAuditCreateFailure(t, svc.store, "test_fail_publish_decl_audit")
	if _, err := svc.PublishDeclarativeProtocolForAdmin(actor.ID, id, v2.SHA256, func(nextVersion string) ([]byte, error) {
		return declarativeProtocolPluginPackage(t, id, nextVersion, "/v3/decl"), nil
	}); err == nil {
		t.Fatal("发布声明式协议 DB 失败应返回错误")
	}

	item, ok := runtimePluginByID(svc.Plugins(), id)
	if !ok || item.Manifest.Version != "2.0.0" || item.Status != "enabled" {
		t.Fatalf("声明式协议发布失败回滚后应恢复 v2 enabled: ok=%v version=%s status=%s", ok, item.Manifest.Version, item.Status)
	}
	for _, rec := range center.ExportSnapshot() {
		if rec.Metadata.ID == id && (len(rec.History) != 1 || rec.History[0].Version != "1.0.0") {
			t.Fatalf("声明式协议发布回滚后必须完整保留 History=[v1]: %+v", rec.History)
		}
	}
	adapter, ok := center.ProtocolRegistry().Resolve(id)
	if !ok || adapter.Metadata().Create != "POST /v2/decl" {
		t.Fatalf("协议注册表应恢复指向 v2: ok=%v", ok)
	}
	pkgFilesAfterV3, err := os.ReadDir(filepath.Join(runtimeDir, "plugin-packages"))
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgFilesAfterV3) != len(pkgFilesBeforeV3) {
		t.Fatalf("声明式协议发布回滚后不得遗留 v3 孤儿包: before=%d after=%d", len(pkgFilesBeforeV3), len(pkgFilesAfterV3))
	}
	var auditCountAfter int64
	if err := svc.store.Model(&audit.AdminAuditEvent{}).
		Where("action = ? AND target_id = ?", "plugin.protocol.publish", id).
		Count(&auditCountAfter).Error; err != nil || auditCountAfter != 2 {
		t.Fatalf("回滚失败不应写入额外审计: count=%d err=%v", auditCountAfter, err)
	}
}

func TestInstallAndUninstallWriteAudit(t *testing.T) {
	svc, _ := newTestPlugins(t)
	actor := usersdto.Actor{ID: "a1", Role: "admin"}
	if _, err := svc.InstallPluginForAdmin(actor, smsPluginPackage(t, "p13-sms"), "p.yingce-plugin"); err != nil {
		t.Fatal(err)
	}
	if err := svc.UninstallPluginForAdmin(actor, "p13-sms"); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := svc.store.Model(&audit.AdminAuditEvent{}).Where("action IN ?", []string{"plugin.install", "plugin.uninstall"}).Count(&count).Error; err != nil || count != 2 {
		t.Fatalf("audit count=%d err=%v", count, err)
	}
}

func TestPluginStatesForUserUsesBatchQueriesAndUnknownIsNotFound(t *testing.T) {
	svc, _ := newTestPlugins(t)
	states, err := svc.PluginStatesForUser(usersdto.Actor{ID: "u1", Role: "user"})
	if err != nil || len(states) == 0 {
		t.Fatalf("states=%d err=%v", len(states), err)
	}
	if _, err := svc.AdminSetPluginPlatformAvailability(usersdto.Actor{ID: "a1", Role: "admin"}, "no-such-plugin", true); err == nil {
		t.Fatal("未知插件应报错")
	} else if appErr, ok := err.(*kernel.AppError); !ok || appErr.Status != kernel.CodeNotFound {
		t.Fatalf("未知插件应为 NotFound AppError: %#v", err)
	}
}

func TestRunningHubWorkflowColdStartAlignmentWithoutPluginCenter(t *testing.T) {
	db := testdb.OpenTestDB(t)
	dir := t.TempDir()
	center, err := pluginruntime.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	lifecycle := payment.NewLifecycle(func(string, string) (int64, error) { return 0, nil })
	// 模拟默认冷启动设置：PluginCenterEnabled == false，普通用户无法自行进入插件中心切换开关。
	svc := NewPlugins(db, center, lifecycle, func(*gorm.DB, string) (bool, error) {
		return false, nil
	})
	const pluginID = "runninghub-workflow-provider"
	userActor := usersdto.Actor{ID: "u-cold", Role: "user"}
	adminActor := usersdto.Actor{ID: "admin-1", Role: "admin"}

	// 1. 空库冷启动下，内置 RunningHub 插件运行时状态、管理端工作流开放状态与普通用户生效状态必须完全一致。
	runtimeItem, ok := runtimePluginByID(svc.Plugins(), pluginID)
	if !ok || runtimeItem.Status != "enabled" {
		t.Fatalf("冷启动内置 RunningHub 运行时状态应为 enabled: ok=%v status=%q", ok, runtimeItem.Status)
	}
	if got := svc.WorkflowPluginStatuses(db)[pluginID]; got != "enabled" {
		t.Fatalf("管理端 WorkflowPluginStatuses=%q want enabled", got)
	}
	userStates, err := svc.PluginStatesForUser(userActor)
	if err != nil {
		t.Fatalf("PluginStatesForUser: %v", err)
	}
	rhState, exists := userStates[pluginID]
	if !exists || !rhState.PlatformAvailable || !rhState.UserEnabled || !rhState.EffectiveEnabled {
		t.Fatalf("冷启动下普通用户 RunningHub 状态应默认生效而非 403 死锁: %+v", rhState)
	}
	if err := svc.RequirePluginForUser(userActor.ID, pluginID); err != nil {
		t.Fatalf("冷启动下普通用户执行 RunningHub 工作流不应 403: %v", err)
	}

	// 2. 管理员显式停用后，管理端与普通用户必须同步不可用。
	if _, err := svc.AdminSetPluginPlatformAvailability(adminActor, pluginID, false); err != nil {
		t.Fatalf("AdminSetPluginPlatformAvailability(false): %v", err)
	}
	if got := svc.WorkflowPluginStatuses(db)[pluginID]; got != "disabled" {
		t.Fatalf("管理员停用后 WorkflowPluginStatuses=%q want disabled", got)
	}
	if err := svc.RequirePluginForUser(userActor.ID, pluginID); err == nil {
		t.Fatal("管理员停用 RunningHub 后普通用户应被拒绝")
	}

	// 3. 管理员重新开放后恢复生效；若用户显式关闭个人开关，则尊重用户关闭态。
	if _, err := svc.AdminSetPluginPlatformAvailability(adminActor, pluginID, true); err != nil {
		t.Fatalf("AdminSetPluginPlatformAvailability(true): %v", err)
	}
	if err := svc.RequirePluginForUser(userActor.ID, pluginID); err != nil {
		t.Fatalf("管理员重新启用后普通用户应恢复可用: %v", err)
	}
	if _, err := svc.SetUserPluginEnabled(userActor, pluginID, false); err != nil {
		t.Fatalf("SetUserPluginEnabled(false): %v", err)
	}
	if err := svc.RequirePluginForUser(userActor.ID, pluginID); err == nil {
		t.Fatal("用户显式关闭 RunningHub 后应被拒绝")
	}

	// 4. 即便历史运行目录快照中 runtime 状态曾为 disabled，但平台状态为开放且用户未配置时，仍不产生 403 死锁。
	staleItems := []AdminPluginListItem{
		{PluginView: pluginruntime.PluginView{
			Manifest: runtimeItem.Manifest,
			Source:   "official",
			Status:   "disabled",
		}},
	}
	staleState, err := buildPluginState(usersdto.Actor{ID: "u-stale", Role: "user"}, pluginID, staleItems, nil, nil)
	if err != nil {
		t.Fatalf("buildPluginState(stale): %v", err)
	}
	if !staleState.PlatformAvailable || !staleState.UserEnabled || !staleState.EffectiveEnabled {
		t.Fatalf("平台开放且用户未配置时应与平台开放对齐避免死锁: %+v", staleState)
	}
}

func TestPluginProviderCatalogProjectsVideoDrafts(t *testing.T) {
	svc, _ := newTestPlugins(t)
	actor := usersdto.Actor{ID: "admin-draft", Role: "admin"}
	const pluginID = "video-draft-catalog-test"
	const providerID = "video-draft-catalog-provider"
	manifest := `{
		"apiVersion": "yingce.plugin/v2",
		"id": "` + pluginID + `",
		"version": "1.0.0",
		"name": "视频样片目录测试",
		"author": "test",
		"contributes": {
			"providers": [{
				"id": "` + providerID + `",
				"label": "视频样片测试协议",
				"capabilities": ["video"],
				"scopes": ["admin.system-channel", "canvas"],
				"videoDrafts": {
					"demo-seedance": {
						"resolution": "480p",
						"finalResolutions": ["720p", "1080p"],
						"referenceOnly": true
					}
				},
				"create": {"method": "POST", "path": "/v1/videos"},
				"response": {"taskIdPaths": ["id"]}
			}]
		}
	}`
	if _, err := svc.InstallPluginForAdmin(actor, zipManifest(t, manifest), "video-draft.yingce-plugin"); err != nil {
		t.Fatalf("install video draft plugin: %v", err)
	}
	if _, err := svc.AdminSetPluginPlatformAvailability(actor, pluginID, true); err != nil {
		t.Fatalf("enable video draft plugin: %v", err)
	}

	adminItems := svc.PluginProviderCatalog("admin.system-channel", "video", true)
	foundAdmin := false
	for _, item := range adminItems {
		if item.ID != providerID {
			continue
		}
		foundAdmin = true
		capTop, okTop := item.VideoDrafts["demo-seedance"]
		if !okTop || capTop.Resolution != "480p" || len(capTop.FinalResolutions) != 2 || !capTop.ReferenceOnly {
			t.Fatalf("admin catalog item.VideoDrafts = %#v", item.VideoDrafts)
		}
		if len(item.Releases) == 0 {
			t.Fatalf("admin catalog expected releases for %s", providerID)
		}
		capRel, okRel := item.Releases[0].VideoDrafts["demo-seedance"]
		if !okRel || capRel.Resolution != "480p" || len(capRel.FinalResolutions) != 2 || !capRel.ReferenceOnly {
			t.Fatalf("admin catalog release.VideoDrafts = %#v", item.Releases[0].VideoDrafts)
		}
	}
	if !foundAdmin {
		t.Fatalf("provider %s not found in admin catalog", providerID)
	}

	canvasItems := svc.PluginProviderCatalog("canvas", "video", false)
	foundCanvas := false
	for _, item := range canvasItems {
		if item.ID != providerID {
			continue
		}
		foundCanvas = true
		capCanvas, okCanvas := item.VideoDrafts["demo-seedance"]
		if !okCanvas || capCanvas.Resolution != "480p" || !capCanvas.ReferenceOnly {
			t.Fatalf("canvas catalog item.VideoDrafts = %#v", item.VideoDrafts)
		}
	}
	if !foundCanvas {
		t.Fatalf("provider %s not found in canvas catalog", providerID)
	}
}
