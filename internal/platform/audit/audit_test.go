package audit

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/testutil/testdb"
)

func TestListAdminAuditEventsMultiDimensionalFilters(t *testing.T) {
	db := testdb.OpenTestDB(t)

	seed := []AdminAuditEvent{
		{
			ID:           "audit-1",
			ActorUserID:  "admin-a",
			Action:       "user.save",
			TargetType:   "user",
			TargetID:     "u-100",
			Summary:      "修改用户分组与状态",
			MetadataJSON: `{"before":{"status":"active","userGroup":"default"},"after":{"status":"ban","userGroup":"vip"}}`,
			CreatedAt:    "2026-05-01T08:00:00Z",
		},
		{
			ID:           "audit-2",
			ActorUserID:  "admin-b",
			Action:       "plugin.availability.update",
			TargetType:   "plugin",
			TargetID:     "runninghub-workflow-provider",
			Summary:      "停用 RunningHub 插件",
			MetadataJSON: `{"before":{"available":true},"after":{"available":false},"source":"official"}`,
			CreatedAt:    "2026-05-02T12:30:00Z",
		},
		{
			ID:           "audit-3",
			ActorUserID:  "admin-a",
			Action:       "settings.storage.update",
			TargetType:   "system_setting",
			TargetID:     "storage",
			Summary:      "更新存储桶配置",
			MetadataJSON: `{"provider":"s3","bucket":"prod-assets"}`,
			CreatedAt:    "2026-05-05T18:00:00Z",
		},
	}
	for i := range seed {
		if err := db.Create(&seed[i]).Error; err != nil {
			t.Fatalf("seed audit event %s: %v", seed[i].ID, err)
		}
	}

	t.Run("按时间范围RFC3339与时区归一化筛选并返回完整MetadataJSON", func(t *testing.T) {
		res, err := ListAdminAuditEvents(db, ListQuery{
			// +08:00 的 2026-05-02T20:30:00+08:00 等价于 2026-05-02T12:30:00Z，精确命中 audit-2。
			StartAt: "2026-05-02T00:00:00Z",
			EndAt:   "2026-05-02T20:30:00+08:00",
		})
		if err != nil {
			t.Fatalf("ListAdminAuditEvents: %v", err)
		}
		if res.Total != 1 || len(res.Items) != 1 || res.Items[0].ID != "audit-2" {
			t.Fatalf("unexpected time range result: total=%d items=%+v", res.Total, res.Items)
		}
		if res.Items[0].MetadataJSON != seed[1].MetadataJSON {
			t.Fatalf("metadataJson mismatch: got %q want %q", res.Items[0].MetadataJSON, seed[1].MetadataJSON)
		}
	})

	t.Run("按YYYY-MM-DD日期区间筛选", func(t *testing.T) {
		res, err := ListAdminAuditEvents(db, ListQuery{
			StartAt: "2026-05-01",
			EndAt:   "2026-05-02",
		})
		if err != nil {
			t.Fatalf("ListAdminAuditEvents date range: %v", err)
		}
		if res.Total != 2 || len(res.Items) != 2 || res.Items[0].ID != "audit-2" || res.Items[1].ID != "audit-1" {
			t.Fatalf("unexpected date range result: total=%d items=%+v", res.Total, res.Items)
		}
	})

	t.Run("按Action与TargetType与ActorUserID与Keyword多维组合筛选", func(t *testing.T) {
		res, err := ListAdminAuditEvents(db, ListQuery{
			Action:      "user.save",
			TargetType:  "user",
			ActorUserID: "admin-a",
			Keyword:     "u-100",
			Page:        1,
			PageSize:    10,
		})
		if err != nil {
			t.Fatalf("ListAdminAuditEvents multi filter: %v", err)
		}
		if res.Total != 1 || len(res.Items) != 1 || res.Items[0].ID != "audit-1" {
			t.Fatalf("unexpected multi filter result: total=%d items=%+v", res.Total, res.Items)
		}
		if res.Items[0].MetadataJSON != seed[0].MetadataJSON {
			t.Fatalf("metadataJson mismatch: got %q want %q", res.Items[0].MetadataJSON, seed[0].MetadataJSON)
		}
	})

	t.Run("分页与空结果返回非nil切片", func(t *testing.T) {
		page1, err := ListAdminAuditEvents(db, ListQuery{Page: 1, PageSize: 2})
		if err != nil {
			t.Fatalf("page1: %v", err)
		}
		if page1.Total != 3 || len(page1.Items) != 2 || page1.Items[0].ID != "audit-3" || page1.Items[1].ID != "audit-2" {
			t.Fatalf("unexpected page1: %+v", page1)
		}
		empty, err := ListAdminAuditEvents(db, ListQuery{TargetType: "non-existent"})
		if err != nil {
			t.Fatalf("empty: %v", err)
		}
		if empty.Total != 0 || empty.Items == nil || len(empty.Items) != 0 {
			t.Fatalf("unexpected empty result: %+v", empty)
		}
	})

	t.Run("非法时间格式或起止时间倒置返回400", func(t *testing.T) {
		_, err := ListAdminAuditEvents(db, ListQuery{StartAt: "not-a-date"})
		var appErr *kernel.AppError
		if !errors.As(err, &appErr) || appErr.Status != http.StatusBadRequest {
			t.Fatalf("invalid startAt should return 400 AppError, got: %v", err)
		}
		_, err = ListAdminAuditEvents(db, ListQuery{
			StartAt: "2026-05-10T00:00:00Z",
			EndAt:   "2026-05-01T00:00:00Z",
		})
		if !errors.As(err, &appErr) || appErr.Status != http.StatusBadRequest {
			t.Fatalf("inverted range should return 400 AppError, got: %v", err)
		}
	})

	t.Run("关键词含下划线与百分号时不产生ILIKE通配失真", func(t *testing.T) {
		specialSeed := []AdminAuditEvent{
			{
				ID:          "audit-like-1",
				ActorUserID: "admin-like",
				Action:      "setting.update",
				TargetType:  string(TargetTypeSystemSetting),
				TargetID:    "quota_100%",
				Summary:     "调整配额 100%_real 上限",
				CreatedAt:   "2026-05-06T01:00:00Z",
			},
			{
				ID:          "audit-like-2",
				ActorUserID: "admin-like",
				Action:      "setting.update",
				TargetType:  string(TargetTypeSystemSetting),
				TargetID:    "quotaX1000",
				Summary:     "调整配额 1000Xreal 上限",
				CreatedAt:   "2026-05-06T02:00:00Z",
			},
		}
		for i := range specialSeed {
			if err := db.Create(&specialSeed[i]).Error; err != nil {
				t.Fatalf("seed like audit %s: %v", specialSeed[i].ID, err)
			}
		}
		res, err := ListAdminAuditEvents(db, ListQuery{Keyword: "100%_real"})
		if err != nil {
			t.Fatalf("ListAdminAuditEvents wildcard keyword: %v", err)
		}
		if res.Total != 1 || len(res.Items) != 1 || res.Items[0].ID != "audit-like-1" {
			t.Fatalf("wildcard keyword must match literal only, got total=%d items=%+v", res.Total, res.Items)
		}
	})

	t.Run("parseAuditTimeBound带毫秒下界不误召回上一秒记录", func(t *testing.T) {
		msSeed := []AdminAuditEvent{
			{
				ID:          "audit-ms-0",
				ActorUserID: "admin-ms",
				Action:      "user.save",
				TargetType:  string(TargetTypeUser),
				TargetID:    "u-ms-0",
				Summary:     "秒整点记录",
				CreatedAt:   "2026-05-07T10:00:00Z",
			},
			{
				ID:          "audit-ms-1",
				ActorUserID: "admin-ms",
				Action:      "user.save",
				TargetType:  string(TargetTypeUser),
				TargetID:    "u-ms-1",
				Summary:     "下一秒记录",
				CreatedAt:   "2026-05-07T10:00:01Z",
			},
		}
		for i := range msSeed {
			if err := db.Create(&msSeed[i]).Error; err != nil {
				t.Fatalf("seed ms audit %s: %v", msSeed[i].ID, err)
			}
		}
		res, err := ListAdminAuditEvents(db, ListQuery{
			ActorUserID: "admin-ms",
			StartAt:     "2026-05-07T10:00:00.500Z",
			EndAt:       "2026-05-07T10:00:01.900Z",
		})
		if err != nil {
			t.Fatalf("ListAdminAuditEvents ms range: %v", err)
		}
		if res.Total != 1 || len(res.Items) != 1 || res.Items[0].ID != "audit-ms-1" {
			t.Fatalf("ms startAt must not include 10:00:00Z, got total=%d items=%+v", res.Total, res.Items)
		}
	})

	t.Run("权威TargetType枚举完备性校验", func(t *testing.T) {
		all := AllTargetTypes()
		if len(all) != 28 {
			t.Fatalf("unexpected AllTargetTypes count: %d, want 28", len(all))
		}
		seen := make(map[TargetType]bool, len(all))
		for _, tt := range all {
			if strings.TrimSpace(string(tt)) == "" {
				t.Fatal("AllTargetTypes contains empty target type")
			}
			if seen[tt] {
				t.Fatalf("AllTargetTypes contains duplicate target type %q", tt)
			}
			seen[tt] = true
			if !ValidTargetType(string(tt)) {
				t.Fatalf("ValidTargetType(%q) should be true", tt)
			}
		}
		if ValidTargetType("non_existent_type") {
			t.Fatal("ValidTargetType must reject unknown target type")
		}
	})

	t.Run("支持ActorUserIDs与Keyword组合OR筛选且底层保持纯审计表返回", func(t *testing.T) {
		if err := AppendAdminAudit(db, "admin-pure-1", "user.save", string(TargetTypeUser), "u-pure-1", "保存纯审计记录", nil); err != nil {
			t.Fatalf("append pure audit 1: %v", err)
		}
		if err := AppendAdminAudit(db, "admin-pure-2", "channel.update", string(TargetTypeModelChannel), "ch-pure-1", "更新渠道命中关键字-omega", nil); err != nil {
			t.Fatalf("append pure audit 2: %v", err)
		}

		// Keyword 命中 admin-pure-2 的 summary，ActorUserIDs 命中 admin-pure-1，二者呈 OR 关系且完全不查询 users 表。
		res, err := ListAdminAuditEvents(db, ListQuery{
			Keyword:      "omega",
			ActorUserIDs: []string{" ", "admin-pure-1", "admin-pure-1"},
			Page:         1,
			PageSize:     10,
		})
		if err != nil {
			t.Fatalf("ListAdminAuditEvents with ActorUserIDs + Keyword: %v", err)
		}
		if res.Total != 2 || len(res.Items) != 2 {
			t.Fatalf("expected 2 events matched by Keyword OR ActorUserIDs, got total=%d len=%d", res.Total, len(res.Items))
		}
		for _, item := range res.Items {
			if item.ActorUsername != "" || item.TargetLabel != "" {
				t.Fatalf("platform/audit must return pure audit columns without cross-module hydration, got %+v", item)
			}
		}

		// 仅传 ActorUserIDs 时按 IN 精确过滤，且与 ActorUserID 保持 AND 约束。
		onlyIDs, err := ListAdminAuditEvents(db, ListQuery{
			ActorUserIDs: []string{"admin-pure-1"},
			Page:         1,
			PageSize:     10,
		})
		if err != nil {
			t.Fatalf("ListAdminAuditEvents ActorUserIDs only: %v", err)
		}
		if onlyIDs.Total != 1 || len(onlyIDs.Items) != 1 || onlyIDs.Items[0].ActorUserID != "admin-pure-1" {
			t.Fatalf("unexpected ActorUserIDs-only result: %+v", onlyIDs)
		}

		// 按目标查询同样支持 ActorUserIDs + Keyword 组合并返回纯审计表字段。
		byTarget, err := ListAdminAuditEventsByTarget(db, string(TargetTypeUser), "u-pure-1", ListQuery{
			Keyword:      "not-in-summary",
			ActorUserIDs: []string{"admin-pure-1"},
			Page:         1,
			PageSize:     10,
		})
		if err != nil {
			t.Fatalf("ListAdminAuditEventsByTarget with ActorUserIDs: %v", err)
		}
		if byTarget.Total != 1 || len(byTarget.Items) != 1 || byTarget.Items[0].ActorUsername != "" || byTarget.Items[0].TargetLabel != "" {
			t.Fatalf("unexpected ListAdminAuditEventsByTarget result: %+v", byTarget)
		}
	})
}

