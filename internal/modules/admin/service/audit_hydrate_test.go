package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"testing"

	"gorm.io/gorm"

	audit "mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/userprincipal"
	"mfncanvas/internal/testutil/testdb"
)

type capturedLogRecord struct {
	Level slog.Level
	Msg   string
	Attrs map[string]any
}

type captureSlogHandler struct {
	mu      sync.Mutex
	records []capturedLogRecord
}

func (h *captureSlogHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *captureSlogHandler) Handle(_ context.Context, r slog.Record) error {
	attrs := make(map[string]any, r.NumAttrs())
	r.Attrs(func(a slog.Attr) bool {
		attrs[a.Key] = a.Value.Any()
		return true
	})
	h.mu.Lock()
	h.records = append(h.records, capturedLogRecord{
		Level: r.Level,
		Msg:   r.Message,
		Attrs: attrs,
	})
	h.mu.Unlock()
	return nil
}

func (h *captureSlogHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *captureSlogHandler) WithGroup(string) slog.Handler      { return h }

func (h *captureSlogHandler) snapshot() []capturedLogRecord {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]capturedLogRecord, len(h.records))
	copy(out, h.records)
	return out
}

type dbBackedDetailAudit struct{ db *gorm.DB }

func (a dbBackedDetailAudit) CountAdminAuditByTarget(targetType, targetID string) (int64, error) {
	return audit.CountAdminAuditByTarget(a.db, targetType, targetID)
}

func (a dbBackedDetailAudit) ListAdminAuditEventsByTarget(ctx context.Context, targetType, targetID string, query audit.ListQuery) (audit.AdminAuditEventList, error) {
	return ListAdminAuditEventsByTarget(ctx, a.db, targetType, targetID, query)
}

