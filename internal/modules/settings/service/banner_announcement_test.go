package service

import (
	"mfncanvas/internal/testutil/testdb"
	"testing"

	"mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/kernel"
)

func TestBannerLifecycle(t *testing.T) {
	db := testdb.OpenTestDB(t)
	svc := New(db)
	req := CreateBannerAnnouncementRequest{Title: "站点更新", Status: "active", NoticeType: "notice"}
	banner, err := svc.CreateBannerAnnouncement("admin-1", req)
	if err != nil {
		t.Fatal(err)
	}
	active, err := svc.ActiveBannerAnnouncements()
	if err != nil || len(active) != 1 || active[0].ID != banner.ID || active[0].CreatedBy != "admin-1" {
		t.Fatalf("公开通知: %+v, %v", active, err)
	}
	req.Status = "disabled"
	if _, err := svc.UpdateBannerAnnouncement("admin-2", banner.ID, req); err != nil {
		t.Fatal(err)
	}
	if active, err := svc.ActiveBannerAnnouncements(); err != nil || active == nil || len(active) != 0 {
		t.Fatalf("停用后应返回空数组: %+v, %v", active, err)
	}
	page, err := svc.AdminBannerAnnouncementPage(kernel.Query{Status: "disabled", Keyword: "更新"})
	if err != nil || page.Total != 1 || len(page.Banners) != 1 || page.Banners[0].CreatedBy != "admin-1" {
		t.Fatalf("后台筛选: %+v, %v", page, err)
	}
	if err := svc.DeleteBannerAnnouncement("admin-3", banner.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteBannerAnnouncement("admin-3", banner.ID); err == nil || err.Error() != "常驻通知不存在" {
		t.Fatalf("重复删除: %v", err)
	} else if appErr, ok := err.(*kernel.AppError); !ok || appErr.Status != kernel.CodeNotFound {
		t.Fatalf("重复删除应为 NotFound AppError: %v", err)
	}
	for action, actor := range map[string]string{"banner_announcement.create": "admin-1", "banner_announcement.update": "admin-2", "banner_announcement.delete": "admin-3"} {
		var count int64
		if err := db.Model(&audit.AdminAuditEvent{}).Where("action = ? AND actor_user_id = ? AND target_id = ?", action, actor, banner.ID).Count(&count).Error; err != nil || count != 1 {
			t.Fatalf("缺少审计 %s: count=%d err=%v", action, count, err)
		}
	}
}

func TestBannerValidationErrorsAreBadRequest(t *testing.T) {
	svc := New(testdb.OpenTestDB(t))
	_, err := svc.CreateBannerAnnouncement("admin-1", CreateBannerAnnouncementRequest{Title: "x", Status: "bogus", NoticeType: "notice"})
	if appErr, ok := err.(*kernel.AppError); !ok || appErr.Status != kernel.CodeInvalidArgument {
		t.Fatalf("业务校验应为 BadRequest AppError: %#v", err)
	}
}
