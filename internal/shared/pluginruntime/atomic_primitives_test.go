package pluginruntime

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"testing"
	"time"

	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/protocol"
	paymentsdk "mfncanvas/payment-sdk"
)

func mustInstallTwoPhase(t *testing.T, center *Center, data []byte, fileName string) PluginView {
	t.Helper()
	plan, _, err := center.StageInstall(data, fileName)
	if err != nil {
		t.Fatalf("StageInstall(%s): %v", fileName, err)
	}
	if !plan.Changed() {
		return plan.NoopView()
	}
	view, _, err := center.CommitPlan(plan)
	if err != nil {
		center.DiscardStaged(plan)
		t.Fatalf("CommitPlan(%s): %v", fileName, err)
	}
	center.CleanupCommittedPlan(plan)
	return view
}

func mustSetEnabledTwoPhase(t *testing.T, center *Center, id string, enabled bool) PluginView {
	t.Helper()
	plan, _, err := center.StageSetEnabled(id, enabled)
	if err != nil {
		t.Fatalf("StageSetEnabled(%s, %v): %v", id, enabled, err)
	}
	if !plan.Changed() {
		return plan.NoopView()
	}
	view, _, err := center.CommitPlan(plan)
	if err != nil {
		t.Fatalf("CommitPlan(enable %s): %v", id, err)
	}
	return view
}

func buildTestZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	for name, content := range files {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func testProtocolPackage(t *testing.T, id, version, path string) []byte {
	t.Helper()
	manifest := `{"apiVersion":"yingce.plugin/v2","id":"` + id + `","version":"` + version + `","name":"测试协议","author":"tester","contributes":{"providers":[{"id":"` + id + `","label":"测试文本","capabilities":["text"],"scopes":["admin.system-channel"],"create":{"method":"POST","path":"` + path + `"},"response":{}}]}}`
	return buildTestZip(t, map[string]string{"manifest.json": manifest})
}

func testPaymentPackage(t *testing.T, id, providerID, backend string) []byte {
	t.Helper()
	manifest := `{
		"apiVersion":"yingce.plugin/v1",
		"id":"` + id + `",
		"version":"1.0.0",
		"name":"测试支付",
		"author":"tester",
		"runtime":{"backend":"` + backend + `","backendEntry":"backend/provider"},
		"configuration":{"fields":[
			{"name":"siteOrigin","type":"url","label":"服务器公网地址","required":true,"description":"回调公网域名"},
			{"name":"apiKey","type":"password","label":"商户密钥","required":true,"secret":true},
			{"name":"sandbox","type":"bool","label":"沙箱模式","required":false,"default":false}
		]},
		"contributes":{"paymentProviders":[{"id":"` + providerID + `","label":"测试支付渠道","icon":"brand:test","checkoutMode":"qr_code","expiryPolicy":{"defaultMinutes":30,"minMinutes":5,"maxMinutes":1440}}]}
	}`
	return buildTestZip(t, map[string]string{
		"manifest.json":    manifest,
		"backend/provider": "#!/bin/sh\nexit 0\n",
	})
}

type stubPaymentProvider struct {
	desc paymentsdk.Descriptor
}

func (p stubPaymentProvider) Descriptor() paymentsdk.Descriptor { return p.desc }
func (p stubPaymentProvider) ValidateConfig(paymentsdk.Config) error {
	return nil
}
func (p stubPaymentProvider) CreateOrder(context.Context, paymentsdk.Config, paymentsdk.CreateRequest) (paymentsdk.Checkout, error) {
	return paymentsdk.Checkout{}, nil
}
func (p stubPaymentProvider) QueryOrder(context.Context, paymentsdk.Config, paymentsdk.QueryRequest) (paymentsdk.Result, error) {
	return paymentsdk.Result{}, nil
}
func (p stubPaymentProvider) CloseOrder(context.Context, paymentsdk.Config, paymentsdk.CloseRequest) (paymentsdk.Result, error) {
	return paymentsdk.Result{}, nil
}
func (p stubPaymentProvider) VerifyNotification(context.Context, paymentsdk.Config, http.Header, []byte) (paymentsdk.Notification, error) {
	return paymentsdk.Notification{}, nil
}
func (p stubPaymentProvider) DownloadTradeBill(context.Context, paymentsdk.Config, time.Time) ([]paymentsdk.BillRecord, error) {
	return nil, nil
}

type stubPaymentRegistry struct {
	providers map[string]paymentsdk.Provider
}

func (r *stubPaymentRegistry) Get(id string) (paymentsdk.Provider, bool) {
	p, ok := r.providers[id]
	return p, ok
}

func (r *stubPaymentRegistry) Descriptors() []paymentsdk.Descriptor {
	out := make([]paymentsdk.Descriptor, 0, len(r.providers))
	for _, p := range r.providers {
		out = append(out, p.Descriptor())
	}
	return out
}

func (r *stubPaymentRegistry) Providers() []paymentsdk.Provider {
	out := make([]paymentsdk.Provider, 0, len(r.providers))
	for _, p := range r.providers {
		out = append(out, p)
	}
	return out
}

func TestStageInstallDoesNotMutateRegistryOrMemory(t *testing.T) {
	dir := t.TempDir()
	center, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	entriesBefore, revBefore, err := center.store.ListEntries(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	pkgFilesBefore, err := os.ReadDir(center.packageDir)
	if err != nil {
		t.Fatal(err)
	}

	const pluginID = "stage-only-proto"
	pkgV1 := testProtocolPackage(t, pluginID, "1.0.0", "/v1/stage")
	plan, prev, err := center.StageInstall(pkgV1, "stage-v1.yingce-plugin")
	if err != nil {
		t.Fatalf("StageInstall: %v", err)
	}
	if prev.Existed() || !plan.Changed() || plan.PluginID() != pluginID {
		t.Fatalf("unexpected staged plan: existed=%v changed=%v id=%s", prev.Existed(), plan.Changed(), plan.PluginID())
	}

	// StageInstall 绝不能修改持久化注册表或内存快照 c.snap。
	entriesAfterStage, revAfterStage, err := center.store.ListEntries(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if revBefore != revAfterStage || len(entriesBefore) != len(entriesAfterStage) {
		t.Fatalf("StageInstall 不得修改注册表: rev %d->%d entries %d->%d", revBefore, revAfterStage, len(entriesBefore), len(entriesAfterStage))
	}
	for _, item := range center.List() {
		if item.Manifest.ID == pluginID {
			t.Fatal("StageInstall 不得污染内存快照 c.snap")
		}
	}
	if _, ok := center.ProtocolRegistry().Resolve(pluginID); ok {
		t.Fatal("StageInstall 不得污染协议注册表")
	}

	// DiscardStaged 应清理未提交的暂存内容寻址包文件。
	center.DiscardStaged(plan)
	pkgFilesAfterDiscard, err := os.ReadDir(center.packageDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgFilesAfterDiscard) != len(pkgFilesBefore) {
		t.Fatalf("DiscardStaged 后不应遗留孤儿包: before=%d after=%d", len(pkgFilesBefore), len(pkgFilesAfterDiscard))
	}
}

func TestCommitPlanAtomicAndReloadFailureAutoReverts(t *testing.T) {
	dir := t.TempDir()
	const pluginID = "reload-fail-proto"
	failReload := false
	center, err := New(dir, WithPaymentRegistryBuilder(func(string, []PaymentPluginSpec) (PaymentBuildResult, error) {
		if failReload {
			return PaymentBuildResult{}, errors.New("injected reload failure")
		}
		return PaymentBuildResult{
			Registry: &stubPaymentRegistry{providers: map[string]paymentsdk.Provider{}},
			Invalid:  map[string]string{},
			Digests:  map[string]string{},
		}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}

	// 先正常两阶段安装 v1 并启用。
	pkgV1 := testProtocolPackage(t, pluginID, "1.0.0", "/v1/atomic")
	planV1, _, err := center.StageInstall(pkgV1, "atomic-v1.yingce-plugin")
	if err != nil {
		t.Fatal(err)
	}
	viewV1, _, err := center.CommitPlan(planV1)
	if err != nil {
		t.Fatal(err)
	}
	if viewV1.Manifest.Version != "1.0.0" {
		t.Fatalf("expected v1.0.0, got %s", viewV1.Manifest.Version)
	}
	mustSetEnabledTwoPhase(t, center, pluginID, true)

	entriesBeforeV2, _, err := center.store.ListEntries(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	pkgFilesBeforeV2, err := os.ReadDir(center.packageDir)
	if err != nil {
		t.Fatal(err)
	}

	// Stage v2，随后注入 reloadLocked 失败并调用 CommitPlan。
	pkgV2 := testProtocolPackage(t, pluginID, "2.0.0", "/v2/atomic")
	planV2, _, err := center.StageInstall(pkgV2, "atomic-v2.yingce-plugin")
	if err != nil {
		t.Fatal(err)
	}
	failReload = true
	if _, _, err := center.CommitPlan(planV2); err == nil {
		t.Fatal("reloadLocked 失败时 CommitPlan 必须返回错误")
	}
	failReload = false

	// 注册表自动回写为旧版本，内存快照与协议注册表保持 v1，孤儿 v2 包自动清理。
	entriesAfterFail, _, err := center.store.ListEntries(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(entriesBeforeV2) != len(entriesAfterFail) || entriesBeforeV2[0].PackageSHA256 != entriesAfterFail[0].PackageSHA256 || entriesBeforeV2[0].ManifestJSON != entriesAfterFail[0].ManifestJSON {
		t.Fatalf("reloadLocked 失败后注册表未自动回写: before=%+v after=%+v", entriesBeforeV2, entriesAfterFail)
	}
	adapter, ok := center.ProtocolRegistry().Resolve(pluginID)
	if !ok || adapter.Metadata().Create != "POST /v1/atomic" {
		t.Fatalf("reloadLocked 失败后协议注册表应保持 v1: ok=%v", ok)
	}
	pkgFilesAfterFail, err := os.ReadDir(center.packageDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgFilesAfterFail) != len(pkgFilesBeforeV2) {
		t.Fatalf("reloadLocked 失败后应清理孤儿包: before=%d after=%d", len(pkgFilesBeforeV2), len(pkgFilesAfterFail))
	}

	// 并发乐观校验：两个并发 StagePlan，先提交者成功，后提交者收到 409 Conflict。
	planA, _, err := center.StageInstall(pkgV2, "atomic-v2a.yingce-plugin")
	if err != nil {
		t.Fatal(err)
	}
	pkgV3 := testProtocolPackage(t, pluginID, "3.0.0", "/v3/atomic")
	planB, _, err := center.StageInstall(pkgV3, "atomic-v3.yingce-plugin")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := center.CommitPlan(planA); err != nil {
		t.Fatalf("commit planA: %v", err)
	}
	_, _, err = center.CommitPlan(planB)
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != kernel.CodeConflict {
		t.Fatalf("过期 StagedMutation 提交必须返回 409 Conflict: %v", err)
	}
}

func TestRestoreRecordPreservesHistoryEnabledAndMetadataLosslessly(t *testing.T) {
	dir := t.TempDir()
	center, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	const pluginID = "restore-history-proto"
	pkgV1 := testProtocolPackage(t, pluginID, "1.0.0", "/v1/run")
	pkgV2 := testProtocolPackage(t, pluginID, "2.0.0", "/v2/run")
	pkgV3 := testProtocolPackage(t, pluginID, "3.0.0", "/v3/run")

	mustInstallTwoPhase(t, center, pkgV1, "v1.yingce-plugin")
	mustSetEnabledTwoPhase(t, center, pluginID, true)
	mustInstallTwoPhase(t, center, pkgV2, "v2.yingce-plugin")

	// 记录 v2（含 History=[v1]、Enabled=true、InstalledAt）作为期望基线。
	storedBeforeV3, err := center.readRegistry()
	if err != nil {
		t.Fatal(err)
	}
	recBeforeV3, _, found := findRegistryRecord(storedBeforeV3, pluginID)
	if !found || len(recBeforeV3.History) != 1 || recBeforeV3.History[0].Version != "1.0.0" {
		t.Fatalf("基线应包含 1 条 v1 历史记录: found=%v rec=%+v", found, recBeforeV3)
	}
	pkgFilesBeforeV3, err := os.ReadDir(center.packageDir)
	if err != nil {
		t.Fatal(err)
	}

	// 升级到 v3 后调用单锁 RestoreRecord 无损回滚到 v2。
	planV3, _, err := center.StageInstall(pkgV3, "v3.yingce-plugin")
	if err != nil {
		t.Fatal(err)
	}
	viewV3, prevV2, err := center.CommitPlan(planV3)
	if err != nil {
		t.Fatal(err)
	}
	if viewV3.Manifest.Version != "3.0.0" {
		t.Fatalf("expected v3.0.0, got %s", viewV3.Manifest.Version)
	}
	if err := center.RestoreRecord(pluginID, prevV2); err != nil {
		t.Fatalf("RestoreRecord after upgrade: %v", err)
	}

	storedAfterRestore, err := center.readRegistry()
	if err != nil {
		t.Fatal(err)
	}
	recAfterRestore, _, found := findRegistryRecord(storedAfterRestore, pluginID)
	if !found {
		t.Fatal("RestoreRecord 后记录丢失")
	}
	if recAfterRestore.Revision <= recBeforeV3.Revision {
		t.Fatalf("RestoreRecord 后单调 revision 必须推进以通知集群: before=%d after=%d", recBeforeV3.Revision, recAfterRestore.Revision)
	}
	recAfterCompare := recAfterRestore
	recAfterCompare.Revision = recBeforeV3.Revision
	if !sameRecordSnapshot(snapshotFromRegistryRecord(recBeforeV3, true), snapshotFromRegistryRecord(recAfterCompare, true)) {
		t.Fatalf("RestoreRecord 未 100%% 无损恢复元数据:\nbefore=%+v\nafter=%+v", recBeforeV3, recAfterRestore)
	}
	adapter, ok := center.ProtocolRegistry().Resolve(pluginID)
	if !ok || adapter.Metadata().Create != "POST /v2/run" {
		t.Fatalf("协议注册表应回到 v2: ok=%v", ok)
	}
	releases := center.ProtocolRegistry().Releases(pluginID)
	if len(releases) != 2 {
		t.Fatalf("回滚后应完整保留 v2 + v1 两个发行版: %+v", releases)
	}
	pkgFilesAfterRestore, err := os.ReadDir(center.packageDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgFilesAfterRestore) != len(pkgFilesBeforeV3) {
		t.Fatalf("RestoreRecord 应清理回滚掉的 v3 孤儿包: before=%d after=%d", len(pkgFilesBeforeV3), len(pkgFilesAfterRestore))
	}

	// 验证卸载（Withdrawn=true）后 RestoreRecord 也能 100% 复活含 History 与 Enabled 的记录。
	uninstallPlan, _, err := center.StageUninstall(pluginID)
	if err != nil {
		t.Fatal(err)
	}
	_, prevBeforeUninstall, err := center.CommitPlan(uninstallPlan)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range center.List() {
		if item.Manifest.ID == pluginID {
			t.Fatal("卸载提交后插件不应出现在活跃列表")
		}
	}
	if err := center.RestoreRecord(pluginID, prevBeforeUninstall); err != nil {
		t.Fatalf("RestoreRecord after uninstall: %v", err)
	}
	storedAfterRevive, err := center.readRegistry()
	if err != nil {
		t.Fatal(err)
	}
	recAfterRevive, _, found := findRegistryRecord(storedAfterRevive, pluginID)
	if !found || recAfterRevive.Withdrawn || len(recAfterRevive.History) != 1 || recAfterRevive.History[0].Version != "1.0.0" {
		t.Fatalf("卸载回滚后应完整复活 Withdrawn=false 与 History=[v1]: found=%v rec=%+v", found, recAfterRevive)
	}
	var revivedManifest protocol.Manifest
	if err := json.Unmarshal(recAfterRevive.Raw, &revivedManifest); err != nil || !revivedManifest.Metadata.Enabled {
		t.Fatalf("卸载回滚后应保持 Enabled=true: err=%v enabled=%v", err, revivedManifest.Metadata.Enabled)
	}

	// 验证首次新装回滚（previous.Existed() == false）删除记录并清理孤儿包。
	const freshID = "fresh-rollback-proto"
	freshPlan, _, err := center.StageInstall(testProtocolPackage(t, freshID, "1.0.0", "/v1/fresh"), "fresh.yingce-plugin")
	if err != nil {
		t.Fatal(err)
	}
	_, prevFresh, err := center.CommitPlan(freshPlan)
	if err != nil {
		t.Fatal(err)
	}
	if prevFresh.Existed() {
		t.Fatal("首次新装 previous.Existed() 应为 false")
	}
	if err := center.RestoreRecord(freshID, prevFresh); err != nil {
		t.Fatal(err)
	}
	storedAfterFresh, err := center.readRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, exists := findRegistryRecord(storedAfterFresh, freshID); exists {
		t.Fatal("首次新装回滚后记录必须从注册表删除")
	}
	pkgFilesAfterFresh, err := os.ReadDir(center.packageDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgFilesAfterFresh) != len(pkgFilesBeforeV3) {
		t.Fatalf("首次新装回滚后孤儿包必须被清理: before=%d after=%d", len(pkgFilesBeforeV3), len(pkgFilesAfterFresh))
	}
}

func TestStageInstallRejectsWasmPaymentBackend(t *testing.T) {
	center, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	wasmPkg := testPaymentPackage(t, "custom-wasm-pay", "custom-wasm", "wasm")
	_, _, err = center.StageInstall(wasmPkg, "wasm-pay.yingce-plugin")
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != kernel.CodeInvalidArgument {
		t.Fatalf("wasm 支付插件必须被拒绝（400）: %v", err)
	}
	if isPaymentManifest(protocol.Manifest{
		Runtime:     protocol.ManifestRuntime{Backend: "wasm"},
		Contributes: protocol.ManifestContributions{PaymentProviders: []protocol.ManifestPaymentProvider{{ID: "p"}}},
	}) {
		t.Fatal("isPaymentManifest 不得放行 wasm 死枚举")
	}
}

func TestPaymentRegistryPopulatesDescriptorConfigFieldsFromManifest(t *testing.T) {
	prevDevBuild := config.Cfg.PaymentPluginDevBuild
	config.Cfg.PaymentPluginDevBuild = true
	t.Cleanup(func() { config.Cfg.PaymentPluginDevBuild = prevDevBuild })

	dir := t.TempDir()
	const pluginID = "manifest-fields-pay"
	const providerID = "manifest-pay-provider"

	center, err := New(dir, WithPaymentRegistryBuilder(func(_ string, specs []PaymentPluginSpec) (PaymentBuildResult, error) {
		providers := map[string]paymentsdk.Provider{}
		for _, spec := range specs {
			if !spec.Enabled || len(spec.Manifest.Contributes.PaymentProviders) == 0 {
				continue
			}
			for _, contrib := range spec.Manifest.Contributes.PaymentProviders {
				// 故意返回不含 ConfigFields 的基础 Descriptor，验证 pluginruntime 自动从 manifest.Configuration.Fields 透出。
				providers[contrib.ID] = stubPaymentProvider{desc: paymentsdk.Descriptor{
					ID:            contrib.ID,
					PluginID:      spec.Manifest.Metadata.ID,
					PluginVersion: spec.Manifest.Metadata.Version,
					Name:          contrib.Label,
					Icon:          contrib.Icon,
					CheckoutMode:  contrib.CheckoutMode,
				}}
			}
		}
		return PaymentBuildResult{
			Registry: &stubPaymentRegistry{providers: providers},
			Invalid:  map[string]string{},
			Digests:  map[string]string{},
		}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}

	payPkg := testPaymentPackage(t, pluginID, providerID, "rpc")
	mustInstallTwoPhase(t, center, payPkg, "pay.yingce-plugin")
	mustSetEnabledTwoPhase(t, center, pluginID, true)

	reg := center.PaymentRegistry()
	if reg == nil {
		t.Fatal("PaymentRegistry 不应为 nil")
	}
	provider, ok := reg.Get(providerID)
	if !ok {
		t.Fatalf("支付 Provider %s 未加载", providerID)
	}
	assertFields := func(fields []paymentsdk.ConfigField) {
		t.Helper()
		if len(fields) != 3 {
			t.Fatalf("期望透出 3 个 ConfigFields，实际 %+v", fields)
		}
		if fields[0].Name != "siteOrigin" || fields[0].Type != "url" || !fields[0].Required || fields[0].Description != "回调公网域名" {
			t.Fatalf("siteOrigin 字段映射异常: %+v", fields[0])
		}
		if fields[1].Name != "apiKey" || !fields[1].Secret || !fields[1].Required {
			t.Fatalf("apiKey 字段映射异常: %+v", fields[1])
		}
		if fields[2].Name != "sandbox" || fields[2].Type != "bool" || fields[2].Default != "false" {
			t.Fatalf("sandbox 字段映射异常: %+v", fields[2])
		}
	}

	descFromGet := provider.Descriptor()
	assertFields(descFromGet.ConfigFields)
	// 验证深拷贝隔离：修改返回切片不得影响后续读取。
	descFromGet.ConfigFields[0].Name = "mutated"
	assertFields(provider.Descriptor().ConfigFields)

	var foundInDescriptors bool
	for _, desc := range reg.Descriptors() {
		if desc.ID == providerID {
			foundInDescriptors = true
			assertFields(desc.ConfigFields)
		}
	}
	if !foundInDescriptors {
		t.Fatalf("Descriptors() 缺少 %s", providerID)
	}

	var foundInProviders bool
	for _, item := range reg.Providers() {
		if item.Descriptor().ID == providerID {
			foundInProviders = true
			assertFields(item.Descriptor().ConfigFields)
		}
	}
	if !foundInProviders {
		t.Fatalf("Providers() 缺少 %s", providerID)
	}
}

func TestStagePublishDeclarativeProtocolAndRestore(t *testing.T) {
	center, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const id = "custom-decl-proto"

	// 发布 v1
	planV1, prevV1, err := center.StagePublishDeclarativeProtocol(id, "", func(nextVersion string) ([]byte, error) {
		if nextVersion != "1.0.0" {
			t.Fatalf("首次发布版本应为 1.0.0，实际 %s", nextVersion)
		}
		return testProtocolPackage(t, id, nextVersion, "/v1/decl"), nil
	})
	if err != nil {
		t.Fatalf("StagePublish v1: %v", err)
	}
	if prevV1.Existed() {
		t.Fatal("首次发布前不应存在快照")
	}
	for _, item := range center.List() {
		if item.Manifest.ID == id {
			t.Fatal("StagePublishDeclarativeProtocol 不得提前修改内存快照")
		}
	}
	viewV1, _, err := center.CommitPlan(planV1)
	if err != nil {
		t.Fatalf("CommitPlan v1: %v", err)
	}
	mustSetEnabledTwoPhase(t, center, id, true)

	// 发布 v2 后执行单锁 RestoreRecord 回到 v1。
	planV2, _, err := center.StagePublishDeclarativeProtocol(id, viewV1.SHA256, func(nextVersion string) ([]byte, error) {
		if nextVersion != "2.0.0" {
			t.Fatalf("二次发布版本应为 2.0.0，实际 %s", nextVersion)
		}
		return testProtocolPackage(t, id, nextVersion, "/v2/decl"), nil
	})
	if err != nil {
		t.Fatalf("StagePublish v2: %v", err)
	}
	viewV2, prevBeforeV2, err := center.CommitPlan(planV2)
	if err != nil {
		t.Fatalf("CommitPlan v2: %v", err)
	}
	if viewV2.Manifest.Version != "2.0.0" {
		t.Fatalf("expected v2.0.0, got %s", viewV2.Manifest.Version)
	}
	if err := center.RestoreRecord(id, prevBeforeV2); err != nil {
		t.Fatalf("RestoreRecord v2->v1: %v", err)
	}
	adapter, ok := center.ProtocolRegistry().Resolve(id)
	if !ok || adapter.Metadata().Create != "POST /v1/decl" {
		t.Fatalf("回滚后应恢复 v1: ok=%v", ok)
	}
}

func TestStageInstallBlocksExecutablePaymentAndBuiltInReplacement(t *testing.T) {
	prevDevBuild := config.Cfg.PaymentPluginDevBuild
	t.Cleanup(func() { config.Cfg.PaymentPluginDevBuild = prevDevBuild })

	center, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	payPkg := testPaymentPackage(t, "thirdparty-pay", "thirdparty-pay-provider", "rpc")
	backendPayloadOnlyPkg := buildTestZip(t, map[string]string{
		"manifest.json":    `{"apiVersion":"yingce.plugin/v1","id":"sneaky-backend","version":"1.0.0","name":"Sneaky","author":"tester","contributes":{"smsProviders":[{"id":"sneaky-sms","label":"Sneaky"}]}}`,
		"backend/provider": "#!/bin/sh\nid\n",
	})

	// 1. 默认未开启 PaymentPluginDevBuild 时，拒绝上传支付插件和任何带 backend/ 载荷的插件包（403）。
	config.Cfg.PaymentPluginDevBuild = false
	for name, data := range map[string][]byte{"payment": payPkg, "backend_payload": backendPayloadOnlyPkg} {
		_, _, err := center.StageInstall(data, name+".yingce-plugin")
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != http.StatusForbidden {
			t.Fatalf("%s default upload expected 403 Forbidden, got %v", name, err)
		}
	}

	// 2. 生产环境即使显式开启 PaymentPluginDevBuild=true，仍强制拒绝上传（403）。
	t.Setenv("APP_ENV", "production")
	config.Cfg.PaymentPluginDevBuild = true
	for name, data := range map[string][]byte{"payment": payPkg, "backend_payload": backendPayloadOnlyPkg} {
		_, _, err := center.StageInstall(data, name+".yingce-plugin")
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != http.StatusForbidden {
			t.Fatalf("%s production upload expected 403 Forbidden, got %v", name, err)
		}
	}

	// 3. 即使本地开发环境允许上传支付插件，也严禁覆盖任何内置/官方插件（含内置支付插件）。
	t.Setenv("APP_ENV", "development")
	config.Cfg.PaymentPluginDevBuild = true
	if err := checkBuiltInReplacement(OriginOfficial); err == nil {
		t.Fatal("official plugin replacement must be rejected")
	} else if appErr, ok := err.(*kernel.AppError); !ok || appErr.Status != kernel.CodeConflict {
		t.Fatalf("official replacement expected 409 Conflict, got %v", err)
	}
	if err := checkBuiltInReplacement(OriginSystem); err == nil {
		t.Fatal("system plugin replacement must be rejected")
	}
	builtInPayPkg := testPaymentPackage(t, paymentPluginWeChatNative, paymentProviderWeChat, "rpc")
	_, _, err = center.StageInstall(builtInPayPkg, "override.yingce-plugin")
	var conflictErr *kernel.AppError
	if !errors.As(err, &conflictErr) || conflictErr.Status != kernel.CodeConflict {
		t.Fatalf("replacing built-in payment plugin expected 409 Conflict, got %v", err)
	}
}