func TestAdminAuditListKeywordActorSearchAndFull10TableHydration(t *testing.T) {
	db := testdb.OpenTestDB(t)
	ctx := context.Background()

	// 1. 准备全部 10 张业务对象表测试数据。
	execOrFail := func(sql string) {
		t.Helper()
		if err := db.Exec(sql).Error; err != nil {
			t.Fatalf("exec %s: %v", sql, err)
		}
	}
	execOrFail(`INSERT INTO users (id, username, display_name, role, status) VALUES
		('admin-hy-1', 'root_ops_100%', '运维主管', 'admin', 'active'),
		('admin-hy-2', 'other_ops', '其他值班', 'admin', 'active'),
		('u-hy-target', 'alice_user', '', 'user', 'active')`)
	execOrFail(`INSERT INTO user_groups (id, code, name) VALUES ('ug-hy-1', 'vip_pro', 'VIP 尊享组')`)
	execOrFail(`INSERT INTO model_channels (id, name, api_format, base_url, enabled) VALUES ('ch-hy-1', '官方 OpenAI 主线', 'openai', 'https://api.example.com', true)`)
	execOrFail(`INSERT INTO channel_models (id, channel_id, model_key, display_name) VALUES ('cm-hy-1', 'ch-hy-1', 'gpt-4o-mini', 'GPT-4o Mini')`)
	execOrFail(`INSERT INTO logical_models (id, code, name) VALUES ('lm-hy-1', 'flux-pro', 'Flux Pro 逻辑模型')`)
	execOrFail(`INSERT INTO model_capability_templates (id, name, capability, capability_config_json) VALUES ('tpl-hy-1', '标准文生图模板', 'image', '{}')`)
	execOrFail(`INSERT INTO prompts (id, title) VALUES ('pr-hy-1', '赛博霓虹人像')`)
	execOrFail(`INSERT INTO prompt_categories (category, name) VALUES ('cat-hy-1', '人像摄影')`)
	execOrFail(`INSERT INTO topup_products (id, name) VALUES ('prod-hy-1', '100元算力加油包')`)
	execOrFail(`INSERT INTO banner_announcements (id, title) VALUES ('ban-hy-1', '国庆维护公告')`)

	type auditCase struct {
		action     string
		targetType audit.TargetType
		targetID   string
		metadata   map[string]any
		wantLabel  string
	}
	cases := []auditCase{
		{"user.save", audit.TargetTypeUser, "u-hy-target", nil, "alice_user"},
		{"user_group.update", audit.TargetTypeUserGroup, "ug-hy-1", nil, "VIP 尊享组 (vip_pro)"},
		{"channel.update", audit.TargetTypeModelChannel, "ch-hy-1", nil, "官方 OpenAI 主线"},
		{"channel_model.update", audit.TargetTypeChannelModel, "cm-hy-1", nil, "GPT-4o Mini (gpt-4o-mini)"},
		{"logical_model.update", audit.TargetTypeLogicalModel, "lm-hy-1", nil, "Flux Pro 逻辑模型 (flux-pro)"},
		{"capability_template.update", audit.TargetTypeCapabilityTemplate, "tpl-hy-1", nil, "标准文生图模板"},
		{"prompt.update", audit.TargetTypePrompt, "pr-hy-1", nil, "赛博霓虹人像"},
		{"prompt_category.update", audit.TargetTypePromptCategory, "cat-hy-1", nil, "人像摄影"},
		{"topup_product.update", audit.TargetTypeTopupProduct, "prod-hy-1", nil, "100元算力加油包"},
		{"banner.update", audit.TargetTypeBannerAnnouncement, "ban-hy-1", nil, "国庆维护公告"},
		{"settings.storage.update", audit.TargetTypeSystemSetting, "storage", nil, "对象存储设置"},
		{"payment.provider.update", audit.TargetTypePaymentProvider, "alipay", nil, "支付宝"},
		{"plugin.update", audit.TargetTypePlugin, "plg-1", map[string]any{"name": "官方生图协议"}, "官方生图协议"},
	}
	for _, tc := range cases {
		if err := audit.AppendAdminAudit(db, "admin-hy-1", tc.action, string(tc.targetType), tc.targetID, "执行 "+tc.action, tc.metadata); err != nil {
			t.Fatalf("append audit %s: %v", tc.action, err)
		}
	}
	// 额外写入一条另一管理员事件，验证关键词搜管理员用户名/昵称精确隔离。
	if err := audit.AppendAdminAudit(db, "admin-hy-2", "settings.basic.update", string(audit.TargetTypeSystemSetting), "basic", "修改站点基础设置", nil); err != nil {
		t.Fatalf("append other admin audit: %v", err)
	}

	// 2. 按管理员用户名（含 % 通配符）关键词检索，验证全部 13 条命中并完成 10 类对象表 + 静态映射 + Metadata 批量回填。
	byUsername, err := ListAdminAuditEvents(ctx, db, audit.ListQuery{
		Keyword:  "root_ops_100%",
		Page:     1,
		PageSize: 50,
	})
	if err != nil {
		t.Fatalf("ListAdminAuditEvents by username: %v", err)
	}
	if byUsername.Total != int64(len(cases)) || len(byUsername.Items) != len(cases) {
		t.Fatalf("expected %d events for root_ops_100%%, got total=%d len=%d", len(cases), byUsername.Total, len(byUsername.Items))
	}
	gotLabels := make(map[string]string, len(byUsername.Items))
	for _, item := range byUsername.Items {
		if item.ActorUsername != "运维主管 (@root_ops_100%)" {
			t.Fatalf("unexpected actorUsername=%q for action=%s", item.ActorUsername, item.Action)
		}
		gotLabels[item.Action] = item.TargetLabel
	}
	for _, tc := range cases {
		if gotLabels[tc.action] != tc.wantLabel {
			t.Errorf("action %s targetLabel = %q, want %q", tc.action, gotLabels[tc.action], tc.wantLabel)
		}
	}

	// 3. 按管理员展示昵称检索同样生效。
	byDisplayName, err := ListAdminAuditEvents(ctx, db, audit.ListQuery{
		Keyword:  "其他值班",
		Page:     1,
		PageSize: 10,
	})
	if err != nil {
		t.Fatalf("ListAdminAuditEvents by display_name: %v", err)
	}
	if byDisplayName.Total != 1 || len(byDisplayName.Items) != 1 || byDisplayName.Items[0].ActorUserID != "admin-hy-2" {
		t.Fatalf("unexpected display_name search result: %+v", byDisplayName)
	}
	if byDisplayName.Items[0].ActorUsername != "其他值班 (@other_ops)" || byDisplayName.Items[0].TargetLabel != "站点基础设置" {
		t.Fatalf("unexpected hydrated item: %+v", byDisplayName.Items[0])
	}

	// 4. 用户详情审计 Tab（通过 UserDetailAggregator.AdminUserAuditEvents）按管理员用户名检索与水合。
	agg := NewUserDetailAggregator(UserDetailAggregatorDeps{
		Audit: dbBackedDetailAudit{db: db},
	})
	userTabRes, err := agg.AdminUserAuditEvents(
		ctx,
		userprincipal.Actor{ID: "admin-hy-1", Role: "admin"},
		"u-hy-target",
		kernel.Query{Keyword: "运维主管", Page: 1, PageSize: 20},
	)
	if err != nil {
		t.Fatalf("AdminUserAuditEvents failed: %v", err)
	}
	if userTabRes.Total != 1 || len(userTabRes.Items) != 1 {
		t.Fatalf("expected 1 user detail audit event, got %+v", userTabRes)
	}
	if userTabRes.Items[0].ActorUsername != "运维主管 (@root_ops_100%)" || userTabRes.Items[0].TargetLabel != "alice_user" {
		t.Fatalf("unexpected hydrated user detail audit item: %+v", userTabRes.Items[0])
	}
}

