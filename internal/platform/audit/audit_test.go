package audit

import (
	"errors"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/testutil/testdb"
	"net/http"
	"testing"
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
		if len(all) < 20 {
			t.Fatalf("unexpected AllTargetTypes count: %d", len(all))
		}
		for _, tt := range all {
			if !ValidTargetType(string(tt)) {
				t.Fatalf("ValidTargetType(%q) should be true", tt)
			}
		}
		if ValidTargetType("non_existent_type") {
			t.Fatal("ValidTargetType must reject unknown target type")
		}
	})
}
