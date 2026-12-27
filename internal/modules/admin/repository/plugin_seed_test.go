package repository

import (
	"mfncanvas/internal/testutil/testdb"
	"os"
	"path/filepath"
	"testing"
	"time"

	admindto "mfncanvas/internal/modules/admin/dto"
	"mfncanvas/internal/platform/config"
)

func writeSeedPluginManifest(t *testing.T, root, dirName, id string, enabled bool) {
	t.Helper()
	pluginDir := filepath.Join(root, dirName)
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatalf("mkdir plugin dir: %v", err)
	}
	enabledText := "false"
	if enabled {
		enabledText = "true"
	}
	raw := `{"id":"` + id + `","enabled":` + enabledText + `}`
	if err := os.WriteFile(filepath.Join(pluginDir, "manifest.json"), []byte(raw), 0o644); err != nil {
		t.Fatalf("write manifest.json: %v", err)
	}
}

func TestSeedBundledPluginPlatformStatesDoesNotReviveAdminDisabledPlugin(t *testing.T) {
	db := testdb.OpenTestDB(t)
	pluginRoot := t.TempDir()
	writeSeedPluginManifest(t, pluginRoot, "official-alpha", "official-seed-alpha", true)

	origOfficialDir := config.Cfg.CanvasOfficialPluginDir
	origPaymentDir := config.Cfg.PaymentPluginPackagesDir
	config.Cfg.CanvasOfficialPluginDir = pluginRoot
	config.Cfg.PaymentPluginPackagesDir = ""
	t.Cleanup(func() {
		config.Cfg.CanvasOfficialPluginDir = origOfficialDir
		config.Cfg.PaymentPluginPackagesDir = origPaymentDir
	})

	// 1. 首次冷启动播种：写入 available = true, updated_by = "system"。
	if err := SeedBundledPluginPlatformStates(db); err != nil {
		t.Fatalf("first SeedBundledPluginPlatformStates: %v", err)
	}
	store := NewStore(db)
	state, err := store.PluginPlatformState("official-seed-alpha")
	if err != nil || state == nil {
		t.Fatalf("state after first seed: state=%+v err=%v", state, err)
	}
	if !state.Available || state.UpdatedBy != "system" {
		t.Fatalf("want available=true updatedBy=system, got %+v", state)
	}

	// 2. 管理员手动停用该官方插件。
	now := time.Now().UTC()
	if err := store.SavePluginPlatformState(&admindto.PluginPlatformState{
		PluginID:  "official-seed-alpha",
		Available: false,
		UpdatedBy: "admin-1",
		CreatedAt: now,
		UpdatedAt: now,
	}); err != nil {
		t.Fatalf("admin disable plugin: %v", err)
	}

	// 3. 新增第二个官方插件并模拟服务重启再次播种：已停用插件必须保持停用，新插件应正常播种。
	writeSeedPluginManifest(t, pluginRoot, "official-beta", "official-seed-beta", true)
	if err := SeedBundledPluginPlatformStates(db); err != nil {
		t.Fatalf("second SeedBundledPluginPlatformStates: %v", err)
	}

	alphaAfterRestart, err := store.PluginPlatformState("official-seed-alpha")
	if err != nil || alphaAfterRestart == nil {
		t.Fatalf("alpha after restart: state=%+v err=%v", alphaAfterRestart, err)
	}
	if alphaAfterRestart.Available || alphaAfterRestart.UpdatedBy != "admin-1" {
		t.Fatalf("服务重启不得复活管理员停用的官方插件: got %+v", alphaAfterRestart)
	}

	betaAfterRestart, err := store.PluginPlatformState("official-seed-beta")
	if err != nil || betaAfterRestart == nil {
		t.Fatalf("beta after restart: state=%+v err=%v", betaAfterRestart, err)
	}
	if !betaAfterRestart.Available || betaAfterRestart.UpdatedBy != "system" {
		t.Fatalf("新官方插件首次播种应设为可用: got %+v", betaAfterRestart)
	}
}