func TestHydrateAuditEventsLogsWarningOnQueryFailureWithoutBlocking(t *testing.T) {
	db := testdb.OpenTestDB(t)

	handler := &captureSlogHandler{}
	prev := slog.Default()
	slog.SetDefault(slog.New(handler))
	defer slog.SetDefault(prev)

	// 注册仅对 model_channels 报错的只读回调，验证水合故障绝不静默吞错且不阻塞其他表与主查询降级。
	injectedErr := errors.New("simulated column schema drift on model_channels")
	const cbName = "test:fail_model_channels_hydrate"
	if err := db.Callback().Query().Before("gorm:query").Register(cbName, func(tx *gorm.DB) {
		if tx.Statement != nil && tx.Statement.Table == "model_channels" {
			_ = tx.AddError(injectedErr)
		}
	}); err != nil {
		t.Fatalf("register query callback: %v", err)
	}
	defer func() {
		_ = db.Callback().Query().Remove(cbName)
	}()

	if err := db.Exec(`INSERT INTO users (id, username, display_name, role, status) VALUES ('admin-warn-1', 'ops_warn', '', 'admin', 'active')`).Error; err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if err := audit.AppendAdminAudit(db, "admin-warn-1", "channel.delete", string(audit.TargetTypeModelChannel), "ch-broken-id", "删除渠道", nil); err != nil {
		t.Fatalf("append audit: %v", err)
	}

	res, err := ListAdminAuditEvents(context.Background(), db, audit.ListQuery{
		ActorUserID: "admin-warn-1",
		Page:        1,
		PageSize:    10,
	})
	if err != nil {
		t.Fatalf("ListAdminAuditEvents must not fail when hydration fails: %v", err)
	}
	if res.Total != 1 || len(res.Items) != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}
	// 健康表 users 仍正常回填，故障表 model_channels 降级保留原始 TargetID（TargetLabel 为空）。
	if res.Items[0].ActorUsername != "ops_warn" {
		t.Fatalf("expected healthy users table to hydrate actorUsername=ops_warn, got %q", res.Items[0].ActorUsername)
	}
	if res.Items[0].TargetID != "ch-broken-id" || res.Items[0].TargetLabel != "" {
		t.Fatalf("expected failed table to degrade to raw TargetID with empty TargetLabel, got id=%q label=%q", res.Items[0].TargetID, res.Items[0].TargetLabel)
	}

	foundWarn := false
	for _, rec := range handler.snapshot() {
		if rec.Level == slog.LevelWarn && rec.Msg == "审计对象名称批量水合失败" && rec.Attrs["table"] == "model_channels" && rec.Attrs["err"] != nil {
			foundWarn = true
			break
		}
	}
	if !foundWarn {
		t.Fatalf("expected slog.Warn with msg='审计对象名称批量水合失败' table='model_channels' and err, got logs=%+v", handler.snapshot())
	}
}