// TestPlatformAuditHasNoBusinessTableSQL 永久架构守卫：确保 internal/platform/audit 纯粹归属基础设施层，
// 不得重新引入 hydrate.go、不得在非测试源文件中出现任何上层业务表名 SQL 或跨表 Table(...) 查询。
func TestPlatformAuditHasNoBusinessTableSQL(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("unable to resolve current test file path")
	}
	pkgDir := filepath.Dir(thisFile)

	if _, err := os.Stat(filepath.Join(pkgDir, "hydrate.go")); err == nil {
		t.Fatal("internal/platform/audit/hydrate.go 必须已物理删除，跨业务表水合归口 admin 模块")
	}

	forbiddenTables := []string{
		"users",
		"user_groups",
		"model_channels",
		"channel_models",
		"logical_models",
		"model_capability_templates",
		"prompts",
		"prompt_categories",
		"topup_products",
		"banner_announcements",
		"tasks",
		"billing_orders",
		"payment_orders",
		"canvas_projects",
		"api_call_logs",
		"client_diagnostic_reports",
	}
	tableSQLPatterns := make([]*regexp.Regexp, 0, len(forbiddenTables))
	for _, tbl := range forbiddenTables {
		tableSQLPatterns = append(tableSQLPatterns, regexp.MustCompile(`(?i)(?:^|\b(?:from|join|into|update|table)\s+|\s)`+regexp.QuoteMeta(tbl)+`(?:\b|\.)`))
	}

	entries, err := os.ReadDir(pkgDir)
	if err != nil {
		t.Fatalf("read audit package dir: %v", err)
	}
	fset := token.NewFileSet()
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || strings.HasPrefix(name, "._") || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		fullPath := filepath.Join(pkgDir, name)
		file, parseErr := parser.ParseFile(fset, fullPath, nil, 0)
		if parseErr != nil {
			t.Fatalf("parse %s: %v", name, parseErr)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			switch n := node.(type) {
			case *ast.CallExpr:
				if sel, ok := n.Fun.(*ast.SelectorExpr); ok && sel.Sel != nil && sel.Sel.Name == "Table" && len(n.Args) > 0 {
					if lit, ok := n.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
						if tbl, uerr := strconv.Unquote(lit.Value); uerr == nil && tbl != "admin_audit_events" {
							pos := fset.Position(n.Pos())
							t.Errorf("%s:%d 禁止 platform/audit 通过 .Table(%q) 查询上层业务表", name, pos.Line, tbl)
						}
					}
				}
			case *ast.BasicLit:
				if n.Kind != token.STRING {
					return true
				}
				val, uerr := strconv.Unquote(n.Value)
				if uerr != nil {
					return true
				}
				trimmed := strings.TrimSpace(val)
				for idx, tbl := range forbiddenTables {
					if strings.EqualFold(trimmed, tbl) || tableSQLPatterns[idx].MatchString(val) {
						pos := fset.Position(n.Pos())
						t.Errorf("%s:%d 禁止 platform/audit 源码出现上层业务表 %q 引用: %q", name, pos.Line, tbl, val)
					}
				}
			}
			return true
		})
	}
}