func TestAdminAuditKeywordActorFiltersAdminRoleAndPropagatesCancellation(t *testing.T) {
	db := testdb.OpenTestDB(t)
	ctx := context.Background()

	// 1. 写入 210 个普通用户（id 字典序全部小于管理员，用户名均含共享前缀），
	// 验证关键词预查限定 role='admin'，绝不被普通用户挤占 LIMIT 200 漏搜管理员。
	for i := 0; i < 210; i++ {
		if err := db.Exec(
			`INSERT INTO users (id, username, display_name, role, status) VALUES (?, ?, ?, 'user', 'active')`,
			fmt.Sprintf("000-user-%03d", i),
			fmt.Sprintf("shared_ops_user_%03d", i),
			"普通用户",
		).Error; err != nil {
			t.Fatalf("seed user %d: %v", i, err)
		}
	}
	if err := db.Exec(`INSERT INTO users (id, username, display_name, role, status) VALUES ('zzz-admin-last', 'shared_ops_admin', '值班总监', 'admin', 'active')`).Error; err != nil {
		t.Fatalf("seed admin: %v", err)
	}
	if err := audit.AppendAdminAudit(db, "zzz-admin-last", "settings.basic.update", string(audit.TargetTypeSystemSetting), "basic", "更新配置", nil); err != nil {
		t.Fatalf("append admin audit: %v", err)
	}

	res, err := ListAdminAuditEvents(ctx, db, audit.ListQuery{Keyword: "shared_ops", Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("ListAdminAuditEvents failed: %v", err)
	}
	if res.Total != 1 || len(res.Items) != 1 || res.Items[0].ActorUserID != "zzz-admin-last" {
		t.Fatalf("admin actor must not be crowded out by regular users: got %+v", res)
	}

	// 2. 预取消上下文：ListAdminAuditEvents 与 UserDetailAggregator.AdminUserAuditEvents 必须立即透传 context.Canceled 且零额外日志。
	handler := &captureSlogHandler{}
	prev := slog.Default()
	slog.SetDefault(slog.New(handler))
	defer slog.SetDefault(prev)

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ListAdminAuditEvents(canceledCtx, db, audit.ListQuery{Keyword: "shared_ops", Page: 1, PageSize: 20}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled from ListAdminAuditEvents, got %v", err)
	}
	agg := NewUserDetailAggregator(UserDetailAggregatorDeps{Audit: dbBackedDetailAudit{db: db}})
	if _, err := agg.AdminUserAuditEvents(canceledCtx, userprincipal.Actor{ID: "zzz-admin-last", Role: "admin"}, "000-user-001", kernel.Query{Page: 1, PageSize: 10}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled from AdminUserAuditEvents, got %v", err)
	}

	// 3. 水合阶段中途遇上下文取消：立即中止后续对象表查询、向上返回 context.Canceled 且不打无用 slog.Warn。
	if err := audit.AppendAdminAudit(db, "zzz-admin-last", "channel.update", string(audit.TargetTypeModelChannel), "ch-cancel-1", "改渠道", nil); err != nil {
		t.Fatal(err)
	}
	if err := audit.AppendAdminAudit(db, "zzz-admin-last", "prompt.update", string(audit.TargetTypePrompt), "pr-cancel-1", "改提示词", nil); err != nil {
		t.Fatal(err)
	}
	midCtx, midCancel := context.WithCancel(context.Background())
	defer midCancel()
	queriedAfterCancel := false
	const cbName = "test:cancel_mid_hydrate"
	if err := db.Callback().Query().Before("gorm:query").Register(cbName, func(tx *gorm.DB) {
		if tx.Statement == nil {
			return
		}
		if tx.Statement.Table == "model_channels" {
			midCancel()
			_ = tx.AddError(context.Canceled)
			return
		}
		if tx.Statement.Table == "prompts" {
			queriedAfterCancel = true
		}
	}); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Callback().Query().Remove(cbName) }()

	if _, err := ListAdminAuditEvents(midCtx, db, audit.ListQuery{ActorUserID: "zzz-admin-last", Page: 1, PageSize: 20}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled on mid-hydration cancel, got %v", err)
	}
	if queriedAfterCancel {
		t.Fatal("hydration must stop immediately on context cancellation without querying remaining tables")
	}
	for _, rec := range handler.snapshot() {
		if rec.Level == slog.LevelWarn && rec.Msg == "审计对象名称批量水合失败" {
			t.Fatalf("cancellation must not emit noisy slog.Warn: %+v", rec)
		}
	}
}
